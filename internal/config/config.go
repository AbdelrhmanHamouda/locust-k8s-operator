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

package config

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

// OperatorConfig holds all operator configuration loaded from environment variables.
type OperatorConfig struct {
	// MaxConcurrentReconciles is how many tests the operator works on at the same time.
	// Each step of a test waits for the API server, and so do the tests behind it.
	MaxConcurrentReconciles int32

	// Job configuration
	// TTLSecondsAfterFinished specifies how long a Job should exist after completion.
	// nil means use Kubernetes default (don't set the field).
	TTLSecondsAfterFinished *int32

	// MasterResources and WorkerResources are the defaults for the Locust
	// containers. A test that has its own resources does not use them. What is not
	// set for a role comes from the POD_* variables.
	MasterResources corev1.ResourceRequirements
	WorkerResources corev1.ResourceRequirements

	// Metrics exporter sidecar configuration
	MetricsExporterImage      string
	MetricsExporterPort       int32
	MetricsExporterPullPolicy string
	MetricsExporterResources  corev1.ResourceRequirements

	// Kafka configuration for optional Kafka integration
	KafkaBootstrapServers string
	KafkaSecurityEnabled  bool
	KafkaSecurityProtocol string
	KafkaUsername         string
	KafkaPassword         string
	KafkaSaslMechanism    string
	KafkaSaslJaasConfig   string
	// KafkaCredentialsSecret names a Secret in the namespace of the test. If it is
	// set, the pods refer to it and KafkaUsername and KafkaPassword are not used.
	KafkaCredentialsSecret string
	KafkaUsernameKey       string
	KafkaPasswordKey       string

	// Feature flags
	// EnableAffinityCRInjection enables injecting affinity rules from CR spec
	EnableAffinityCRInjection bool
	// EnableTolerationsCRInjection enables injecting tolerations from CR spec
	EnableTolerationsCRInjection bool

	// DefaultRuntimeClassName is the operator-wide default runtimeClassName applied to
	// generated Locust master/worker pods when the CR does not specify one. Empty means unset.
	DefaultRuntimeClassName string
}

// LoadConfig loads operator configuration from environment variables.
// Default values match the Helm chart's values.yaml and the env in
// config/olm/manager_olm_patch.yaml. Change all three together.
// Returns error if any resource values are invalid Kubernetes quantities.
func LoadConfig() (*OperatorConfig, error) {
	podResources, podErr := resourcesFromEnv("POD", corev1.ResourceRequirements{
		Requests: resourceList("250m", "128Mi", "30M"),
		Limits:   resourceList("1000m", "1024Mi", "50M"),
	})
	masterResources, masterErr := resourcesFromEnv("MASTER_POD", podResources)
	workerResources, workerErr := resourcesFromEnv("WORKER_POD", podResources)
	exporterResources, exporterErr := resourcesFromEnv("METRICS_EXPORTER", corev1.ResourceRequirements{
		Requests: resourceList("100m", "64Mi", "30M"),
		Limits:   resourceList("250m", "128Mi", "50M"),
	})

	cfg := &OperatorConfig{
		MaxConcurrentReconciles: getEnvInt32("MAX_CONCURRENT_RECONCILES", 10),

		// Job configuration
		TTLSecondsAfterFinished: getEnvInt32Ptr("JOB_TTL_SECONDS_AFTER_FINISHED"),

		MasterResources: masterResources,
		WorkerResources: workerResources,

		// Metrics exporter configuration
		MetricsExporterImage:      getEnv("METRICS_EXPORTER_IMAGE", "containersol/locust_exporter:v0.5.2"),
		MetricsExporterPort:       getEnvInt32("METRICS_EXPORTER_PORT", 9646),
		MetricsExporterPullPolicy: getEnv("METRICS_EXPORTER_IMAGE_PULL_POLICY", "IfNotPresent"),
		MetricsExporterResources:  exporterResources,

		// Kafka configuration
		KafkaBootstrapServers:  getEnv("KAFKA_BOOTSTRAP_SERVERS", "localhost:9092"),
		KafkaSecurityEnabled:   getEnvBool("KAFKA_SECURITY_ENABLED", false),
		KafkaSecurityProtocol:  getEnv("KAFKA_SECURITY_PROTOCOL_CONFIG", "SASL_PLAINTEXT"),
		KafkaUsername:          getEnv("KAFKA_USERNAME", ""),
		KafkaPassword:          getEnv("KAFKA_PASSWORD", ""),
		KafkaSaslMechanism:     getEnv("KAFKA_SASL_MECHANISM", "SCRAM-SHA-512"),
		KafkaSaslJaasConfig:    getEnv("KAFKA_SASL_JAAS_CONFIG", ""),
		KafkaCredentialsSecret: getEnv("KAFKA_CREDENTIALS_SECRET", ""),
		KafkaUsernameKey:       getEnv("KAFKA_USERNAME_KEY", "username"),
		KafkaPasswordKey:       getEnv("KAFKA_PASSWORD_KEY", "password"),

		// Feature flags
		EnableAffinityCRInjection:    getEnvBool("ENABLE_AFFINITY_CR_INJECTION", true),
		EnableTolerationsCRInjection: getEnvBool("ENABLE_TAINT_TOLERATIONS_CR_INJECTION", true),

		// Scheduling defaults
		DefaultRuntimeClassName: getEnv("DEFAULT_RUNTIME_CLASS_NAME", ""),
	}

	if err := errors.Join(podErr, masterErr, workerErr, exporterErr); err != nil {
		return nil, fmt.Errorf("invalid operator configuration: resource validation failed:\n%w", err)
	}

	if cfg.MaxConcurrentReconciles < 1 {
		return nil, fmt.Errorf("invalid operator configuration: invalid value for MAX_CONCURRENT_RECONCILES: %d is less than 1",
			cfg.MaxConcurrentReconciles)
	}

	// Validate scheduling defaults at startup
	if err := validateSchedulingDefaults(cfg); err != nil {
		return nil, fmt.Errorf("invalid operator configuration: %w", err)
	}

	return cfg, nil
}

