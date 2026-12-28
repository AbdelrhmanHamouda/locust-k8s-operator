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
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MasterPort is where the master listens for workers.
const MasterPort = 5557

// MasterSpec defines master node configuration.
type MasterSpec struct {
	// Command is the base command for the master node.
	// The operator appends: --master --master-port=5557 --expect-workers=N
	// --enable-rebalancing --only-summary, and unless you turn them off
	// --autostart --autoquit 60.
	// +kubebuilder:validation:Required
	Command string `json:"command"`

	// Resources defines resource requests and limits for the master pod.
	// +optional
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// Labels for the master pod.
	// +optional
	Labels map[string]string `json:"labels,omitempty"`

	// Annotations for the master pod.
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// Autostart enables the --autostart flag to start the test automatically.
	// +optional
	// +kubebuilder:default=true
	Autostart *bool `json:"autostart,omitempty"`

	// Autoquit configuration for automatic test termination.
	// +optional
	Autoquit *AutoquitConfig `json:"autoquit,omitempty"`

	// ExtraArgs are additional CLI arguments appended to the command.
	// +optional
	ExtraArgs []string `json:"extraArgs,omitempty"`
}

// AutoquitConfig defines autoquit behavior for the master.
type AutoquitConfig struct {
	// Enabled enables the --autoquit flag.
	// +kubebuilder:default=true
	Enabled bool `json:"enabled"`

	// Timeout in seconds after test completion before quitting.
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:default=60
	Timeout int32 `json:"timeout,omitempty"`
}

// WorkerSpec defines worker node configuration.
type WorkerSpec struct {
	// Command is the base command for worker nodes.
	// The operator appends: --worker --master-host=<service> --master-port=5557
	// +kubebuilder:validation:Required
	Command string `json:"command"`

	// Replicas is the number of worker pods to create.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=500
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Worker Replicas",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:number"}
	Replicas int32 `json:"replicas"`

	// Resources defines resource requests and limits for worker pods.
	// +optional
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// Labels for worker pods.
	// +optional
	Labels map[string]string `json:"labels,omitempty"`

	// Annotations for worker pods.
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// ExtraArgs are additional CLI arguments appended to the command.
	// +optional
	ExtraArgs []string `json:"extraArgs,omitempty"`

	// Startup defines when the workers start. By default they start together with
	// the master.
	// +optional
	Startup *WorkerStartupConfig `json:"startup,omitempty"`
}

// StartupPolicy says when the workers of a test start.
type StartupPolicy string

const (
	// StartupPolicyParallel starts the workers together with the master.
	StartupPolicyParallel StartupPolicy = "Parallel"
	// StartupPolicyMasterReady starts the workers once the master pod is ready,
	// which means that the master accepts connections.
	StartupPolicyMasterReady StartupPolicy = "MasterReady"
)

// DefaultStartupTimeout is how long workers wait for the master if the test
// does not say so.
const DefaultStartupTimeout = 5 * time.Minute

