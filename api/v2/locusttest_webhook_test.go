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

package v2

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPathConflicts(t *testing.T) {
	for _, path := range []string{
		"/lotest/src", "/lotest/src/", "/lotest/src/secrets", "/lotest", "/", "",
		// As the kubelet sees them
		"lotest/src", "//lotest/src", "/lotest//src", "/lotest/./src/a", "/lotest/other/../src", "/lotest/src/..",
	} {
		assert.True(t, PathConflicts(path, "/lotest/src"), path)
		assert.True(t, PathConflicts("/lotest/src", path), path)
	}
	for _, path := range []string{"/etc/certs", "/lotest/src2", "/lotest/src/../other"} {
		assert.False(t, PathConflicts(path, "/lotest/src"), path)
		assert.False(t, PathConflicts("/lotest/src", path), path)
	}
}

func TestGeneratedNodeName(t *testing.T) {
	assert.Equal(t, "my-test-master", GeneratedNodeName("my-test", NodeModeMaster))
	assert.Equal(t, "my-test-worker", GeneratedNodeName("my-test", NodeModeWorker))
	assert.Equal(t, "team-a-load-test-master", GeneratedNodeName("team-a.load.test", NodeModeMaster))
}

func TestValidate(t *testing.T) {
	secretAt := func(path string) *EnvConfig {
		return &EnvConfig{SecretMounts: []SecretMount{{Name: "login", MountPath: path}}}
	}
	volumes := func(names ...string) (volumes []corev1.Volume) {
		for _, name := range names {
			volumes = append(volumes, corev1.Volume{Name: name})
		}
		return volumes
	}
	mount := func(name, path string) TargetedVolumeMount {
		return TargetedVolumeMount{VolumeMount: corev1.VolumeMount{Name: name, MountPath: path}}
	}
	otel := func(config *OpenTelemetryConfig) *ObservabilityConfig {
		return &ObservabilityConfig{OpenTelemetry: config}
	}

	for _, tt := range []struct {
		name string
		spec LocustTestSpec
		want string // "" if the spec is valid
	}{
		{"nothing set", LocustTestSpec{}, ""},

		{"secret", LocustTestSpec{Env: secretAt("/etc/certs")}, ""},
		{"secret in the default path of the test files", LocustTestSpec{Env: secretAt("/lotest/src/secrets")},
			`secretMount path "/lotest/src/secrets" conflicts with reserved path "/lotest/src"; operator uses this path for test files`},
		{"secret in the default path of the library", LocustTestSpec{Env: secretAt("/opt/locust/lib")},
			`secretMount path "/opt/locust/lib" conflicts with reserved path "/opt/locust/lib"; operator uses this path for test files`},
		{"second secret in the test files", LocustTestSpec{Env: &EnvConfig{SecretMounts: []SecretMount{
			{Name: "login", MountPath: "/etc/login"}, {Name: "certs", MountPath: "/lotest/src"}}}},
			`secretMount path "/lotest/src" conflicts with reserved path "/lotest/src"; operator uses this path for test files`},

		// Only the paths that are in use are reserved
		{"test files, secret in the path of the library",
			LocustTestSpec{TestFiles: &TestFilesConfig{ConfigMapRef: "tests"}, Env: secretAt("/opt/locust/lib")}, ""},
		{"library, secret in the path of the test files",
			LocustTestSpec{TestFiles: &TestFilesConfig{LibConfigMapRef: "lib"}, Env: secretAt("/lotest/src")}, ""},
		{"both, secret in the test files",
			LocustTestSpec{TestFiles: &TestFilesConfig{ConfigMapRef: "tests", LibConfigMapRef: "lib"}, Env: secretAt("/lotest/src")},
			`secretMount path "/lotest/src" conflicts with reserved path "/lotest/src"; operator uses this path for test files`},
		{"both, secret in the library",
			LocustTestSpec{TestFiles: &TestFilesConfig{ConfigMapRef: "tests", LibConfigMapRef: "lib"}, Env: secretAt("/opt/locust/lib")},
			`secretMount path "/opt/locust/lib" conflicts with reserved path "/opt/locust/lib"; operator uses this path for test files`},
		{"test files moved, secret in them",
			LocustTestSpec{TestFiles: &TestFilesConfig{ConfigMapRef: "tests", SrcMountPath: "/mine"}, Env: secretAt("/mine/secrets")},
			`secretMount path "/mine/secrets" conflicts with reserved path "/mine"; operator uses this path for test files`},
		{"test files moved, secret in the default path",
			LocustTestSpec{TestFiles: &TestFilesConfig{ConfigMapRef: "tests", SrcMountPath: "/mine"}, Env: secretAt("/lotest/src")}, ""},
		{"library moved, secret in it",
			LocustTestSpec{TestFiles: &TestFilesConfig{LibConfigMapRef: "lib", LibMountPath: "/mine"}, Env: secretAt("/mine")},
			`secretMount path "/mine" conflicts with reserved path "/mine"; operator uses this path for test files`},
		{"library moved, secret in the default path",
			LocustTestSpec{TestFiles: &TestFilesConfig{LibConfigMapRef: "lib", LibMountPath: "/mine"}, Env: secretAt("/opt/locust/lib")}, ""},

		{"volumes", LocustTestSpec{Volumes: volumes("a", "b"),
			VolumeMounts: []TargetedVolumeMount{mount("a", "/a"), mount("b", "/b")}}, ""},
		{"volume in the test files", LocustTestSpec{Volumes: volumes("a"),
			VolumeMounts: []TargetedVolumeMount{mount("a", "/lotest/src")}},
			`volumeMount path "/lotest/src" conflicts with reserved path "/lotest/src"`},
		{"second mount without a volume", LocustTestSpec{Volumes: volumes("a"),
			VolumeMounts: []TargetedVolumeMount{mount("a", "/a"), mount("b", "/b")}},
			`volumeMount "b" references undefined volume`},
		{"volume with the prefix for secrets", LocustTestSpec{Volumes: volumes("a", "secret-b")},
			`volume name "secret-b" uses reserved prefix "secret-"`},
		{"volume with the name of the library", LocustTestSpec{Volumes: volumes("locust-lib")},
			`volume name "locust-lib" is reserved by the operator`},
		{"volume with the name of the master", LocustTestSpec{Volumes: volumes("my-test-master")},
			`volume name "my-test-master" conflicts with operator-generated name`},
		{"volume with the name of the worker", LocustTestSpec{Volumes: volumes("my-test-worker")},
			`volume name "my-test-worker" conflicts with operator-generated name`},
		// The operator replaces the dot, so these names are free
		{"volumes with the name of the test", LocustTestSpec{Volumes: volumes("my.test-master", "my.test-worker")}, ""},

		{"no OpenTelemetry", LocustTestSpec{Observability: otel(nil)}, ""},
		{"OpenTelemetry disabled", LocustTestSpec{Observability: otel(&OpenTelemetryConfig{})}, ""},
		{"OpenTelemetry", LocustTestSpec{Observability: otel(&OpenTelemetryConfig{Enabled: true, Endpoint: "collector:4317"})}, ""},
		{"OpenTelemetry without endpoint", LocustTestSpec{Observability: otel(&OpenTelemetryConfig{Enabled: true})},
			"observability.openTelemetry.endpoint is required when OpenTelemetry is enabled"},

		{"two errors, the first is reported", LocustTestSpec{Env: secretAt("/lotest/src"), Volumes: volumes("locust-lib")},
			`secretMount path "/lotest/src" conflicts with reserved path "/lotest/src"; operator uses this path for test files`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkValidation(t, &LocustTest{ObjectMeta: metav1.ObjectMeta{Name: "my.test"}, Spec: tt.spec}, tt.want)
		})
	}
}

