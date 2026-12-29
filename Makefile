# VERSION is the operator release the OLM bundle describes. The bundle deploys
# the operator image with this tag, so it should be a published tag of
# lotest/locust-k8s-operator. bundle/ and bundle.Dockerfile are generated, not
# committed: the release workflow runs `make bundle VERSION=<tag>` on the tag
# it releases and attaches the result to the GitHub release. Locally it
# defaults to the newest release tag reachable from HEAD (0.0.1 if the clone
# has no tags); set it on the command line to build another version.
VERSION ?= $(shell git describe --tags --abbrev=0 --match '[0-9]*.[0-9]*.[0-9]*' 2>/dev/null || echo 0.0.1)

# CHANNELS / DEFAULT_CHANNEL are the OLM channels written into
# bundle/metadata/annotations.yaml. DEFAULT_CHANNEL defaults to the first
# entry of CHANNELS, e.g. `make bundle CHANNELS=candidate,stable` makes
# candidate the default.
comma := ,
CHANNELS ?= stable
DEFAULT_CHANNEL ?= $(firstword $(subst $(comma), ,$(CHANNELS)))
BUNDLE_METADATA_OPTS ?= --channels=$(CHANNELS) --default-channel=$(DEFAULT_CHANNEL)

# IMAGE_TAG_BASE is the operator image repository. The bundle image is
# <base>-bundle.
IMAGE_TAG_BASE ?= docker.io/lotest/locust-k8s-operator

# BUNDLE_OPERATOR_IMG is the operator image the generated CSV deploys. It
# defaults to the release image for VERSION. Passing IMG on the command line
# (`make bundle IMG=quay.io/me/locust-op:dev`, to test an unreleased build
# through OLM) uses that image instead.
ifeq ($(origin IMG),command line)
BUNDLE_OPERATOR_IMG ?= $(IMG)
else
BUNDLE_OPERATOR_IMG ?= $(IMAGE_TAG_BASE):$(VERSION)
endif

BUNDLE_IMG ?= $(IMAGE_TAG_BASE)-bundle:v$(VERSION)

# BUNDLE_K8S_VERSION is the Kubernetes version `make bundle-validate` checks
# the bundle against for removed APIs. It follows k8s.io/api in go.mod, the
# same minor version envtest runs (ENVTEST_K8S_VERSION, defined below).
BUNDLE_K8S_VERSION ?= $(ENVTEST_K8S_VERSION)

# OPENSHIFT_VERSIONS is the com.redhat.openshift.versions value `make bundle`
# adds to the bundle metadata. The OpenShift community-operators pipeline
# rejects a bundle with a minKubeVersion and no such value. "v4.16" means 4.16
# and later, which matches the CSV's minKubeVersion of 1.29.
OPENSHIFT_VERSIONS ?= v4.16

BUNDLE_GEN_FLAGS ?= -q --overwrite --version $(VERSION) $(BUNDLE_METADATA_OPTS)

# operator-sdk release downloaded into bin/ by `make operator-sdk`. Keep the
# scorecard-test image tags in config/scorecard/patches/ on the same version.
OPERATOR_SDK_VERSION ?= v1.42.3

IMG ?= controller:latest

# Get the currently used golang install path (in GOPATH/bin, unless GOBIN is set)
ifeq (,$(shell go env GOBIN))
GOBIN=$(shell go env GOPATH)/bin
else
GOBIN=$(shell go env GOBIN)
endif

# Only tested with Docker.
CONTAINER_TOOL ?= docker

SHELL = /usr/bin/env bash -o pipefail
.SHELLFLAGS = -ec

.PHONY: all
all: build

##@ General

.PHONY: help
help: ## Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)

##@ Development

.PHONY: manifests
manifests: controller-gen ## Generate WebhookConfiguration, ClusterRole and CustomResourceDefinition objects, and the JSON schema in the docs.
	$(CONTROLLER_GEN) rbac:roleName=manager-role crd webhook paths="./..." output:crd:artifacts:config=config/crd/bases
	go run ./hack/schema

.PHONY: generate
generate: controller-gen ## Generate code containing DeepCopy, DeepCopyInto, and DeepCopyObject method implementations.
	$(CONTROLLER_GEN) object:headerFile="hack/boilerplate.go.txt" paths="./..."

.PHONY: fmt
fmt: ## Run go fmt against code.
	go fmt ./...

.PHONY: vet
vet: ## Run go vet against code.
	go vet -tags e2e ./...

.PHONY: tidy
tidy: ## Run go mod tidy
	go mod tidy