// WorkerStartupConfig defines when the workers of a test start.
// +kubebuilder:validation:XValidation:rule="!has(self.timeout) || (has(self.policy) && self.policy == 'MasterReady')",message="timeout needs the policy MasterReady"
type WorkerStartupConfig struct {
	// Policy is Parallel to start the workers together with the master, or
	// MasterReady to start them once the master accepts connections.
	// +optional
	// +kubebuilder:validation:Enum=Parallel;MasterReady
	// +kubebuilder:default=Parallel
	Policy StartupPolicy `json:"policy,omitempty"`

	// Timeout is how long the workers wait for the master, 5m by default. It can
	// only be set with the policy MasterReady. It counts from the start of the master
	// container. The workers start when it has passed, even if the master is not
	// ready.
	// +optional
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^([0-9]+(\.[0-9]+)?(h|m|s|ms|us|µs|ns))+$`
	// +kubebuilder:validation:XValidation:rule="duration(self) > duration('0s')",message="must be greater than 0"
	Timeout *metav1.Duration `json:"timeout,omitempty"`
}

// WaitsForMaster reports whether the workers start only once the master is ready.
func (w *WorkerSpec) WaitsForMaster() bool {
	return w.Startup != nil && w.Startup.Policy == StartupPolicyMasterReady
}

// TestFilesConfig defines test file mounting configuration.
type TestFilesConfig struct {
	// ConfigMapRef is the name of the ConfigMap containing locustfile(s).
	// +optional
	ConfigMapRef string `json:"configMapRef,omitempty"`

	// LibConfigMapRef is the name of the ConfigMap containing library files. The test
	// script can import them: the operator sets PYTHONPATH to LibMountPath, unless
	// env.variables has a PYTHONPATH.
	// +optional
	LibConfigMapRef string `json:"libConfigMapRef,omitempty"`

	// SrcMountPath is the mount path for test files.
	// +optional
	// +kubebuilder:default="/lotest/src"
	SrcMountPath string `json:"srcMountPath,omitempty"`

	// LibMountPath is the mount path for library files.
	// +optional
	// +kubebuilder:default="/opt/locust/lib"
	LibMountPath string `json:"libMountPath,omitempty"`
}

// Default mount paths of the test files. They cannot be used for secret mounts.
const (
	DefaultSrcMountPath = "/lotest/src"
	DefaultLibMountPath = "/opt/locust/lib"
)

// MountPaths returns where the test files and the library files are mounted.
func (t *TestFilesConfig) MountPaths() (src, lib string) {
	return cmp.Or(t.SrcMountPath, DefaultSrcMountPath), cmp.Or(t.LibMountPath, DefaultLibMountPath)
}

// SchedulingConfig defines pod scheduling configuration.
type SchedulingConfig struct {
	// Affinity rules for pod scheduling.
	// +optional
	Affinity *corev1.Affinity `json:"affinity,omitempty"`

	// Tolerations for pod scheduling.
	// +optional
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`

	// NodeSelector for pod scheduling.
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// RuntimeClassName sets the pod spec runtimeClassName (e.g. gvisor) for master and worker pods.
	// Omit the field to inherit the operator-wide default (DEFAULT_RUNTIME_CLASS_NAME). Set it to
	// the empty string to explicitly opt out of that default and use the cluster default runtime.
	// +optional
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^$|^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`
	RuntimeClassName *string `json:"runtimeClassName,omitempty"`
}

// EnvConfig defines environment variable injection configuration.
type EnvConfig struct {
	// ConfigMapRefs injects all keys from ConfigMaps as environment variables.
	// +optional
	ConfigMapRefs []ConfigMapEnvSource `json:"configMapRefs,omitempty"`

	// SecretRefs injects all keys from Secrets as environment variables.
	// +optional
	SecretRefs []SecretEnvSource `json:"secretRefs,omitempty"`

	// Variables defines specific environment variables.
	// +optional
	Variables []corev1.EnvVar `json:"variables,omitempty"`

	// SecretMounts mounts secrets as files in the container.
	// +optional
	SecretMounts []SecretMount `json:"secretMounts,omitempty"`
}

// ConfigMapEnvSource defines a ConfigMap environment source.
type ConfigMapEnvSource struct {
	// Name of the ConfigMap.
	// +kubebuilder:validation:Required
	Name string `json:"name"`

	// Prefix to add to all keys when injecting as env vars.
	// +optional
	Prefix string `json:"prefix,omitempty"`
}

// SecretEnvSource defines a Secret environment source.
type SecretEnvSource struct {
	// Name of the Secret.
	// +kubebuilder:validation:Required
	Name string `json:"name"`

	// Prefix to add to all keys when injecting as env vars.
	// +optional
	Prefix string `json:"prefix,omitempty"`
}

// SecretMount defines a secret file mount.
type SecretMount struct {
	// Name of the secret to mount.
	// +kubebuilder:validation:Required
	Name string `json:"name"`

	// MountPath is the path where the secret should be mounted.
	// +kubebuilder:validation:Required
	MountPath string `json:"mountPath"`

	// ReadOnly mounts the secret as read-only.
	// +optional
	// +kubebuilder:default=true
	ReadOnly bool `json:"readOnly,omitempty"`
}

// TargetedVolumeMount extends VolumeMount with target pod selection.
type TargetedVolumeMount struct {
	corev1.VolumeMount `json:",inline"`

	// Target specifies which pods receive this mount.
	// +optional
	// +kubebuilder:validation:Enum=master;worker;both
	// +kubebuilder:default=both
	Target string `json:"target,omitempty"`
}

// SecurityConfig defines security context configuration for managed pods.
type SecurityConfig struct {
	// PodSecurityContext applies to all containers in the pod.
	// When set, this completely overrides the operator's default PodSecurityContext.
	// When unset, the operator applies a minimal default (SeccompProfile: RuntimeDefault).
	// On OpenShift, leave this unset or configure it to comply with your SCC.
	// +optional
	PodSecurityContext *corev1.PodSecurityContext `json:"podSecurityContext,omitempty"`

	// ContainerSecurityContext applies to the Locust container.
	// When set, this is applied to the main locust container in each pod.
	// +optional
	ContainerSecurityContext *corev1.SecurityContext `json:"containerSecurityContext,omitempty"`
}

// ObservabilityConfig defines observability settings.
type ObservabilityConfig struct {
	// OpenTelemetry configuration for native Locust OTel integration.
	// +optional
	OpenTelemetry *OpenTelemetryConfig `json:"openTelemetry,omitempty"`
}

// OpenTelemetryConfig defines OpenTelemetry integration settings.
type OpenTelemetryConfig struct {
	// Enabled enables OpenTelemetry integration.
	// When true, adds --otel flag to Locust command.
	// +kubebuilder:default=false
	Enabled bool `json:"enabled"`

	// Endpoint is the URL of the OTel collector (e.g., "http://otel-collector:4317").
	// Required when Enabled is true.
	// +optional
	Endpoint string `json:"endpoint,omitempty"`

	// Protocol for OTel export.
	// +optional
	// +kubebuilder:validation:Enum=grpc;http/protobuf
	// +kubebuilder:default=grpc
	Protocol string `json:"protocol,omitempty"`

	// Insecure connects to the collector without TLS. It only applies to the grpc
	// protocol and an endpoint without a scheme.
	// +optional
	// +kubebuilder:default=false
	Insecure bool `json:"insecure,omitempty"`

	// ExtraEnvVars for additional OTel SDK configuration.
	// +optional
	ExtraEnvVars map[string]string `json:"extraEnvVars,omitempty"`
}

// EnabledOTel returns the OpenTelemetry configuration, or nil if it is not enabled.
func (lt *LocustTest) EnabledOTel() *OpenTelemetryConfig {
	if o := lt.Spec.Observability; o != nil && o.OpenTelemetry != nil && o.OpenTelemetry.Enabled {
		return o.OpenTelemetry
	}
	return nil
}

// ThresholdsConfig defines the limits that the results of a test have to stay
// within. They apply to all requests of the test together. A value that is equal
// to its limit passes.
// +kubebuilder:validation:MinProperties=1
type ThresholdsConfig struct {
	// P50 is the limit for the median response time, for example 200ms.
	// +optional
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^([0-9]+(\.[0-9]+)?(h|m|s|ms))+$`
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1ms')",message="must be at least 1ms"
	P50 *metav1.Duration `json:"p50,omitempty"`

	// P95 is the limit for the 95th percentile of the response time, for example
	// 500ms.
	// +optional
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^([0-9]+(\.[0-9]+)?(h|m|s|ms))+$`
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1ms')",message="must be at least 1ms"
	P95 *metav1.Duration `json:"p95,omitempty"`

	// P99 is the limit for the 99th percentile of the response time, for example
	// 1.5s.
	// +optional
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^([0-9]+(\.[0-9]+)?(h|m|s|ms))+$`
	// +kubebuilder:validation:XValidation:rule="duration(self) >= duration('1ms')",message="must be at least 1ms"
	P99 *metav1.Duration `json:"p99,omitempty"`

	// FailureRatio is the limit for the share of requests that failed, as a
	// percentage from 0% to 100% with up to 4 decimals, for example 1% or 0.5%.
	// Without it, failed requests alone do not fail the test.
	// +optional
	// +kubebuilder:validation:Pattern=`^(100(\.0{1,4})?|[0-9]{1,2}(\.[0-9]{1,4})?)%$`
	FailureRatio string `json:"failureRatio,omitempty"`
}

