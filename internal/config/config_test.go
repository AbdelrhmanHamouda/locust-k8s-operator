/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package config

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/utils/ptr"
)

// Every variable that LoadConfig reads, with a value that no other one has.
var allVariables = map[string]string{
	"MAX_CONCURRENT_RECONCILES": "7",

	"JOB_TTL_SECONDS_AFTER_FINISHED": "600",

	"POD_CPU_REQUEST":       "101m",
	"POD_MEM_REQUEST":       "102Mi",
	"POD_EPHEMERAL_REQUEST": "103M",
	"POD_CPU_LIMIT":         "104m",
	"POD_MEM_LIMIT":         "105Mi",
	"POD_EPHEMERAL_LIMIT":   "106M",

	"MASTER_POD_CPU_REQUEST":       "201m",
	"MASTER_POD_MEM_REQUEST":       "202Mi",
	"MASTER_POD_EPHEMERAL_REQUEST": "203M",
	"MASTER_POD_CPU_LIMIT":         "204m",
	"MASTER_POD_MEM_LIMIT":         "205Mi",
	"MASTER_POD_EPHEMERAL_LIMIT":   "206M",

	"WORKER_POD_CPU_REQUEST":       "301m",
	"WORKER_POD_MEM_REQUEST":       "302Mi",
	"WORKER_POD_EPHEMERAL_REQUEST": "303M",
	"WORKER_POD_CPU_LIMIT":         "304m",
	"WORKER_POD_MEM_LIMIT":         "305Mi",
	"WORKER_POD_EPHEMERAL_LIMIT":   "306M",

	"METRICS_EXPORTER_IMAGE":             "exporter:v1",
	"METRICS_EXPORTER_PORT":              "9000",
	"METRICS_EXPORTER_IMAGE_PULL_POLICY": "Always",
	"METRICS_EXPORTER_CPU_REQUEST":       "401m",
	"METRICS_EXPORTER_MEM_REQUEST":       "402Mi",
	"METRICS_EXPORTER_EPHEMERAL_REQUEST": "403M",
	"METRICS_EXPORTER_CPU_LIMIT":         "404m",
	"METRICS_EXPORTER_MEM_LIMIT":         "405Mi",
	"METRICS_EXPORTER_EPHEMERAL_LIMIT":   "406M",

	"KAFKA_BOOTSTRAP_SERVERS":        "kafka:9092",
	"KAFKA_SECURITY_ENABLED":         "true",
	"KAFKA_SECURITY_PROTOCOL_CONFIG": "SASL_SSL",
	"KAFKA_USERNAME":                 "kafka-user",
	"KAFKA_PASSWORD":                 "kafka-password",
	"KAFKA_SASL_MECHANISM":           "PLAIN",
	"KAFKA_SASL_JAAS_CONFIG":         "kafka-jaas",
	"KAFKA_CREDENTIALS_SECRET":       "kafka-secret",
	"KAFKA_USERNAME_KEY":             "kafka-user-key",
	"KAFKA_PASSWORD_KEY":             "kafka-password-key",

	"ENABLE_AFFINITY_CR_INJECTION":          "false",
	"ENABLE_TAINT_TOLERATIONS_CR_INJECTION": "false",
	"DEFAULT_RUNTIME_CLASS_NAME":            "gvisor",
}

func TestLoadConfig_Defaults(t *testing.T) {
	for name := range allVariables {
		t.Setenv(name, "") // empty counts as not set
	}

	cfg, err := LoadConfig()

	require.NoError(t, err)
	podDefaults := corev1.ResourceRequirements{
		Requests: resourceList("250m", "128Mi", "30M"),
		Limits:   resourceList("1000m", "1024Mi", "50M"),
	}
	assert.Equal(t, &OperatorConfig{
		MaxConcurrentReconciles: 10,
		TTLSecondsAfterFinished: nil,

		MasterResources: podDefaults,
		WorkerResources: podDefaults,

		MetricsExporterImage:      "containersol/locust_exporter:v0.5.2",
		MetricsExporterPort:       9646,
		MetricsExporterPullPolicy: "IfNotPresent",
		MetricsExporterResources: corev1.ResourceRequirements{
			Requests: resourceList("100m", "64Mi", "30M"),
			Limits:   resourceList("250m", "128Mi", "50M"),
		},

		KafkaBootstrapServers: "localhost:9092",
		KafkaSecurityEnabled:  false,
		KafkaSecurityProtocol: "SASL_PLAINTEXT",
		KafkaSaslMechanism:    "SCRAM-SHA-512",
		KafkaUsernameKey:      "username",
		KafkaPasswordKey:      "password",

		EnableAffinityCRInjection:    true,
		EnableTolerationsCRInjection: true,
	}, cfg)
}

