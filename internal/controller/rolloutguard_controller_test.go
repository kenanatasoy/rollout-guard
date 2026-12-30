package controller

import (
	"context"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	guardv1 "github.com/kenanatasoy/rollout-guard/api/v1alpha1"
)

// fakeProm returns a scripted value.
type fakeProm struct{ value float64 }

func (f *fakeProm) Query(context.Context, string, string) (float64, error) { return f.value, nil }

const ns = "shop"

var (
	trueVal  = true
	deployID = types.UID("deploy-uid")
	key      = types.NamespacedName{Namespace: ns, Name: "checkout-guard"}
)

func replicaSet(rev, hash, image string) *appsv1.ReplicaSet {
	return &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Name: "checkout-" + hash, Namespace: ns,
			Labels:          map[string]string{"app": "checkout", podTemplateHashLabel: hash},
			Annotations:     map[string]string{revisionAnnotation: rev},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: "checkout", UID: deployID, Controller: &trueVal}},
		},
		Spec: appsv1.ReplicaSetSpec{Template: podTemplate(image, hash)},
	}
}

func podTemplate(image, hash string) corev1.PodTemplateSpec {
	labels := map[string]string{"app": "checkout"}
	if hash != "" {
		labels[podTemplateHashLabel] = hash
	}
	return corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: labels},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: image}}},
	}
}

type harness struct {
	t    *testing.T
	c    client.Client
	r    *RolloutGuardReconciler
	prom *fakeProm
	now  time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = guardv1.AddToScheme(scheme)

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout", Namespace: ns, UID: deployID,
			Annotations: map[string]string{revisionAnnotation: "1"}},
		Spec: appsv1.DeploymentSpec{Template: podTemplate("checkout:1.0", "")},
	}
	guard := &guardv1.RolloutGuard{
		ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: ns},
		Spec: guardv1.RolloutGuardSpec{
			DeploymentName: "checkout",
			Prometheus:     guardv1.PrometheusSpec{URL: "http://prom:9090", Query: "error_ratio"},
			Threshold:      "0.05", IntervalSeconds: 10, FailureThreshold: 3, ObservationWindowSeconds: 300,
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).
		WithStatusSubresource(&guardv1.RolloutGuard{}).
		WithObjects(deploy, guard, replicaSet("1", "aaa", "checkout:1.0")).Build()

	h := &harness{t: t, c: c, prom: &fakeProm{}, now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	h.r = &RolloutGuardReconciler{Client: c, Prometheus: h.prom, Recorder: record.NewFakeRecorder(100), Now: func() time.Time { return h.now }}
	return h
}

func (h *harness) reconcile() ctrl.Result {
	h.t.Helper()
	res, err := h.r.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})
	if err != nil {
		h.t.Fatalf("reconcile: %v", err)
	}
	return res
}

func (h *harness) status() guardv1.RolloutGuardStatus {
	var g guardv1.RolloutGuard
	if err := h.c.Get(context.Background(), key, &g); err != nil {
		h.t.Fatal(err)
	}
	return g.Status
}

func (h *harness) deployment() *appsv1.Deployment {
	var d appsv1.Deployment
	if err := h.c.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "checkout"}, &d); err != nil {
		h.t.Fatal(err)
	}
	return &d
}

// rollout simulates the Deployment controller creating a new revision.
func (h *harness) rollout(rev, hash, image string) {
	h.t.Helper()
	d := h.deployment()
	d.Annotations[revisionAnnotation] = rev
	d.Spec.Template = podTemplate(image, "")
	if err := h.c.Update(context.Background(), d); err != nil {
		h.t.Fatal(err)
	}
	if err := h.c.Create(context.Background(), replicaSet(rev, hash, image)); err != nil {
		h.t.Fatal(err)
	}
}

