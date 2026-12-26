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

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
)

// NodeName constructs the node name from the CR name and operational mode.
// Format: "{cr-name}-{mode}" with dots replaced by dashes.
// Example: "team-a.load-test" -> "team-a-load-test-master"
//
// Delegates to locustv2.GeneratedNodeName so that name generation, lookup and
// webhook validation all derive names from one implementation.
func NodeName(crName string, mode OperationalMode) string {
	return locustv2.GeneratedNodeName(crName, mode.String())
}

// buildLabels constructs the labels for a pod based on the LocustTest CR and mode.
// Includes required labels and merges user-defined labels from the CR spec.
func buildLabels(lt *locustv2.LocustTest, mode OperationalMode) map[string]string {
	nodeName := NodeName(lt.Name, mode)

	labels := map[string]string{
		LabelApp:       lt.Name,
		LabelPodName:   nodeName,
		LabelManagedBy: ManagedByValue,
		LabelTestName:  lt.Name,
	}

	// Merge user-defined labels, protecting operator-critical labels: the master
	// Service selects on LabelPodName and the pod health check on LabelTestName.
	userLabels := lt.Spec.Worker.Labels
	if mode == Master {
		userLabels = lt.Spec.Master.Labels
	}
	for k, v := range userLabels {
		if k == LabelPodName || k == LabelManagedBy || k == LabelTestName {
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
			annotations[AnnotationPrometheusScrape] = "true"
			annotations[AnnotationPrometheusPath] = MetricsEndpointPath
			annotations[AnnotationPrometheusPort] = fmt.Sprintf("%d", cfg.MetricsExporterPort)
		}
	}
	maps.Copy(annotations, userAnnotations)
	return annotations
}
