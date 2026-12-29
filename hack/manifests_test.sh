#!/usr/bin/env bash
# Checks the manifests that users install, without a cluster:
# - Helm chart: the deprecated v1 values (config.*) end up in the operator's env
#   vars, the new values win over them, unknown keys are refused, and the
#   PodDisruptionBudget covers the right pods
# - chart against config/: the same permissions, and the same env in OLM installs
# - config/: nothing calls a webhook that isn't there
# Needs helm, kubectl and yq (https://github.com/mikefarah/yq).
# Usage: hack/manifests_test.sh
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
chart=charts/locust-k8s-operator
v1_values=hack/testdata/chart-v1-values.yaml

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failures=0

# Prints the operator's env as sorted NAME=value lines, or NAME=secret/key for a
# secretKeyRef. Arguments go to helm template.
render_env() {
  helm template test "$chart" --show-only templates/deployment.yaml "$@" > "$tmp/deployment.yaml"
  awk '
    /^ *- name: [A-Z0-9_]+$/ { env = $3; next }
    env == "" { next }
    /^ *value: / {
      sub(/^ *value: /, ""); gsub(/^"|"$/, ""); gsub(/\\"/, "\"")
      print env "=" $0; env = ""
    }
    /^ *name: / { secret = $2 }
    /^ *key: / { print env "=" secret "/" $2; env = "" }
  ' "$tmp/deployment.yaml" | sort
}

# test_case NAME [helm args]: renders the chart for the checks that follow.
test_case() {
  name=$1
  shift
  echo "--- $name"
  render_env "$@" > "$tmp/env"
  if [ ! -s "$tmp/env" ]; then
    echo "found no env vars in the rendered Deployment" >&2
    exit 1
  fi
}

# expect NAME=value...: these env vars are set to these values.
expect() {
  local want
  for want in "$@"; do
    if ! grep -qxF -- "$want" "$tmp/env"; then
      echo "FAIL: $name: want $want, got $(grep "^${want%%=*}=" "$tmp/env" || echo "no ${want%%=*}")"
      failures=$((failures + 1))
    fi
  done
}

# expect_unset NAME...: these env vars are not set.
expect_unset() {
  local var
  for var in "$@"; do
    if grep "^$var=" "$tmp/env" > "$tmp/found"; then
      echo "FAIL: $name: want no $var, got $(cat "$tmp/found")"
      failures=$((failures + 1))
    fi
  done
}

# expect_exactly: the whole env is what stdin says, in any order.
expect_exactly() {
  sort > "$tmp/want"
  if ! diff -u "$tmp/want" "$tmp/env" > "$tmp/diff"; then
    echo "FAIL: $name (- want, + got):"
    tail -n +3 "$tmp/diff"
    failures=$((failures + 1))
  fi
}

# expect_refused NAME MESSAGE [helm args]: the chart does not render, and says why.
expect_refused() {
  name=$1
  local message=$2
  shift 2
  echo "--- $name"
  if helm template test "$chart" "$@" > /dev/null 2> "$tmp/error"; then
    echo "FAIL: $name: want an error, but the chart rendered"
    failures=$((failures + 1))
  elif ! grep -qF -- "$message" "$tmp/error"; then
    echo "FAIL: $name: want an error with \"$message\", got $(cat "$tmp/error")"
    failures=$((failures + 1))
  fi
}

# Every legacy key, with values that differ from the defaults.
cat > "$tmp/legacy.yaml" <<'EOF'
config:
  loadGenerationJobs:
    ttlSecondsAfterFinished: 2592000
  loadGenerationPods:
    resource:
      cpuRequest: 1
      memRequest: 1Gi
      ephemeralRequest: 1G
      cpuLimit: 1.5
      memLimit: 2Gi
      ephemeralLimit: 2G
    affinity:
      enableCrInjection: false
    taintTolerations:
      enableCrInjection: false
    metricsExporter:
      image: old/exporter:1
      port: 1111
      pullPolicy: Never
      resource:
        cpuRequest: 11m
        memRequest: 11Mi
        ephemeralRequest: 11M
        cpuLimit: 12m
        memLimit: 12Mi
        ephemeralLimit: 12M
    kafka:
      bootstrapServers: old:9092
      locustK8sKafkaUser:
        userName: old-secret
      acl:
        enabled: true
        protocol: SASL_SSL
        secret:
          userKey: old-user
          passwordKey: old-pass
      sasl:
        mechanism: PLAIN
        jaas:
          config: old-jaas
