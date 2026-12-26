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

package resources

import (
	"strings"
	"testing"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

func TestBuildEnvFrom_NilEnvConfig(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: nil,
		},
	}

	result := buildEnvFrom(lt)
	assert.Nil(t, result)
}

func TestBuildEnvFrom_EmptyEnvConfig(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{},
		},
	}

	result := buildEnvFrom(lt)
	assert.Nil(t, result)
}

func TestBuildEnvFrom_ConfigMapRefs(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				ConfigMapRefs: []locustv2.ConfigMapEnvSource{
					{Name: "app-config"},
				},
			},
		},
	}

	result := buildEnvFrom(lt)

	assert.Len(t, result, 1)
	assert.NotNil(t, result[0].ConfigMapRef)
	assert.Nil(t, result[0].SecretRef)
	assert.Equal(t, "app-config", result[0].ConfigMapRef.Name)
	assert.Empty(t, result[0].Prefix)
}

func TestBuildEnvFrom_ConfigMapRefs_WithPrefix(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				ConfigMapRefs: []locustv2.ConfigMapEnvSource{
					{Name: "app-config", Prefix: "APP_"},
				},
			},
		},
	}

	result := buildEnvFrom(lt)

	assert.Len(t, result, 1)
	assert.Equal(t, "APP_", result[0].Prefix)
	assert.Equal(t, "app-config", result[0].ConfigMapRef.Name)
}

func TestBuildEnvFrom_SecretRefs(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretRefs: []locustv2.SecretEnvSource{
					{Name: "api-credentials"},
				},
			},
		},
	}

	result := buildEnvFrom(lt)

	assert.Len(t, result, 1)
	assert.Nil(t, result[0].ConfigMapRef)
	assert.NotNil(t, result[0].SecretRef)
	assert.Equal(t, "api-credentials", result[0].SecretRef.Name)
	assert.Empty(t, result[0].Prefix)
}

func TestBuildEnvFrom_SecretRefs_WithPrefix(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretRefs: []locustv2.SecretEnvSource{
					{Name: "api-credentials", Prefix: "SECRET_"},
				},
			},
		},
	}

	result := buildEnvFrom(lt)

	assert.Len(t, result, 1)
	assert.Equal(t, "SECRET_", result[0].Prefix)
	assert.Equal(t, "api-credentials", result[0].SecretRef.Name)
}

func TestBuildEnvFrom_Multiple(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				ConfigMapRefs: []locustv2.ConfigMapEnvSource{
					{Name: "config1", Prefix: "CFG1_"},
					{Name: "config2", Prefix: "CFG2_"},
				},
				SecretRefs: []locustv2.SecretEnvSource{
					{Name: "secret1"},
					{Name: "secret2", Prefix: "SEC_"},
				},
			},
		},
	}

	result := buildEnvFrom(lt)

	assert.Len(t, result, 4)

	// ConfigMaps come first
	assert.Equal(t, "config1", result[0].ConfigMapRef.Name)
	assert.Equal(t, "CFG1_", result[0].Prefix)
	assert.Equal(t, "config2", result[1].ConfigMapRef.Name)
	assert.Equal(t, "CFG2_", result[1].Prefix)

	// Secrets come after
	assert.Equal(t, "secret1", result[2].SecretRef.Name)
	assert.Empty(t, result[2].Prefix)
	assert.Equal(t, "secret2", result[3].SecretRef.Name)
	assert.Equal(t, "SEC_", result[3].Prefix)
}

// kafkaEnvVars is the number of variables that every Locust container has. The ones
// of the user come after them.
const kafkaEnvVars = 7

func TestBuildEnvVars_EmptyVariables(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{},
			},
		},
	}

	result := buildEnvVars(lt, &config.OperatorConfig{})
	assert.Len(t, result, kafkaEnvVars)
}

