# Testing Guide

| Test Type             | Framework     | Scope                   | Speed           |
| --------------------- | ------------- | ----------------------- | --------------- |
| **Unit Tests**        | Go testing    | Individual functions    | Fast (~seconds) |
| **Integration Tests** | envtest       | Controller + API Server | Medium (~30s)   |
| **E2E Tests**         | Ginkgo + Kind | Full cluster deployment | Slow (~5-10min) |

## Test Structure

Unit and integration tests live next to the code they cover, in the `*_test.go` files of each package under `api/`, `cmd/` and `internal/`. The end-to-end suites are in `test/e2e/` and their helpers in `test/utils/`. `config/samples/` has sample CRs.

## Running Tests

You need Go, and for the end-to-end tests also Docker and Kind. See [Local Development](https://abdelrhmanhamouda.github.io/locust-k8s-operator/local-development/#prerequisites).

### Unit & Integration Tests (envtest)

```bash
# Run all tests with coverage
make test

# Run tests with verbose output
go test ./api/... ./cmd/... ./internal/... -v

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

# Delete the cluster yourself if the tests failed
make cleanup-test-e2e
```

Both use the cluster `locust-k8s-operator-test-e2e`. To use another name, add `KIND_CLUSTER=<name>` to both commands.

The E2E tests act on the cluster of the current `kubectl` context

They install the operator, its CRD and cert-manager there, and don't remove them. `make test-e2e` switches the context when it creates the cluster, but not if the cluster already exists. `go test ./...` runs them too, on whatever cluster is current, so name the packages as shown above.

## Troubleshooting

### envtest Binary Issues

```bash
# Re-download envtest binaries
make setup-envtest

# Verify binaries are installed
ls bin/k8s/
```

### Test Timeouts

```bash
# Increase timeout for slow systems
go test ./api/... ./cmd/... ./internal/... -v -timeout 10m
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
1. Use `k8sClient` for Kubernetes operations
1. Use `Eventually` for async assertions
1. Clean up resources in `AfterEach`