// DurationLimit is one of the limits for the response time.
// +kubebuilder:object:generate=false
type DurationLimit struct {
	Name  string
	Value *metav1.Duration
}

// Durations returns the limits for the response time, also those that are not
// set, in the order of the API.
func (t *ThresholdsConfig) Durations() []DurationLimit {
	return []DurationLimit{{"p50", t.P50}, {"p95", t.P95}, {"p99", t.P99}}
}

// ParsePercentage returns the ratio that a string such as "1.5%" stands for.
func ParsePercentage(text string) (float64, error) {
	number, isPercentage := strings.CutSuffix(text, "%")
	// Moving the decimal point gives the same number as a division of the
	// counts. Dividing the result by 100 would not always do so.
	ratio, err := strconv.ParseFloat(number+"e-2", 64)
	if !isPercentage || err != nil || !(ratio >= 0 && ratio <= 1) {
		return 0, fmt.Errorf("%q is not a percentage from 0%% to 100%%", text)
	}
	return ratio, nil
}

// TestResults are the figures of a finished test, over all of its requests.
type TestResults struct {
	// Requests is the number of requests.
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Requests",xDescriptors={"urn:alm:descriptor:text"}
	Requests int64 `json:"requests"`

	// Failures is the number of requests that failed.
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Failed Requests",xDescriptors={"urn:alm:descriptor:text"}
	Failures int64 `json:"failures"`

	// FailureRatio is the share of requests that failed, for example 0.12%.
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Failure Ratio",xDescriptors={"urn:alm:descriptor:text"}
	FailureRatio string `json:"failureRatio"`

	// RequestsPerSecond is the average over the whole test, for example 160.7.
	RequestsPerSecond string `json:"requestsPerSecond"`

	// P50Milliseconds is the median response time. Like the other two, it is not set
	// if no request had a response time.
	// +optional
	P50Milliseconds *int64 `json:"p50Milliseconds,omitempty"`

	// P95Milliseconds is the 95th percentile of the response time.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="95th Percentile (ms)",xDescriptors={"urn:alm:descriptor:text"}
	P95Milliseconds *int64 `json:"p95Milliseconds,omitempty"`

	// P99Milliseconds is the 99th percentile of the response time.
	// +optional
	P99Milliseconds *int64 `json:"p99Milliseconds,omitempty"`
}