func TestBuildEnvVars_DirectValues(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{Name: "TARGET_HOST", Value: "https://example.com"},
					{Name: "LOG_LEVEL", Value: "DEBUG"},
				},
			},
		},
	}

	result := buildEnvVars(lt, &config.OperatorConfig{})[kafkaEnvVars:]

	assert.Len(t, result, 2)
	assert.Equal(t, "TARGET_HOST", result[0].Name)
	assert.Equal(t, "https://example.com", result[0].Value)
	assert.Equal(t, "LOG_LEVEL", result[1].Name)
	assert.Equal(t, "DEBUG", result[1].Value)
}

func TestBuildEnvVars_ValueFrom(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{
						Name: "API_KEY",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{
									Name: "api-secret",
								},
								Key: "key",
							},
						},
					},
				},
			},
		},
	}

	result := buildEnvVars(lt, &config.OperatorConfig{})[kafkaEnvVars:]

	assert.Len(t, result, 1)
	assert.Equal(t, "API_KEY", result[0].Name)
	assert.NotNil(t, result[0].ValueFrom)
	assert.NotNil(t, result[0].ValueFrom.SecretKeyRef)
	assert.Equal(t, "api-secret", result[0].ValueFrom.SecretKeyRef.Name)
	assert.Equal(t, "key", result[0].ValueFrom.SecretKeyRef.Key)
}

func TestBuildEnvVars_CopiesVariables(t *testing.T) {
	original := []corev1.EnvVar{
		{Name: "KEY", Value: "value"},
	}
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: original,
			},
		},
	}

	result := buildEnvVars(lt, &config.OperatorConfig{})

	// Modify the result
	require.Equal(t, "KEY", result[kafkaEnvVars].Name)
	result[kafkaEnvVars].Value = "modified"

	// Original should be unchanged
	assert.Equal(t, "value", original[0].Value)
}

func TestBuildEnvVars_OnlyKafka(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: nil,
		},
	}
	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
		KafkaSecurityEnabled:  false,
	}

	result := buildEnvVars(lt, cfg)

	// Should have 7 Kafka env vars
	assert.Len(t, result, 7)
	assert.Equal(t, EnvKafkaBootstrapServers, result[0].Name)
	assert.Equal(t, "kafka:9092", result[0].Value)
}

func TestBuildEnvVars_Combined(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{Name: "USER_VAR", Value: "user-value"},
				},
			},
		},
	}
	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
	}

	result := buildEnvVars(lt, cfg)

	// 7 Kafka vars + 1 user var
	assert.Len(t, result, 8)

	// Kafka vars come first
	assert.Equal(t, EnvKafkaBootstrapServers, result[0].Name)

	// User var comes last
	assert.Equal(t, "USER_VAR", result[7].Name)
	assert.Equal(t, "user-value", result[7].Value)
}

