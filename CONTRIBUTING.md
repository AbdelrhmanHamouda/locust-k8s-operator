# Contributing

So you'd like to contribute? Awesome! Here are some things worth knowing.

## Reporting a bug / requesting a feature / asking a question

Go [open an issue](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/issues) and I'll probably reply soon.

## Contributing code

If you're willing to contribute your ideas and effort to making the _locust-k8s-operator_ better, then that's awesome and I'm truly
grateful. A lot of thought has gone into the architecture of the project, and I do have opinions about naming, internal APIs, and keeping
the tool simple, so please don't be offended if there is some push back.

Please discuss the change you wish to make via an issue first, and follow the [code of conduct](CODE_OF_CONDUCT.md) in all your
interactions with the project.

| Guide | What it covers |
| --- | --- |
| [Local development](https://abdelrhmanhamouda.github.io/locust-k8s-operator/local-development/) | Prerequisites, setup, `make` targets, running the operator on Kind, building the documentation |
| [Testing](https://abdelrhmanhamouda.github.io/locust-k8s-operator/integration-testing/) | Running and writing unit, integration and end-to-end tests |
| [Pull request process](https://abdelrhmanhamouda.github.io/locust-k8s-operator/pull-request-process/) | Commit messages, and what a pull request needs |

Before you push, run the linter and the tests with `make ci`.

## CI test matrix

These jobs run on every pull request:

| Job | Workflow | What it runs |
| --- | --- | --- |
| `build-go` | `ci.yaml` | Tests of the release scripts, linter, `make tidy build` with a check that `go.mod`, the generated files and the chart's copy of the CRD are up to date, `make test` |
| `lint-test-helm` | `ci.yaml` | `ct lint`, and `hack/manifests_test.sh` (the chart's deprecated v1 values, its permissions and env against `config/`, and the webhook set-up in `config/`). Then `hack/chart-e2e.sh` installs the chart with each values file in `charts/locust-k8s-operator/ci/` on the oldest Kubernetes version that the chart allows, and runs tests with the namespaced role and with the webhook |
| `docs-test` | `ci.yaml` | `zensical build --strict` |
| `test-e2e` | `go-test-e2e.yml` | `make test-e2e` on Kind. The suite deploys with `make deploy-with-webhook` |
| `test-e2e-helm` | `go-test-e2e.yml` | `make test-e2e-helm` on Kind: load tests with the default values of the chart, including the quickstart and the pipeline of the CI tutorial |

The specs in `test/e2e` with the label `any-install` hold for every install that has the webhook. `test-e2e`, `lint-test-helm` and `olm-e2e.yaml` run them.

Other workflows only run if you change files they depend on: `olm-e2e.yaml`, `upgrade-e2e.yaml`, `locust-versions.yaml`, `docs-preview.yml` and `security-scan-scheduled.yaml`.

- `olm-e2e.yaml` installs your build through OLM.
- `upgrade-e2e.yaml` upgrades the latest release to your build with Helm.
- `docs-preview.yml` links a preview of the docs in a comment. It doesn't run for forks.
- `security-scan-scheduled.yaml` scans the operator image with Trivy if you change its dependencies or base image. It can fail because of a vulnerability that became known today and has nothing to do with your change, so it doesn't block a pull request.

`weekly-e2e.yaml` runs every Monday, by hand, and if a PR changes its tests. Locally, use `make test-e2e-weekly SCENARIO=<label>`. It covers the upgrade from the last 1.x chart, the webhook with your own certificate, the Prometheus Operator, OpenTelemetry, Kafka settings, and tests that can't work. `upgrade-e2e.yaml` and `locust-versions.yaml` run every Monday too. If a scheduled run fails, GitHub sends a mail to the person who last changed its schedule.

## Versions of tools and images

Each version is in one place, and Dependabot updates it:

| What | Where |
| --- | --- |
| Helm, ko, golangci-lint, cert-manager | `hack/tools.Dockerfile` |
| Kind, kubectl and the Kubernetes version of the tests | The defaults of `helm/kind-action` |
| kube-prometheus-stack | The newest one, in the weekly run only |
| Images of the samples and the end-to-end tests | Their manifests. Scripts read the Locust image from the quickstart sample |

The tools that only the `Makefile` uses have their version there. Update them by hand.