EOF

# The new key for each of them, with other values. The two injection switches
# and kafka.security.enabled have only one value that is not the default.
cat > "$tmp/new.yaml" <<'EOF'
locustPods:
  ttlSecondsAfterFinished: 60
  resources:
    requests:
      cpu: 3
      memory: 3Gi
      ephemeralStorage: 3G
    limits:
      cpu: 4
      memory: 4Gi
      ephemeralStorage: 4G
  affinityInjection: false
  tolerationsInjection: false
  metricsExporter:
    image: new/exporter:1
    port: 2222
    pullPolicy: Always
    resources:
      requests:
        cpu: 21m
        memory: 21Mi
        ephemeralStorage: 21M
      limits:
        cpu: 22m
        memory: 22Mi
        ephemeralStorage: 22M
kafka:
  enabled: true
  bootstrapServers: new:9092
  security:
    enabled: true
    protocol: SSL
    saslMechanism: SCRAM-SHA-256
    jaasConfig: new-jaas
  credentials:
    secretName: new-secret
    usernameKey: new-user
    passwordKey: new-pass
EOF

test_case "nothing set"
expect POD_CPU_LIMIT=1000m METRICS_EXPORTER_PORT=9646 \
  ENABLE_AFFINITY_CR_INJECTION=true ENABLE_TAINT_TOLERATIONS_CR_INJECTION=true
expect_unset JOB_TTL_SECONDS_AFTER_FINISHED KAFKA_BOOTSTRAP_SERVERS KAFKA_SECURITY_ENABLED

# config/olm carries a copy of this env. It spells out docker.io/ for registries
# that don't default to it.
test_case "the env of OLM installs (-) matches the chart's defaults (+)"
yq 'select(.kind == "Deployment") | .spec.template.spec.containers[0].env[] |
  .name + "=" + (.value | sub("^docker\.io/"; ""))' \
  config/manager/manager.yaml config/olm/manager_olm_patch.yaml > "$tmp/olm-env"
expect_exactly < "$tmp/olm-env"

test_case "complete v1 values file" -f "$v1_values"
expect_exactly <<'EOF'
MAX_CONCURRENT_RECONCILES=10
POD_CPU_REQUEST=250m
POD_MEM_REQUEST=128Mi
POD_EPHEMERAL_REQUEST=30M
POD_CPU_LIMIT=1000m
POD_MEM_LIMIT=1024Mi
POD_EPHEMERAL_LIMIT=50M
ENABLE_AFFINITY_CR_INJECTION=true
ENABLE_TAINT_TOLERATIONS_CR_INJECTION=true
METRICS_EXPORTER_IMAGE=containersol/locust_exporter:v0.5.0
METRICS_EXPORTER_PORT=9646
METRICS_EXPORTER_IMAGE_PULL_POLICY=IfNotPresent
METRICS_EXPORTER_CPU_REQUEST=250m
METRICS_EXPORTER_MEM_REQUEST=128Mi
METRICS_EXPORTER_EPHEMERAL_REQUEST=30M
METRICS_EXPORTER_CPU_LIMIT=250m
METRICS_EXPORTER_MEM_LIMIT=128Mi
METRICS_EXPORTER_EPHEMERAL_LIMIT=50M
KAFKA_BOOTSTRAP_SERVERS=localhost:9092
KAFKA_SECURITY_ENABLED=false
EOF

