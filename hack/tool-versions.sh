#!/usr/bin/env bash
# Prints the versions in hack/tools.Dockerfile as lines like ko=v1.2.3, which fit
# into $GITHUB_OUTPUT.
# Usage: hack/tool-versions.sh
set -euo pipefail

file="$(dirname "${BASH_SOURCE[0]}")/tools.Dockerfile"
for tool in cert-manager golangci-lint helm ko; do
  version=$(sed -nE "s/^FROM .*:(v?[0-9]+\.[0-9]+\.[0-9]+) AS $tool\$/\1/p" "$file")
  if [ -z "$version" ]; then
    echo "::error::No version of $tool in $file" >&2
    exit 1
  fi
  echo "$tool=$version"
done
