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
	"encoding/json"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

func newTestLocustTest() *locustv2.LocustTest {
	return &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-test",
			Namespace: "default",
		},
		Spec: locustv2.LocustTestSpec{
			Image:           "locustio/locust:latest",
			ImagePullPolicy: corev1.PullAlways,
			Master: locustv2.MasterSpec{
				Command: "locust -f /lotest/src/test.py",
			},
			Worker: locustv2.WorkerSpec{
				Command:  "locust -f /lotest/src/test.py",
				Replicas: 3,
			},
			TestFiles: &locustv2.TestFilesConfig{
				ConfigMapRef: "my-test-configmap",
			},
		},
	}
}

func testResources(cpuRequest, memRequest, ephemeralRequest, cpuLimit, memLimit, ephemeralLimit string) corev1.ResourceRequirements {
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:              resource.MustParse(cpuRequest),
			corev1.ResourceMemory:           resource.MustParse(memRequest),
			corev1.ResourceEphemeralStorage: resource.MustParse(ephemeralRequest),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:              resource.MustParse(cpuLimit),
			corev1.ResourceMemory:           resource.MustParse(memLimit),
			corev1.ResourceEphemeralStorage: resource.MustParse(ephemeralLimit),
		},
	}
}

func newTestConfig() *config.OperatorConfig {
	return &config.OperatorConfig{
		MasterResources: testResources("250m", "128Mi", "30M", "1000m", "1024Mi", "50M"),
		WorkerResources: testResources("250m", "128Mi", "30M", "1000m", "1024Mi", "50M"),

		MetricsExporterImage:      "containersol/locust_exporter:v0.5.0",
		MetricsExporterPort:       9646,
		MetricsExporterPullPolicy: "Always",
		MetricsExporterResources:  testResources("100m", "64Mi", "20M", "200m", "96Mi", "40M"),

		KafkaBootstrapServers: "localhost:9092",
		KafkaSecurityEnabled:  false,
		KafkaSecurityProtocol: "SASL_PLAINTEXT",
		KafkaSaslMechanism:    "SCRAM-SHA-512",
	}
}

func buildMaster(t *testing.T, lt *locustv2.LocustTest, cfg *config.OperatorConfig) *batchv1.Job {
	t.Helper()
	master, err := BuildMasterJob(lt, cfg, logr.Discard())
	require.NoError(t, err)
	return master
}

// All Jobs are built from one config, and the client writes the answer of the API
// server into the Job that it creates.
func TestBuildJob_SharesNoResourcesWithConfig(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	for _, job := range []*batchv1.Job{buildMaster(t, lt, cfg), BuildWorkerJob(lt, cfg, "", logr.Discard())} {
		pod := job.Spec.Template.Spec
		for _, container := range append(pod.InitContainers, pod.Containers...) {
			for _, list := range []corev1.ResourceList{container.Resources.Requests, container.Resources.Limits} {
				require.NotEmpty(t, list, container.Name)
				list[corev1.ResourceCPU] = resource.MustParse("99")
				list["example.com/gpu"] = resource.MustParse("1")
			}
		}
	}

	assert.Equal(t, newTestConfig(), cfg)
}

func TestBuildMasterJob_InvalidThresholds(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Thresholds = &locustv2.ThresholdsConfig{FailureRatio: "1"} // no percentage
	_, err := BuildMasterJob(lt, newTestConfig(), logr.Discard())
	assert.Error(t, err)
}

// OpenTelemetry replaces the metrics exporter, not the thresholds.
func TestBuildMasterJob_ThresholdsWithOpenTelemetry(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{Enabled: true, Endpoint: "http://collector:4317"}}
	lt.Spec.Thresholds = &locustv2.ThresholdsConfig{FailureRatio: "1%"}
	master := buildMaster(t, lt, newTestConfig())
	assert.True(t, thresholds.HasScript(&corev1.Pod{Spec: master.Spec.Template.Spec}))
	assert.Equal(t, thresholds.Limits{"failureRatio": 0.01}, thresholds.LimitsOf(master))
}

func TestBuildJobs_KafkaCredentialsSecret(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()
	cfg.KafkaUsername = "plain-user"
	cfg.KafkaPassword = "plain-pass"
	cfg.KafkaCredentialsSecret = "kafka-credentials"
	cfg.KafkaUsernameKey = "username"
	cfg.KafkaPasswordKey = "password"

	for _, job := range []*batchv1.Job{
		buildMaster(t, lt, cfg),
		BuildWorkerJob(lt, cfg, "", logr.Discard()),
	} {
		manifest, err := json.Marshal(job)
		require.NoError(t, err)
		assert.Contains(t, string(manifest), `"secretKeyRef":{"name":"kafka-credentials","key":"password"}`)
		assert.NotContains(t, string(manifest), "plain-user")
		assert.NotContains(t, string(manifest), "plain-pass")
	}
}