// LocustTestStatus defines the observed state of LocustTest.
type LocustTestStatus struct {
	// Phase is the current lifecycle phase of the test.
	// +kubebuilder:validation:Enum=Pending;Running;Succeeded;Failed
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Phase",xDescriptors={"urn:alm:descriptor:io.kubernetes.phase"}
	Phase Phase `json:"phase,omitempty"`

	// ObservedGeneration is the most recent generation observed by the controller.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// ExpectedWorkers is the number of workers expected to connect.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Expected Workers",xDescriptors={"urn:alm:descriptor:text"}
	ExpectedWorkers int32 `json:"expectedWorkers,omitempty"`

	// ConnectedWorkers is the number of worker pods that became ready, from the
	// status of the worker Job. It does not go down when workers end, so a
	// finished test still shows how many there were. The operator cannot see
	// whether a worker has connected to the Locust master.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Connected Workers",xDescriptors={"urn:alm:descriptor:text"}
	ConnectedWorkers int32 `json:"connectedWorkers,omitempty"`

	// StartTime is when the test started.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Start Time",xDescriptors={"urn:alm:descriptor:timestamp"}
	StartTime *metav1.Time `json:"startTime,omitempty"`

	// CompletionTime is when the test completed.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Completion Time",xDescriptors={"urn:alm:descriptor:timestamp"}
	CompletionTime *metav1.Time `json:"completionTime,omitempty"`

	// Results has the figures of a finished test. It is only filled for tests with
	// thresholds, and not if the master pod could not be read.
	// +optional
	Results *TestResults `json:"results,omitempty"`

	// Conditions represent the latest available observations of the test's state.
	// +optional
	// +patchMergeKey=type
	// +patchStrategy=merge
	// +listType=map
	// +listMapKey=type
	// +operator-sdk:csv:customresourcedefinitions:type=status,displayName="Conditions",xDescriptors={"urn:alm:descriptor:io.kubernetes.conditions"}
	Conditions []metav1.Condition `json:"conditions,omitempty" patchStrategy:"merge" patchMergeKey:"type"`
}

