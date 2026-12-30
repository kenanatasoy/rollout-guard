#!/usr/bin/env bash
# End-to-end scenario on a kind cluster (run by CI after the chart is installed):
#   1. deploy a demo app and a fake Prometheus whose answer we control
#   2. create a RolloutGuard -> baseline revision becomes healthy
#   3. roll out a new image -> guard starts observing
#   4. make the fake Prometheus report 50% errors -> guard must roll back
set -euo pipefail

NS=demo
kubectl create namespace "$NS"

kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: fake-prometheus
spec:
  selector: {matchLabels: {app: fake-prometheus}}
  template:
    metadata: {labels: {app: fake-prometheus}}
    spec:
      containers:
        - name: prom
          image: python:3.12-alpine
          command: ["python", "-c"]
          args:
            - |
              import http.server, json, time
              open("/tmp/value", "w").write("0")
              class H(http.server.BaseHTTPRequestHandler):
                  def do_GET(self):
                      v = open("/tmp/value").read().strip()
                      body = {"status": "success", "data": {"resultType": "vector",
                              "result": [{"metric": {}, "value": [time.time(), v]}]}}
                      self.send_response(200)
                      self.send_header("Content-Type", "application/json")
                      self.end_headers()
                      self.wfile.write(json.dumps(body).encode())
              http.server.HTTPServer(("", 9090), H).serve_forever()
          ports: [{containerPort: 9090}]
---
apiVersion: v1
kind: Service
metadata:
  name: fake-prometheus
spec:
  selector: {app: fake-prometheus}
  ports: [{port: 9090, targetPort: 9090}]
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo
spec:
  replicas: 1
  selector: {matchLabels: {app: demo}}
  template:
    metadata: {labels: {app: demo}}
    spec:
      containers:
        - name: web
          image: nginx:1.27-alpine
YAML

kubectl -n "$NS" rollout status deploy/fake-prometheus --timeout=120s
kubectl -n "$NS" rollout status deploy/demo --timeout=120s

kubectl -n "$NS" apply -f - <<'YAML'
apiVersion: guard.kenanatasoy.dev/v1alpha1
kind: RolloutGuard
metadata:
  name: demo-guard
spec:
  deploymentName: demo
  prometheus:
    url: http://fake-prometheus.demo.svc:9090  # the controller runs in another namespace
    query: error_ratio
  threshold: "0.05"
  intervalSeconds: 5
  failureThreshold: 2
  observationWindowSeconds: 120
YAML

wait_for() { # wait_for <description> <command...>
  local desc=$1; shift
  for _ in $(seq 1 60); do
    if "$@" >/dev/null 2>&1; then echo "ok: $desc"; return 0; fi
    sleep 2
  done
  echo "timeout: $desc"
  kubectl -n "$NS" get rolloutguard demo-guard -o yaml
  kubectl -n rollout-guard logs deploy/rollout-guard --tail=50
  return 1
}
phase() { [ "$(kubectl -n "$NS" get rolloutguard demo-guard -o jsonpath='{.status.phase}')" = "$1" ]; }
image() { [ "$(kubectl -n "$NS" get deploy demo -o jsonpath='{.spec.template.spec.containers[0].image}')" = "$1" ]; }

wait_for "baseline is healthy" phase Healthy

kubectl -n "$NS" set image deploy/demo web=nginx:1.27.1-alpine
wait_for "new revision is observed" phase Observing

POD=$(kubectl -n "$NS" get pod -l app=fake-prometheus -o jsonpath='{.items[0].metadata.name}')
kubectl -n "$NS" exec "$POD" -- sh -c 'echo 0.5 > /tmp/value'

wait_for "deployment rolled back to nginx:1.27-alpine" image nginx:1.27-alpine
wait_for "restored revision accepted" phase Healthy
kubectl -n "$NS" get rolloutguard demo-guard
kubectl -n "$NS" get events --field-selector involvedObject.kind=RolloutGuard
echo "e2e passed"
