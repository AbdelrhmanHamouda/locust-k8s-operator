# Not built. The versions of the tools that CI, releases and the Makefile use, in the
# one form that Dependabot can update. hack/tool-versions.sh reads them.
FROM quay.io/jetstack/cert-manager-controller:v1.21.2 AS cert-manager
FROM golangci/golangci-lint:v2.14.0 AS golangci-lint
FROM alpine/helm:3.22.0 AS helm
FROM ghcr.io/ko-build/ko:v0.19.2 AS ko
