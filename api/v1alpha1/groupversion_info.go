package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// GroupVersion is the API group and version of RolloutGuard.
var GroupVersion = schema.GroupVersion{Group: "guard.kenanatasoy.dev", Version: "v1alpha1"}

// AddToScheme registers the types with a scheme.
func AddToScheme(s *runtime.Scheme) error {
	s.AddKnownTypes(GroupVersion, &RolloutGuard{}, &RolloutGuardList{})
	metav1.AddToGroupVersion(s, GroupVersion)
	return nil
}
