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

// Package thresholds has both sides of the check that a test stayed within its
// limits: the script that runs in the Locust master, and the code that reads
// its result.
package thresholds

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"slices"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/locustargs"
)

// version is the format of the two JSON objects that the operator and the
// script exchange. A test can outlive an upgrade of the operator, so a new
// version has to read the results of the old one.
const version = 1

// ExitNotEvaluated is the exit code of Locust if the script could not do its
// work and the test script did not set an exit code itself.
const ExitNotEvaluated = 70

// What the operator adds to the master pod. A test with thresholds cannot use
// these names itself.
const (
	// AnnotationLimits holds the limits, as JSON.
	AnnotationLimits = "locust.io/thresholds"
	// AnnotationScript holds the script that checks them.
	AnnotationScript = "locust.io/thresholds-script"
	// VolumeName is the volume that turns the annotations into files.
	VolumeName = "locust-operator"
	// MountPath is where the Locust container of the master has them.
	MountPath = "/locust-operator"
)

const (
	scriptFile = "locust_operator_thresholds.py"
	configFile = "thresholds.json"

	failureRatio = "failureRatio"
)

// script checks the thresholds in the Locust master.
//
//go:embed locust_operator_thresholds.py
var script string

// scriptPath is where the Locust container of the master finds the script.
var scriptPath = path.Join(MountPath, scriptFile)

// Limits are the thresholds of a test as numbers. The unit for the response time
// is a millisecond, as in Locust, and that of the failure ratio is 1.
type Limits map[string]float64

// scriptConfig is the input of the script.
type scriptConfig struct {
	Version int    `json:"version"`
	Limits  Limits `json:"limits"`
}

// AddTo makes the master Job of a test check its thresholds. The script comes
// first in the list of locustfiles: Locust calls the listeners for its end in
// reverse order, so the script sees what those of the test script did.
//
// The operator needs no further permissions for this. The script is an annotation
// of the pod, which the kubelet turns into a file.
func AddTo(job *batchv1.Job, spec *locustv2.ThresholdsConfig) error {
	limits, err := encodeLimits(spec)
	if err != nil {
		return err
	}
	pod := &job.Spec.Template
	for i := range pod.Spec.Containers {
		// The Locust container has the same name as the Job
		if container := &pod.Spec.Containers[i]; container.Name == job.Name {
			if container.Args, err = locustargs.PrependLocustfile(container.Args, scriptPath); err != nil {
				return err
			}
			container.VolumeMounts = append(container.VolumeMounts, corev1.VolumeMount{
				Name:      VolumeName,
				MountPath: MountPath,
				ReadOnly:  true,
			})
		}
	}
	pod.Spec.Volumes = append(pod.Spec.Volumes, annotationVolume())
	metav1.SetMetaDataAnnotation(&pod.ObjectMeta, AnnotationLimits, limits)
	metav1.SetMetaDataAnnotation(&pod.ObjectMeta, AnnotationScript, script)
	// The status depends on the limits that the Job was created with, not on what
	// the spec says when it ends
	metav1.SetMetaDataAnnotation(&job.ObjectMeta, AnnotationLimits, limits)
	return nil
}

func encodeLimits(spec *locustv2.ThresholdsConfig) (string, error) {
	limits := Limits{}
	for _, limit := range spec.Durations() {
		if limit.Value != nil {
			limits[limit.Name] = float64(limit.Value.Duration) / float64(time.Millisecond)
		}
	}
	if spec.FailureRatio != "" {
		ratio, err := locustv2.ParsePercentage(spec.FailureRatio)
		if err != nil {
			return "", err
		}
		limits[failureRatio] = ratio
	}
	encoded, err := json.Marshal(scriptConfig{Version: version, Limits: limits})
	if err != nil {
		return "", fmt.Errorf("failed to encode the thresholds: %w", err)
	}
	return string(encoded), nil
}

// HasScript reports whether the script runs in a pod. Unlike the annotations,
// volumes cannot change while the pod exists.
func HasScript(pod *corev1.Pod) bool {
	return slices.ContainsFunc(pod.Spec.Volumes, func(volume corev1.Volume) bool {
		return volume.Name == VolumeName && volume.DownwardAPI != nil
	})
}

// LimitsOf returns the thresholds that a Job was created with, or nil if it has
// none. They are empty if the annotation is damaged or has an unknown version.
func LimitsOf(job *batchv1.Job) Limits {
	encoded, ok := job.Annotations[AnnotationLimits]
	if !ok {
		return nil
	}
	var c scriptConfig
	if err := json.Unmarshal([]byte(encoded), &c); err != nil || c.Version != version || c.Limits == nil {
		return Limits{}
	}
	return c.Limits
}

// annotationVolume makes files of the annotations.
func annotationVolume() corev1.Volume {
	file := func(name, annotation string) corev1.DownwardAPIVolumeFile {
		return corev1.DownwardAPIVolumeFile{
			Path: name,
			FieldRef: &corev1.ObjectFieldSelector{
				APIVersion: "v1",
				FieldPath:  fmt.Sprintf("metadata.annotations['%s']", annotation),
			},
		}
	}
	return corev1.Volume{
		Name: VolumeName,
		VolumeSource: corev1.VolumeSource{DownwardAPI: &corev1.DownwardAPIVolumeSource{
			Items: []corev1.DownwardAPIVolumeFile{
				file(scriptFile, AnnotationScript),
				file(configFile, AnnotationLimits),
			},
		}},
	}
}

// milliseconds rounds to a microsecond. Few decimal fractions are exact as a float.
func milliseconds(ms float64) time.Duration {
	return duration(ms, time.Microsecond)
}

func duration(ms float64, precision time.Duration) time.Duration {
	return time.Duration(math.Round(ms*float64(time.Millisecond)/float64(precision))) * precision
}
