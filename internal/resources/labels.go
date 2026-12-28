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
	"fmt"
	"maps"
	"strings"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
)

// OperationalMode represents the mode of operation for a Locust node.
type OperationalMode string

const (
	// Master represents the master node mode.
	Master OperationalMode = "master"
	// Worker represents the worker node mode.
	Worker OperationalMode = "worker"
)

// String returns the string representation of the OperationalMode.
func (m OperationalMode) String() string {
	return string(m)
}

// NodeName constructs the node name from the CR name and operational mode.
// Format: "{cr-name}-{mode}" with dots replaced by dashes, because the names
// of Services and volumes must not contain dots.
// Example: "team-a.load-test" -> "team-a-load-test-master"
//
// Anything that creates, looks up or validates these names must use this function.
func NodeName(crName string, mode OperationalMode) string {
	return strings.ReplaceAll(crName+"-"+mode.String(), ".", "-")
}

// buildLabels constructs the labels for a pod based on the LocustTest CR and mode.
// Includes required labels and merges user-defined labels from the CR spec.
func buildLabels(lt *locustv2.LocustTest, mode OperationalMode) map[string]string {
	nodeName := NodeName(lt.Name, mode)

	labels := map[string]string{
		labelApp:       lt.Name,
		LabelPodName:   nodeName,
		labelManagedBy: managedByValue,
		LabelTestName:  lt.Name,
	}

	// Merge user-defined labels, protecting operator-critical labels: the master
	// Service selects on LabelPodName and LabelTestUID, and the operator finds the pods
	// of a test, and the test of a pod, by LabelTestName.
	userLabels := lt.Spec.Worker.Labels
	if mode == Master {
		userLabels = lt.Spec.Master.Labels
		labels[LabelTestUID] = string(lt.UID)
	}
	for k, v := range userLabels {
		if k == LabelPodName || k == LabelTestUID || k == labelManagedBy || k == LabelTestName {
			continue
		}
		labels[k] = v
	}

	return labels
}

// buildAnnotations constructs the annotations for a pod based on the LocustTest CR and mode.
// Master pods include Prometheus scrape annotations; worker pods do not.
// When OTel is enabled, Prometheus annotations are suppressed (Locust exports natively via OTLP).
// Merges user-defined annotations from the CR spec.
func buildAnnotations(lt *locustv2.LocustTest, mode OperationalMode, cfg *config.OperatorConfig) map[string]string {
	annotations := map[string]string{}
	userAnnotations := lt.Spec.Worker.Annotations
	if mode == Master {
		userAnnotations = lt.Spec.Master.Annotations
		if !isOTelEnabled(lt) {
			annotations[annotationPrometheusScrape] = "true"
			annotations[annotationPrometheusPath] = metricsEndpointPath
			annotations[annotationPrometheusPort] = fmt.Sprintf("%d", cfg.MetricsExporterPort)
		}
	}
	maps.Copy(annotations, userAnnotations)
	return annotations
}