test_case "only v1 keys, all changed" -f "$tmp/legacy.yaml"
expect_exactly <<'EOF'
MAX_CONCURRENT_RECONCILES=10
POD_CPU_REQUEST=1
POD_MEM_REQUEST=1Gi
POD_EPHEMERAL_REQUEST=1G
POD_CPU_LIMIT=1.5
POD_MEM_LIMIT=2Gi
POD_EPHEMERAL_LIMIT=2G
ENABLE_AFFINITY_CR_INJECTION=false
ENABLE_TAINT_TOLERATIONS_CR_INJECTION=false
METRICS_EXPORTER_IMAGE=old/exporter:1
METRICS_EXPORTER_PORT=1111
METRICS_EXPORTER_IMAGE_PULL_POLICY=Never
METRICS_EXPORTER_CPU_REQUEST=11m
METRICS_EXPORTER_MEM_REQUEST=11Mi
METRICS_EXPORTER_EPHEMERAL_REQUEST=11M
METRICS_EXPORTER_CPU_LIMIT=12m
METRICS_EXPORTER_MEM_LIMIT=12Mi
METRICS_EXPORTER_EPHEMERAL_LIMIT=12M
JOB_TTL_SECONDS_AFTER_FINISHED=2592000
KAFKA_BOOTSTRAP_SERVERS=old:9092
KAFKA_SECURITY_ENABLED=true
KAFKA_SECURITY_PROTOCOL_CONFIG=SASL_SSL
KAFKA_SASL_MECHANISM=PLAIN
KAFKA_SASL_JAAS_CONFIG=old-jaas
KAFKA_USERNAME=old-secret/old-user
KAFKA_PASSWORD=old-secret/old-pass
EOF

test_case "every new key wins over its v1 key" -f "$tmp/legacy.yaml" -f "$tmp/new.yaml" \
  --set config.loadGenerationPods.affinity.enableCrInjection=true \
  --set config.loadGenerationPods.taintTolerations.enableCrInjection=true \
  --set config.loadGenerationPods.kafka.acl.enabled=false
expect_exactly <<'EOF'
MAX_CONCURRENT_RECONCILES=10
POD_CPU_REQUEST=3
POD_MEM_REQUEST=3Gi
POD_EPHEMERAL_REQUEST=3G
POD_CPU_LIMIT=4
POD_MEM_LIMIT=4Gi
POD_EPHEMERAL_LIMIT=4G
ENABLE_AFFINITY_CR_INJECTION=false
ENABLE_TAINT_TOLERATIONS_CR_INJECTION=false
METRICS_EXPORTER_IMAGE=new/exporter:1
METRICS_EXPORTER_PORT=2222
METRICS_EXPORTER_IMAGE_PULL_POLICY=Always
METRICS_EXPORTER_CPU_REQUEST=21m
METRICS_EXPORTER_MEM_REQUEST=21Mi
METRICS_EXPORTER_EPHEMERAL_REQUEST=21M
METRICS_EXPORTER_CPU_LIMIT=22m
METRICS_EXPORTER_MEM_LIMIT=22Mi
METRICS_EXPORTER_EPHEMERAL_LIMIT=22M
JOB_TTL_SECONDS_AFTER_FINISHED=60
KAFKA_BOOTSTRAP_SERVERS=new:9092
KAFKA_SECURITY_ENABLED=true
KAFKA_SECURITY_PROTOCOL_CONFIG=SSL
KAFKA_SASL_MECHANISM=SCRAM-SHA-256
KAFKA_SASL_JAAS_CONFIG=new-jaas
KAFKA_USERNAME=new-secret/new-user
KAFKA_PASSWORD=new-secret/new-pass
EOF

test_case "v1 file left in place, some new keys added" -f "$v1_values" -f - <<'EOF'
config:
  loadGenerationPods:
    resource:
      memLimit: 2Gi
locustPods:
  resources:
    limits:
      cpu: 2
kafka:
  enabled: true
  bootstrapServers: broker:9093
  security:
    enabled: true
  credentials:
    secretName: my-secret
EOF
expect POD_CPU_LIMIT=2 POD_MEM_LIMIT=2Gi \
  KAFKA_BOOTSTRAP_SERVERS=broker:9093 KAFKA_SECURITY_ENABLED=true \
  KAFKA_USERNAME=my-secret/username KAFKA_PASSWORD=my-secret/password

test_case "Kafka Secret in the namespace of the test, v1 keys" -f "$tmp/legacy.yaml" \
  --set kafka.credentials.useTestNamespaceSecret=true
expect KAFKA_CREDENTIALS_SECRET=old-secret KAFKA_USERNAME_KEY=old-user KAFKA_PASSWORD_KEY=old-pass \
  KAFKA_SASL_JAAS_CONFIG=old-jaas
expect_unset KAFKA_USERNAME KAFKA_PASSWORD