func TestLoadConfig_AllVariables(t *testing.T) {
	for name, value := range allVariables {
		t.Setenv(name, value)
	}

	cfg, err := LoadConfig()

	require.NoError(t, err)
	assert.Equal(t, &OperatorConfig{
		MaxConcurrentReconciles: 7,
		TTLSecondsAfterFinished: ptr.To[int32](600),

		MasterResources: corev1.ResourceRequirements{
			Requests: resourceList("201m", "202Mi", "203M"),
			Limits:   resourceList("204m", "205Mi", "206M"),
		},
		WorkerResources: corev1.ResourceRequirements{
			Requests: resourceList("301m", "302Mi", "303M"),
			Limits:   resourceList("304m", "305Mi", "306M"),
		},

		MetricsExporterImage:      "exporter:v1",
		MetricsExporterPort:       9000,
		MetricsExporterPullPolicy: "Always",
		MetricsExporterResources: corev1.ResourceRequirements{
			Requests: resourceList("401m", "402Mi", "403M"),
			Limits:   resourceList("404m", "405Mi", "406M"),
		},

		KafkaBootstrapServers: "kafka:9092",
		KafkaSecurityEnabled:  true,
		KafkaSecurityProtocol: "SASL_SSL",
		KafkaUsername:         "kafka-user",
		KafkaPassword:         "kafka-password",
		KafkaSaslMechanism:    "PLAIN",
		KafkaSaslJaasConfig:   "kafka-jaas",

		KafkaCredentialsSecret: "kafka-secret",
		KafkaUsernameKey:       "kafka-user-key",
		KafkaPasswordKey:       "kafka-password-key",

		EnableAffinityCRInjection:    false,
		EnableTolerationsCRInjection: false,
		DefaultRuntimeClassName:      "gvisor",
	}, cfg)
}

// What is not set for a role comes from the POD_* variables, one by one. Here each of
// the six values is set for one role and missing for the other.
func TestLoadConfig_RolesFallBackToPodResources(t *testing.T) {
	for name, value := range allVariables {
		t.Setenv(name, value)
	}
	for _, name := range []string{
		"MASTER_POD_MEM_REQUEST", "MASTER_POD_CPU_LIMIT", "MASTER_POD_EPHEMERAL_LIMIT",
		"WORKER_POD_CPU_REQUEST", "WORKER_POD_EPHEMERAL_REQUEST", "WORKER_POD_MEM_LIMIT",
	} {
		t.Setenv(name, "")
	}

	cfg, err := LoadConfig()

	require.NoError(t, err)
	assert.Equal(t, corev1.ResourceRequirements{
		Requests: resourceList("201m", "102Mi", "203M"),
		Limits:   resourceList("104m", "205Mi", "106M"),
	}, cfg.MasterResources)
	assert.Equal(t, corev1.ResourceRequirements{
		Requests: resourceList("101m", "302Mi", "103M"),
		Limits:   resourceList("304m", "105Mi", "306M"),
	}, cfg.WorkerResources)
}

// The POD_* values are also the fallback for the roles, but are reported once.
func TestLoadConfig_InvalidQuantities(t *testing.T) {
	want := "invalid operator configuration: resource validation failed:"
	for _, name := range []string{
		"POD_CPU_REQUEST", "POD_MEM_REQUEST", "POD_EPHEMERAL_REQUEST",
		"POD_CPU_LIMIT", "POD_MEM_LIMIT", "POD_EPHEMERAL_LIMIT",
		"MASTER_POD_CPU_REQUEST", "MASTER_POD_MEM_REQUEST", "MASTER_POD_EPHEMERAL_REQUEST",
		"MASTER_POD_CPU_LIMIT", "MASTER_POD_MEM_LIMIT", "MASTER_POD_EPHEMERAL_LIMIT",
		"WORKER_POD_CPU_REQUEST", "WORKER_POD_MEM_REQUEST", "WORKER_POD_EPHEMERAL_REQUEST",
		"WORKER_POD_CPU_LIMIT", "WORKER_POD_MEM_LIMIT", "WORKER_POD_EPHEMERAL_LIMIT",
		"METRICS_EXPORTER_CPU_REQUEST", "METRICS_EXPORTER_MEM_REQUEST", "METRICS_EXPORTER_EPHEMERAL_REQUEST",
		"METRICS_EXPORTER_CPU_LIMIT", "METRICS_EXPORTER_MEM_LIMIT", "METRICS_EXPORTER_EPHEMERAL_LIMIT",
	} {
		t.Setenv(name, "lots")
		want += "\ninvalid value for " + name + `: "lots" is not a valid Kubernetes quantity`
	}

	cfg, err := LoadConfig()

	assert.Nil(t, cfg)
	assert.EqualError(t, err, want)
}

