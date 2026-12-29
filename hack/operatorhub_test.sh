#!/usr/bin/env bash
#
# Tests for hack/operatorhub.sh. Run it from anywhere. Local repositories take
# the place of GitHub and gh is replaced by a stub, so it doesn't use the network.

set -euo pipefail

hack="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
catalogues="k8s-operatorhub/community-operators redhat-openshift-ecosystem/community-operators-prod"
operator=operators/locust-k8s-operator
csv=manifests/locust-k8s-operator.clusterserviceversion.yaml
failures=0

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
export GIT_AUTHOR_NAME=Environment GIT_AUTHOR_EMAIL=environment@example.com
export TMP="$tmp" GIT_CONFIG_GLOBAL="$tmp/gitconfig" GIT_CONFIG_NOSYSTEM=1
git config --global user.name "Somebody Else"
git config --global user.email else@example.com
git config --global init.defaultBranch main
git config --global uploadpack.allowFilter true
git config --global "url.file://$tmp/github/.insteadOf" https://github.com/

mkdir "$tmp/bin"
cat > "$tmp/bin/gh" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
echo "gh $*" >> "$TMP/calls"
case "$1 $2" in
  "api user") echo me ;;
  "api repos/"*"/pulls?state=open&head=me:locust-k8s-operator-"*) cat "$TMP/open-pr" ;;
  "api repos/me/"*"/branches/main") ;;
  "release download") cp "$TMP/bundle.tar.gz" "$9/$7" ;;
  "attestation verify") [[ ! -e "$TMP/unattested" ]] ;;
  "repo view") [[ -d "$TMP/github/$3.git" ]] ;;
  "repo fork") git clone --quiet --bare "$TMP/github/$3.git" "$TMP/github/me/${3##*/}.git" ;;
  "repo sync") git -C "$TMP/github/$3.git" fetch --quiet "$TMP"/github/*-*/"${3##*/}.git" main:main ;;
  "pr create") [[ ! -e "$TMP/no-pr" ]] && echo "https://github.com/$4/pull/1" ;;
  *) echo "unexpected: gh $*" >&2; exit 1 ;;
esac
STUB
chmod +x "$tmp/bin/gh"

mkdir -p "$tmp"/content/bundle/{manifests,metadata,tests/scorecard}
touch "$tmp"/content/bundle/{metadata/annotations.yaml,tests/scorecard/config.yaml} "$tmp/content/bundle.Dockerfile"
cat > "$tmp/content/bundle/$csv" <<'CSV'
spec:
  maintainers:
  - email: author@example.com
    name: Release Author
  maturity: stable
  provider:
    name: Somebody Else
CSV
tar -czf "$tmp/bundle.tar.gz" -C "$tmp/content" bundle bundle.Dockerfile

# A copy, because one test changes ci.yaml.
mkdir "$tmp/hack"
cp -R "$hack/operatorhub.sh" "$hack/operatorhub" "$tmp/hack/"

for catalogue in $catalogues; do
  git init --quiet "$tmp/seed"
  mkdir -p "$tmp/seed/operators/other/1.0.0"
  touch "$tmp/seed/README.md" "$tmp/seed/operators/other/1.0.0/csv.yaml"
  git -C "$tmp/seed" add .
  git -C "$tmp/seed" commit --quiet --message start
  git clone --quiet --bare "$tmp/seed" "$tmp/github/$catalogue.git"
  rm -rf "$tmp/seed"
done

fail() {
  echo "FAIL: ${name}: $1"
  failures=$((failures + 1))
}

# run NAME ARGUMENT...: calls the script.
run() {
  name="$1"
  shift
  status=0
  : > "$tmp/calls"
  out="$(PATH="$tmp/bin:$PATH" "$tmp/hack/operatorhub.sh" "$@" 2>&1)" || status=$?
}

succeeds() { ((status == 0)) || fail "failed: ${out}"; }
refused() { ((status != 0)) || fail "accepted: ${out}"; }
says() { [[ "$out" == *"$1"* ]] || fail "no '$1' in: ${out}"; }
nothing_submitted() {
  ! grep -qE '^gh (repo (fork|sync)|pr create)' "$tmp/calls" || fail "changed something: $(cat "$tmp/calls")"
}