// An empty section of the spec changes nothing. In particular it leaves no fields
// with empty values in the Jobs.
func TestBuild_EmptySections(t *testing.T) {
	cfg := newTestConfig()
	none := &locustv2.LocustTest{}

	for name, spec := range map[string]locustv2.LocustTestSpec{
		"testFiles":               {TestFiles: &locustv2.TestFilesConfig{}},
		"scheduling":              {Scheduling: &locustv2.SchedulingConfig{}},
		"scheduling.nodeSelector": {Scheduling: &locustv2.SchedulingConfig{NodeSelector: map[string]string{}}},
		"env":                     {Env: &locustv2.EnvConfig{}},
		"env.variables":           {Env: &locustv2.EnvConfig{Variables: []corev1.EnvVar{}}},
		"env.secretMounts":        {Env: &locustv2.EnvConfig{SecretMounts: []locustv2.SecretMount{}}},
		"security":                {Security: &locustv2.SecurityConfig{}},
		"observability":           {Observability: &locustv2.ObservabilityConfig{}},
		"openTelemetry disabled": {Observability: &locustv2.ObservabilityConfig{
			OpenTelemetry: &locustv2.OpenTelemetryConfig{Enabled: false, Endpoint: "collector:4317"}}},
	} {
		t.Run(name, func(t *testing.T) {
			lt := &locustv2.LocustTest{Spec: spec}
			assert.Equal(t, buildMaster(t, none, cfg), buildMaster(t, lt, cfg))
			assert.Equal(t, BuildWorkerJob(none, cfg, "", logr.Discard()), BuildWorkerJob(lt, cfg, "", logr.Discard()))
			assert.Equal(t, BuildMasterService(none, cfg), BuildMasterService(lt, cfg))
		})
	}
}

func TestBuildWorkerJob_MasterIP(t *testing.T) {
	for _, ip := range []string{"10.96.0.7", "fd00::7"} {
		worker := BuildWorkerJob(newTestLocustTest(), newTestConfig(), ip, logr.Discard())
		assert.Equal(t, []corev1.HostAlias{{IP: ip, Hostnames: []string{"my-test-master"}}}, worker.Spec.Template.Spec.HostAliases)
		assert.Equal(t, ip, MasterIP(worker, "my-test-master"))
	}
	for _, noIP := range []string{"", corev1.ClusterIPNone} {
		worker := BuildWorkerJob(newTestLocustTest(), newTestConfig(), noIP, logr.Discard())
		assert.Nil(t, worker.Spec.Template.Spec.HostAliases)
		assert.Empty(t, MasterIP(worker, "my-test-master"))
	}
}

// Requests or limits of a test replace the defaults completely: the two are not merged.
func TestBuildResources_OnlyRequestsOrLimits(t *testing.T) {
	cfg := newTestConfig()
	cpu := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("3")}

	for _, own := range []corev1.ResourceRequirements{{Requests: cpu}, {Limits: cpu}} {
		lt := newTestLocustTest()
		lt.Spec.Master.Resources = own
		assert.Equal(t, own, buildResources(lt, cfg, Master))
		assert.Equal(t, cfg.WorkerResources, buildResources(lt, cfg, Worker))

		lt = newTestLocustTest()
		lt.Spec.Worker.Resources = own
		assert.Equal(t, cfg.MasterResources, buildResources(lt, cfg, Master))
		assert.Equal(t, own, buildResources(lt, cfg, Worker))
	}
}

func TestBuildJob_AffinityAndTolerationsSwitchedOff(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Affinity:    &corev1.Affinity{PodAntiAffinity: &corev1.PodAntiAffinity{}},
		Tolerations: []corev1.Toleration{{Operator: corev1.TolerationOpExists}},
	}
	cfg := newTestConfig()

	cfg.EnableAffinityCRInjection, cfg.EnableTolerationsCRInjection = false, true
	pod := buildMaster(t, lt, cfg).Spec.Template.Spec
	assert.Nil(t, pod.Affinity)
	assert.Equal(t, lt.Spec.Scheduling.Tolerations, pod.Tolerations)

	cfg.EnableAffinityCRInjection, cfg.EnableTolerationsCRInjection = true, false
	pod = buildMaster(t, lt, cfg).Spec.Template.Spec
	assert.Equal(t, lt.Spec.Scheduling.Affinity, pod.Affinity)
	assert.Nil(t, pod.Tolerations)
}

func TestBuildRuntimeClassName_NoRuntimeClass(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()
	assert.Nil(t, buildRuntimeClassName(lt, cfg))

	// An empty name in the test opts out of the default of the operator
	cfg.DefaultRuntimeClassName = "gvisor"
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{RuntimeClassName: ptr.To("")}
	assert.Nil(t, buildRuntimeClassName(lt, cfg))
}

func TestBuildRuntimeClassName_CopiesName(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{RuntimeClassName: ptr.To("gvisor")}

	got := buildRuntimeClassName(lt, newTestConfig())

	assert.Equal(t, ptr.To("gvisor"), got)
	assert.NotSame(t, lt.Spec.Scheduling.RuntimeClassName, got)
}

// Without RestartPolicy: Always, the exporter is an init container that never ends,
// so Locust does not start. The pod health check relies on IsNativeSidecar to ignore
// that the exporter is stopped at the end.
func TestIsNativeSidecar(t *testing.T) {
	exporter := buildMetricsExporterSidecar(newTestConfig())
	assert.True(t, IsNativeSidecar(exporter))

	exporter.RestartPolicy = nil
	assert.False(t, IsNativeSidecar(exporter))
	exporter.RestartPolicy = ptr.To(corev1.ContainerRestartPolicyNever)
	assert.False(t, IsNativeSidecar(exporter))
}

// The API server rejects names of container ports that are longer than 15 characters.
func TestMetricsContainerPortName(t *testing.T) {
	assert.Empty(t, validation.IsValidPortName(metricsContainerPortName))
}
