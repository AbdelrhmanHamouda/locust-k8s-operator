#!/usr/bin/env bash
#
# Submits the OLM bundle of a release to the two community catalogues: the one
# of OperatorHub.io and the one in OpenShift. Run it by hand after a release,
# see docs/releasing.md.
#
#   hack/operatorhub.sh 2.4.0            # dry run: shows the commits
#   hack/operatorhub.sh 2.4.0 --submit   # opens the pull requests
#
# With --submit, it works in the forks of the account that gh is logged in with,
# and creates them if they don't exist. Running it again is harmless: it skips a
# catalogue that has the version or an open pull request for it.
#
# Needs git, and gh with a login that has the scopes
# "repo" and "workflow". GitHub asks for the second one when it syncs a fork
# with changed workflows.

set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 || -z "$1" || "${2:---submit}" != --submit ]]; then
  echo "usage: $0 VERSION [--submit]" >&2
  exit 2
fi

version="$1"
submit="${2:-}"
if [[ -n "$submit" && "$version" == *-* ]]; then
  echo "${version} is a pre-release. Only stable releases go into the catalogues." >&2
  exit 1
fi

hack="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source_repo=AbdelrhmanHamouda/locust-k8s-operator
release="locust-k8s-operator-${version}"
operator=operators/locust-k8s-operator
branch="$release"
title="operator locust-k8s-operator (${version})"

# They would win over the author that the commit gets below.
unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL

login="$(gh api user --jq .login)"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

package="locust-k8s-operator-olm-bundle-${version}.tar.gz"
gh release download "$release" --repo "$source_repo" --pattern "$package" --dir "$tmp"
gh attestation verify "$tmp/$package" --repo "$source_repo" \
  --cert-identity "https://github.com/${source_repo}/.github/workflows/release.yaml@refs/tags/${version}" \
  --cert-oidc-issuer https://token.actions.githubusercontent.com
tar -xzf "$tmp/$package" -C "$tmp"

# The catalogues need a sign-off with a real name that matches the author. The
# bundle has it, as its only maintainer.
csv="$tmp/bundle/manifests/locust-k8s-operator.clusterserviceversion.yaml"
author="$(sed -n '/^  maintainers:/,/^  maturity:/s/^.* name: //p' "$csv")"
email="$(sed -n '/^  maintainers:/,/^  maturity:/s/^.* email: //p' "$csv")"
if [[ -z "$author" || -z "$email" ]]; then
  echo "The bundle has no maintainer with a name and an e-mail address." >&2
  exit 1
fi

# submit_to CATALOGUE
submit_to() {
  local catalogue="$1" clone_from="$1" fork="${login}/${1##*/}" clone="$tmp/${1##*/}" pr
  echo
  echo "== ${catalogue}"

  pr="$(gh api "repos/${catalogue}/pulls?state=open&head=${login}:${branch}" --jq '.[].html_url')"
  if [[ -n "$pr" ]]; then
    echo "A pull request for ${version} is open: ${pr}"
    return
  fi

  if [[ -n "$submit" ]]; then
    if ! gh repo view "$fork" --json name >/dev/null 2>&1; then
      gh repo fork "$catalogue" --clone=false --default-branch-only
      # GitHub copies the content in the background.
      for _ in 1 2 3 4 5 6; do
        gh api "repos/${fork}/branches/main" --silent 2>/dev/null && break
        sleep 10
      done
    fi
    # The catalogue's tests refuse a branch without our earlier versions.
    gh repo sync "$fork" --branch main
    clone_from="$fork"
  fi

  # The repositories are large. This gets the latest commit and only the files
  # of this operator.
  git clone --quiet --depth 1 --filter=blob:none --no-checkout --branch main \
    "https://github.com/${clone_from}.git" "$clone"
  git -C "$clone" sparse-checkout set "$operator"
  git -C "$clone" checkout --quiet -b "$branch"

  if [[ -e "$clone/$operator/$version" ]]; then
    echo "The catalogue has ${version} already."
    return
  fi
  mkdir -p "$clone/$operator/$version"
  cp -R "$tmp/bundle/manifests" "$tmp/bundle/metadata" "$tmp/bundle/tests" "$clone/$operator/$version/"
  # Only the first time: a pull request that changes it isn't merged automatically.
  if [[ ! -e "$clone/$operator/ci.yaml" ]]; then
    cp "$hack/operatorhub/ci.yaml" "$clone/$operator/"
  fi
  git -C "$clone" add "$operator"
  git -C "$clone" -c user.name="$author" -c user.email="$email" commit --quiet --signoff --message "$title"
  git -C "$clone" log -1 --name-status --format='Author: %an <%ae>%n%n%B'

  if [[ -z "$submit" ]]; then
    return
  fi
  # --force replaces the branch of a run that stopped before the pull request.
  git -C "$clone" -c credential.helper= -c credential.helper='!gh auth git-credential' \
    push --quiet --force origin "$branch"
  gh pr create --repo "$catalogue" --base main --head "${login}:${branch}" --title "$title" \
    --body "Adds version ${version} of the Locust Kubernetes Operator. Release notes: https://github.com/${source_repo}/releases/tag/${release}"
}

submit_to k8s-operatorhub/community-operators
submit_to redhat-openshift-ecosystem/community-operators-prod

if [[ -z "$submit" ]]; then
  echo
  echo "Dry run: nothing was pushed. Add --submit to open the pull requests."
fi