func TestBadRolloutIsRolledBack(t *testing.T) {
	h := newHarness(t)

	h.reconcile()
	if st := h.status(); st.Phase != guardv1.PhaseHealthy || st.LastHealthyRevision != 1 {
		t.Fatalf("baseline not recorded: %+v", st)
	}

	h.rollout("2", "bbb", "checkout:2.0-broken")
	if res := h.reconcile(); res.RequeueAfter != 10*time.Second {
		t.Fatalf("expected requeue after interval, got %v", res)
	}
	if st := h.status(); st.Phase != guardv1.PhaseObserving || st.ObservedRevision != 2 {
		t.Fatalf("not observing revision 2: %+v", st)
	}

	h.prom.value = 0.30 // 30% errors
	for i := 0; i < 3; i++ {
		h.now = h.now.Add(10 * time.Second)
		h.reconcile()
	}

	st := h.status()
	if st.Phase != guardv1.PhaseRolledBack {
		t.Fatalf("expected RolledBack, got %+v", st)
	}
	d := h.deployment()
	if img := d.Spec.Template.Spec.Containers[0].Image; img != "checkout:1.0" {
		t.Fatalf("deployment not restored, image = %s", img)
	}
	if _, ok := d.Spec.Template.Labels[podTemplateHashLabel]; ok {
		t.Fatal("pod-template-hash label must not be copied into the Deployment")
	}
	if d.Annotations[rolledBackFromAnnot] != "2" {
		t.Fatalf("missing rolled-back-from annotation: %v", d.Annotations)
	}

	// While the restored revision is not there yet, the guard must wait.
	h.reconcile()
	if d := h.deployment(); d.Spec.Template.Spec.Containers[0].Image != "checkout:1.0" {
		t.Fatal("guard acted twice on the same bad revision")
	}

	// Kubernetes re-stamps the old ReplicaSet with revision 3.
	var rs appsv1.ReplicaSet
	_ = h.c.Get(context.Background(), types.NamespacedName{Namespace: ns, Name: "checkout-aaa"}, &rs)
	rs.Annotations[revisionAnnotation] = "3"
	_ = h.c.Update(context.Background(), &rs)
	d = h.deployment()
	d.Annotations[revisionAnnotation] = "3"
	_ = h.c.Update(context.Background(), d)

	h.reconcile()
	if st := h.status(); st.Phase != guardv1.PhaseHealthy || st.LastHealthyRevision != 3 {
		t.Fatalf("restored revision not accepted as healthy: %+v", st)
	}
}

func TestGoodRolloutBecomesHealthy(t *testing.T) {
	h := newHarness(t)
	h.reconcile()
	h.rollout("2", "bbb", "checkout:2.0")
	h.reconcile()

	h.prom.value = 0.01
	for i := 0; i < 31; i++ {
		h.now = h.now.Add(10 * time.Second)
		h.reconcile()
	}
	st := h.status()
	if st.Phase != guardv1.PhaseHealthy || st.LastHealthyRevision != 2 {
		t.Fatalf("expected revision 2 healthy, got %+v", st)
	}
	if img := h.deployment().Spec.Template.Spec.Containers[0].Image; img != "checkout:2.0" {
		t.Fatalf("healthy rollout was touched: %s", img)
	}
}

func TestDryRunNeverTouchesDeployment(t *testing.T) {
	h := newHarness(t)
	var g guardv1.RolloutGuard
	_ = h.c.Get(context.Background(), key, &g)
	g.Spec.DryRun = true
	_ = h.c.Update(context.Background(), &g)

	h.reconcile()
	h.rollout("2", "bbb", "checkout:2.0-broken")
	h.reconcile()
	h.prom.value = 0.5
	for i := 0; i < 5; i++ {
		h.now = h.now.Add(10 * time.Second)
		h.reconcile()
	}
	if img := h.deployment().Spec.Template.Spec.Containers[0].Image; img != "checkout:2.0-broken" {
		t.Fatalf("dry run changed the deployment: %s", img)
	}
}

func TestMissingDeploymentReportsError(t *testing.T) {
	h := newHarness(t)
	_ = h.c.Delete(context.Background(), h.deployment())
	h.reconcile()
	if st := h.status(); st.Phase != guardv1.PhaseError {
		t.Fatalf("expected Error phase, got %+v", st)
	}
}