.PHONY: test
test: manifests generate fmt vet setup-envtest ## Run tests.
	KUBEBUILDER_ASSETS="$(shell $(ENVTEST) use -i $(ENVTEST_K8S_VERSION) --bin-dir $(LOCALBIN) -p path)" go test ./... -coverprofile cover.out.tmp
	@grep -v -E '(zz_generated|test/utils|hack/)' cover.out.tmp > cover.out
	@rm -f cover.out.tmp

# The e2e tests install cert-manager if the cluster has none. CERT_MANAGER_INSTALL_SKIP=true
# skips that.
# E2E_IMAGE is an operator image that the cluster already has. By default, they build one.
KIND_CLUSTER ?= locust-k8s-operator-test-e2e

.PHONY: setup-test-e2e
setup-test-e2e: ## Set up a Kind cluster for e2e tests if it does not exist
	@command -v $(KIND) >/dev/null 2>&1 || { \
		echo "Kind is not installed. Please install Kind manually."; \
		exit 1; \
	}
	@case "$$($(KIND) get clusters)" in \
		*"$(KIND_CLUSTER)"*) \
			echo "Kind cluster '$(KIND_CLUSTER)' already exists. Skipping creation." ;; \
		*) \
			echo "Creating Kind cluster '$(KIND_CLUSTER)'..."; \
			$(KIND) create cluster --name $(KIND_CLUSTER) ;; \
	esac
	@$(KIND) export kubeconfig --name $(KIND_CLUSTER) # makes it the current context

# The image they build needs DeepCopy code that fits api/
ifndef E2E_IMAGE
test-e2e test-e2e-helm test-e2e-weekly: generate
endif

.PHONY: test-e2e
test-e2e: setup-test-e2e ## Run the e2e tests. Expected an isolated environment using Kind.
	KIND_CLUSTER=$(KIND_CLUSTER) go test -tags e2e ./test/e2e/ -v -ginkgo.v -ginkgo.timeout 10m -timeout 11m
	$(MAKE) cleanup-test-e2e

.PHONY: test-e2e-helm
test-e2e-helm: setup-test-e2e ## Run the e2e tests for the Helm chart with its default values. Needs a new Kind cluster.
	E2E_INSTALL=helm KIND_CLUSTER=$(KIND_CLUSTER) go test -tags e2e ./test/e2e/ -v -ginkgo.v -ginkgo.timeout 10m -timeout 11m
	$(MAKE) cleanup-test-e2e

.PHONY: test-e2e-weekly
test-e2e-weekly: setup-test-e2e ## Run one scenario of the weekly e2e tests, such as SCENARIO=webhook. Needs a new Kind cluster.
	@[ -n "$(SCENARIO)" ] || { echo "Set SCENARIO to a label in test/e2e/weekly_e2e_test.go" >&2; exit 1; }
	E2E_INSTALL=$(SCENARIO) KIND_CLUSTER=$(KIND_CLUSTER) go test -tags e2e ./test/e2e/ -v -ginkgo.v -ginkgo.timeout 11m -timeout 12m
	$(MAKE) cleanup-test-e2e

.PHONY: cleanup-test-e2e
cleanup-test-e2e: ## Tear down the Kind cluster used for e2e tests
	@$(KIND) delete cluster --name $(KIND_CLUSTER)

.PHONY: lint
lint: golangci-lint ## Run golangci-lint linter
	$(GOLANGCI_LINT) run

.PHONY: lint-fix
lint-fix: golangci-lint ## Run golangci-lint linter and perform fixes
	$(GOLANGCI_LINT) run --fix

##@ CI

.PHONY: ci
ci: lint test ## Run all CI checks locally

##@ Build

.PHONY: build
build: manifests generate fmt vet ## Build manager binary.
	go build -o bin/manager ./cmd

.PHONY: run
run: manifests generate fmt vet ## Run a controller from your host.
	go run ./cmd --enable-webhooks=false

# The same build as in release.yaml, but for the architecture of this machine: without
# --platform, ko builds for linux/amd64, on Apple Silicon too. It goes through a file
# because "ko build --local" ignores CONTAINER_TOOL and Docker contexts.
.PHONY: docker-build
docker-build: ko ## Build docker image with the manager.
	@set -e ;\
	repo='$(IMG)'; tag=latest ;\
	case "$${repo##*/}" in *:*) tag="$${repo##*:}"; repo="$${repo%:*}" ;; esac ;\
	tarball="$$(mktemp)" ;\
	trap 'rm -f "$$tarball"' EXIT ;\
	KO_DOCKER_REPO="$$repo" $(KO) build ./cmd --push=false --tarball="$$tarball" --bare --tags="$$tag" \
		--platform="linux/$$(go env GOARCH)" ;\
	$(CONTAINER_TOOL) load -i "$$tarball"

