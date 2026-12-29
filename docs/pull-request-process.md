---
title: Pull Request Process
description: How to propose a change to the Locust Kubernetes Operator - discussing it first, tests, the title, CI checks and review.
---

# Pull Request Process

Please discuss significant changes in an [issue](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues) first. All interactions should follow the project's [Code of Conduct](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/CODE_OF_CONDUCT.md).

1. **Fork and clone** the repository, and create a branch. See [Local Development](local-development.md) for the setup.

2. **Make your changes.** If you modified API types, regenerate the code and manifests:
   ```bash
   make generate    # DeepCopy methods
   make manifests   # CRDs, RBAC, webhooks
   ```

3. **Run the linter and the tests**:
   ```bash
   make ci          # Linter, unit and integration tests
   make test-e2e    # E2E tests (requires Docker, Kind and Helm)
   ```

4. **Push your branch** to your fork and open a pull request. A maintainer reviews it, may ask for changes, and merges it once it's approved and all checks pass.

## Pull Request Requirements

### Commit Messages

Pull requests are squash-merged, so the **title of the pull request** becomes the commit on `master`. It decides the content of `CHANGELOG.md` and the next version number. Write the title in the [Conventional Commits](https://www.conventionalcommits.org/) format:

```
feat: add support for OpenTelemetry metrics export
fix: correct volume mount path validation
docs: update API reference for v2 fields
refactor: simplify resource builder functions
test: add integration tests for env injection
```

### Tests

- Unit tests for new or modified functions, and integration tests for changed controller behaviour. See the [Testing Guide](integration-testing.md)
- At least 80% test coverage for new packages
- Existing tests updated if behaviour changes

### Documentation

- API changes are in `docs/api_reference.md`, and new reasons in `docs/reference/status.md`
- New features are in the relevant section of `docs/how-to-guides/`
- Changes to the Helm chart are in `docs/reference/helm-values.md`
- Breaking changes are noted in the description of the pull request

## CI Pipeline Checks

The required checks must pass before a pull request can be merged. The [CI test matrix](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/CONTRIBUTING.md#ci-test-matrix) lists what each one runs. Besides the linter and the tests, CI installs the Helm chart on Kind and builds the documentation with `zensical build --strict`. If you change the dependencies, it also scans the operator image with Trivy. That check isn't required.
