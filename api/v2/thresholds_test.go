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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestParsePercentage(t *testing.T) {
	for text, want := range map[string]float64{
		"0%": 0, "1%": 0.01, "0.3%": 0.003, "0.0001%": 0.000001, "99.9999%": 0.999999, "100%": 1, "100.0%": 1,
	} {
		ratio, err := ParsePercentage(text)
		require.NoError(t, err, text)
		assert.Equal(t, want, ratio, text)
	}
	// The limit has to be the same number as the division in Locust
	ratio, err := ParsePercentage("0.3%")
	require.NoError(t, err)
	failures, requests := 3.0, 1000.0
	assert.Equal(t, failures/requests, ratio)

	for _, text := range []string{"", "%", "1", "0.01", "-1%", "100.1%", "NaN%", "Inf%", "1e1%", "1%%", " 1%"} {
		_, err := ParsePercentage(text)
		assert.Error(t, err, text)
	}
}

func TestValidateThresholds(t *testing.T) {
	const file = "-f /lotest/src/shop.py"
	tests := []struct {
		name   string
		change func(*LocustTestSpec)
		want   string // part of the error, "" if valid
	}{
		{name: "valid", change: func(*LocustTestSpec) {}},
		{name: "file in extraArgs", change: func(s *LocustTestSpec) {
			s.Master.Command, s.Master.ExtraArgs = "--headless", []string{"--locustfile=shop.py"}
		}},
		{name: "other names and paths", change: func(s *LocustTestSpec) {
			s.Master.Annotations = map[string]string{"locust.io/team": "shop"}
			s.Volumes = []corev1.Volume{{Name: "locust-operator-data"}}
			s.VolumeMounts = []TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{Name: "locust-operator-data", MountPath: "/locust-operator-data"}}}
		}},
		{name: "same names without thresholds", change: func(s *LocustTestSpec) {
			s.Thresholds = nil
			s.Master.Command = "--headless"
			s.Master.Annotations = map[string]string{AnnotationThresholds: "mine"}
			s.Volumes = []corev1.Volume{{Name: ThresholdsVolumeName}}
			s.VolumeMounts = []TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{Name: ThresholdsVolumeName, MountPath: ThresholdsMountPath}}}
		}},

		{name: "no limit", change: func(s *LocustTestSpec) { s.Thresholds = &ThresholdsConfig{} }, want: "at least one of"},
		{name: "zero", change: func(s *LocustTestSpec) { s.Thresholds.P95 = &metav1.Duration{} }, want: "thresholds.p95 must be at least 1ms"},
		{name: "below a millisecond", change: func(s *LocustTestSpec) { s.Thresholds.P50 = &metav1.Duration{Duration: 999 * time.Microsecond} },
			want: "thresholds.p50 must be at least 1ms"},
		{name: "a millisecond", change: func(s *LocustTestSpec) { s.Thresholds.P99 = &metav1.Duration{Duration: time.Millisecond} }},
		{name: "bad ratio", change: func(s *LocustTestSpec) { s.Thresholds.FailureRatio = "2" }, want: "thresholds.failureRatio"},
		{name: "no file", change: func(s *LocustTestSpec) { s.Master.Command = "--headless" },
			want: `add "-f <path of the test script>" to master.command`},
		{name: "file only for the worker", change: func(s *LocustTestSpec) { s.Master.Command, s.Worker.Command = "", file },
			want: `add "-f <path of the test script>" to master.command`},
		{name: "file from the master", change: func(s *LocustTestSpec) { s.Master.Command = "-f -" }, want: "only works on a worker"},
		{name: "value lost between command and extraArgs", change: func(s *LocustTestSpec) {
			s.Master.Command, s.Master.ExtraArgs = "-f", []string{"shop.py"}
		}, want: "has no value"},
		{name: "annotation with the limits", change: func(s *LocustTestSpec) {
			s.Master.Annotations = map[string]string{AnnotationThresholds: "{}"}
		}, want: "is reserved for thresholds"},
		{name: "annotation with the script", change: func(s *LocustTestSpec) {
			s.Master.Annotations = map[string]string{AnnotationThresholdsScript: ""}
		}, want: "is reserved for thresholds"},
		{name: "volume", change: func(s *LocustTestSpec) { s.Volumes = []corev1.Volume{{Name: ThresholdsVolumeName}} },
			want: `volume name "locust-operator" is reserved`},
		{name: "volume mount", change: func(s *LocustTestSpec) {
			s.Volumes = []corev1.Volume{{Name: "data"}}
			s.VolumeMounts = []TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{Name: "data", MountPath: "/locust-operator/"}}}
		}, want: `volumeMount path "/locust-operator/" conflicts`},
		{name: "secret mount", change: func(s *LocustTestSpec) {
			s.Env = &EnvConfig{SecretMounts: []SecretMount{{Name: "data", MountPath: "/locust-operator/thresholds.json"}}}
		}, want: `secretMount path "/locust-operator/thresholds.json" conflicts`},
		{name: "path of the test files", change: func(s *LocustTestSpec) { s.TestFiles = &TestFilesConfig{SrcMountPath: ThresholdsMountPath} },
			want: `testFiles path "/locust-operator" conflicts`},
		{name: "path of the library", change: func(s *LocustTestSpec) { s.TestFiles = &TestFilesConfig{LibMountPath: "/locust-operator/lib"} },
			want: `testFiles path "/locust-operator/lib" conflicts`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := &LocustTest{ObjectMeta: metav1.ObjectMeta{Name: "test"}, Spec: LocustTestSpec{
				Master:     MasterSpec{Command: file},
				Worker:     WorkerSpec{Command: file},
				Thresholds: &ThresholdsConfig{P95: &metav1.Duration{Duration: time.Second}, FailureRatio: "1%"},
			}}
			tt.change(&lt.Spec)

			webhook := &LocustTestCustomValidator{}
			_, createErr := webhook.ValidateCreate(t.Context(), lt)
			_, updateErr := webhook.ValidateUpdate(t.Context(), lt, lt)
			err := ValidateThresholds(lt)
			assert.Equal(t, err, createErr)
			assert.Equal(t, err, updateErr)
			if tt.want == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.want)
			}
		})
	}
}

// A test can be invalid if it was created while the webhook was off.
func TestValidateUpdate_AllowsDeletion(t *testing.T) {
	now := metav1.Now()
	lt := &LocustTest{Spec: LocustTestSpec{Thresholds: &ThresholdsConfig{FailureRatio: "1%"}}}
	webhook := &LocustTestCustomValidator{}

	_, err := webhook.ValidateUpdate(t.Context(), lt, lt)
	require.Error(t, err)

	lt.DeletionTimestamp = &now
	_, err = webhook.ValidateUpdate(t.Context(), lt, lt)
	assert.NoError(t, err)
}