.PHONY: docker-push
docker-push: ## Push docker image with the manager.
	$(CONTAINER_TOOL) push ${IMG}

##@ Deployment

ifndef ignore-not-found
  ignore-not-found = false
endif

.PHONY: install
install: manifests kustomize ## Install CRDs into the K8s cluster specified in ~/.kube/config.
	$(KUSTOMIZE) build config/crd | $(KUBECTL) apply -f -

.PHONY: uninstall
uninstall: manifests kustomize ## Uninstall CRDs from the K8s cluster specified in ~/.kube/config. Call with ignore-not-found=true to ignore resource not found errors during deletion.
	$(KUSTOMIZE) build config/crd | $(KUBECTL) delete --ignore-not-found=$(ignore-not-found) -f -

.PHONY: deploy
deploy: manifests kustomize ## Deploy controller (webhooks DISABLED — safe default, no cert-manager required).
	cd config/manager && $(KUSTOMIZE) edit set image controller=${IMG}
	$(KUSTOMIZE) build config/default | $(KUBECTL) apply -f -

.PHONY: deploy-with-webhook
deploy-with-webhook: manifests kustomize ## Deploy controller WITH admission webhook (requires cert-manager pre-installed).
	cd config/manager && $(KUSTOMIZE) edit set image controller=${IMG}
	$(KUSTOMIZE) build config/default-webhook | $(KUBECTL) apply -f -

.PHONY: cert-manager
cert-manager: ## Install cert-manager with Helm. deploy-with-webhook needs it.
	helm upgrade --install cert-manager cert-manager --repo https://charts.jetstack.io \
		--version $(CERT_MANAGER_VERSION) --namespace cert-manager --create-namespace \
		--set crds.enabled=true --wait --timeout 5m

.PHONY: undeploy
undeploy: kustomize ## Undeploy controller from the K8s cluster specified in ~/.kube/config. Call with ignore-not-found=true to ignore resource not found errors during deletion.
	$(KUSTOMIZE) build config/default | $(KUBECTL) delete --ignore-not-found=$(ignore-not-found) -f -

.PHONY: undeploy-with-webhook
undeploy-with-webhook: kustomize ## Undeploy controller deployed via deploy-with-webhook.
	$(KUSTOMIZE) build config/default-webhook | $(KUBECTL) delete --ignore-not-found=$(ignore-not-found) -f -

##@ Dependencies

LOCALBIN ?= $(shell pwd)/bin
$(LOCALBIN):
	mkdir -p $(LOCALBIN)

## Tool Binaries
KUBECTL ?= kubectl
KIND ?= kind
KUSTOMIZE ?= $(LOCALBIN)/kustomize
CONTROLLER_GEN ?= $(LOCALBIN)/controller-gen
ENVTEST ?= $(LOCALBIN)/setup-envtest
GOLANGCI_LINT = $(LOCALBIN)/golangci-lint
KO ?= $(LOCALBIN)/ko

## Tool Versions
# The ones that workflows need too are in hack/tools.Dockerfile. Dependabot updates them.
tool-version = $(shell hack/tool-versions.sh | sed -n 's/^$(1)=//p')
CERT_MANAGER_VERSION ?= $(call tool-version,cert-manager)
GOLANGCI_LINT_VERSION ?= $(call tool-version,golangci-lint)
KO_VERSION ?= $(call tool-version,ko)
KUSTOMIZE_VERSION ?= v5.8.2
CONTROLLER_TOOLS_VERSION ?= v0.22.0
# The controller-runtime release branch in go.mod, e.g. release-0.20
ENVTEST_VERSION ?= $(shell go list -m -f "{{ .Version }}" sigs.k8s.io/controller-runtime | awk -F'[v.]' '{printf "release-%d.%d", $$2, $$3}')
# The Kubernetes minor version of k8s.io/api in go.mod, e.g. 1.31
ENVTEST_K8S_VERSION ?= $(shell go list -m -f "{{ .Version }}" k8s.io/api | awk -F'[v.]' '{printf "1.%d", $$3}')

.PHONY: kustomize
kustomize: $(KUSTOMIZE) ## Download kustomize locally if necessary.
$(KUSTOMIZE): $(LOCALBIN)
	$(call go-install-tool,$(KUSTOMIZE),sigs.k8s.io/kustomize/kustomize/v5,$(KUSTOMIZE_VERSION))

