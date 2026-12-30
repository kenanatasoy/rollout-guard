IMG ?= ghcr.io/kenanatasoy/rollout-guard:dev

.PHONY: test vet build run docker-build helm-lint

test: ## Run unit tests with the race detector
	go test -race -cover ./...

vet:
	go vet ./...

build:
	go build -o bin/rollout-guard ./cmd

run: ## Run against the cluster in your current kubeconfig
	go run ./cmd --zap-log-level=debug

docker-build:
	docker build -t $(IMG) .

helm-lint:
	helm lint charts/rollout-guard