// controller-runtime would silently take 0 or less as 1.
func TestLoadConfig_MaxConcurrentReconciles(t *testing.T) {
	for _, value := range []string{"0", "-1"} {
		t.Setenv("MAX_CONCURRENT_RECONCILES", value)
		cfg, err := LoadConfig()
		assert.Nil(t, cfg)
		assert.EqualError(t, err,
			"invalid operator configuration: invalid value for MAX_CONCURRENT_RECONCILES: "+value+" is less than 1")
	}
}

// The API server would refuse every Job with an invalid name, so the operator does not
// start with one.
func TestLoadConfig_RuntimeClassName(t *testing.T) {
	for _, name := range []string{"gvisor", "kata-containers", "sandbox.example.com"} {
		t.Setenv("DEFAULT_RUNTIME_CLASS_NAME", name)
		cfg, err := LoadConfig()
		require.NoError(t, err, name)
		assert.Equal(t, name, cfg.DefaultRuntimeClassName)
	}
	for _, name := range []string{"gVisor", "gvisor_sandbox", "-gvisor", "gvisor ", strings.Repeat("a", 254)} {
		t.Setenv("DEFAULT_RUNTIME_CLASS_NAME", name)
		cfg, err := LoadConfig()
		assert.Nil(t, cfg)
		assert.ErrorContains(t, err, `invalid operator configuration: invalid value for DEFAULT_RUNTIME_CLASS_NAME: "`+name+`" is not a valid RuntimeClass name: `)
	}
}

// TestLoadConfig_DefaultsMatchOLM keeps the defaults for kustomize installs,
// which set no env, equal to the env of the OLM bundle. CI compares that env
// with the Helm chart's defaults, so the three stay in step.
func TestLoadConfig_DefaultsMatchOLM(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config", "olm", "manager_olm_patch.yaml"))
	require.NoError(t, err)

	deployment := &appsv1.Deployment{}
	require.NoError(t, yaml.UnmarshalStrict(data, deployment))
	require.Len(t, deployment.Spec.Template.Spec.Containers, 1)
	env := deployment.Spec.Template.Spec.Containers[0].Env
	require.NotEmpty(t, env)

	for _, e := range env {
		t.Setenv(e.Name, "") // empty counts as not set
	}
	defaults, err := LoadConfig()
	require.NoError(t, err)

	for _, e := range env {
		t.Setenv(e.Name, e.Value)
	}
	olm, err := LoadConfig()
	require.NoError(t, err)

	// The bundle spells out the registry
	olm.MetricsExporterImage = strings.TrimPrefix(olm.MetricsExporterImage, "docker.io/")
	assert.Equal(t, olm, defaults)
}

func TestGetEnvInt32_ZeroAndNegative(t *testing.T) {
	for value, want := range map[string]int32{"0": 0, "-5": -5} {
		t.Setenv("TEST_VAR", value)
		assert.Equal(t, want, getEnvInt32("TEST_VAR", 42))
		assert.Equal(t, &want, getEnvInt32Ptr("TEST_VAR"))
	}
}

// An invalid number or boolean does not stop the operator. It uses the default and
// logs a warning.
func TestGetEnv_InvalidValues(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	t.Setenv("TEST_VAR", "many")
	assert.True(t, getEnvBool("TEST_VAR", true))
	assert.False(t, getEnvBool("TEST_VAR", false))
	assert.Contains(t, logged.String(), `WARNING: env var TEST_VAR has unparseable boolean value "many", using default true`)
	assert.Contains(t, logged.String(), `WARNING: env var TEST_VAR has unparseable boolean value "many", using default false`)

	for _, value := range []string{"many", "99999999999"} { // the second one does not fit into 32 bits
		t.Setenv("TEST_VAR", value)
		logged.Reset()
		assert.Equal(t, int32(42), getEnvInt32("TEST_VAR", 42))
		assert.Contains(t, logged.String(), `WARNING: env var TEST_VAR has unparseable int32 value "`+value+`", using default 42`)
		assert.Nil(t, getEnvInt32Ptr("TEST_VAR"))
		assert.Contains(t, logged.String(), `WARNING: env var TEST_VAR has unparseable int32 value "`+value+`", ignoring`)
	}
}