func TestBuildEnvVars_KafkaCredentials(t *testing.T) {
	secretRef := func(name, key string) corev1.EnvVar {
		return corev1.EnvVar{Name: name, ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: "kafka-credentials"},
				Key:                  key,
			},
		}}
	}
	withSecret := config.OperatorConfig{ //nolint:gosec // G101 - names of a Secret and its keys, not credentials
		KafkaCredentialsSecret: "kafka-credentials",
		KafkaUsernameKey:       "user-key",
		KafkaPasswordKey:       "pass-key",
	}
	ownUsername := corev1.EnvVar{Name: EnvKafkaUsername, Value: "own-user"}
	ownPassword := corev1.EnvVar{Name: EnvKafkaPassword, Value: "own-password"}

	tests := []struct {
		name      string
		cfg       config.OperatorConfig
		variables []corev1.EnvVar
		otelVars  map[string]string
		expected  []corev1.EnvVar // the username and password variables, in order
	}{
		{
			name: "plain values without a Secret",
			cfg:  config.OperatorConfig{KafkaUsername: "user", KafkaPassword: "password"},
			expected: []corev1.EnvVar{
				{Name: EnvKafkaUsername, Value: "user"},
				{Name: EnvKafkaPassword, Value: "password"},
			},
		},
		{
			name:      "plain values stay when the test overrides them",
			cfg:       config.OperatorConfig{KafkaUsername: "user", KafkaPassword: "password"},
			variables: []corev1.EnvVar{ownPassword},
			expected: []corev1.EnvVar{
				{Name: EnvKafkaUsername, Value: "user"},
				{Name: EnvKafkaPassword, Value: "password"},
				ownPassword,
			},
		},
		{
			name:     "references with a Secret",
			cfg:      withSecret,
			expected: []corev1.EnvVar{secretRef(EnvKafkaUsername, "user-key"), secretRef(EnvKafkaPassword, "pass-key")},
		},
		{
			name:      "the test sets the password",
			cfg:       withSecret,
			variables: []corev1.EnvVar{ownPassword},
			expected:  []corev1.EnvVar{secretRef(EnvKafkaUsername, "user-key"), ownPassword},
		},
		{
			name:      "the test sets both",
			cfg:       withSecret,
			variables: []corev1.EnvVar{ownUsername, ownPassword},
			expected:  []corev1.EnvVar{ownUsername, ownPassword},
		},
		{
			name:     "the test sets the username in the OpenTelemetry variables",
			cfg:      withSecret,
			otelVars: map[string]string{EnvKafkaUsername: "own-user"},
			expected: []corev1.EnvVar{secretRef(EnvKafkaPassword, "pass-key"), ownUsername},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := &locustv2.LocustTest{
				Spec: locustv2.LocustTestSpec{
					Env: &locustv2.EnvConfig{Variables: tt.variables},
					Observability: &locustv2.ObservabilityConfig{
						OpenTelemetry: &locustv2.OpenTelemetryConfig{Enabled: true, ExtraEnvVars: tt.otelVars},
					},
				},
			}

			var credentials []corev1.EnvVar
			others := map[string]bool{}
			for _, env := range buildEnvVars(lt, &tt.cfg) {
				if env.Name == EnvKafkaUsername || env.Name == EnvKafkaPassword {
					credentials = append(credentials, env)
					continue
				}
				others[env.Name] = env.ValueFrom == nil
			}
			assert.Equal(t, tt.expected, credentials)

			for _, name := range []string{
				EnvKafkaBootstrapServers, EnvKafkaSecurityEnabled, EnvKafkaSecurityProtocol,
				EnvKafkaSaslMechanism, EnvKafkaSaslJaasConfig,
			} {
				assert.True(t, others[name], "%s should be a plain value", name)
			}
		})
	}
}

func TestBuildSecretVolumes_Nil(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: nil,
		},
	}

	result := buildSecretVolumes(lt)
	assert.Nil(t, result)
}

func TestBuildSecretVolumes_Empty(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{},
			},
		},
	}

	result := buildSecretVolumes(lt)
	assert.Nil(t, result)
}

func TestBuildSecretVolumes_Single(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{
					{Name: "tls-certs", MountPath: "/etc/certs"},
				},
			},
		},
	}

	result := buildSecretVolumes(lt)

	assert.Len(t, result, 1)
	assert.Equal(t, "secret-tls-certs", result[0].Name)
	assert.NotNil(t, result[0].Secret)
	assert.Equal(t, "tls-certs", result[0].Secret.SecretName)
}

func TestBuildSecretVolumes_Multiple(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{
					{Name: "tls-certs", MountPath: "/etc/certs"},
					{Name: "ssh-keys", MountPath: "/root/.ssh"},
				},
			},
		},
	}

	result := buildSecretVolumes(lt)

	assert.Len(t, result, 2)
	assert.Equal(t, "secret-tls-certs", result[0].Name)
	assert.Equal(t, "tls-certs", result[0].Secret.SecretName)
	assert.Equal(t, "secret-ssh-keys", result[1].Name)
	assert.Equal(t, "ssh-keys", result[1].Secret.SecretName)
}

func TestBuildSecretVolumeMounts_Nil(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: nil,
		},
	}

	result := buildSecretVolumeMounts(lt)
	assert.Nil(t, result)
}

func TestBuildSecretVolumeMounts_Empty(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{},
			},
		},
	}

	result := buildSecretVolumeMounts(lt)
	assert.Nil(t, result)
}

