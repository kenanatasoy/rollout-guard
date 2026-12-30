// Package v1alpha1 contains the RolloutGuard API.
//
// A RolloutGuard watches one Deployment. Whenever the Deployment gets a new
// revision, the guard evaluates a Prometheus query for an observation window.
// If the query breaches the threshold for a number of consecutive checks, the
// Deployment is rolled back to the last revision that was marked healthy.
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Phase is the high-level state of a guard.
type Phase string

const (
	// PhaseObserving means a new revision is being watched.
	PhaseObserving Phase = "Observing"
	// PhaseHealthy means the current revision passed its observation window.
	PhaseHealthy Phase = "Healthy"
	// PhaseRolledBack means the guard rolled the Deployment back.
	PhaseRolledBack Phase = "RolledBack"
	// PhaseError means the guard could not do its job (missing Deployment, bad query...).
	PhaseError Phase = "Error"
)

// PrometheusSpec tells the guard how to reach Prometheus and what to ask it.
type PrometheusSpec struct {
	// URL of the Prometheus HTTP API, e.g. http://prometheus.monitoring:9090
	URL string `json:"url"`
	// Query is a PromQL expression that returns a single number, typically an
	// error ratio such as
	//   sum(rate(http_requests_total{app="checkout",code=~"5.."}[1m]))
	//     / sum(rate(http_requests_total{app="checkout"}[1m]))
	Query string `json:"query"`
	// TimeoutSeconds bounds a single query. Defaults to 5.
	// +optional
	TimeoutSeconds int32 `json:"timeoutSeconds,omitempty"`
}

// RolloutGuardSpec defines the desired behaviour of a guard.
type RolloutGuardSpec struct {
	// DeploymentName is the Deployment (in the same namespace) to protect.
	DeploymentName string `json:"deploymentName"`
	// Prometheus holds the health query.
	Prometheus PrometheusSpec `json:"prometheus"`
	// Threshold: the revision is unhealthy while the query result is above it.
	Threshold string `json:"threshold"`
	// IntervalSeconds between two checks. Defaults to 30.
	// +optional
	IntervalSeconds int32 `json:"intervalSeconds,omitempty"`
	// FailureThreshold is how many consecutive breaches trigger a rollback. Defaults to 3.
	// +optional
	FailureThreshold int32 `json:"failureThreshold,omitempty"`
	// ObservationWindowSeconds: a new revision that stays healthy this long is
	// marked healthy and becomes the rollback target. Defaults to 600.
	// +optional
	ObservationWindowSeconds int32 `json:"observationWindowSeconds,omitempty"`
	// DryRun reports what would happen without touching the Deployment.
	// +optional
	DryRun bool `json:"dryRun,omitempty"`
}

// RolloutGuardStatus is the observed state of a guard.
type RolloutGuardStatus struct {
	// +optional
	Phase Phase `json:"phase,omitempty"`
	// ObservedRevision is the Deployment revision currently being judged.
	// +optional
	ObservedRevision int64 `json:"observedRevision,omitempty"`
	// LastHealthyRevision is the rollback target.
	// +optional
	LastHealthyRevision int64 `json:"lastHealthyRevision,omitempty"`
	// ObservationStarted is when the current revision was first seen.
	// +optional
	ObservationStarted *metav1.Time `json:"observationStarted,omitempty"`
	// ConsecutiveFailures counts threshold breaches in a row.
	// +optional
	ConsecutiveFailures int32 `json:"consecutiveFailures,omitempty"`
	// LastValue is the last query result, as a string.
	// +optional
	LastValue string `json:"lastValue,omitempty"`
	// LastRollbackTime is set whenever the guard rolls back.
	// +optional
	LastRollbackTime *metav1.Time `json:"lastRollbackTime,omitempty"`
	// RollbackTemplateHash is the pod-template-hash the guard rolled back to.
	// Kubernetes gives the restored template a new revision number; the guard
	// uses this hash to recognise that revision and accept it as healthy.
	// +optional
	RollbackTemplateHash string `json:"rollbackTemplateHash,omitempty"`
	// Message is a human-readable explanation of the current phase.
	// +optional
	Message string `json:"message,omitempty"`
}

// RolloutGuard is the Schema for the rolloutguards API.
type RolloutGuard struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RolloutGuardSpec   `json:"spec,omitempty"`
	Status RolloutGuardStatus `json:"status,omitempty"`
}

// RolloutGuardList contains a list of RolloutGuard.
type RolloutGuardList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RolloutGuard `json:"items"`
}

// Defaults returns the spec with zero values replaced by defaults.
func (s RolloutGuardSpec) Defaults() RolloutGuardSpec {
	if s.IntervalSeconds <= 0 {
		s.IntervalSeconds = 30
	}
	if s.FailureThreshold <= 0 {
		s.FailureThreshold = 3
	}
	if s.ObservationWindowSeconds <= 0 {
		s.ObservationWindowSeconds = 600
	}
	if s.Prometheus.TimeoutSeconds <= 0 {
		s.Prometheus.TimeoutSeconds = 5
	}
	return s
}