test_case "Kafka Secret in the namespace of the test, new keys" -f "$tmp/new.yaml" \
  --set kafka.credentials.useTestNamespaceSecret=true
expect KAFKA_CREDENTIALS_SECRET=new-secret KAFKA_USERNAME_KEY=new-user KAFKA_PASSWORD_KEY=new-pass \
  KAFKA_SASL_JAAS_CONFIG=new-jaas
expect_unset KAFKA_USERNAME KAFKA_PASSWORD

test_case "number of tests at the same time" --set maxConcurrentReconciles=20
expect MAX_CONCURRENT_RECONCILES=20
expect_refused "no test at a time" "maxConcurrentReconciles" --set maxConcurrentReconciles=0

expect_refused "TTL that is not a number" "ttlSecondsAfterFinished" \
  --set locustPods.ttlSecondsAfterFinished=soon
expect_refused "Kafka Secret in the namespace of the test without a name" \
  "useTestNamespaceSecret=true needs kafka.credentials.secretName" \
  --set kafka.credentials.useTestNamespaceSecret=true

test_case "false in v1 keys counts as set" \
  --set config.loadGenerationPods.affinity.enableCrInjection=false \
  --set config.loadGenerationPods.taintTolerations.enableCrInjection=false
expect ENABLE_AFFINITY_CR_INJECTION=false ENABLE_TAINT_TOLERATIONS_CR_INJECTION=false
expect_unset KAFKA_BOOTSTRAP_SERVERS

test_case "0 in a v1 key counts as set" --set config.loadGenerationPods.resource.cpuRequest=0
expect POD_CPU_REQUEST=0

test_case "a TTL of 0, new key" -f - <<'EOF'
locustPods: {ttlSecondsAfterFinished: 0}
EOF
expect JOB_TTL_SECONDS_AFTER_FINISHED=0

test_case "a TTL of 0, v1 key" -f - <<'EOF'
config: {loadGenerationJobs: {ttlSecondsAfterFinished: 0}}
EOF
expect JOB_TTL_SECONDS_AFTER_FINISHED=0

test_case "a TTL of 0 wins over a v1 key" -f - <<'EOF'
config: {loadGenerationJobs: {ttlSecondsAfterFinished: 3600}}
locustPods: {ttlSecondsAfterFinished: 0}
EOF
expect JOB_TTL_SECONDS_AFTER_FINISHED=0

test_case "null and empty v1 keys count as not set" -f - <<'EOF'
config:
  loadGenerationPods:
    resource:
      cpuLimit: null
      memLimit: ""
EOF
expect POD_CPU_LIMIT=1000m POD_MEM_LIMIT=1024Mi

# --set gives an int64, a values file a float64.
test_case "a new key set to its default leaves the v1 key in use, --set" \
  --set locustPods.metricsExporter.port=9646 --set config.loadGenerationPods.metricsExporter.port=1111
expect METRICS_EXPORTER_PORT=1111

test_case "a new key set to its default leaves the v1 key in use, values file" -f - <<'EOF'
config: {loadGenerationPods: {metricsExporter: {port: 1111}}}
locustPods: {metricsExporter: {port: 9646}}
EOF
expect METRICS_EXPORTER_PORT=1111

# The defaults in _helpers.tpl must match values.yaml. null removes a default of
# values.yaml, so the second render shows the ones in _helpers.tpl. Some Kafka
# env vars depend on others, hence the three variants.
cat > "$tmp/no-defaults.yaml" <<'EOF'
locustPods: null
kafka:
  bootstrapServers: null
  security:
    enabled: null
    protocol: null
    saslMechanism: null
    jaasConfig: null
  credentials:
    secretName: null
    usernameKey: null
    passwordKey: null
EOF
compare_defaults() {
  render_env "$@" > "$tmp/values-defaults"
  test_case "defaults in _helpers.tpl match values.yaml ($*)" -f "$tmp/no-defaults.yaml" "$@"
  expect_exactly < "$tmp/values-defaults"
}
compare_defaults --set kafka.enabled=true
compare_defaults --set kafka.enabled=true,kafka.security.enabled=true
# An empty default in values.yaml counts as not set, so both renders above use the
# one in _helpers.tpl. These two must be empty there as well.
expect_unset KAFKA_SASL_JAAS_CONFIG KAFKA_USERNAME
compare_defaults --set kafka.enabled=true,kafka.security.enabled=true,kafka.credentials.secretName=s

