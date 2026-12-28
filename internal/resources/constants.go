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

const (
	// masterBindPort is the secondary port for master binding.
	masterBindPort = 5558
	webUIPort      = 8089
	workerPort     = 8080
)

const (
	LabelTestName = "performance-test-name"
	// LabelPodName is the label key for the pod name (used as service selector).
	LabelPodName = "performance-test-pod-name"
	// LabelTestUID is on the master pod. Its value is the UID of the LocustTest.
	LabelTestUID   = "locust.io/test-uid"
	labelManagedBy = "managed-by"
	managedByValue = "locust-k8s-operator"
	// labelAppManagedBy is the recommended Kubernetes label key for the managing
	// operator. The master Service has it, pods only have labelManagedBy.
	labelAppManagedBy = "app.kubernetes.io/managed-by"
	// labelRole is the label key for the role a resource serves in a test.
	// Its values are the OperationalMode strings.
	labelRole = "locust.io/role"
	labelApp  = "app"
)

const (
	annotationPrometheusScrape = "prometheus.io/scrape"
	annotationPrometheusPath   = "prometheus.io/path"
	annotationPrometheusPort   = "prometheus.io/port"
	metricsEndpointPath        = "/metrics"
)

const (
	// AnnotationGeneration is set on the master Job. It holds the generation of
	// the LocustTest that the Job was built from.
	AnnotationGeneration = "locust.io/generation"
	// backoffLimit is the number of retries before marking a job as failed.
	backoffLimit       = 0
	masterReplicaCount = 1
)

// Names of the volumes that the operator adds to the pods. Users cannot use them.
const (
	// SecretVolumePrefix starts the names of the volumes for env.secretMounts.
	SecretVolumePrefix = "secret-"
	// LibVolumeName is the volume for testFiles.libConfigMapRef.
	LibVolumeName = "locust-lib"
)

const MetricsExporterContainerName = "locust-metrics-exporter"

const (
	exporterURIEnvVar  = "LOCUST_EXPORTER_URI"
	exporterPortEnvVar = "LOCUST_EXPORTER_WEB_LISTEN_ADDRESS"
)

const (
	envKafkaBootstrapServers = "KAFKA_BOOTSTRAP_SERVERS"
	envKafkaSecurityEnabled  = "KAFKA_SECURITY_ENABLED"
	envKafkaSecurityProtocol = "KAFKA_SECURITY_PROTOCOL_CONFIG"
	envKafkaSaslMechanism    = "KAFKA_SASL_MECHANISM"
	envKafkaSaslJaasConfig   = "KAFKA_SASL_JAAS_CONFIG"
	envKafkaUsername         = "KAFKA_USERNAME"
	envKafkaPassword         = "KAFKA_PASSWORD"
)

const envPythonPath = "PYTHONPATH"

const (
	portNamePrefix  = "port"
	metricsPortName = "prometheus-metrics"
	// metricsContainerPortName is the name for the exporter's container port.
	// Container port names are limited to 15 characters, so metricsPortName
	// cannot be used there. The chart's PodMonitor selects this name.
	metricsContainerPortName = "locust-metrics"
)