// The longest name of a Job is the name of the test with "-worker".
func TestValidate_NameLength(t *testing.T) {
	longest := strings.Repeat("a", 56)
	checkValidation(t, &LocustTest{ObjectMeta: metav1.ObjectMeta{Name: longest}}, "")
	checkValidation(t, &LocustTest{ObjectMeta: metav1.ObjectMeta{Name: longest + "a"}},
		`name "`+longest+`a" is too long: generated Job names would exceed 63 characters (max CR name length is 56)`)
}

// checkValidation compares the error for a new test, and for an existing one that is
// changed to it.
func checkValidation(t *testing.T, lt *LocustTest, want string) {
	t.Helper()
	validator := &LocustTestCustomValidator{}

	createWarnings, createErr := validator.ValidateCreate(t.Context(), lt)
	updateWarnings, updateErr := validator.ValidateUpdate(t.Context(), &LocustTest{}, lt)

	assert.Empty(t, createWarnings)
	assert.Empty(t, updateWarnings)
	if want == "" {
		assert.NoError(t, createErr)
		assert.NoError(t, updateErr)
		return
	}
	assert.EqualError(t, createErr, want)
	assert.EqualError(t, updateErr, want)
}

func TestValidateDelete(t *testing.T) {
	invalid := &LocustTest{Spec: LocustTestSpec{Volumes: []corev1.Volume{{Name: LibVolumeName}}}}

	warnings, err := (&LocustTestCustomValidator{}).ValidateDelete(t.Context(), invalid)

	assert.NoError(t, err)
	assert.Empty(t, warnings)
}

func TestEnabledOTel(t *testing.T) {
	otel := &OpenTelemetryConfig{Endpoint: "otel-collector:4317", Protocol: "grpc"}
	lt := &LocustTest{Spec: LocustTestSpec{Observability: &ObservabilityConfig{OpenTelemetry: otel}}}
	assert.Nil(t, lt.EnabledOTel(), "not enabled")

	otel.Enabled = true
	assert.Same(t, otel, lt.EnabledOTel())
}
