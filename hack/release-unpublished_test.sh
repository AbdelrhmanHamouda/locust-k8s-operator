#!/usr/bin/env bash
#
# Tests for hack/release-unpublished.sh. Run it from anywhere. gh, curl and
# sleep are replaced by stubs, so it doesn't use the network.

set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/release-unpublished.sh"
failures=0

stubs="$(mktemp -d)"
trap 'rm -rf "$stubs"' EXIT

# The stubs take the next status from a file with one status per line, and keep
# using the last one. 000 stands for "no answer".
cat > "$stubs/next" <<'EOF'
#!/usr/bin/env bash
file="$STUBS/$1.statuses"
head -n 1 "$file"
if (($(wc -l < "$file") > 1)); then
  tail -n +2 "$file" > "$file.new"
  mv "$file.new" "$file"
fi
EOF
cat > "$stubs/gh" <<'EOF'
#!/usr/bin/env bash
echo "gh $*" >> "$STUBS/calls"
status="$("$STUBS/next" gh)"
if [[ "$status" == 000 ]]; then
  echo "error connecting to api.github.com" >&2
  exit 1
fi
printf 'HTTP/2.0 %s Some Text\r\nContent-Type: application/json\r\n\r\n{"status":"200"}\n' "$status"
[[ "$status" == 200 ]]
EOF
cat > "$stubs/curl" <<'EOF'
#!/usr/bin/env bash
echo "curl $*" >> "$STUBS/calls"
status="$("$STUBS/next" curl)"
printf '%s' "$status"
[[ "$status" != 000 ]]
EOF
cat > "$stubs/sleep" <<'EOF'
#!/usr/bin/env bash
EOF
chmod +x "$stubs"/{next,gh,curl,sleep}

fail() {
  echo "FAIL: $1"
  failures=$((failures + 1))
}

# check NAME GH_STATUSES CURL_STATUSES WANT: WANT is "free", or a part of the
# expected error message. The statuses are separated by spaces.
check() {
  local out status=0
  tr ' ' '\n' <<< "$2" > "$stubs/gh.statuses"
  tr ' ' '\n' <<< "$3" > "$stubs/curl.statuses"
  : > "$stubs/calls"
  out="$(STUBS="$stubs" PATH="$stubs:$PATH" GITHUB_REPOSITORY=owner/repo "$script" 2.4.0-rc.1 2>&1)" || status=$?
  if [[ "$4" == free ]]; then
    if ((status != 0)); then
      fail "$1: refused: ${out}"
    fi
  elif ((status == 0)); then
    fail "$1: accepted"
  elif [[ "$out" != *"::error"*"$4"* ]]; then
    fail "$1: no clear message: ${out}"
  fi
}

check "new version" 404 404 free
# The two places it has to look in.
for call in \
  "repos/owner/repo/releases/tags/locust-k8s-operator-2.4.0-rc.1" \
  "https://hub.docker.com/v2/repositories/lotest/locust-k8s-operator/tags/2.4.0-rc.1"; do
  if ! grep -qE "(^| )${call}\$" "$stubs/calls"; then
    fail "didn't ask for ${call}"
  fi
done

check "release exists" 200 404 "Re-run failed jobs"
check "image exists" 404 200 "Re-run failed jobs"
check "both exist" 200 200 "Re-run failed jobs"

check "GitHub recovers" "000 502 404" 404 free
check "Docker Hub recovers" 404 "000 429 404" free
check "release found on a retry" "502 200" 404 "Re-run failed jobs"
check "image found on a retry" 404 "502 200" "Re-run failed jobs"

for status in 000 301 401 403 429 500 503; do
  check "GitHub answers ${status}" "$status" 404 "Couldn't check whether GitHub release"
  check "Docker Hub answers ${status}" 404 "$status" "Couldn't check whether Image"
done

if "$script" >/dev/null 2>&1; then
  fail "accepted a missing version"
fi
if "$script" "" >/dev/null 2>&1; then
  fail "accepted an empty version"
fi

if ((failures > 0)); then
  echo "${failures} failed"
  exit 1
fi
echo "release-unpublished.sh: all tests passed"