// LocustTestSpec defines the desired state of LocustTest.
type LocustTestSpec struct {
	// Image is the container image for Locust pods.
	// +kubebuilder:validation:Required
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Locust Image",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:text"}
	Image string `json:"image"`

	// ImagePullPolicy for the Locust container.
	// +optional
	// +kubebuilder:validation:Enum=Always;IfNotPresent;Never
	// +kubebuilder:default=IfNotPresent
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Image Pull Policy",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:imagePullPolicy"}
	ImagePullPolicy corev1.PullPolicy `json:"imagePullPolicy,omitempty"`

	// ImagePullSecrets for pulling from private registries.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Image Pull Secrets",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	ImagePullSecrets []corev1.LocalObjectReference `json:"imagePullSecrets,omitempty"`

	// Master configuration for the master node.
	// +kubebuilder:validation:Required
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Master"
	Master MasterSpec `json:"master"`

	// Worker configuration for worker nodes.
	// +kubebuilder:validation:Required
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Worker"
	Worker WorkerSpec `json:"worker"`

	// TestFiles configuration for locustfile and library mounting.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Test Files"
	TestFiles *TestFilesConfig `json:"testFiles,omitempty"`

	// Scheduling configuration for pod placement.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Scheduling",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	Scheduling *SchedulingConfig `json:"scheduling,omitempty"`

	// Env configuration for environment variable injection.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Environment",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	Env *EnvConfig `json:"env,omitempty"`

	// Volumes to add to pods.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Volumes",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	Volumes []corev1.Volume `json:"volumes,omitempty"`

	// VolumeMounts for the locust container with target selection.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Volume Mounts",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	VolumeMounts []TargetedVolumeMount `json:"volumeMounts,omitempty"`

	// Security configuration for pod and container security contexts.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Security",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	Security *SecurityConfig `json:"security,omitempty"`

	// Observability configuration for metrics and tracing.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Observability",xDescriptors={"urn:alm:descriptor:com.tectonic.ui:advanced"}
	Observability *ObservabilityConfig `json:"observability,omitempty"`

	// Thresholds are limits for the results. The test fails if one is exceeded, if
	// no request was made, if a task raised an exception, or if the master was
	// stopped early. The master needs a -f or --locustfile argument and Locust
	// 2.11.0 or later.
	// +optional
	// +operator-sdk:csv:customresourcedefinitions:type=spec,displayName="Thresholds"
	Thresholds *ThresholdsConfig `json:"thresholds,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=lotest
// +kubebuilder:storageversion
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`,description="Current test phase"
// +kubebuilder:printcolumn:name="Workers",type=integer,JSONPath=`.spec.worker.replicas`,description="Requested worker count"
// +kubebuilder:printcolumn:name="Connected",type=integer,JSONPath=`.status.connectedWorkers`,description="Workers that became ready"
// +kubebuilder:printcolumn:name="P95(ms)",type=integer,JSONPath=`.status.results.p95Milliseconds`,description="95th percentile of the response time, for tests with thresholds",priority=1
// +kubebuilder:printcolumn:name="Failures",type=string,JSONPath=`.status.results.failureRatio`,description="Share of failed requests, for tests with thresholds",priority=1
// +kubebuilder:printcolumn:name="Image",type=string,JSONPath=`.spec.image`,priority=1
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +operator-sdk:csv:customresourcedefinitions:displayName="Locust Test",resources={{Job,v1},{Service,v1},{Pod,v1}}

// LocustTest is the Schema for the locusttests API.
type LocustTest struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   LocustTestSpec   `json:"spec,omitempty"`
	Status LocustTestStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// LocustTestList contains a list of LocustTest.
type LocustTestList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []LocustTest `json:"items"`
}

func init() {
	SchemeBuilder.Register(&LocustTest{}, &LocustTestList{})
}
