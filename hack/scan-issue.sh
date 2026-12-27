#!/usr/bin/env bash
#
# Keeps one open GitHub issue about the vulnerabilities in the published image.
# Used by .github/workflows/security-scan-scheduled.yaml.
#
#   hack/scan-issue.sh trivy-results.sarif
#
# Each scan rewrites the text of the issue, which notifies nobody. A CRITICAL or
# HIGH finding that the issue hasn't shown before also gets a comment. When
# nothing is left, the issue is closed. LOW and UNKNOWN findings don't count,
# they are only in the Security tab.
#
# Fails without touching the issue if the file isn't the result of an image scan.
# Needs jq, gh with a token that can write issues, and the GITHUB_* variables of
# a workflow run.

set -euo pipefail

issues="repos/${GITHUB_REPOSITORY}/issues"
repo_url="${GITHUB_SERVER_URL}/${GITHUB_REPOSITORY}"
run="[scan of $(date -u +%Y-%m-%d)](${repo_url}/actions/runs/${GITHUB_RUN_ID})"

# One entry per id, the most severe first. Trivy reports an id once for each
# package it affects.
scan="$(jq -e '
  def field($name): [.message.text | capture("(^|\n)" + $name + ": (?<value>.+)").value][0];
  ["CRITICAL", "HIGH", "MEDIUM", "LOW", "UNKNOWN"] as $severities
  | .runs[0]
  | (.tool.driver.rules // [] | INDEX(.id)) as $rules
  | {
      image: (if .properties.imageID then .properties.imageName else error("not the result of an image scan") end),
      findings: (
        [.results // [] | .[] | {
          id: .ruleId,
          severity: field("Severity"),
          rank: (field("Severity") as $s | $severities | index([$s]) // error("unknown severity")),
          package: (field("Package") // "-"),
          url: $rules[.ruleId].helpUri,
          summary: ($rules[.ruleId].shortDescription.text // "" | gsub("[|\\s]+"; " ") | .[:100])
        } | select(.rank < 3)]
        | group_by(.id)
        | map(min_by(.rank) + {package: (map(.package) | unique | join(", "))})
        | sort_by(.rank, .id)
      )
    }' "$1")"

# Not found by its title, which people may change. An issue in the older format has
# the same labels and the same hidden comment. It is rewritten like any other.
issue="$(gh api "${issues}?state=open&labels=security,automated&creator=github-actions%5Bbot%5D" |
  jq -e '.[0] | {number, body}')"
number="$(jq -r '.number // empty' <<< "$issue")"

if jq -e '.findings == []' <<< "$scan" > /dev/null; then
  echo "Nothing found."
  if [[ -n "$number" ]]; then
    gh api "${issues}/${number}/comments" -f body="The ${run} found nothing any more." > /dev/null
    gh api -X PATCH "${issues}/${number}" -f state=closed > /dev/null
    echo "Closed #${number}."
  fi
  exit
fi

# The ids that the issue has shown are in a hidden comment in its text.
text="$(jq -n --argjson scan "$scan" --argjson issue "$issue" --arg run "$run" --arg repo_url "$repo_url" '
  def link: if .url then "[\(.id)](\(.url))" else .id end;
  ([$issue.body // "" | capture("<!-- trivy-ids: (?<ids>[^>]*) -->").ids | split(",")[]]) as $seen
  | ($scan.findings | map(select(.rank < 2))) as $severe
  | {
      comment: ($severe | map(select(.id | IN($seen[]) | not) | "- \(link) (\(.severity)) in \(.package)")
        | if . == [] then "" else "New in the \($run):\n\n" + join("\n") end),
      body: "MEDIUM, HIGH and CRITICAL findings in `\($scan.image)`, from the \($run): \($scan.findings | length).

| ID | Severity | Package | Summary |
| --- | --- | --- | --- |
\($scan.findings[:100] | map("| \(link) | \(.severity) | \(.package) | \(.summary) |") | join("\n"))
\(if ($scan.findings | length) > 100 then "\nThese are the 100 most severe.\n" else "" end)
The [Security tab](\($repo_url)/security/code-scanning) has the details. [SECURITY.md](\($repo_url)/blob/master/SECURITY.md#cve-remediation) says how soon a fix is due.

Every scan rewrites this text. A new CRITICAL or HIGH finding also gets a comment, and the issue is closed when nothing is left.

<!-- trivy-ids: \($seen + ($severe | map(.id)) | unique | join(",")) -->"
    }')"
body="$(jq -r .body <<< "$text")"
comment="$(jq -r .comment <<< "$text")"
title="🚨 Trivy: vulnerabilities in the published image"

if [[ -z "$number" ]]; then
  gh api "$issues" -f title="$title" -f body="$body" -f 'labels[]=security' -f 'labels[]=automated' > /dev/null
  echo "Opened an issue."
  exit
fi

# The comment comes first: if the second call fails, the next scan repeats it
# instead of never sending it.
if [[ -n "$comment" ]]; then
  gh api "${issues}/${number}/comments" -f body="$comment" > /dev/null
fi
gh api -X PATCH "${issues}/${number}" -f title="$title" -f body="$body" > /dev/null
echo "Updated #${number}."