# Older Helm versions write "Additional property"
expect_refused "misspelt key" "dditional propert" --set locustPods.resource.limits.memory=300Mi
expect_refused "misspelt key at the top" "dditional propert" --set replicas=1
expect_refused "misspelt key of a limit" "dditional propert" --set locustPods.workerResources.limits.mem=300Mi

test_case "keys of charts around this one, and of the v1 chart, are not refused" -f "$v1_values" -f - <<'EOF'
global: {imageRegistry: example.com}
enabled: true
environmentVariables: []
livenessProbe: {failureThreshold: 10}
readinessProbe: {failureThreshold: 10}
resources: {limits: {ephemeral-storage: 1Gi}}
EOF

echo "--- every level of values.schema.json that lists its keys says what happens to others"
open_levels=$(yq '.. | select(tag == "!!map" and has("properties") and (has("additionalProperties") | not)) | path | join(".")' \
  "$chart/values.schema.json")
if [ -n "$open_levels" ]; then
  echo "FAIL: add additionalProperties to: $open_levels"
  failures=$((failures + 1))
fi

echo "--- the PodDisruptionBudget covers the operator pods only"
got=$(helm template test "$chart" --show-only templates/pdb.yaml | sed -n '/^spec:/,$p' | grep -v '^ *#' | tr -s ' \n' ' ')
want="spec: maxUnavailable: 1 unhealthyPodEvictionPolicy: AlwaysAllow selector:"
want+=" matchLabels: app.kubernetes.io/name: locust-k8s-operator app.kubernetes.io/instance: test"
want+=" matchExpressions: - key: app.kubernetes.io/component operator: NotIn values: [otel-collector] "
if [ "$got" != "$want" ]; then
  printf 'FAIL: got  %s\n      want %s\n' "$got" "$want"
  failures=$((failures + 1))
fi

echo "--- the chart's permissions (+) match config/rbac (-)"
# shellcheck disable=SC2016 # variables of yq
rules='select(.kind == "ClusterRole" or .kind == "Role") | .kind as $kind | .rules[] | .verbs[] as $verb | .resources[] as $resource |
  .apiGroups[] as $group | $kind + " " + $group + "/" + $resource + " " + $verb'
yq -N "$rules" config/rbac/{role,metrics_auth_role,leader_election_role}.yaml | sort -u > "$tmp/want"
helm template test "$chart" --set metrics.enabled=true,metrics.secure=true | yq -N "$rules" | sort -u > "$tmp/got"
if [ ! -s "$tmp/want" ] || ! diff -u "$tmp/want" "$tmp/got"; then
  echo "FAIL: update templates/serviceaccount-and-roles.yaml, or the markers for config/rbac/role.yaml"
  failures=$((failures + 1))
fi

# The API server fails every v1 request if the CRD names a webhook without a Service.
# Without a conversion webhook, v1 tests would lose their commands.
for overlay in crd default default-webhook olm; do
  echo "--- config/$overlay: every webhook has its Service, and v1 its webhook"
  kubectl kustomize "config/$overlay" > "$tmp/config.yaml"
  yq -N 'select(.kind == "Service") | .metadata.name' "$tmp/config.yaml" > "$tmp/services"
  yq -N '.. | select(has("clientConfig")) | .clientConfig.service.name' "$tmp/config.yaml" > "$tmp/called"
  if grep -vxFf "$tmp/services" "$tmp/called"; then
    echo "FAIL: config/$overlay has no such Service"
    failures=$((failures + 1))
  fi
  if [ "$(yq 'select(.kind == "CustomResourceDefinition") | (.spec.versions[] | select(.name == "v1") | .served) ==
    (.spec.conversion.strategy == "Webhook")' "$tmp/config.yaml")" != true ]; then
    echo "FAIL: config/$overlay must serve v1 only with the conversion webhook"
    failures=$((failures + 1))
  fi
done

if [ "$failures" -gt 0 ]; then
  echo "$failures check(s) failed"
  exit 1
fi
echo "all checks passed"