.PHONY: controller-gen
controller-gen: $(CONTROLLER_GEN) ## Download controller-gen locally if necessary.
$(CONTROLLER_GEN): $(LOCALBIN)
	$(call go-install-tool,$(CONTROLLER_GEN),sigs.k8s.io/controller-tools/cmd/controller-gen,$(CONTROLLER_TOOLS_VERSION))

.PHONY: setup-envtest
setup-envtest: envtest ## Download the binaries required for ENVTEST in the local bin directory.
	@echo "Setting up envtest binaries for Kubernetes version $(ENVTEST_K8S_VERSION)..."
	@for delay in 5 15 30 0; do \
		if $(ENVTEST) use $(ENVTEST_K8S_VERSION) --bin-dir $(LOCALBIN) -p path; then exit 0; fi; \
		sleep $$delay; \
	done; \
	echo "Error: Failed to set up envtest binaries for version $(ENVTEST_K8S_VERSION)."; \
	exit 1

.PHONY: envtest
envtest: $(ENVTEST) ## Download setup-envtest locally if necessary.
$(ENVTEST): $(LOCALBIN)
	$(call go-install-tool,$(ENVTEST),sigs.k8s.io/controller-runtime/tools/setup-envtest,$(ENVTEST_VERSION))

.PHONY: golangci-lint
golangci-lint: $(GOLANGCI_LINT) ## Download golangci-lint locally if necessary.
$(GOLANGCI_LINT): $(LOCALBIN)
	$(call go-install-tool,$(GOLANGCI_LINT),github.com/golangci/golangci-lint/v2/cmd/golangci-lint,$(GOLANGCI_LINT_VERSION))

# Set KO to use a binary you already have, as CI does. The target then leaves it alone.
.PHONY: ko
ko: ## Download ko locally if necessary (skipped when KO is set).
ifeq ($(KO),$(LOCALBIN)/ko)
ko: $(LOCALBIN)
	$(call go-install-tool,$(KO),github.com/google/ko,$(KO_VERSION))
endif

# go-install-tool will 'go install' any package with custom target and name of binary, if it doesn't exist
# $1 - target path with name of binary
# $2 - package url which can be installed
# $3 - specific version of package
define go-install-tool
@[ -f "$(1)-$(3)" ] || { \
set -e; \
package=$(2)@$(3) ;\
echo "Downloading $${package}" ;\
rm -f $(1) || true ;\
GOBIN=$(LOCALBIN) go install $${package} ;\
mv $(1) $(1)-$(3) ;\
} ;\
ln -sf $(1)-$(3) $(1)
endef

# operator-sdk ships as a release binary rather than a `go install`-able
# module, so it gets its own download helper. Same layout as go-install-tool:
# a versioned binary plus an unversioned symlink in $(LOCALBIN). The download
# is checked against the release's checksums.txt; update the hashes below
# together with OPERATOR_SDK_VERSION.
#
# Set OPERATOR_SDK to use a binary you already have. The target then leaves it
# alone and downloads nothing.
OPERATOR_SDK ?= $(LOCALBIN)/operator-sdk
OPERATOR_SDK_SHA256_darwin_amd64 := 7cb0f24bb63b6383a117291ee4c808953c5dd789d5877da98051aa68b41f40ac
OPERATOR_SDK_SHA256_darwin_arm64 := 098ae8b9dbe7dfd557e8e7ed0f1996736922dd4b984621df2aa033f225cae161
OPERATOR_SDK_SHA256_linux_amd64 := 887a3bb0d63ccc4ca47a522d0c8ffac56d9d5246f6a2bd886b4ed23eb2e2672f
OPERATOR_SDK_SHA256_linux_arm64 := 6db93cd821b429f0bb514cea4bbb5553827d273fc8aa211f13e14798599d31cd