func TestBuildSecretVolumeMounts_Single(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{
					{Name: "tls-certs", MountPath: "/etc/certs", ReadOnly: true},
				},
			},
		},
	}

	result := buildSecretVolumeMounts(lt)

	assert.Len(t, result, 1)
	assert.Equal(t, "secret-tls-certs", result[0].Name)
	assert.Equal(t, "/etc/certs", result[0].MountPath)
	assert.True(t, result[0].ReadOnly)
}

func TestBuildSecretVolumeMounts_ReadOnly(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{
					{Name: "secret1", MountPath: "/path1", ReadOnly: true},
					{Name: "secret2", MountPath: "/path2", ReadOnly: false},
				},
			},
		},
	}

	result := buildSecretVolumeMounts(lt)

	assert.Len(t, result, 2)
	assert.True(t, result[0].ReadOnly)
	assert.False(t, result[1].ReadOnly)
}

func TestSecretVolumeName(t *testing.T) {
	longest := strings.Repeat("a", 56) // "secret-" + 56 = 63 characters

	tests := []struct {
		name       string
		secretName string
		expected   string
	}{
		{"valid name", "tls-certs", "secret-tls-certs"},
		{"another valid name", "api-keys", "secret-api-keys"},
		{"longest valid name", longest, "secret-" + longest},
		{"dotted name", "my.secret", "secret-my-secret-ba2d73fb69"},
		{"one character too long", longest + "a", "secret-" + strings.Repeat("a", 45) + "-f13b2d7246"},
		{"truncated at a separator", strings.Repeat("a", 44) + "." + strings.Repeat("b", 20), "secret-" + strings.Repeat("a", 44) + "-c2f847a775"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := secretVolumeName(tt.secretName)
			assert.Equal(t, tt.expected, result)
			assert.Empty(t, validation.IsDNS1123Label(result))
		})
	}
}

func TestSecretVolumeName_NoCollisions(t *testing.T) {
	long := strings.Repeat("a", 60)
	names := []string{"a.b", "a-b", "a.b.c", "a-b.c", "a.b-c", long + "x", long + "y"}

	seen := map[string]string{}
	for _, name := range names {
		volume := secretVolumeName(name)
		assert.NotContains(t, seen, volume, "Secrets %q and %q share a volume name", seen[volume], name)
		seen[volume] = name
	}
}

func TestBuildSecretVolumes_SameSecretAtTwoPaths(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{
					{Name: "tls-certs", MountPath: "/etc/locust/certs"},
					{Name: "ssh-keys", MountPath: "/etc/locust/ssh"},
					{Name: "tls-certs", MountPath: "/etc/ssl/custom", ReadOnly: true},
				},
			},
		},
	}

	volumes := buildSecretVolumes(lt)
	assert.Len(t, volumes, 2)
	assert.Equal(t, "secret-tls-certs", volumes[0].Name)
	assert.Equal(t, "secret-ssh-keys", volumes[1].Name)

	mounts := buildSecretVolumeMounts(lt)
	assert.Equal(t, []corev1.VolumeMount{
		{Name: "secret-tls-certs", MountPath: "/etc/locust/certs"},
		{Name: "secret-ssh-keys", MountPath: "/etc/locust/ssh"},
		{Name: "secret-tls-certs", MountPath: "/etc/ssl/custom", ReadOnly: true},
	}, mounts)
}

