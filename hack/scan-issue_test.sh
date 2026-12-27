#!/usr/bin/env bash
#
# Tests for hack/scan-issue.sh. Run it from anywhere. gh is replaced by a stub,
# so it doesn't use the network.

set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/scan-issue.sh"
failures=0

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# Answers the search for open issues from a file, and records the other calls.
cat > "$tmp/gh" <<'STUB'
#!/usr/bin/env bash
if [[ "$*" == *"?state=open&labels=security,automated&creator=github-actions%5Bbot%5D" ]]; then
  [[ ! -e "$TMP/offline" ]] && cat "$TMP/issues.json"
else
  echo "gh $*" >> "$TMP/calls"
fi
STUB
chmod +x "$tmp/gh"

fail() {
  echo "FAIL: ${name}: $1"
  failures=$((failures + 1))
}

# findings "ID SEVERITY PACKAGE"...: writes what Trivy would report.
findings() {
  printf '%s\n' "$@" | jq -Rn '[inputs | select(. != "") | split(" ")] | {runs: [{
    properties: {imageID: "sha256:1", imageName: "example/image:latest"},
    tool: {driver: {rules: (map({id: .[0], helpUri: "https://example.com/\(.[0])", shortDescription: {text: "a | b"}}) | unique)}},
    results: map({ruleId: .[0], message: {text: "Package: \(.[2])\nInstalled Version: 1\nVulnerability \(.[0])\nSeverity: \(.[1])\nFixed Version: 2"}})
  }]}' > "$tmp/scan.sarif"
}

# open_issue IDS: issue 7 is open and has shown these ids.
open_issue() {
  jq -n --arg ids "$1" '[{number: 7, title: "🚨 Trivy: 2 vulnerabilities in latest image (2026-12-22)",
    body: "old text\n\n<!-- trivy-fingerprint: 9084 -->\n<!-- trivy-ids: \($ids) -->"}]' > "$tmp/issues.json"
}

# run NAME: calls the script.
run() {
  name="$1"
  status=0
  : > "$tmp/calls"
  out="$(TMP="$tmp" PATH="$tmp:$PATH" GITHUB_REPOSITORY=owner/repo GITHUB_SERVER_URL=https://github.com \
    GITHUB_RUN_ID=1 "$script" "$tmp/scan.sarif" 2>&1)" || status=$?
}

succeeds() { ((status == 0)) || fail "failed: ${out}"; }
has() { grep -qF -- "$1" "$tmp/calls" || fail "no '$1' in: $(cat "$tmp/calls")"; }
hasnt() { ! grep -qF -- "$1" "$tmp/calls" || fail "unexpected '$1' in: $(cat "$tmp/calls")"; }
fails_untouched() {
  ((status != 0)) || fail "didn't fail"
  [[ ! -s "$tmp/calls" ]] || fail "touched the issue: $(cat "$tmp/calls")"
}

echo '[]' > "$tmp/issues.json"

findings
run "nothing found, no issue"
succeeds
hasnt "gh"

findings "CVE-1 LOW a"
run "only LOW, no issue"
succeeds
hasnt "gh"

findings "CVE-2 MEDIUM b" "CVE-1 HIGH z" "CVE-1 HIGH a"
run "first findings"
succeeds
has "gh api repos/owner/repo/issues -f title=🚨 Trivy: "
has "-f labels[]=security -f labels[]=automated"
has "findings in \`example/image:latest\`, from the [scan of "
has "/actions/runs/1): 2."
has "| [CVE-1](https://example.com/CVE-1) | HIGH | a, z | a b |"
has "<!-- trivy-ids: CVE-1 -->"
hasnt "comments"

medium=()
for i in {100..199}; do medium+=("CVE-$i MEDIUM a"); done
findings "${medium[@]}" "CVE-999 HIGH a"
run "more than 100 findings"
succeeds
has "| [CVE-999]"
has "| [CVE-198]"
hasnt "| [CVE-199]"
has "These are the 100 most severe."

open_issue "CVE-1,CVE-2"
findings "CVE-2 MEDIUM b"
run "a finding goes"
succeeds
has "gh api -X PATCH repos/owner/repo/issues/7 -f title="
hasnt "| [CVE-1]"
has "<!-- trivy-ids: CVE-1,CVE-2 -->"
hasnt "comments"

findings "CVE-1 HIGH a" "CVE-2 MEDIUM b"
run "and comes back"
succeeds
has "| [CVE-1]"
hasnt "comments"

findings "CVE-1 HIGH a" "CVE-3 CRITICAL c" "CVE-4 MEDIUM d"
run "a severe finding is new"
succeeds
has "gh api repos/owner/repo/issues/7/comments"
has "- [CVE-3](https://example.com/CVE-3) (CRITICAL) in c"
hasnt "- [CVE-1]"
hasnt "- [CVE-4]"
has "<!-- trivy-ids: CVE-1,CVE-2,CVE-3 -->"

jq '.[0].title = "Fix these before the next release"' "$tmp/issues.json" > "$tmp/renamed"
mv "$tmp/renamed" "$tmp/issues.json"
run "a renamed issue"
succeeds
has "gh api -X PATCH repos/owner/repo/issues/7 -f title="

findings
run "nothing left"
succeeds
has "gh api repos/owner/repo/issues/7/comments"
has "gh api -X PATCH repos/owner/repo/issues/7 -f state=closed"

touch "$tmp/offline"
run "GitHub doesn't answer"
fails_untouched
rm "$tmp/offline"

findings "CVE-1 SEVERE a"
run "unknown severity"
fails_untouched

echo '{"runs": [{"results": []}]}' > "$tmp/scan.sarif"
run "no image in the result"
fails_untouched

: > "$tmp/scan.sarif"
run "empty result"
fails_untouched

rm "$tmp/scan.sarif"
run "no result"
fails_untouched

if ((failures > 0)); then
  echo "${failures} failed"
  exit 1
fi
echo "scan-issue.sh: all tests passed"
