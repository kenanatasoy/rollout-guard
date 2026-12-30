package controller

import (
	"context"
	"fmt"
	"strconv"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	revisionAnnotation   = "deployment.kubernetes.io/revision"
	podTemplateHashLabel = "pod-template-hash"
	rolledBackFromAnnot  = "guard.kenanatasoy.dev/rolled-back-from"
)

// deploymentRevision reads the revision the Deployment controller stamps on
// every Deployment and ReplicaSet.
func deploymentRevision(obj metav1.Object) (int64, error) {
	v, ok := obj.GetAnnotations()[revisionAnnotation]
	if !ok {
		return 0, fmt.Errorf("%s has no %s annotation yet", obj.GetName(), revisionAnnotation)
	}
	return strconv.ParseInt(v, 10, 64)
}

// ownedReplicaSets lists the ReplicaSets that belong to the Deployment.
func ownedReplicaSets(ctx context.Context, c client.Client, d *appsv1.Deployment) ([]appsv1.ReplicaSet, error) {
	var list appsv1.ReplicaSetList
	if err := c.List(ctx, &list, client.InNamespace(d.Namespace)); err != nil {
		return nil, err
	}
	var owned []appsv1.ReplicaSet
	for _, rs := range list.Items {
		for _, ref := range rs.OwnerReferences {
			if ref.UID == d.UID && ref.Controller != nil && *ref.Controller {
				owned = append(owned, rs)
				break
			}
		}
	}
	return owned, nil
}

// replicaSetForRevision finds the ReplicaSet that carries a given revision.
func replicaSetForRevision(rss []appsv1.ReplicaSet, revision int64) (*appsv1.ReplicaSet, error) {
	for i := range rss {
		rev, err := deploymentRevision(&rss[i])
		if err == nil && rev == revision {
			return &rss[i], nil
		}
	}
	return nil, fmt.Errorf("no ReplicaSet found for revision %d (revisionHistoryLimit too low?)", revision)
}

// rollBack restores the pod template of the target revision, the same thing
// `kubectl rollout undo --to-revision` does. It returns the pod-template-hash
// of the restored template.
func rollBack(ctx context.Context, c client.Client, d *appsv1.Deployment, from, to int64) (string, error) {
	rss, err := ownedReplicaSets(ctx, c, d)
	if err != nil {
		return "", err
	}
	target, err := replicaSetForRevision(rss, to)
	if err != nil {
		return "", err
	}

	patch := client.MergeFrom(d.DeepCopy())
	tmpl := target.Spec.Template.DeepCopy()
	delete(tmpl.Labels, podTemplateHashLabel) // the Deployment controller adds it back
	d.Spec.Template = *tmpl
	if d.Annotations == nil {
		d.Annotations = map[string]string{}
	}
	d.Annotations[rolledBackFromAnnot] = strconv.FormatInt(from, 10)

	if err := c.Patch(ctx, d, patch); err != nil {
		return "", fmt.Errorf("patch deployment: %w", err)
	}
	return target.Labels[podTemplateHashLabel], nil
}

// currentTemplateHash returns the pod-template-hash of the ReplicaSet that
// matches the Deployment's current revision, or "" if it is not there yet.
func currentTemplateHash(ctx context.Context, c client.Client, d *appsv1.Deployment, revision int64) string {
	rss, err := ownedReplicaSets(ctx, c, d)
	if err != nil {
		return ""
	}
	rs, err := replicaSetForRevision(rss, revision)
	if err != nil {
		return ""
	}
	return rs.Labels[podTemplateHashLabel]
}
