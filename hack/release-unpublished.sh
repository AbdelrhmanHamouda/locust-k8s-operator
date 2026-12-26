#!/usr/bin/env bash
#
# Checks that a version hasn't been published before. Used by
# .github/workflows/release.yaml, before it publishes anything.
#
#   hack/release-unpublished.sh 2.4.0-rc.1
#
# A tag that was moved, or "Re-run all jobs" on an old run, would otherwise
# replace a published image, and the new one would pass verification just as
# well. "Re-run failed jobs" doesn't come through here again once this check
# has passed, so it can still finish a release that stopped halfway.
#
# Fails if the GitHub release or the image tag exists, and also if it can't
# find out. Needs curl, and gh with a token that can read the repository.

set -euo pipefail

if [[ $# -ne 1 || -z "$1" ]]; then
  echo "usage: $0 VERSION" >&2
  exit 2
fi

version="$1"
release="locust-k8s-operator-${version}"
repository="${GITHUB_REPOSITORY:-AbdelrhmanHamouda/locust-k8s-operator}"
image=lotest/locust-k8s-operator

# Both print the HTTP status, or something that isn't one if there was no
# answer. gh exits with an error for a 404 and for a lost connection alike, so
# its exit status doesn't help here.
github_status() {
  { gh api --include "repos/${repository}/releases/tags/${release}" || true; } \
    | awk 'NR == 1 { print $2 }'
}

dockerhub_status() {
  curl --silent --show-error --max-time 30 --output /dev/null --write-out '%{http_code}' \
    "https://hub.docker.com/v2/repositories/${image}/tags/${version}" || true
}

# must_be_free WHAT STATUS_FUNCTION
must_be_free() {
  local what="$1" status_function="$2" attempt status
  for attempt in 1 2 3; do
    status="$("$status_function")"
    case "$status" in
      404)
        echo "${what} doesn't exist yet."
        return
        ;;
      200)
        echo "::error title=Already published::${what} already exists. To finish a release that stopped halfway, use \"Re-run failed jobs\" on its workflow run. Otherwise tag the next version. This run published nothing." >&2
        exit 1
        ;;
    esac
    echo "Attempt ${attempt}: HTTP status '${status}' for ${what}." >&2
    if ((attempt < 3)); then
      sleep $((attempt * 5))
    fi
  done
  echo "::error title=Couldn't check for an earlier release::Couldn't check whether ${what} exists (HTTP status '${status}'). Run this job again later. This run published nothing." >&2
  exit 1
}

must_be_free "GitHub release ${release}" github_status
must_be_free "Image ${image}:${version}" dockerhub_status
