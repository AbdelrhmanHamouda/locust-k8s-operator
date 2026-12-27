---
title: Testing Guide
description: How the Locust Kubernetes Operator is tested - Go unit tests, envtest integration tests against a real API server, and Ginkgo end-to-end tests on Kind.
---

# Testing Guide

| Test Type | Framework | Scope | Speed |
|-----------|-----------|-------|-------|
| **Unit Tests** | Go testing | Individual functions | Fast (~seconds) |
| **Integration Tests** | envtest | Controller + API Server | Medium (~30s) |
| **E2E Tests** | Ginkgo + Kind | Full cluster deployment | Slow (~5-10min) |

## Test Structure

Unit and integration tests live next to the code they cover, in the `*_test.go` files of each package under `api/`, `cmd/` and `internal/`. The end-to-end suites are in `test/e2e/` and their helpers in `test/utils/`. `config/samples/` has sample CRs.

## Running Tests

You need Go, and for the end-to-end tests also Docker, Kind and Helm. See [Local Development](local-development.md#prerequisites).

### Unit & Integration Tests (envtest)

```bash
# Run all tests with coverage
make test

# Run tests with verbose output
go test ./... -v

# Run specific package tests
go test ./internal/resources/... -v
go test ./internal/controller/... -v
go test ./internal/validation/... -v
go test ./api/v2/... -v

# Run specific test by name
go test ./internal/controller/... -v -run TestReconcile

# Show the coverage from the last "make test"
go tool cover -html=cover.out -o coverage.html
```

### E2E Tests (Kind)

```bash
# Create a Kind cluster, run the E2E tests and delete the cluster
make test-e2e

# The same for the Helm chart with its default values
make test-e2e-helm

# Install nothing, and test the operator in the current cluster. It needs its webhook
E2E_INSTALL=any-install go test -tags e2e ./test/e2e/ -v -ginkgo.v

# One of the scenarios that CI runs every week: migration, webhook, prometheus or settings
make test-e2e-weekly SCENARIO=webhook

# Delete the cluster yourself if the tests failed
make cleanup-test-e2e
```

## Troubleshooting

### envtest Binary Issues
```bash
# Re-download envtest binaries
make setup-envtest

# Verify binaries are installed
ls bin/k8s/
```

### Kind Cluster Issues
```bash
# Check if cluster exists
kind get clusters

# Delete and recreate
kind delete cluster --name locust-k8s-operator-test-e2e
make test-e2e
```

### Debug Mode

Run tests with verbose output, which includes the debug logs of the controller:
```bash
go test ./internal/controller/... -v -ginkgo.v
```

## Writing New Tests

### Test Naming Conventions

```go
// Unit tests: Test<FunctionName>_<Scenario>
func TestBuildMasterJob_WithEnvConfig(t *testing.T) {}

// Integration tests: Describe/Context/It
Describe("LocustTest Controller", func() {
    Context("When creating a LocustTest", func() {
        It("Should create master Job", func() {})
    })
})
```

### Adding Integration Tests

1. Add test to `internal/controller/integration_test.go`
2. Use `k8sClient` for Kubernetes operations
3. Use `Eventually` for async assertions
