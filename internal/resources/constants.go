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

import locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"

const (
	MasterPort = locustv2.MasterPort
	// MasterBindPort is the secondary port for master binding.
	MasterBindPort = 5558
	WebUIPort      = 8089
	WorkerPort     = 8080
)

const (
	LabelTestName = "performance-test-name"
	// LabelPodName is the label key for the pod name (used as service selector).
	LabelPodName   = "performance-test-pod-name"
	LabelManagedBy = "managed-by"
	ManagedByValue = "locust-k8s-operator"
	// LabelAppManagedBy is the recommended Kubernetes label key for the managing
	// operator. The master Service has it, pods only have LabelManagedBy.
	LabelAppManagedBy = "app.kubernetes.io/managed-by"
	// LabelRole is the label key for the role a resource serves in a test.
	// Its values are the OperationalMode strings.
	LabelRole = "locust.io/role"
	LabelApp  = "app"
)

const (
	AnnotationPrometheusScrape = "prometheus.io/scrape"
	AnnotationPrometheusPath   = "prometheus.io/path"
	AnnotationPrometheusPort   = "prometheus.io/port"
	MetricsEndpointPath        = "/metrics"
)

const (
	// AnnotationGeneration is set on the master Job. It holds the generation of
	// the LocustTest that the Job was built from.
	AnnotationGeneration = "locust.io/generation"
	// BackoffLimit is the number of retries before marking a job as failed.
	BackoffLimit       = 0
	MasterReplicaCount = 1
)

const (
	MetricsExporterContainerName = "locust-metrics-exporter"
	LibVolumeName                = locustv2.LibVolumeName
)

const (
	ExporterURIEnvVar  = "LOCUST_EXPORTER_URI"
	ExporterPortEnvVar = "LOCUST_EXPORTER_WEB_LISTEN_ADDRESS"
)

const (
	EnvKafkaBootstrapServers = "KAFKA_BOOTSTRAP_SERVERS"
	EnvKafkaSecurityEnabled  = "KAFKA_SECURITY_ENABLED"
	EnvKafkaSecurityProtocol = "KAFKA_SECURITY_PROTOCOL_CONFIG"
	EnvKafkaSaslMechanism    = "KAFKA_SASL_MECHANISM"
	EnvKafkaSaslJaasConfig   = "KAFKA_SASL_JAAS_CONFIG"
	EnvKafkaUsername         = "KAFKA_USERNAME"
	EnvKafkaPassword         = "KAFKA_PASSWORD"
)

const (
	PortNamePrefix  = "port"
	MetricsPortName = "prometheus-metrics"
	// MetricsContainerPortName is the name for the exporter's container port.
	// Container port names are limited to 15 characters, so MetricsPortName
	// cannot be used there. The chart's PodMonitor selects this name.
	MetricsContainerPortName = "locust-metrics"
)