// validateSchedulingDefaults validates scheduling defaults that the operator injects into every
// generated pod. Unlike the CR fields, these values never pass through CRD schema validation, so
// an invalid value would be rejected by the API server on every single Job create. Failing at
// startup surfaces the typo once, loudly, instead of at test-run time for every user.
func validateSchedulingDefaults(cfg *OperatorConfig) error {
	if cfg.DefaultRuntimeClassName == "" {
		return nil // Empty string means "not set", which is valid
	}

	if msgs := validation.IsDNS1123Subdomain(cfg.DefaultRuntimeClassName); len(msgs) > 0 {
		return fmt.Errorf("invalid value for DEFAULT_RUNTIME_CLASS_NAME: %q is not a valid RuntimeClass name: %s",
			cfg.DefaultRuntimeClassName, strings.Join(msgs, "; "))
	}

	return nil
}

// resourcesFromEnv reads the resources of a container. A variable that is not set
// keeps its value from defaults. All invalid values are reported together.
//
// The names of the variables are put together from a prefix and a suffix, so a
// search for a whole name does not lead here:
//
//	POD, MASTER_POD, WORKER_POD, METRICS_EXPORTER
//	_CPU_REQUEST, _MEM_REQUEST, _EPHEMERAL_REQUEST, _CPU_LIMIT, _MEM_LIMIT, _EPHEMERAL_LIMIT
func resourcesFromEnv(prefix string, defaults corev1.ResourceRequirements) (corev1.ResourceRequirements, error) {
	resources := *defaults.DeepCopy()
	var errs []error
	for _, v := range []struct {
		suffix   string
		list     corev1.ResourceList
		resource corev1.ResourceName
	}{
		{"_CPU_REQUEST", resources.Requests, corev1.ResourceCPU},
		{"_MEM_REQUEST", resources.Requests, corev1.ResourceMemory},
		{"_EPHEMERAL_REQUEST", resources.Requests, corev1.ResourceEphemeralStorage},
		{"_CPU_LIMIT", resources.Limits, corev1.ResourceCPU},
		{"_MEM_LIMIT", resources.Limits, corev1.ResourceMemory},
		{"_EPHEMERAL_LIMIT", resources.Limits, corev1.ResourceEphemeralStorage},
	} {
		value := os.Getenv(prefix + v.suffix)
		if value == "" {
			continue
		}
		quantity, err := resource.ParseQuantity(value)
		if err != nil {
			errs = append(errs, fmt.Errorf("invalid value for %s: %q is not a valid Kubernetes quantity", prefix+v.suffix, value))
			continue
		}
		v.list[v.resource] = quantity
	}
	return resources, errors.Join(errs...)
}

// resourceList is for the defaults in this file: it panics if a quantity is invalid.
func resourceList(cpu, memory, ephemeralStorage string) corev1.ResourceList {
	return corev1.ResourceList{
		corev1.ResourceCPU:              resource.MustParse(cpu),
		corev1.ResourceMemory:           resource.MustParse(memory),
		corev1.ResourceEphemeralStorage: resource.MustParse(ephemeralStorage),
	}
}

// getEnv returns the value of an environment variable or a default value if not set.
func getEnv(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

// getEnvBool returns the boolean value of an environment variable or a default value if not set.
func getEnvBool(key string, defaultValue bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			log.Printf("WARNING: env var %s has unparseable boolean value %q, using default %v", key, v, defaultValue) //nolint:gosec // G706 - env var value is safely quoted with %q
			return defaultValue
		}
		return b
	}
	return defaultValue
}

// getEnvInt32 returns the int32 value of an environment variable or a default value if not set.
func getEnvInt32(key string, defaultValue int32) int32 {
	if v := os.Getenv(key); v != "" {
		i, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			log.Printf("WARNING: env var %s has unparseable int32 value %q, using default %d", key, v, defaultValue) //nolint:gosec // G706 - env var value is safely quoted with %q
			return defaultValue
		}
		return int32(i)
	}
	return defaultValue
}

// getEnvInt32Ptr returns a pointer to an int32 value of an environment variable, or nil if not set.
// This is used for optional fields where nil indicates "not configured" vs 0.
func getEnvInt32Ptr(key string) *int32 {
	if v := os.Getenv(key); v != "" {
		i, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			log.Printf("WARNING: env var %s has unparseable int32 value %q, ignoring", key, v) //nolint:gosec // G706 - env var value is safely quoted with %q
			return nil
		}
		val := int32(i)
		return &val
	}
	return nil
}
