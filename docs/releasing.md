---
title: Releasing
description: Maintainer notes for the Locust Kubernetes Operator - cutting a release candidate or a stable release, what each one publishes, and the one-time registry set-up.
---

# Releasing

This page is for maintainers. Pushing a tag runs `.github/workflows/release.yaml`, which publishes everything. Two things are left to do by hand: the text of the GitHub release, and [the submission to OperatorHub](#submit-the-bundle-to-operatorhub).

## Tags

Tags have no leading `v`. The GitHub release uses the same tag. Up to 2.4.0-rc.1, it had one of its own, such as `locust-k8s-operator-2.3.1`.

| Tag | Meaning |
|-----|---------|
| `X.Y.Z`, such as `2.4.0` | Stable release |
| `X.Y.Z-rc.N`, such as `2.4.0-rc.1` | Pre-release. `alpha` and `beta` work too. |

The first job, `prepare`, refuses any other tag (`v2.4.0`, `2.4`, `2.4.0-rc1`, `2.4.0-RC.1`, `2.4.0+1`) before anything is published. Delete the tag and push a correct one. To check a tag before you push it:

```bash
hack/release-tag.sh 2.4.0-rc.1
```

`prepare` also refuses a version that was published before, see [When a job fails](#when-a-job-fails).

The tag sets the version of the image and the chart. The `version` and `appVersion` in `Chart.yaml` don't matter for a release.

## What gets published

| | Stable | Pre-release |
|---|---|---|
| Image on Docker Hub | version tag, then `latest` as the last step | version tag only |
| Chart in the Helm repository | yes | yes, but Helm hides it without `--devel` or an exact `--version` |
| Chart on `ghcr.io`, signed | yes | yes, hidden in the same way |
| Provenance attestations (image, chart, OLM bundle) | yes | yes |
| `artifacthub.io/prerelease` in the chart | `"false"` | `"true"` |
| GitHub release | marked "Latest" | marked "Pre-release" |
| Artifact Hub | new version of the package | ignored, see [Before the first candidate](#before-the-first-candidate) |
| SBOMs on the GitHub release | yes, for the linux/amd64 image | yes, for the linux/amd64 image |
| OLM bundle on the GitHub release | yes | yes |
| OLM channel of the bundle | `stable` | `candidate` |
| Docs site | deployed | not touched |
| Docker Hub description | not touched, paste [`docs/dockerhub.md`](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/docs/dockerhub.md) by hand if it changed | not touched |

`latest` only moves once the image is attested, the chart is published and the bundle installs through OLM. If one of those fails, `latest` stays on the previous release.

## Before the first candidate

Artifact Hub shows the highest version of a package as the latest one, even if it's a pre-release. The `ignore` rule in `artifacthub-repo.yml` keeps candidates out, but Artifact Hub reads the copy on the `gh-pages` branch. The docs job puts it there, and that job doesn't run for a candidate. So copy the file by hand once, before you push the first candidate:

```bash
git switch master && git pull
git worktree add --detach ../gh-pages origin/gh-pages
cp artifacthub-repo.yml ../gh-pages/
git -C ../gh-pages add artifacthub-repo.yml
git -C ../gh-pages commit -m "docs: ignore pre-releases on Artifact Hub"
git -C ../gh-pages push origin HEAD:gh-pages
git worktree remove ../gh-pages
```

Then check that the rule is live. It can take a few minutes:

```bash
curl -s https://abdelrhmanhamouda.github.io/locust-k8s-operator/artifacthub-repo.yml | grep -A 2 '^ignore:'
```

## Cut a release candidate

Wait until CI on `master` is green for the commit you want to tag. The release workflow doesn't run the tests again. Start the workflow [Weekly tests](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/actions/workflows/weekly-e2e.yaml) by hand and wait for it too. Then let [Commitizen](https://github.com/commitizen-tools/commitizen) make the version, the changelog and the tag:

```bash
git switch master && git pull
cz bump --prerelease rc
git push origin master
```

Wait until CI on `master` is green for that commit too, then push the tag:

```bash
git push origin 2.4.0-rc.1
```

When the run is green, install the candidate and [verify it](security.md#verify-the-operator-image-and-chart):

```bash
helm repo update
helm install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system --create-namespace --version 2.4.0-rc.1
```

If you find a problem, fix it on `master` and run `cz bump --prerelease rc` again. It makes `2.4.0-rc.2`. Don't move or reuse a tag that was published.

## Merge pull requests with the release in mind

Pull requests are squash-merged, so each one becomes a single commit on `master`:

- **The title becomes a line in `CHANGELOG.md`.** Commitizen lists `feat`, `fix`, `refactor` and `perf`, and uses them to pick the next version. Write the title for the people who read the release notes.
- **The commit messages become the body of the squash commit.** Remove noise such as "fix lint" before you merge.
- **User-facing changes have a "Release notes" section** in the description of the pull request. Copy these sections into the notes of the GitHub release.

After the bottom pull request of a stack is merged, move the next one onto `master`. `<old-parent>` is the last commit of the branch that was just merged:

```bash
git fetch origin
git rebase --onto origin/master <old-parent> <next-branch>
git push --force-with-lease origin <next-branch>
```

## Cut a stable release

Before the first stable release with an OCI chart, check that [the package on `ghcr.io` is public](#one-time-set-up-for-the-oci-chart). The docs that go live with the release tell people to install from there.

Commitizen works out the version from the commits, updates `CHANGELOG.md` and `appVersion` in `Chart.yaml`, and creates the tag. The changes of the candidates move into the section of the stable release.

```bash
git switch master && git pull
cz bump
git push origin master
```

Wait until CI on `master` is green for that commit, then push the tag `cz bump` created:

```bash
git push origin 2.4.0
```

The text of the GitHub release starts as the chart's one-line description. When the run is green, replace it by hand with the release notes, and the title with `v2.4.0`. Don't do it earlier, because the later jobs still add files to the release.

!!! warning "Patching an older line"
    Every stable tag moves the image's `latest` tag, GitHub's "Latest" release and the docs site, even when a newer stable version exists. If you tag `2.4.2` after `2.5.0`, all three go back to 2.4.2 until the next release.

## Submit the bundle to OperatorHub

When the run is green, `hack/operatorhub.sh` opens a pull request with the OLM bundle in the catalogue of [OperatorHub.io](https://github.com/k8s-operatorhub/community-operators) and in [the one of OpenShift](https://github.com/redhat-openshift-ecosystem/community-operators-prod). Without `--submit` it only shows what it would send, which works for a candidate too:

```bash
hack/operatorhub.sh 2.4.0
hack/operatorhub.sh 2.4.0 --submit
```

Not every version has to be submitted, because the catalogues allow gaps between versions. Always submit a version with a security fix. If the script stops halfway, run it again.

## When a job fails

Use **Re-run failed jobs**. It works for every job, and the jobs that were waiting for the failed one run too. The chart is packaged once, in `prepare`, and the later jobs publish and sign that same file, so do it within 30 days, before the file expires.

**Re-run all jobs** is refused by `prepare` once the image or the GitHub release exists. It would build a new image under a version that people may already use. Moving the tag to another commit is refused for the same reason.

If `prepare` says that:

- **the version already exists**: look for an earlier run of the workflow for this tag. If it stopped halfway, use **Re-run failed jobs** on that run. If you wanted to release something else, tag the next version.
- **it couldn't check**: Docker Hub or GitHub didn't give a clear answer. Nothing was published, so re-run the job later.

If "Publish Helm chart" fails while it uploads the chart or publishes the release, it leaves an unpublished draft behind. The re-run doesn't use it, it makes a new release. Delete leftover drafts of that version by hand on the [releases page](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/releases).

## One-time set-up for the OCI chart

### Make the package public

Do this after the first tag that pushes a chart to `ghcr.io`, and before the stable release. A release candidate is a good moment, because the docs that mention the OCI chart only go live with the stable release.

A package that a workflow creates may start as private, so test it without a login. Helm falls back to Docker's credentials, so log out of both:

```bash
helm registry logout ghcr.io
docker logout ghcr.io
helm show chart oci://ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator --version 2.4.0-rc.1
```

If the last command is denied, open the [package settings](https://github.com/users/AbdelrhmanHamouda/packages/container/charts%2Flocust-k8s-operator/settings), choose **Change visibility**, then **Public**. This can't be undone: a public package can't be made private again. Then run the last command again.

### Move the Artifact Hub listing to the OCI chart

Do this once, after the first stable release with an OCI chart. The listing keeps its page, its ID and its stars, and from then on shows the OCI install command and the "Signed" label. The Helm repository on GitHub Pages stays, so nothing changes for people who already use it.

1. **Copy the older versions to `ghcr.io`.** Artifact Hub removes versions that it doesn't find at the new address. The loop skips versions that are already there, because pushing one again would replace the signed chart. The older versions stay unsigned. Log in with a token that has the `write:packages` scope:

    ```bash
    helm registry login ghcr.io
    helm repo add locust-k8s-operator https://abdelrhmanhamouda.github.io/locust-k8s-operator
    helm repo update
    oci=oci://ghcr.io/abdelrhmanhamouda/charts
    dir="$(mktemp -d)"
    helm search repo locust-k8s-operator/locust-k8s-operator --versions -o json | jq -r '.[].version' |
      while read -r version; do
        helm show chart "$oci/locust-k8s-operator" --version "$version" >/dev/null 2>&1 && continue
        helm pull locust-k8s-operator/locust-k8s-operator --version "$version" --destination "$dir" &&
          helm push "$dir/locust-k8s-operator-$version.tgz" "$oci"
      done
    ```

2. **Push the repository metadata.** It gives the listing its "Verified publisher" label and keeps candidates out. The ID doesn't change, so push `artifacthub-repo.yml` as it is, with [oras](https://oras.land/) and the tag `artifacthub.io`:

    ```bash
    oras login ghcr.io
    oras push \
      ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator:artifacthub.io \
      --config /dev/null:application/vnd.cncf.artifacthub.config.v1+yaml \
      artifacthub-repo.yml:application/vnd.cncf.artifacthub.repository-metadata.layer.v1.yaml
    ```

    Push it again whenever you change the file.

3. **Change the address.** In the Artifact Hub control panel, edit the existing repository and replace its URL. Don't add a second repository, or the chart is listed twice:

    ```text
    oci://ghcr.io/abdelrhmanhamouda/charts/locust-k8s-operator
    ```

    Artifact Hub picks up the change the next time it processes the repository.
