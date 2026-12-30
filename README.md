# rollout-guard

[![ci](https://github.com/kenanatasoy/rollout-guard/actions/workflows/ci.yml/badge.svg)](https://github.com/kenanatasoy/rollout-guard/actions/workflows/ci.yml)

A small Kubernetes controller, written in Go, that **rolls a Deployment back automatically when a release starts hurting**.

After every rollout it watches a Prometheus query (typically the 5xx ratio) for an observation window. If the value stays above a threshold for N checks in a row, it restores the last healthy revision — the same thing `kubectl rollout undo` does, but without waiting for someone to notice the dashboard at 3 a.m.

## Why

On the 24/7 platforms I have operated, the first move when a release misbehaves is always the same: roll back to the last version that worked, then investigate. That decision is mechanical enough to automate, as long as the automation is careful:

- it only acts on **consecutive** breaches, so a single spike does not trigger it;
- it **never** rolls back because Prometheus itself is unreachable;
- it treats "no data" (no traffic yet) as neutral;
- it never judges the same bad revision twice, and accepts the restored revision as healthy;
- it has a **dry-run** mode to try it on a real service first.

Tools like Argo Rollouts and Flagger do this (and much more) by replacing your Deployments with their own resources. rollout-guard keeps plain Deployments and adds one small CRD next to them.

## How it works

```
 new revision seen ──► Observing ──(window passes)──────────► Healthy (new rollback target)
                          │
                          └──(N consecutive breaches)──► RolledBack ──► Healthy (restored revision)
```

1. The first time a guard sees its Deployment, the current revision becomes the healthy baseline.
2. When the Deployment gets a new revision (`deployment.kubernetes.io/revision`), the guard opens an observation window and queries Prometheus every `intervalSeconds`.
3. `failureThreshold` breaches in a row → the guard copies the pod template of the last healthy ReplicaSet back into the Deployment, records an event and annotates the Deployment with `guard.kenanatasoy.dev/rolled-back-from`.
4. Kubernetes re-stamps the restored template with a new revision number; the guard recognises it by its `pod-template-hash` and marks it healthy.

The decision logic lives in a pure function (`internal/controller/evaluator.go`) so it is unit-tested without a cluster.

## Example

```yaml
apiVersion: guard.kenanatasoy.dev/v1alpha1
kind: RolloutGuard
metadata:
  name: checkout-guard
  namespace: shop
spec:
  deploymentName: checkout
  prometheus:
    url: http://prometheus-operated.monitoring:9090
    query: |
      sum(rate(http_server_requests_seconds_count{app="checkout",status=~"5.."}[1m]))
        /
      sum(rate(http_server_requests_seconds_count{app="checkout"}[1m]))
  threshold: "0.05"            # unhealthy while the error ratio is above 5 %
  intervalSeconds: 30
  failureThreshold: 3          # 3 bad checks in a row → roll back
  observationWindowSeconds: 600
  dryRun: false
```

```console
$ kubectl get rolloutguards -n shop
NAME             DEPLOYMENT   PHASE        REVISION   HEALTHY   VALUE   AGE
checkout-guard   checkout     RolledBack   7          6         0.31    2d
```

| Field | Default | Meaning |
|---|---|---|
| `deploymentName` | – | Deployment in the same namespace |
| `prometheus.url` / `query` | – | Instant query that must return **one** number (wrap in `sum()`/`max()`) |
| `prometheus.timeoutSeconds` | 5 | Per-query timeout |
| `threshold` | – | Breach when value > threshold |
| `intervalSeconds` | 30 | Time between checks |
| `failureThreshold` | 3 | Consecutive breaches before rollback |
| `observationWindowSeconds` | 600 | How long a new revision is watched |
| `dryRun` | false | Only report (event + status) what would happen |

## Install

```bash
helm install rollout-guard charts/rollout-guard -n rollout-guard --create-namespace
kubectl apply -f examples/checkout-guard.yaml
```

The chart installs the CRD, a least-privilege ClusterRole (patch on Deployments, read on ReplicaSets), and a non-root, read-only-filesystem controller pod. Set `replicaCount: 2` for leader election.

## Development

```bash
make test        # unit tests with -race (fake client + fake Prometheus)
make run         # run against your current kubeconfig
make docker-build
make helm-lint
```

CI (GitHub Actions) runs vet and tests, lints the chart, then spins up a **kind** cluster, installs the chart and runs `hack/e2e.sh`: it deploys a demo app and a fake Prometheus, rolls out a new image, makes the fake Prometheus report 50 % errors and checks that the Deployment is rolled back. On `main` the multi-arch image is pushed to GHCR.

## Project layout

```
api/v1alpha1/            CRD Go types (hand-written deepcopy)
cmd/                     controller entrypoint (controller-runtime manager)
internal/controller/     reconciler, rollback logic, pure evaluator
internal/prometheus/     minimal Prometheus instant-query client
charts/rollout-guard/    Helm chart incl. CRD and RBAC
hack/e2e.sh              kind end-to-end scenario
```

## Status

Personal project, `v1alpha1`. Built to learn Go and controller-runtime properly on a problem I know from operating production platforms. Feedback and issues are welcome.

## License

MIT