# submitted VERSION FILE...: both forks have a branch with one signed-off commit
# on top of the catalogue that adds exactly these files, and a pull request.
submitted() {
  local version="$1" catalogue git_dir got want want_message
  shift
  want="$(printf 'A\t%s\n' "$@" | sort)"
  for catalogue in $catalogues; do
    git_dir="$tmp/github/me/${catalogue##*/}.git"
    got="$(git -C "$git_dir" diff --name-status main "locust-k8s-operator-$version" | sort)"
    [[ "$got" == "$want" ]] || fail "${catalogue}: wrong files: ${got}"
    [[ "$(git -C "$git_dir" rev-parse "locust-k8s-operator-$version^")" == "$(git -C "$tmp/github/$catalogue.git" rev-parse main)" ]] ||
      fail "${catalogue}: not one commit on top of the catalogue"
    got="$(git -C "$git_dir" log -1 --format='%an <%ae>|%B' "locust-k8s-operator-$version")"
    want_message="$(printf 'Release Author <author@example.com>|operator locust-k8s-operator (%s)\n\nSigned-off-by: Release Author <author@example.com>' "$version")"
    [[ "$got" == "$want_message" ]] || fail "${catalogue}: wrong author or message: ${got}"
    grep -qF -- "gh pr create --repo $catalogue --base main --head me:locust-k8s-operator-$version --title operator locust-k8s-operator ($version)" "$tmp/calls" ||
      fail "${catalogue}: no pull request"
  done
  grep -q "^gh release download $version " "$tmp/calls" || fail "downloaded from another release"
  grep -qE "/releases/tag/$version\$" "$tmp/calls" || fail "wrong link to the release notes"
}

# merge VERSION: the catalogues merge the pull requests.
merge() {
  local catalogue
  for catalogue in $catalogues; do
    git -C "$tmp/github/$catalogue.git" fetch --quiet "$tmp/github/me/${catalogue##*/}.git" "locust-k8s-operator-$1:main"
  done
}

: > "$tmp/open-pr"

run "candidate" 2.4.0-rc.1 --submit
refused
says "pre-release"
nothing_submitted

touch "$tmp/unattested"
run "bundle without attestation" 2.4.0 --submit
refused
nothing_submitted
rm "$tmp/unattested"

run "dry run" 2.4.0-rc.1
succeeds
says "$operator/2.4.0-rc.1/$csv"
says "Signed-off-by: Release Author <author@example.com>"
nothing_submitted
[[ ! -e "$tmp/github/me" ]] || fail "made a fork"

touch "$tmp/no-pr"
run "pull request fails" 2.4.0 --submit
refused
rm "$tmp/no-pr"
# The next run replaces the branch that this one has pushed. The catalogue has moved on.
git clone --quiet "$tmp/github/${catalogues%% *}.git" "$tmp/other"
git -C "$tmp/other" commit --quiet --allow-empty --message "another operator"
git -C "$tmp/other" push --quiet origin main

run "first submission" 2.4.0 --submit
succeeds
grep -qxF "gh attestation verify $(sed -n 's/.* --dir //p' "$tmp/calls")/locust-k8s-operator-olm-bundle-2.4.0.tar.gz --repo AbdelrhmanHamouda/locust-k8s-operator --cert-identity https://github.com/AbdelrhmanHamouda/locust-k8s-operator/.github/workflows/release.yaml@refs/tags/2.4.0 --cert-oidc-issuer https://token.actions.githubusercontent.com" "$tmp/calls" ||
  fail "didn't check who built the bundle: $(cat "$tmp/calls")"
! grep -q "^gh repo sync.*--force" "$tmp/calls" || fail "would overwrite the main branch of a fork"
submitted 2.4.0 "$operator/ci.yaml" \
  "$operator/2.4.0/$csv" "$operator/2.4.0/metadata/annotations.yaml" "$operator/2.4.0/tests/scorecard/config.yaml"

echo https://github.com/example/pull/1 > "$tmp/open-pr"
run "open pull request" 2.4.0 --submit
succeeds
says "is open: https://github.com/example/pull/1"
nothing_submitted
: > "$tmp/open-pr"

merge 2.4.0
run "version in the catalogue" 2.4.0 --submit
succeeds
says "has 2.4.0 already"
! grep -q "^gh pr create" "$tmp/calls" || fail "opened a pull request"

# ci.yaml stays as it is in the catalogue, even if ours is different by now.
echo "# changed" >> "$tmp/hack/operatorhub/ci.yaml"
run "later version" 2.5.0 --submit
succeeds
submitted 2.5.0 \
  "$operator/2.5.0/$csv" "$operator/2.5.0/metadata/annotations.yaml" "$operator/2.5.0/tests/scorecard/config.yaml"

if ((failures > 0)); then
  echo "${failures} failed"
  exit 1
fi
echo "operatorhub.sh: all tests passed"