func TestBuildEnvFrom_IntegrationWithFullSpec(t *testing.T) {
	lt := &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-load",
			Namespace: "default",
		},
		Spec: locustv2.LocustTestSpec{
			Image: "locustio/locust:2.20.0",
			Master: locustv2.MasterSpec{
				Command: "locust -f /lotest/src/locustfile.py",
			},
			Worker: locustv2.WorkerSpec{
				Command:  "locust -f /lotest/src/locustfile.py",
				Replicas: 5,
			},
			Env: &locustv2.EnvConfig{
				ConfigMapRefs: []locustv2.ConfigMapEnvSource{
					{Name: "app-config", Prefix: "APP_"},
				},
				SecretRefs: []locustv2.SecretEnvSource{
					{Name: "api-credentials"},
				},
				Variables: []corev1.EnvVar{
					{Name: "TARGET_HOST", Value: "https://api.example.com"},
				},
				SecretMounts: []locustv2.SecretMount{
					{Name: "tls-certs", MountPath: "/etc/locust/certs", ReadOnly: true},
				},
			},
		},
	}

	// Test all builders work together
	envFrom := buildEnvFrom(lt)
	assert.Len(t, envFrom, 2)

	envVars := buildEnvVars(lt, &config.OperatorConfig{})
	assert.Len(t, envVars, kafkaEnvVars+1)

	volumes := buildSecretVolumes(lt)
	assert.Len(t, volumes, 1)

	mounts := buildSecretVolumeMounts(lt)
	assert.Len(t, mounts, 1)
}

// ===== OTel Integration Tests =====

func TestBuildEnvVars_WithOTel_Enabled(t *testing.T) {
	lt := &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-lt",
			Namespace: "default",
		},
		Spec: locustv2.LocustTestSpec{
			Image: "locustio/locust:2.32.0",
			Master: locustv2.MasterSpec{
				Command: "locust -f /lotest/src/locustfile.py",
			},
			Worker: locustv2.WorkerSpec{
				Command:  "locust -f /lotest/src/locustfile.py",
				Replicas: 3,
			},
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{Name: "USER_VAR", Value: "user-value"},
				},
			},
			Observability: &locustv2.ObservabilityConfig{
				OpenTelemetry: &locustv2.OpenTelemetryConfig{
					Enabled:  true,
					Endpoint: "otel-collector.monitoring:4317",
					Protocol: "grpc",
					Insecure: true,
					ExtraEnvVars: map[string]string{
						"OTEL_RESOURCE_ATTRIBUTES": "service.name=locust-test",
					},
				},
			},
		},
	}

	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
		KafkaSecurityEnabled:  false,
	}

	result := buildEnvVars(lt, cfg)

	// Should have: 7 Kafka + 5 OTel (traces, metrics, endpoint, protocol, insecure) + 1 extra OTel + 1 user = 14
	assert.Len(t, result, 14)

	// Convert to map for easier assertions
	envMap := make(map[string]string)
	for _, ev := range result {
		envMap[ev.Name] = ev.Value
	}

	// Verify Kafka env vars present
	assert.Equal(t, "kafka:9092", envMap[EnvKafkaBootstrapServers])

	// Verify OTel env vars present and correct
	assert.Equal(t, "otlp", envMap["OTEL_TRACES_EXPORTER"])
	assert.Equal(t, "otlp", envMap["OTEL_METRICS_EXPORTER"])
	assert.Equal(t, "otel-collector.monitoring:4317", envMap["OTEL_EXPORTER_OTLP_ENDPOINT"])
	assert.Equal(t, "grpc", envMap["OTEL_EXPORTER_OTLP_PROTOCOL"])
	assert.Equal(t, "true", envMap["OTEL_EXPORTER_OTLP_INSECURE"])
	assert.Equal(t, "service.name=locust-test", envMap["OTEL_RESOURCE_ATTRIBUTES"])

	// Verify user env vars present
	assert.Equal(t, "user-value", envMap["USER_VAR"])
}

func TestBuildEnvVars_WithOTel_Disabled(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{Name: "USER_VAR", Value: "user-value"},
				},
			},
			Observability: &locustv2.ObservabilityConfig{
				OpenTelemetry: &locustv2.OpenTelemetryConfig{
					Enabled: false,
				},
			},
		},
	}

	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
	}

	result := buildEnvVars(lt, cfg)

	// Should have: 7 Kafka + 1 user = 8 (no OTel vars)
	assert.Len(t, result, 8)

	// Convert to map for easier assertions
	envMap := make(map[string]string)
	for _, ev := range result {
		envMap[ev.Name] = ev.Value
	}

	// Verify no OTel env vars present
	_, hasOTelTraces := envMap["OTEL_TRACES_EXPORTER"]
	_, hasOTelMetrics := envMap["OTEL_METRICS_EXPORTER"]
	_, hasOTelEndpoint := envMap["OTEL_EXPORTER_OTLP_ENDPOINT"]

	assert.False(t, hasOTelTraces, "OTEL_TRACES_EXPORTER should not be present when OTel disabled")
	assert.False(t, hasOTelMetrics, "OTEL_METRICS_EXPORTER should not be present when OTel disabled")
	assert.False(t, hasOTelEndpoint, "OTEL_EXPORTER_OTLP_ENDPOINT should not be present when OTel disabled")

	// Verify Kafka and user vars still present
	assert.Equal(t, "kafka:9092", envMap[EnvKafkaBootstrapServers])
	assert.Equal(t, "user-value", envMap["USER_VAR"])
}

