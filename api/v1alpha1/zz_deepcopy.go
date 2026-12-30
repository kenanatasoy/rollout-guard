package v1alpha1

import (
	"k8s.io/apimachinery/pkg/runtime"
)

// DeepCopyInto copies the receiver into out.
func (in *RolloutGuardStatus) DeepCopyInto(out *RolloutGuardStatus) {
	*out = *in
	if in.ObservationStarted != nil {
		out.ObservationStarted = in.ObservationStarted.DeepCopy()
	}
	if in.LastRollbackTime != nil {
		out.LastRollbackTime = in.LastRollbackTime.DeepCopy()
	}
}

// DeepCopy returns a deep copy.
func (in *RolloutGuardStatus) DeepCopy() *RolloutGuardStatus {
	if in == nil {
		return nil
	}
	out := new(RolloutGuardStatus)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyInto copies the receiver into out.
func (in *RolloutGuard) DeepCopyInto(out *RolloutGuard) {
	*out = *in
	out.TypeMeta = in.TypeMeta
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	out.Spec = in.Spec
	in.Status.DeepCopyInto(&out.Status)
}

// DeepCopy returns a deep copy.
func (in *RolloutGuard) DeepCopy() *RolloutGuard {
	if in == nil {
		return nil
	}
	out := new(RolloutGuard)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *RolloutGuard) DeepCopyObject() runtime.Object { return in.DeepCopy() }

// DeepCopyInto copies the receiver into out.
func (in *RolloutGuardList) DeepCopyInto(out *RolloutGuardList) {
	*out = *in
	out.TypeMeta = in.TypeMeta
	in.ListMeta.DeepCopyInto(&out.ListMeta)
	if in.Items != nil {
		out.Items = make([]RolloutGuard, len(in.Items))
		for i := range in.Items {
			in.Items[i].DeepCopyInto(&out.Items[i])
		}
	}
}

// DeepCopy returns a deep copy.
func (in *RolloutGuardList) DeepCopy() *RolloutGuardList {
	if in == nil {
		return nil
	}
	out := new(RolloutGuardList)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *RolloutGuardList) DeepCopyObject() runtime.Object { return in.DeepCopy() }
