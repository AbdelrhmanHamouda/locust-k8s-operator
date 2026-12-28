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
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	corev1 "k8s.io/api/core/v1"
)

// OTel environment variable names
const (
	envOTelTracesExporter   = "OTEL_TRACES_EXPORTER"
	envOTelMetricsExporter  = "OTEL_METRICS_EXPORTER"
	envOTelExporterEndpoint = "OTEL_EXPORTER_OTLP_ENDPOINT"
	envOTelExporterProtocol = "OTEL_EXPORTER_OTLP_PROTOCOL"
	envOTelExporterInsecure = "OTEL_EXPORTER_OTLP_INSECURE"

	envOTelServiceName        = "OTEL_SERVICE_NAME"
	envOTelResourceAttributes = "OTEL_RESOURCE_ATTRIBUTES"
)

// Default OTel values
const (
	otelExporterOTLP = "otlp"
	otelProtocolGRPC = "grpc"
)

// isOTelEnabled returns true if OpenTelemetry is enabled in the spec.
func isOTelEnabled(lt *locustv2.LocustTest) bool {
	return lt.EnabledOTel() != nil
}

// buildOTelEnvVars creates environment variables for OpenTelemetry configuration.
// Returns nil if OTel is not enabled.
func buildOTelEnvVars(lt *locustv2.LocustTest) []corev1.EnvVar {
	otelCfg := lt.EnabledOTel()
	if otelCfg == nil {
		return nil
	}

	// Core OTel exporter configuration
	envVars := []corev1.EnvVar{
		{Name: envOTelTracesExporter, Value: otelExporterOTLP},
		{Name: envOTelMetricsExporter, Value: otelExporterOTLP},
	}

	// Endpoint (required when enabled - validated by webhook)
	if otelCfg.Endpoint != "" {
		envVars = append(envVars, corev1.EnvVar{
			Name:  envOTelExporterEndpoint,
			Value: otelCfg.Endpoint,
		})
	}

	envVars = append(envVars, corev1.EnvVar{
		Name:  envOTelExporterProtocol,
		Value: cmp.Or(otelCfg.Protocol, otelProtocolGRPC),
	})

	// Insecure flag (only set if true)
	if otelCfg.Insecure {
		envVars = append(envVars, corev1.EnvVar{
			Name:  envOTelExporterInsecure,
			Value: strconv.FormatBool(true),
		})
	}

	// The name and the namespace tell the tests apart. Extra variables from the spec win:
	// of two attributes with the same key, the SDK takes the last one.
	extraVars := map[string]string{envOTelServiceName: lt.Name}
	maps.Copy(extraVars, otelCfg.ExtraEnvVars)
	extraVars[envOTelResourceAttributes] = strings.TrimSuffix(
		"service.namespace="+lt.Namespace+","+extraVars[envOTelResourceAttributes], ",")

	// Sorted for deterministic order
	for _, key := range slices.Sorted(maps.Keys(extraVars)) {
		envVars = append(envVars, corev1.EnvVar{Name: key, Value: extraVars[key]})
	}

	return envVars
}
