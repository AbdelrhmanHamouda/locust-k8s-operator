#!/usr/bin/env bash
#
# Tests for hack/release-tag.sh. Run it from anywhere, it needs nothing but bash.

set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/release-tag.sh"
failures=0

fail() {
  echo "FAIL: $1"
  failures=$((failures + 1))
}

# accepts TAG PRERELEASE OLM_CHANNEL
accepts() {
  local want got
  want="$(printf 'version=%s\nprerelease=%s\nolm_channel=%s' "$1" "$2" "$3")"
  if ! got="$("$script" "$1" 2>&1)"; then
    fail "'$1' was refused: ${got}"
  elif [[ "$got" != "$want" ]]; then
    fail "'$1' gave: ${got}"
  fi
}

# refuses TAG: the exit status is non-zero, stdout is empty (it goes to
# $GITHUB_OUTPUT) and stderr has the error annotation.
refuses() {
  local out err
  if out="$("$script" "$1" 2>/dev/null)"; then
    fail "'$1' was accepted"
    return
  fi
  if [[ -n "$out" ]]; then
    fail "'$1' was refused but wrote to stdout: ${out}"
  fi
  err="$("$script" "$1" 2>&1 >/dev/null || true)"
  if [[ "$err" != "::error"*"'$1'"* ]]; then
    fail "'$1' was refused without a clear message: ${err}"
  fi
}

accepts 2.4.0 false stable
accepts 0.11.0 false stable
accepts 10.20.30 false stable
accepts 2.4.0-rc.1 true candidate
accepts 2.4.0-rc.0 true candidate
accepts 2.4.0-rc.10 true candidate
accepts 2.4.0-alpha.1 true candidate
accepts 2.4.0-beta.2 true candidate

refuses ""
refuses v2.4.0
refuses v2.4.0-rc.1
refuses 2.4
refuses 2
refuses 2.4.0.1
refuses 02.4.0
refuses 2.04.0
refuses 2.4.0-
refuses 2.4.0-rc.
refuses 2.4.0-rc..1
refuses 2.4.0-rc.01
refuses 2.4.0-rc.-1
refuses 2.4.0-rc.1.1
refuses 2.4.0-rc.1-1
refuses 2.4.0-rc.x
refuses 2.4.0-rc
refuses 2.4.0-rc-
refuses 2.4.0-rc1
refuses 2.4.0rc1
refuses 2.4.0-0
refuses 2.4.0-1
refuses 2.4.0--
refuses 2.4.0--1
refuses 2.4.0-dev.1
refuses 2.4.0-alpha.0.x-y
refuses 2.4.0-RC.1
refuses 2.4.0+build.1
refuses 2.4.0-rc.1+build.1
refuses 2.4.0-rc_1
refuses latest
refuses locust-k8s-operator-2.4.0
refuses "2.4.0 "
refuses "2.4.0,evil"
refuses $'2.4.0\nprerelease=false'
# shellcheck disable=SC2016 # Meant literally: git allows this as a tag name.
refuses '2.4.0-$(id)'

if ((failures > 0)); then
  echo "${failures} failed"
  exit 1
fi
echo "release-tag.sh: all tests passed"
