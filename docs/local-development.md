---
title: Local Development
description: Set up a local development environment for the Locust Kubernetes Operator - Go toolchain, code generation, running the controller locally and testing on Kind.
---

# Local Development Guide

## Development Setup

### Prerequisites

- [Go 1.27+](https://go.dev/dl/)
- [Docker](https://docs.docker.com/get-docker/), with the daemon running
- kubectl
- [Kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation)
- [Helm 3](https://helm.sh/docs/intro/install/)
- [pre-commit](https://pre-commit.com/)

### Initial Setup

1. Clone the repository:
   ```bash
   git clone https://github.com/AbdelrhmanHamouda/locust-k8s-operator.git
   cd locust-k8s-operator
   ```

2. Install dependencies and tools:
   ```bash
   # Download Go dependencies
   make tidy

   # Install development tools
   make controller-gen envtest kustomize
   ```

3. Install the Git hooks. One of them checks your [commit messages](pull-request-process.md#commit-messages):
   ```bash
   pre-commit install --install-hooks
   pre-commit install --hook-type commit-msg
   ```

## Common Development Commands

Run `make help` to see all targets.

### Build & Test

```bash
# Build the operator binary
make build

# Run all tests (unit + integration via envtest)
make test

# Run linter
make lint

# Run linter with auto-fix
make lint-fix

# Run the linter and all tests
make ci
```

See the [Testing Guide](integration-testing.md) for single tests and the end-to-end suite.

### Code Generation

```bash
# Generate CRDs, RBAC, and webhook manifests
make manifests

# Generate DeepCopy implementations
make generate

# Format code
make fmt

# Run go vet
make vet
```

### Running Locally

```bash
# Run the operator locally against your current kubeconfig cluster
make run

# Install CRDs into the cluster
make install

# Uninstall CRDs from the cluster
make uninstall
```

## Local Testing with Kind

1. **Create a Kind Cluster**

    ```bash
    kind create cluster --name locust-dev
    ```

2. **Build and Load the Docker Image**

    ```bash
    # Build the Docker image
    make docker-build IMG=locust-k8s-operator:dev

    # Load the image into Kind
    kind load docker-image locust-k8s-operator:dev --name locust-dev
    ```

3. **Deploy the Operator**

    Option A: With kustomize:
    ```bash
    # Deploy CRDs and operator
    make deploy IMG=locust-k8s-operator:dev
    ```

    Option B: With Helm, as users install it:
    ```bash
    # Package the Helm chart
    helm package charts/locust-k8s-operator

    # Install with local image
    helm install locust-operator locust-k8s-operator-*.tgz \
      --set image.repository=locust-k8s-operator \
      --set image.tag=dev \
      --set image.pullPolicy=IfNotPresent
    ```

4. **Verify the Deployment**

    `make deploy` always uses the namespace `locust-k8s-operator-system`. The Helm command above installs into your current namespace.

    ```bash
    # Check the operator pods
    kubectl get pods -A -l app.kubernetes.io/name=locust-k8s-operator

    # Follow operator logs
    kubectl logs -f -n <namespace> -l app.kubernetes.io/name=locust-k8s-operator
    ```

5. **Test with a Sample CR**

    ```bash
    # Create a test ConfigMap with a simple Locust script
    kubectl create configmap locust-scripts --from-literal=locustfile.py='
    from locust import HttpUser, task
    class TestUser(HttpUser):
        host = "https://example.com"
        @task
        def hello(self):
            self.client.get("/")
    '

    # Apply a sample LocustTest CR
    kubectl apply -f config/samples/locust_v2_locusttest_quickstart.yaml

    # Watch the resources
    kubectl get locusttests,jobs,pods -w
    ```

6. **Cleanup**

    ```bash
    # Delete the Kind cluster and everything in it
    kind delete cluster --name locust-dev
    ```

## Writing Documentation

The documentation is in the `docs/` directory and is built with [MkDocs](https://www.mkdocs.org/) and [Material for MkDocs](https://squidfunk.github.io/mkdocs-material/). Each stable release updates the [site](https://abdelrhmanhamouda.github.io/locust-k8s-operator/). CI builds it for every pull request.

```bash
# Install MkDocs, the theme and the plugins used by mkdocs.yml
pip install mkdocs-material mkdocs-git-revision-date-localized-plugin \
  mkdocs-minify-plugin mkdocs-llmstxt

# Serve documentation locally
mkdocs serve

# Build documentation as CI does
mkdocs build --strict
```