.PHONY: operator-sdk
operator-sdk: ## Download operator-sdk into bin/ if necessary (skipped when OPERATOR_SDK is set).
ifeq ($(OPERATOR_SDK),$(LOCALBIN)/operator-sdk)
operator-sdk: $(LOCALBIN)
	@[ -f "$(OPERATOR_SDK)-$(OPERATOR_SDK_VERSION)" ] || { \
	set -e ;\
	OS=$$(go env GOOS) ; ARCH=$$(go env GOARCH) ;\
	case "$$OS-$$ARCH" in \
		darwin-amd64) want=$(OPERATOR_SDK_SHA256_darwin_amd64) ;; \
		darwin-arm64) want=$(OPERATOR_SDK_SHA256_darwin_arm64) ;; \
		linux-amd64) want=$(OPERATOR_SDK_SHA256_linux_amd64) ;; \
		linux-arm64) want=$(OPERATOR_SDK_SHA256_linux_arm64) ;; \
		*) echo "No pinned operator-sdk checksum for $$OS/$$ARCH; set OPERATOR_SDK to your own binary." >&2 ; exit 1 ;; \
	esac ;\
	echo "Downloading operator-sdk $(OPERATOR_SDK_VERSION)" ;\
	tmp="$(OPERATOR_SDK)-$(OPERATOR_SDK_VERSION).tmp" ;\
	curl -sSfL -o "$$tmp" \
		"https://github.com/operator-framework/operator-sdk/releases/download/$(OPERATOR_SDK_VERSION)/operator-sdk_$${OS}_$${ARCH}" ;\
	got=$$( { command -v sha256sum >/dev/null && sha256sum "$$tmp" || shasum -a 256 "$$tmp" ; } | cut -d' ' -f1 ) ;\
	if [ "$$got" != "$$want" ]; then \
		rm -f "$$tmp" ;\
		echo "operator-sdk checksum mismatch: got $$got, want $$want" >&2 ; exit 1 ;\
	fi ;\
	chmod +x "$$tmp" ;\
	mv "$$tmp" "$(OPERATOR_SDK)-$(OPERATOR_SDK_VERSION)" ;\
	} ;\
	ln -sf "$(OPERATOR_SDK)-$(OPERATOR_SDK_VERSION)" "$(OPERATOR_SDK)"
endif

##@ OLM bundle

# bundle/ and bundle.Dockerfile are generated output (ignored by git), so the
# target starts from scratch: operator-sdk only ever adds files, and a resource
# dropped from config/ would otherwise keep shipping in bundle/manifests.
#
# The operator image comes from BUNDLE_OPERATOR_IMG through config/olm's
# `images:` entry, which is set for the build and restored afterwards so the
# tracked kustomization doesn't change. config/olm resets the manager image
# first, so whatever `make deploy IMG=...` left in config/manager can't leak
# in, and config/manifests copies the final image into the CSV's
# containerImage annotation.
.PHONY: bundle
bundle: manifests kustomize operator-sdk ## Generate and validate the OLM bundle (bundle/, bundle.Dockerfile) for VERSION. Operator image: BUNDLE_OPERATOR_IMG, or IMG if given.
	rm -rf bundle/manifests bundle/metadata bundle/tests bundle.Dockerfile
	$(OPERATOR_SDK) generate kustomize manifests -q --interactive=false
	set -e ;\
	cp config/olm/kustomization.yaml config/olm/kustomization.yaml.orig ;\
	trap 'mv config/olm/kustomization.yaml.orig config/olm/kustomization.yaml' EXIT ;\
	(cd config/olm && $(KUSTOMIZE) edit set image controller=$(BUNDLE_OPERATOR_IMG)) ;\
	manifests="$$($(KUSTOMIZE) build config/manifests)" ;\
	printf '%s\n' "$$manifests" | $(OPERATOR_SDK) generate bundle $(BUNDLE_GEN_FLAGS)
	grep -q '^  com.redhat.openshift.versions:' bundle/metadata/annotations.yaml || \
		printf '\n  # OpenShift versions the bundle supports.\n  com.redhat.openshift.versions: "%s"\n' '$(OPENSHIFT_VERSIONS)' >> bundle/metadata/annotations.yaml
	grep -q '^LABEL com.redhat.openshift.versions=' bundle.Dockerfile || \
		printf '\n# OpenShift versions the bundle supports.\nLABEL com.redhat.openshift.versions="%s"\n' '$(OPENSHIFT_VERSIONS)' >> bundle.Dockerfile
	$(MAKE) bundle-validate

.PHONY: bundle-validate
bundle-validate: operator-sdk ## Validate bundle/ with the checks the OperatorHub and OpenShift community pipelines run.
	$(OPERATOR_SDK) bundle validate ./bundle
	$(OPERATOR_SDK) bundle validate ./bundle --select-optional suite=operatorframework --optional-values=k8s-version=$(BUNDLE_K8S_VERSION)

.PHONY: bundle-build
bundle-build: ## Build the bundle image.
	$(CONTAINER_TOOL) build -f bundle.Dockerfile -t $(BUNDLE_IMG) .

.PHONY: bundle-push
bundle-push: ## Push the bundle image.
	$(MAKE) docker-push IMG=$(BUNDLE_IMG)
