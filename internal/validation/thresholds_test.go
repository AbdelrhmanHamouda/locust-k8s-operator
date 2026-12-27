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

package validation

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

func TestValidateThresholds(t *testing.T) {
	const file = "-f /lotest/src/shop.py"
	tests := []struct {
		name   string
		change func(*locustv2.LocustTestSpec)
		want   string // part of the error, "" if valid
	}{
		{name: "valid", change: func(*locustv2.LocustTestSpec) {}},
		{name: "file in extraArgs", change: func(s *locustv2.LocustTestSpec) {
			s.Master.Command, s.Master.ExtraArgs = "--headless", []string{"--locustfile=shop.py"}
		}},
		{name: "other names and paths", change: func(s *locustv2.LocustTestSpec) {
			s.Master.Annotations = map[string]string{"locust.io/team": "shop"}
			s.Volumes = []corev1.Volume{{Name: "locust-operator-data"}}
			s.VolumeMounts = []locustv2.TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{Name: "locust-operator-data", MountPath: "/locust-operator-data"}}}
		}},
		{name: "same names without thresholds", change: func(s *locustv2.LocustTestSpec) {
			s.Thresholds = nil
			s.Master.Command = "--headless"
			s.Master.Annotations = map[string]string{thresholds.AnnotationLimits: "mine"}
			s.Volumes = []corev1.Volume{{Name: thresholds.VolumeName}}
			s.VolumeMounts = []locustv2.TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{Name: thresholds.VolumeName, MountPath: thresholds.MountPath}}}
		}},

		{name: "no limit", change: func(s *locustv2.LocustTestSpec) { s.Thresholds = &locustv2.ThresholdsConfig{} }, want: "at least one of"},
		{name: "zero", change: func(s *locustv2.LocustTestSpec) { s.Thresholds.P95 = &metav1.Duration{} }, want: "thresholds.p95 must be at least 1ms"},
		{name: "below a millisecond", change: func(s *locustv2.LocustTestSpec) {
			s.Thresholds.P50 = &metav1.Duration{Duration: 999 * time.Microsecond}
		}, want: "thresholds.p50 must be at least 1ms"},
		{name: "a millisecond", change: func(s *locustv2.LocustTestSpec) { s.Thresholds.P99 = &metav1.Duration{Duration: time.Millisecond} }},
		{name: "bad ratio", change: func(s *locustv2.LocustTestSpec) { s.Thresholds.FailureRatio = "2" }, want: "thresholds.failureRatio"},
		{name: "no file", change: func(s *locustv2.LocustTestSpec) { s.Master.Command = "--headless" },
			want: `add "-f <path of the test script>" to master.command`},
		{name: "file only for the worker", change: func(s *locustv2.LocustTestSpec) { s.Master.Command, s.Worker.Command = "", file },
			want: `add "-f <path of the test script>" to master.command`},
		{name: "file from the master", change: func(s *locustv2.LocustTestSpec) { s.Master.Command = "-f -" }, want: "only works on a worker"},
		{name: "value lost between command and extraArgs", change: func(s *locustv2.LocustTestSpec) {
			s.Master.Command, s.Master.ExtraArgs = "-f", []string{"shop.py"}
		}, want: "has no value"},
		{name: "annotation with the limits", change: func(s *locustv2.LocustTestSpec) {
			s.Master.Annotations = map[string]string{thresholds.AnnotationLimits: "{}"}
		}, want: "is reserved for thresholds"},
		{name: "annotation with the script", change: func(s *locustv2.LocustTestSpec) {
			s.Master.Annotations = map[string]string{thresholds.AnnotationScript: ""}
		}, want: "is reserved for thresholds"},
		{name: "volume", change: func(s *locustv2.LocustTestSpec) { s.Volumes = []corev1.Volume{{Name: thresholds.VolumeName}} },
			want: `volume name "locust-operator" is reserved`},
		{name: "volume mount", change: func(s *locustv2.LocustTestSpec) {
			s.Volumes = []corev1.Volume{{Name: "data"}}
			s.VolumeMounts = []locustv2.TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{Name: "data", MountPath: "/locust-operator/"}}}
		}, want: `volumeMount path "/locust-operator/" conflicts`},
		{name: "secret mount", change: func(s *locustv2.LocustTestSpec) {
			s.Env = &locustv2.EnvConfig{SecretMounts: []locustv2.SecretMount{{Name: "data", MountPath: "/locust-operator/thresholds.json"}}}
		}, want: `secretMount path "/locust-operator/thresholds.json" conflicts`},
		{name: "path of the test files", change: func(s *locustv2.LocustTestSpec) {
			s.TestFiles = &locustv2.TestFilesConfig{SrcMountPath: thresholds.MountPath}
		}, want: `testFiles path "/locust-operator" conflicts`},
		{name: "path of the library", change: func(s *locustv2.LocustTestSpec) {
			s.TestFiles = &locustv2.TestFilesConfig{LibMountPath: "/locust-operator/lib"}
		}, want: `testFiles path "/locust-operator/lib" conflicts`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := &locustv2.LocustTest{ObjectMeta: metav1.ObjectMeta{Name: "test"}, Spec: locustv2.LocustTestSpec{
				Master:     locustv2.MasterSpec{Command: file},
				Worker:     locustv2.WorkerSpec{Command: file},
				Thresholds: &locustv2.ThresholdsConfig{P95: &metav1.Duration{Duration: time.Second}, FailureRatio: "1%"},
			}}
			tt.change(&lt.Spec)

			webhook := &locustTestCustomValidator{}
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
	lt := &locustv2.LocustTest{Spec: locustv2.LocustTestSpec{Thresholds: &locustv2.ThresholdsConfig{FailureRatio: "1%"}}}
	webhook := &locustTestCustomValidator{}

	_, err := webhook.ValidateUpdate(t.Context(), lt, lt)
	require.Error(t, err)

	lt.DeletionTimestamp = &now
	_, err = webhook.ValidateUpdate(t.Context(), lt, lt)
	assert.NoError(t, err)
}