func TestBuildEnvVars_WithOTel_NoObservabilityConfig(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{Name: "USER_VAR", Value: "user-value"},
				},
			},
			// No Observability config at all
		},
	}

	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
	}

	result := buildEnvVars(lt, cfg)

	// Should have: 7 Kafka + 1 user = 8 (no OTel vars)
	assert.Len(t, result, 8)

	// Convert to map for easier assertions
	envMap := make(map[string]string)
	for _, ev := range result {
		envMap[ev.Name] = ev.Value
	}

	// Verify no OTel env vars present
	_, hasOTelTraces := envMap["OTEL_TRACES_EXPORTER"]
	assert.False(t, hasOTelTraces, "OTEL_TRACES_EXPORTER should not be present when no Observability config")
}

func TestBuildEnvVars_OTel_HTTPProtocol(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Observability: &locustv2.ObservabilityConfig{
				OpenTelemetry: &locustv2.OpenTelemetryConfig{
					Enabled:  true,
					Endpoint: "http://jaeger:4318/v1/traces",
					Protocol: "http/protobuf",
				},
			},
		},
	}

	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
	}

	result := buildEnvVars(lt, cfg)

	// Find the protocol env var
	envMap := make(map[string]string)
	for _, ev := range result {
		envMap[ev.Name] = ev.Value
	}

	// Verify HTTP protocol is set correctly
	assert.Equal(t, "http/protobuf", envMap["OTEL_EXPORTER_OTLP_PROTOCOL"])
	assert.Equal(t, "http://jaeger:4318/v1/traces", envMap["OTEL_EXPORTER_OTLP_ENDPOINT"])
}

func TestBuildEnvVars_OTel_EnvVarOrder(t *testing.T) {
	lt := &locustv2.LocustTest{
		Spec: locustv2.LocustTestSpec{
			Env: &locustv2.EnvConfig{
				Variables: []corev1.EnvVar{
					{Name: "USER_VAR", Value: "user-value"},
				},
			},
			Observability: &locustv2.ObservabilityConfig{
				OpenTelemetry: &locustv2.OpenTelemetryConfig{
					Enabled:  true,
					Endpoint: "otel-collector:4317",
				},
			},
		},
	}

	cfg := &config.OperatorConfig{
		KafkaBootstrapServers: "kafka:9092",
	}

	result := buildEnvVars(lt, cfg)

	// Verify order: Kafka vars first, then OTel vars, then user vars last
	// First 7 should be Kafka
	assert.Equal(t, EnvKafkaBootstrapServers, result[0].Name)

	// OTel vars come after Kafka (at indices 7-10: traces, metrics, endpoint, protocol)
	otelVarNames := []string{}
	for i := 7; i <= 10; i++ {
		otelVarNames = append(otelVarNames, result[i].Name)
	}
	assert.Contains(t, otelVarNames, "OTEL_TRACES_EXPORTER")
	assert.Contains(t, otelVarNames, "OTEL_METRICS_EXPORTER")
	assert.Contains(t, otelVarNames, "OTEL_EXPORTER_OTLP_ENDPOINT")
	assert.Contains(t, otelVarNames, "OTEL_EXPORTER_OTLP_PROTOCOL")

	// User var should be last
	assert.Equal(t, "USER_VAR", result[len(result)-1].Name)
}
