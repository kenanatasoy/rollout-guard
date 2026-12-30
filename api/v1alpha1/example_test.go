package v1alpha1

import (
	"os"
	"testing"

	"sigs.k8s.io/yaml"
)

// The example in the repo must stay in sync with the Go types.
func TestExampleManifestDecodes(t *testing.T) {
	raw, err := os.ReadFile("../../examples/checkout-guard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var g RolloutGuard
	if err := yaml.UnmarshalStrict(raw, &g); err != nil {
		t.Fatalf("example does not match the API: %v", err)
	}
	if g.Spec.DeploymentName != "checkout" || g.Spec.Threshold != "0.05" || g.Spec.FailureThreshold != 3 {
		t.Fatalf("unexpected spec: %+v", g.Spec)
	}
}

func TestDefaults(t *testing.T) {
	d := RolloutGuardSpec{}.Defaults()
	if d.IntervalSeconds != 30 || d.FailureThreshold != 3 || d.ObservationWindowSeconds != 600 || d.Prometheus.TimeoutSeconds != 5 {
		t.Fatalf("unexpected defaults: %+v", d)
	}
}
