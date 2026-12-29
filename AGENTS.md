# AGENTS.md

For coding agents that change this repository. To use the operator instead, read
[For AI agents](https://abdelrhmanhamouda.github.io/locust-k8s-operator/agents/).

The project is a Kubernetes operator in Go, built with controller-runtime. It runs a
`LocustTest` (`locust.io/v2`) as a master Job, a worker Job and a Service, and writes
the result to the status.

## Layout

| Path | What is there |
| --- | --- |
| `api/v2`, `api/v1` | The types. v1 is deprecated and converted to v2 |
| `cmd` | The operator binary and its flags |
| `internal/controller` | Reconciler, status and pod health |
| `internal/resources` | Builds the Jobs and the Service |
| `internal/validation` | Admission webhook |
| `internal/thresholds` | Script that checks the limits inside Locust |
| `internal/config` | Settings from environment variables |
| `config` | CRD, RBAC, webhook, samples and the OLM bundle for kustomize |
| `charts/locust-k8s-operator` | Helm chart |
| `docs`, `mkdocs.yml`, `overrides` | Documentation site, built with Zensical |
| `skills` | Agent skill for users. It only points to the docs |
| `hack` | Scripts of CI and releases, and the generator of the JSON schema |
| `test/docs` | Runs the examples and commands of the docs against an API server |
| `test/e2e` | End-to-end tests on Kind |

## Commands

```bash
make build        # Generate, format, vet and build
make test         # The same checks, then unit and integration tests
make lint         # golangci-lint
make ci           # lint and test. Run it before a push
make manifests    # CRD, RBAC, webhook and docs/schemas, after a change of the API types or markers
make generate     # DeepCopy code, after a change of the API types
make test-e2e     # Slow, needs Docker and Kind. It deletes its cluster if the tests pass, otherwise run `make cleanup-test-e2e`
```

One package or test, after `make test` or `make setup-envtest` has downloaded the API server:

```bash
export KUBEBUILDER_ASSETS="$(bin/setup-envtest use -i --bin-dir bin -p path)"
go test ./internal/controller/... -run TestName -v
```

The documentation: `pip install -r docs/requirements.txt`, then `zensical build --strict`.

`make install`, `make deploy` and `make run` change the cluster of the current kubeconfig.
Don't run them without being asked.

## Rules

- [CONTRIBUTING.md](CONTRIBUTING.md) has the process and says what each CI job checks.
- Never edit generated files: `zz_generated.deepcopy.go`, `config/crd/bases`,
  `config/rbac/role.yaml`, `config/webhook/manifests.yaml` and `docs/schemas`. CI fails if
  they are out of date.
- Copy a change of the CRD into `charts/locust-k8s-operator/templates/crd.yaml` by hand,
  and keep the lines for Helm there.
- A new permission or environment variable belongs in `config` and in the chart.
  `hack/manifests_test.sh` compares them.
- `CHANGELOG.md` and the version of the chart are set by the release. Don't change them.
- Every field of the API and every reason of a condition needs an entry in
  `docs/api_reference.md` or `docs/reference/status.md`. `test/docs` checks this, and it
  takes code blocks from the pages, so run it after a change of the docs too.
- A change of behaviour comes with a test and with its documentation.
- The title of a pull request is a Conventional Commit, such as `fix: ...`.
