// Package controller holds the RolloutGuard reconciler.
package controller

import (
	"context"
	"fmt"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	guardv1 "github.com/kenanatasoy/rollout-guard/api/v1alpha1"
	"github.com/kenanatasoy/rollout-guard/internal/prometheus"
)

// deploymentNameIndex lets us find the guards that point at a Deployment.
const deploymentNameIndex = "spec.deploymentName"

// RolloutGuardReconciler watches RolloutGuards and the Deployments they protect.
type RolloutGuardReconciler struct {
	client.Client
	Prometheus prometheus.Querier
	Recorder   record.EventRecorder
	// Now is injectable so tests can move time forward.
	Now func() time.Time
}

func (r *RolloutGuardReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// +kubebuilder:rbac:groups=guard.kenanatasoy.dev,resources=rolloutguards,verbs=get;list;watch
// +kubebuilder:rbac:groups=guard.kenanatasoy.dev,resources=rolloutguards/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=apps,resources=replicasets,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch

// Reconcile runs one step of the guard's state machine:
//
//	new revision seen ──► Observing ──(window passes)──► Healthy
//	                         │
//	                         └─(N consecutive breaches)──► RolledBack ──► Healthy (restored revision)
func (r *RolloutGuardReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var guard guardv1.RolloutGuard
	if err := r.Get(ctx, req.NamespacedName, &guard); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	spec := guard.Spec.Defaults()
	interval := time.Duration(spec.IntervalSeconds) * time.Second
	st := guard.Status.DeepCopy()

	threshold, err := strconv.ParseFloat(spec.Threshold, 64)
	if err != nil {
		return r.fail(ctx, &guard, st, fmt.Sprintf("invalid threshold %q: %v", spec.Threshold, err), 0)
	}

	var deploy appsv1.Deployment
	if err := r.Get(ctx, types.NamespacedName{Namespace: guard.Namespace, Name: spec.DeploymentName}, &deploy); err != nil {
		if apierrors.IsNotFound(err) {
			return r.fail(ctx, &guard, st, fmt.Sprintf("deployment %q not found", spec.DeploymentName), interval)
		}
		return ctrl.Result{}, err
	}
	revision, err := deploymentRevision(&deploy)
	if err != nil {
		// The Deployment controller has not stamped it yet; try again shortly.
		return ctrl.Result{RequeueAfter: 2 * time.Second}, nil
	}

	now := r.now()

	switch {
	// First time we see this Deployment: trust what is running now.
	case st.LastHealthyRevision == 0:
		st.LastHealthyRevision = revision
		st.ObservedRevision = revision
		st.Phase = guardv1.PhaseHealthy
		st.Message = fmt.Sprintf("baseline: revision %d is the current healthy revision", revision)
		return r.save(ctx, &guard, st, 0)

	// The revision we restored after a rollback: accept it as healthy.
	case revision != st.ObservedRevision && st.RollbackTemplateHash != "" &&
		currentTemplateHash(ctx, r.Client, &deploy, revision) == st.RollbackTemplateHash:
		st.LastHealthyRevision = revision
		st.ObservedRevision = revision
		st.RollbackTemplateHash = ""
		st.ConsecutiveFailures = 0
		st.ObservationStarted = nil
		st.Phase = guardv1.PhaseHealthy
		st.Message = fmt.Sprintf("restored template is now revision %d", revision)
		return r.save(ctx, &guard, st, 0)

	// A new rollout started: open an observation window.
	case revision != st.ObservedRevision:
		st.ObservedRevision = revision
		st.ObservationStarted = &metav1.Time{Time: now}
		st.ConsecutiveFailures = 0
		st.LastValue = ""
		st.Phase = guardv1.PhaseObserving
		st.Message = fmt.Sprintf("observing revision %d for %ds", revision, spec.ObservationWindowSeconds)
		r.Recorder.Eventf(&guard, corev1.EventTypeNormal, "ObservationStarted",
			"Watching revision %d of %s", revision, deploy.Name)
		return r.save(ctx, &guard, st, interval)

	// We just rolled back and the Deployment controller has not created the
	// restored revision yet: wait, never judge the bad revision twice.
	case st.Phase == guardv1.PhaseRolledBack && revision == st.ObservedRevision:
		return ctrl.Result{RequeueAfter: 2 * time.Second}, nil

	// Nothing to judge: current revision is the healthy one.
	case revision == st.LastHealthyRevision:
		if st.Phase != guardv1.PhaseRolledBack {
			st.Phase = guardv1.PhaseHealthy
		}
		return r.save(ctx, &guard, st, 0)
	}

	// Observing: run one health check.
	qctx, cancel := context.WithTimeout(ctx, time.Duration(spec.Prometheus.TimeoutSeconds)*time.Second)
	value, qerr := r.Prometheus.Query(qctx, spec.Prometheus.URL, spec.Prometheus.Query)
	cancel()
	if qerr == nil {
		st.LastValue = strconv.FormatFloat(value, 'g', 6, 64)
	}

	observedFor := time.Duration(0)
	if st.ObservationStarted != nil {
		observedFor = now.Sub(st.ObservationStarted.Time)
	}
	res := Evaluate(Check{
		Value: value, QueryErr: qerr, Threshold: threshold,
		ConsecutiveFailures: st.ConsecutiveFailures, FailureThreshold: spec.FailureThreshold,
		ObservedFor: observedFor, Window: time.Duration(spec.ObservationWindowSeconds) * time.Second,
	})
	st.ConsecutiveFailures = res.ConsecutiveFailures
	st.Message = res.Message
	logger.V(1).Info("health check", "revision", revision, "value", st.LastValue, "verdict", res.Verdict.String())

	switch res.Verdict {
	case MarkHealthy:
		st.LastHealthyRevision = revision
		st.ObservationStarted = nil
		st.Phase = guardv1.PhaseHealthy
		r.Recorder.Eventf(&guard, corev1.EventTypeNormal, "RevisionHealthy",
			"Revision %d of %s passed its observation window", revision, deploy.Name)
		return r.save(ctx, &guard, st, 0)

	case RollBack:
		if spec.DryRun {
			st.Message = fmt.Sprintf("dry run: would roll back %s from revision %d to %d (%s)",
				deploy.Name, revision, st.LastHealthyRevision, res.Message)
			r.Recorder.Event(&guard, corev1.EventTypeWarning, "DryRunRollback", st.Message)
			return r.save(ctx, &guard, st, interval)
		}
		hash, err := rollBack(ctx, r.Client, &deploy, revision, st.LastHealthyRevision)
		if err != nil {
			return r.fail(ctx, &guard, st, fmt.Sprintf("rollback failed: %v", err), interval)
		}
		st.Phase = guardv1.PhaseRolledBack
		st.RollbackTemplateHash = hash
		st.LastRollbackTime = &metav1.Time{Time: now}
		st.ObservationStarted = nil
		st.ConsecutiveFailures = 0
		st.Message = fmt.Sprintf("rolled back %s from revision %d to %d: %s",
			deploy.Name, revision, st.LastHealthyRevision, res.Message)
		r.Recorder.Event(&guard, corev1.EventTypeWarning, "RolledBack", st.Message)
		logger.Info("rolled back deployment", "deployment", deploy.Name, "from", revision, "to", st.LastHealthyRevision)
		return r.save(ctx, &guard, st, 0)

	default:
		return r.save(ctx, &guard, st, interval)
	}
}

func (r *RolloutGuardReconciler) save(ctx context.Context, g *guardv1.RolloutGuard, st *guardv1.RolloutGuardStatus, requeue time.Duration) (ctrl.Result, error) {
	g.Status = *st
	if err := r.Status().Update(ctx, g); err != nil {
		if apierrors.IsConflict(err) {
			return ctrl.Result{Requeue: true}, nil
		}
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: requeue}, nil
}

func (r *RolloutGuardReconciler) fail(ctx context.Context, g *guardv1.RolloutGuard, st *guardv1.RolloutGuardStatus, msg string, requeue time.Duration) (ctrl.Result, error) {
	st.Phase = guardv1.PhaseError
	st.Message = msg
	r.Recorder.Event(g, corev1.EventTypeWarning, "Error", msg)
	return r.save(ctx, g, st, requeue)
}

// SetupWithManager wires the controller: it reconciles guards and also wakes
// up the matching guards whenever their Deployment changes.
func (r *RolloutGuardReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &guardv1.RolloutGuard{}, deploymentNameIndex,
		func(obj client.Object) []string {
			return []string{obj.(*guardv1.RolloutGuard).Spec.DeploymentName}
		}); err != nil {
		return err
	}
	return ctrl.NewControllerManagedBy(mgr).
		// Only spec changes re-trigger a guard: our own status writes must not,
		// otherwise checks would run back to back instead of every interval.
		For(&guardv1.RolloutGuard{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Watches(&appsv1.Deployment{}, handler.EnqueueRequestsFromMapFunc(r.guardsForDeployment)).
		Complete(r)
}

func (r *RolloutGuardReconciler) guardsForDeployment(ctx context.Context, obj client.Object) []reconcile.Request {
	var guards guardv1.RolloutGuardList
	if err := r.List(ctx, &guards, client.InNamespace(obj.GetNamespace()),
		client.MatchingFields{deploymentNameIndex: obj.GetName()}); err != nil {
		return nil
	}
	reqs := make([]reconcile.Request, 0, len(guards.Items))
	for _, g := range guards.Items {
		reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Namespace: g.Namespace, Name: g.Name}})
	}
	return reqs
}
