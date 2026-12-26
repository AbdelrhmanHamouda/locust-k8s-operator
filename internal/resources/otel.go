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

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	corev1 "k8s.io/api/core/v1"
)

// OTel environment variable names
const (
	EnvOTelTracesExporter   = "OTEL_TRACES_EXPORTER"
	EnvOTelMetricsExporter  = "OTEL_METRICS_EXPORTER"
	EnvOTelExporterEndpoint = "OTEL_EXPORTER_OTLP_ENDPOINT"
	EnvOTelExporterProtocol = "OTEL_EXPORTER_OTLP_PROTOCOL"
	EnvOTelExporterInsecure = "OTEL_EXPORTER_OTLP_INSECURE"
)

// Default OTel values
const (
	OTelExporterOTLP = "otlp"
	OTelProtocolGRPC = "grpc"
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
		{Name: EnvOTelTracesExporter, Value: OTelExporterOTLP},
		{Name: EnvOTelMetricsExporter, Value: OTelExporterOTLP},
	}

	// Endpoint (required when enabled - validated by webhook)
	if otelCfg.Endpoint != "" {
		envVars = append(envVars, corev1.EnvVar{
			Name:  EnvOTelExporterEndpoint,
			Value: otelCfg.Endpoint,
		})
	}

	envVars = append(envVars, corev1.EnvVar{
		Name:  EnvOTelExporterProtocol,
		Value: cmp.Or(otelCfg.Protocol, OTelProtocolGRPC),
	})

	// Insecure flag (only set if true)
	if otelCfg.Insecure {
		envVars = append(envVars, corev1.EnvVar{
			Name:  EnvOTelExporterInsecure,
			Value: strconv.FormatBool(true),
		})
	}

	// Extra environment variables from spec (sorted for deterministic order)
	for _, key := range slices.Sorted(maps.Keys(otelCfg.ExtraEnvVars)) {
		envVars = append(envVars, corev1.EnvVar{Name: key, Value: otelCfg.ExtraEnvVars[key]})
	}

	return envVars
}
