#!/usr/bin/env bash
#
# Decides what a release tag means. Used by .github/workflows/release.yaml.
#
#   hack/release-tag.sh 2.4.0-rc.1
#
# Prints key=value lines for $GITHUB_OUTPUT:
#
#   version      the tag itself
#   prerelease   "true" for 2.4.0-rc.1, "false" for 2.4.0
#   olm_channel  the OLM channel of the bundle: "candidate" for a pre-release,
#                "stable" for a stable release
#
# Fails, and prints nothing on stdout, for any tag that isn't X.Y.Z or
# X.Y.Z-(alpha|beta|rc).N. Semver allows a lot more, but the version ends up in
# image tags, a Kubernetes label and the name of the OLM ClusterServiceVersion.
# Each has its own rules, so a free-form pre-release (2.4.0-rc-, 2.4.0--) could
# break a later job, when part of the release is already out.

set -euo pipefail

# Without this, [0-9] matches other characters too in some locales.
export LC_ALL=C

if [[ $# -ne 1 ]]; then
  echo "usage: $0 TAG" >&2
  exit 2
fi

tag="$1"

number='(0|[1-9][0-9]*)'
pattern="^${number}\.${number}\.${number}(-(alpha|beta|rc)\.${number})?$"

if [[ ! "$tag" =~ $pattern ]]; then
  echo "::error title=Invalid release tag::'${tag}' can't be released. Use X.Y.Z for a stable release or X.Y.Z-rc.N (also alpha, beta) for a pre-release, without a leading \"v\", such as 2.4.0 or 2.4.0-rc.1. Nothing was published." >&2
  exit 1
fi

if [[ "$tag" == *-* ]]; then
  prerelease=true
  olm_channel=candidate
else
  prerelease=false
  olm_channel=stable
fi

echo "version=${tag}"
echo "prerelease=${prerelease}"
echo "olm_channel=${olm_channel}"
