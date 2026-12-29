## 2.4.0-rc.2 (2026-12-29)

### Fix

- **controller**: carry on when a LocustTest cannot be decoded (#482)
- **chart**: give the OpenTelemetry collector more time to start (#477)
- stop workers from connecting to the old master of a test that is created again (#474)

## 2.4.0-rc.1 (2026-12-28)

### Feat

- **kafka**: let test pods refer to a Secret with the Kafka credentials (#440)
- **worker**: start workers once the master accepts connections (#431)
- **release**: sign releases and support release candidates (#424)
- **monitoring**: add ServiceMonitor and PodMonitor support (#422)
- **thresholds**: add pass/fail thresholds and test results (#430)
- **status**: say why a test ended, and count ready workers (#426)
- **olm**: add OLM bundle for OperatorHub.io and OpenShift (#378)

### Fix

- **otel**: report each test under its own name and namespace (#472)
- make helper files importable, correct status texts and refuse unknown chart values (#470)
- say that the master was disrupted when its pod is evicted (#459)
- make workers that connect two minutes late much rarer (#458)
- install the conversion webhook completely or not at all (#456)
- keep only the pods of tests in memory (#446)
- **chart**: leave the collector out of the disruption budget (#448)
- **controller**: ignore pods that don't belong to the Jobs of a test (#444)
- **chart**: make the operator work with a namespaced role (#435)
- let tests with autostart: false start (#434)
- **controller**: don't run a load test again when its Jobs are gone (#425)
- support all Secret names, quoted arguments and v1 Helm values (#423)
- **security**: build on Go 1.27.5 and update dependencies to clear all CVEs (#421)

### Refactor

- move the names of generated objects out of the API package (#449)
- move validation out of the API package (#445)
- let the builders return finished objects (#443)
- simplify config, resource builders and validation (#439)

## 2.3.1 (2026-08-30)

## 2.3.0 (2026-08-08)

### Feat

- **scheduling**: add runtimeClassName support for Locust and operator pods (#293) (#336)

### Fix

- **security**: bump grpc to 1.82.1 and cel-go to 0.29.0 to resolve GHSA-hrxh-6v49-42gf and GHSA-gcjh-h69q-9w9g (#345)
- **naming**: make generated resource names a single source of truth (#341)
- look up resources by sanitized names to stop recovery loop (#326)
- **security**: bump Go to 1.26.5 and x/net to v0.55.0 to resolve stdlib and dependency CVEs (#328) (#335)
- use native sidecar for metrics exporter (k8s 1.29+) (#327)

### Refactor

- codify native-sidecar exit-code policy (#338)

## 2.2.3 (2026-05-23)

### Fix

- **security**: bump Go from 1.26.2 to 1.26.3 to resolve stdlib CVEs (#325)

## 2.2.2 (2026-05-19)

### Fix

- #317 webhook disabled crash (#322)

## 2.2.1 (2026-04-27)

### Fix

- **ci**: repin chart-releaser-action to v1.5.0 to unbreak publish

## 2.2.0 (2026-04-27)

### Feat

- add configurable security context for OpenShift compatibility (#304)

### Fix

- **security**: bump Go directive to 1.26.2 to clear stdlib CVEs (#310)

## 2.1.1 (2026-02-16)

### Fix

- **security**: resolve GitHub code scanning alert #1 (#291)
- **docs**: correct Codacy badge URLs for code quality and coverage (#280)

## 2.1.0 (2026-02-14)

### Feat

- **ci**: add Codacy coverage reporting to CI pipeline

### Fix

- add Artifact Hub metadata (#279)
- **ci**: remove excessive SHA tag from Docker image releases (#278)

## 2.0.0 (2026-02-13)

### Feat

- GO rewrite  (#274)

## 1.1.1 (2025-07-04)

## 1.1.0 (2025-07-03)

### Feat

- add support for Locust Lib ConfigMap (#243)

## 1.0.0 (2025-06-27)

### Feat

- disable resource limits for workers when config value is blank (#237)

## 0.11.0 (2024-10-26)

### Feat

- add metadata.namespace for deployment (#223)

## 0.10.0 (2024-09-16)

### Feat

- Support cluster role

## 0.9.1 (2024-07-04)

### Fix

- Grant job patch permission (#206)
- revert micronaut version (#205)
- Github actions failing to build (#204)

## 0.9.0 (2024-07-03)

### Feat

- implement pull secrets in helm chart  (#192)
- implement pull secrets in helm chart

Co-authored-by: Marcial White <marcial.white+gitlab@wizards.com>
- migrate resource creation from `createOrReplace` to `serverSideApply` (#165)

### Fix

- Stop Github actions from triggering twice in PRs (#161)

## 0.8.0 (2023-08-25)

### Feat

- **#132**: Fully configure the Metrics Exporter based on HELM (or default) configuration (#134)

### Fix

- **#126**: Migrate to JOSDK v4.4.1 (#127)

## 0.7.0 (2023-04-22)

### Feat

- **#89**: add support for pulling the Locust image from private registries (#98) by @jachinte

## 0.6.0 (2023-04-21)

### Feat

- **#13**: Add `managed-by` label to generated resources (#104)
- **#52**: add a TTL period to deployed jobs (#97) by @jachinte

## 0.5.0 (2023-01-27)

### Feat

- **#78**: Support HELM control to enable/disable injecting Affinity & Taint tolerations information from Custom Resources (#84)
- **#78**: Support adding taint tolerations to pods (#83)
- **#78**: Support adding node affinity through the custom resource (#81)

## 0.4.0 (2022-12-02)

### Feat

- **69**: Allow configmap volume mounts to be writable (#70)

## 0.3.0 (2022-11-30)

### Feat

- **65**: Allow for "-" to be part of the metadata name (#66)

## 0.2.3 (2022-11-30)

### Fix

- **63**: Correctly apply k8s service selector (#64)
- **63**: Correctly apply k8s service selector

## 0.2.2 (2022-11-29)

### Fix

- **58**: update the chart image tag to not override the app version (#62)
- **60**: update containersol/locust_exporter version to v0.5.0 (#61)

## 0.2.1 (2022-11-03)

### Fix

- **#53**: Restore release workflow permissions

## 0.2.0 (2022-11-03)

### Feat

- **#32**: add labels and annotations to master and worker pods (#45)

## 0.1.0 (2022-10-08)

### Feat

- **10**: Support HELM
- **10**: Support helm deployment for the operator
- support loadtest from configMap  (#15)
- Add codacy coverage reporter
- Operator reacts to `onAdd`, `onDelete` & noop `onUpdate` events + tessts
- CRD design
