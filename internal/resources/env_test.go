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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func TestBuildEnvFrom_OnlyConfigMapsOrSecrets(t *testing.T) {
	lt := newTestLocustTest()

	lt.Spec.Env = &locustv2.EnvConfig{ConfigMapRefs: []locustv2.ConfigMapEnvSource{{Name: "settings"}}}
	assert.Equal(t, []corev1.EnvFromSource{
		{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "settings"}}},
	}, buildEnvFrom(lt))

	lt.Spec.Env = &locustv2.EnvConfig{SecretRefs: []locustv2.SecretEnvSource{{Name: "login"}}}
	assert.Equal(t, []corev1.EnvFromSource{
		{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "login"}}},
	}, buildEnvFrom(lt))
}

func TestBuildEnvVars_CopiesVariables(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{Variables: []corev1.EnvVar{{Name: "STAGE", Value: "test"}}}

	envVars := buildEnvVars(lt, newTestConfig())
	last := &envVars[len(envVars)-1]
	require.Equal(t, corev1.EnvVar{Name: "STAGE", Value: "test"}, *last)
	last.Value = "changed"

	assert.Equal(t, "test", lt.Spec.Env.Variables[0].Value)
}

func TestBuildEnvVars_PythonPath(t *testing.T) {
	own := &locustv2.EnvConfig{Variables: []corev1.EnvVar{{Name: "PYTHONPATH", Value: "/mine"}}}
	for _, tt := range []struct {
		name  string
		files *locustv2.TestFilesConfig
		env   *locustv2.EnvConfig
		want  []string
	}{
		{"no test files", nil, nil, nil},
		{"no library", &locustv2.TestFilesConfig{ConfigMapRef: "tests", LibMountPath: "/lib"}, nil, nil},
		{"library", &locustv2.TestFilesConfig{LibConfigMapRef: "lib"}, nil, []string{"/opt/locust/lib"}},
		{"library with its own path", &locustv2.TestFilesConfig{LibConfigMapRef: "lib", LibMountPath: "/lib"}, nil, []string{"/lib"}},
		{"the value of the test wins", &locustv2.TestFilesConfig{LibConfigMapRef: "lib"}, own, []string{"/mine"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lt := newTestLocustTest()
			lt.Spec.TestFiles, lt.Spec.Env = tt.files, tt.env

			var got []string
			for _, envVar := range buildEnvVars(lt, newTestConfig()) {
				if envVar.Name == "PYTHONPATH" {
					got = append(got, envVar.Value)
				}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

// The kubelet resolves every reference. So the operator leaves out its own one for a
// variable that the test sets, or the test would need a Secret that it doesn't use.
func TestBuildEnvVars_KafkaCredentialsSecret(t *testing.T) {
	cfg := newTestConfig()
	cfg.KafkaCredentialsSecret, cfg.KafkaUsernameKey, cfg.KafkaPasswordKey = "kafka", "user-key", "pass-key"
	ref := func(name, key string) corev1.EnvVar {
		return corev1.EnvVar{Name: name, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: "kafka"}, Key: key,
		}}}
	}
	username, password := ref(envKafkaUsername, "user-key"), ref(envKafkaPassword, "pass-key")
	ownUsername := corev1.EnvVar{Name: envKafkaUsername, Value: "own-user"}
	ownPassword := corev1.EnvVar{Name: envKafkaPassword, Value: "own-password"}

	for _, tt := range []struct {
		name      string
		variables []corev1.EnvVar
		otelVars  map[string]string
		want      []corev1.EnvVar
	}{
		{name: "nothing set", want: []corev1.EnvVar{username, password}},
		{name: "password set", variables: []corev1.EnvVar{ownPassword}, want: []corev1.EnvVar{username, ownPassword}},
		{name: "both set", variables: []corev1.EnvVar{ownUsername, ownPassword}, want: []corev1.EnvVar{ownUsername, ownPassword}},
		{name: "username set for OpenTelemetry", otelVars: map[string]string{envKafkaUsername: "own-user"},
			want: []corev1.EnvVar{password, ownUsername}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lt := newTestLocustTest()
			lt.Spec.Env = &locustv2.EnvConfig{Variables: tt.variables}
			lt.Spec.Observability = &locustv2.ObservabilityConfig{
				OpenTelemetry: &locustv2.OpenTelemetryConfig{Enabled: true, ExtraEnvVars: tt.otelVars}}

			var got, others []corev1.EnvVar
			for _, envVar := range buildEnvVars(lt, cfg) {
				switch {
				case envVar.Name == envKafkaUsername || envVar.Name == envKafkaPassword:
					got = append(got, envVar)
				case strings.HasPrefix(envVar.Name, "KAFKA_"):
					others = append(others, envVar)
				}
			}
			assert.Equal(t, tt.want, got)
			assert.Equal(t, []corev1.EnvVar{
				{Name: envKafkaBootstrapServers, Value: "localhost:9092"},
				{Name: envKafkaSecurityEnabled, Value: "false"},
				{Name: envKafkaSecurityProtocol, Value: "SASL_PLAINTEXT"},
				{Name: envKafkaSaslMechanism, Value: "SCRAM-SHA-512"},
				{Name: envKafkaSaslJaasConfig},
			}, others)
		})
	}
}

// Without a Secret, the variables are the same as in earlier versions: the value of the
// test comes later and wins.
func TestBuildEnvVars_KafkaOverrideWithoutSecret(t *testing.T) {
	cfg := newTestConfig()
	cfg.KafkaUsername, cfg.KafkaPassword = "user", "password"
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{Variables: []corev1.EnvVar{{Name: envKafkaPassword, Value: "own-password"}}}

	envVars := buildEnvVars(lt, cfg)

	assert.Equal(t, []corev1.EnvVar{
		{Name: envKafkaUsername, Value: "user"},
		{Name: envKafkaPassword, Value: "password"},
		{Name: envKafkaPassword, Value: "own-password"},
	}, envVars[len(envVars)-3:])
}

func TestBuildOTelEnvVars_HTTP(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{OpenTelemetry: &locustv2.OpenTelemetryConfig{
		Enabled: true, Endpoint: "collector:4318", Protocol: "http/protobuf",
	}}

	assert.Equal(t, []corev1.EnvVar{
		{Name: "OTEL_TRACES_EXPORTER", Value: "otlp"},
		{Name: "OTEL_METRICS_EXPORTER", Value: "otlp"},
		{Name: "OTEL_EXPORTER_OTLP_ENDPOINT", Value: "collector:4318"},
		{Name: "OTEL_EXPORTER_OTLP_PROTOCOL", Value: "http/protobuf"},
		{Name: "OTEL_RESOURCE_ATTRIBUTES", Value: "service.namespace=default"},
		{Name: "OTEL_SERVICE_NAME", Value: "my-test"},
	}, buildOTelEnvVars(lt))
}

// The kubelet takes the last of two variables with the same name, and the OpenTelemetry
// SDK the last of two attributes with the same key.
func TestBuildEnvVars_OTelNames(t *testing.T) {
	const name, attributes = "OTEL_SERVICE_NAME", "OTEL_RESOURCE_ATTRIBUTES"
	for _, tt := range []struct {
		name      string
		otelVars  map[string]string
		variables []corev1.EnvVar
		want      map[string][]string
	}{
		{name: "name set", otelVars: map[string]string{name: "shop"},
			want: map[string][]string{name: {"shop"}, attributes: {"service.namespace=default"}}},
		{name: "attributes set", otelVars: map[string]string{attributes: "team=a,service.namespace=mine"},
			want: map[string][]string{name: {"my-test"}, attributes: {"service.namespace=default,team=a,service.namespace=mine"}}},
		{name: "both set in env.variables", variables: []corev1.EnvVar{{Name: name, Value: "shop"}, {Name: attributes, Value: "team=a"}},
			want: map[string][]string{name: {"my-test", "shop"}, attributes: {"service.namespace=default", "team=a"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lt := newTestLocustTest()
			lt.Spec.Env = &locustv2.EnvConfig{Variables: tt.variables}
			lt.Spec.Observability = &locustv2.ObservabilityConfig{
				OpenTelemetry: &locustv2.OpenTelemetryConfig{Enabled: true, ExtraEnvVars: tt.otelVars}}

			got := map[string][]string{}
			for _, envVar := range buildEnvVars(lt, newTestConfig()) {
				if envVar.Name == name || envVar.Name == attributes {
					got[envVar.Name] = append(got[envVar.Name], envVar.Value)
				}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSecretVolumeName(t *testing.T) {
	longest := strings.Repeat("a", 56) // "secret-" + 56 = 63 characters

	tests := []struct {
		name       string
		secretName string
		expected   string
	}{
		{"valid name", "tls-certs", "secret-tls-certs"},
		{"longest valid name", longest, "secret-" + longest},
		{"dotted name", "my.secret", "secret-my-secret-ba2d73fb69"},
		{"two dots", "a.b.c", "secret-a-b-c-845e304488"},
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
