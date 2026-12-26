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

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

const secretTLSCertsVolumeName = "secret-tls-certs"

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
			corev1.ResourceCPU:              mustParseQuantity(cpuRequest),
			corev1.ResourceMemory:           mustParseQuantity(memRequest),
			corev1.ResourceEphemeralStorage: mustParseQuantity(ephemeralRequest),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:              mustParseQuantity(cpuLimit),
			corev1.ResourceMemory:           mustParseQuantity(memLimit),
			corev1.ResourceEphemeralStorage: mustParseQuantity(ephemeralLimit),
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

func TestBuildMasterJob(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.NotNil(t, job)
	assert.Equal(t, "my-test-master", job.Name)
	assert.Equal(t, "default", job.Namespace)
}

func TestBuildJob_Generation(t *testing.T) {
	lt := newTestLocustTest()
	lt.Generation = 12

	master := BuildMasterJob(lt, newTestConfig(), logr.Discard())
	assert.Equal(t, map[string]string{"locust.io/generation": "12"}, master.Annotations)
	assert.NotContains(t, master.Spec.Template.Annotations, "locust.io/generation")

	worker := BuildWorkerJob(lt, newTestConfig(), logr.Discard())
	assert.Empty(t, worker.Annotations)
}

func TestBuildMasterJob_Parallelism(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.NotNil(t, job.Spec.Parallelism)
	assert.Equal(t, int32(1), *job.Spec.Parallelism, "Master parallelism should always be 1")
}

func TestBuildMasterJob_Containers(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	containers := job.Spec.Template.Spec.Containers
	assert.Len(t, containers, 1, "Master should have 1 main container (locust); metrics exporter is a native sidecar")
	assert.Equal(t, "my-test-master", containers[0].Name)

	initContainers := job.Spec.Template.Spec.InitContainers
	assert.Len(t, initContainers, 1, "Master should have the metrics exporter as a native sidecar initContainer")
	assert.Equal(t, MetricsExporterContainerName, initContainers[0].Name)
}

func TestBuildMasterJob_WithTTL(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()
	ttl := int32(3600)
	cfg.TTLSecondsAfterFinished = &ttl

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.NotNil(t, job.Spec.TTLSecondsAfterFinished)
	assert.Equal(t, int32(3600), *job.Spec.TTLSecondsAfterFinished)
}

func TestBuildMasterJob_WithImagePullSecrets(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.ImagePullSecrets = []corev1.LocalObjectReference{
		{Name: "my-registry-secret"},
		{Name: "another-secret"},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	secrets := job.Spec.Template.Spec.ImagePullSecrets
	assert.Len(t, secrets, 2)
	assert.Equal(t, "my-registry-secret", secrets[0].Name)
	assert.Equal(t, "another-secret", secrets[1].Name)
}

func TestBuildMasterJob_WithLibConfigMap(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.TestFiles.LibConfigMapRef = "my-lib-configmap"
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	volumes := job.Spec.Template.Spec.Volumes
	assert.Len(t, volumes, 2, "Should have 2 volumes (configmap + lib)")

	// Check lib volume exists
	var libVolumeFound bool
	for _, v := range volumes {
		if v.Name == LibVolumeName {
			libVolumeFound = true
			assert.Equal(t, "my-lib-configmap", v.ConfigMap.Name)
		}
	}
	assert.True(t, libVolumeFound, "Lib volume should exist")

	// Check volume mounts
	container := job.Spec.Template.Spec.Containers[0]
	var libMountFound bool
	for _, m := range container.VolumeMounts {
		if m.Name == LibVolumeName {
			libMountFound = true
			assert.Equal(t, locustv2.DefaultLibMountPath, m.MountPath)
		}
	}
	assert.True(t, libMountFound, "Lib volume mount should exist")
}

func TestBuildMasterJob_Labels(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	labels := job.Spec.Template.Labels
	assert.Equal(t, "my-test", labels[LabelApp])
	assert.Equal(t, "my-test-master", labels[LabelPodName])
	assert.Equal(t, ManagedByValue, labels[LabelManagedBy])
}

func TestBuildMasterJob_Annotations(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	annotations := job.Spec.Template.Annotations
	assert.Equal(t, "true", annotations[AnnotationPrometheusScrape])
	assert.Equal(t, MetricsEndpointPath, annotations[AnnotationPrometheusPath])
	assert.Equal(t, "9646", annotations[AnnotationPrometheusPort])
}

func TestBuildWorkerJob(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	require.NotNil(t, job)
	assert.Equal(t, "my-test-worker", job.Name)
	assert.Equal(t, "default", job.Namespace)
}

func TestBuildWorkerJob_Parallelism(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Worker.Replicas = 5
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	require.NotNil(t, job.Spec.Parallelism)
	assert.Equal(t, int32(5), *job.Spec.Parallelism, "Worker parallelism should equal Worker.Replicas")
}

func TestBuildWorkerJob_Containers(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	containers := job.Spec.Template.Spec.Containers
	assert.Len(t, containers, 1, "Worker should have 1 container only")
	assert.Equal(t, "my-test-worker", containers[0].Name)
}

func TestBuildWorkerJob_NoPrometheusAnnotations(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	annotations := job.Spec.Template.Annotations
	assert.Empty(t, annotations[AnnotationPrometheusScrape])
	assert.Empty(t, annotations[AnnotationPrometheusPath])
	assert.Empty(t, annotations[AnnotationPrometheusPort])
}

func TestBuildMetricsExporterSidecar_Resources(t *testing.T) {
	resources := buildMetricsExporterSidecar(newTestConfig()).Resources

	assert.Equal(t, "100m", resources.Requests.Cpu().String())
	assert.Equal(t, "64Mi", resources.Requests.Memory().String())
	assert.Equal(t, "20M", resources.Requests.StorageEphemeral().String())
	assert.Equal(t, "200m", resources.Limits.Cpu().String())
	assert.Equal(t, "96Mi", resources.Limits.Memory().String())
	assert.Equal(t, "40M", resources.Limits.StorageEphemeral().String())
}

// All Jobs are built from one config, and the client writes the answer of the API
// server into the Job that it creates.
func TestBuildJob_SharesNoResourcesWithConfig(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	for _, job := range []*batchv1.Job{BuildMasterJob(lt, cfg, logr.Discard()), BuildWorkerJob(lt, cfg, logr.Discard())} {
		pod := job.Spec.Template.Spec
		for _, container := range append(pod.InitContainers, pod.Containers...) {
			for _, list := range []corev1.ResourceList{container.Resources.Requests, container.Resources.Limits} {
				require.NotEmpty(t, list, container.Name)
				list[corev1.ResourceCPU] = mustParseQuantity("99")
				list["example.com/gpu"] = mustParseQuantity("1")
			}
		}
	}

	assert.Equal(t, newTestConfig(), cfg)
}

func TestBuildAffinity_Disabled(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Affinity: &corev1.Affinity{
			NodeAffinity: &corev1.NodeAffinity{
				RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
					NodeSelectorTerms: []corev1.NodeSelectorTerm{
						{
							MatchExpressions: []corev1.NodeSelectorRequirement{
								{
									Key:      "node-type",
									Operator: corev1.NodeSelectorOpIn,
									Values:   []string{"performance"},
								},
							},
						},
					},
				},
			},
		},
	}
	cfg := newTestConfig()
	cfg.EnableAffinityCRInjection = false

	job := BuildMasterJob(lt, cfg, logr.Discard())

	assert.Nil(t, job.Spec.Template.Spec.Affinity, "Affinity should be nil when feature flag is disabled")
}

func TestBuildAffinity_Enabled(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Affinity: &corev1.Affinity{
			NodeAffinity: &corev1.NodeAffinity{
				RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
					NodeSelectorTerms: []corev1.NodeSelectorTerm{
						{
							MatchExpressions: []corev1.NodeSelectorRequirement{
								{
									Key:      "node-type",
									Operator: corev1.NodeSelectorOpIn,
									Values:   []string{"performance"},
								},
							},
						},
					},
				},
			},
		},
	}
	cfg := newTestConfig()
	cfg.EnableAffinityCRInjection = true

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.NotNil(t, job.Spec.Template.Spec.Affinity)
	require.NotNil(t, job.Spec.Template.Spec.Affinity.NodeAffinity)
	require.NotNil(t, job.Spec.Template.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution)

	terms := job.Spec.Template.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	require.Len(t, terms, 1)
	require.Len(t, terms[0].MatchExpressions, 1)
	assert.Equal(t, "node-type", terms[0].MatchExpressions[0].Key)
	assert.Equal(t, corev1.NodeSelectorOpIn, terms[0].MatchExpressions[0].Operator)
	assert.Contains(t, terms[0].MatchExpressions[0].Values, "performance")
}

func TestBuildTolerations_Disabled(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Tolerations: []corev1.Toleration{
			{
				Key:      "dedicated",
				Operator: corev1.TolerationOpEqual,
				Value:    "performance",
				Effect:   corev1.TaintEffectNoSchedule,
			},
		},
	}
	cfg := newTestConfig()
	cfg.EnableTolerationsCRInjection = false

	job := BuildMasterJob(lt, cfg, logr.Discard())

	assert.Nil(t, job.Spec.Template.Spec.Tolerations, "Tolerations should be nil when feature flag is disabled")
}

func TestBuildTolerations_Enabled(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Tolerations: []corev1.Toleration{
			{
				Key:      "dedicated",
				Operator: corev1.TolerationOpEqual,
				Value:    "performance",
				Effect:   corev1.TaintEffectNoSchedule,
			},
		},
	}
	cfg := newTestConfig()
	cfg.EnableTolerationsCRInjection = true

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.Len(t, job.Spec.Template.Spec.Tolerations, 1)
	assert.Equal(t, "dedicated", job.Spec.Template.Spec.Tolerations[0].Key)
	assert.Equal(t, corev1.TolerationOpEqual, job.Spec.Template.Spec.Tolerations[0].Operator)
	assert.Equal(t, "performance", job.Spec.Template.Spec.Tolerations[0].Value)
	assert.Equal(t, corev1.TaintEffectNoSchedule, job.Spec.Template.Spec.Tolerations[0].Effect)
}

func TestBuildTolerations_ExistsOperator(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Tolerations: []corev1.Toleration{
			{
				Key:      "node.kubernetes.io/not-ready",
				Operator: corev1.TolerationOpExists,
				Effect:   corev1.TaintEffectNoExecute,
			},
		},
	}
	cfg := newTestConfig()
	cfg.EnableTolerationsCRInjection = true

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.Len(t, job.Spec.Template.Spec.Tolerations, 1)
	assert.Equal(t, corev1.TolerationOpExists, job.Spec.Template.Spec.Tolerations[0].Operator)
	assert.Empty(t, job.Spec.Template.Spec.Tolerations[0].Value, "Value should be empty for Exists operator")
}

// nodeSelector is plumbed straight from the CR onto both pod specs with no
// feature flag guarding it (unlike affinity and tolerations). Nothing else
// asserts it reaches the pod, so a dropped assignment would
// silently schedule load-test pods on the wrong nodes.
func TestBuildNodeSelector_AppliedToBothPodSpecs(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		NodeSelector: map[string]string{
			"node-type":                   "performance",
			"topology.kubernetes.io/zone": "us-west-2a",
		},
	}
	cfg := newTestConfig()

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	for name, job := range map[string]*batchv1.Job{"master": master, "worker": worker} {
		selector := job.Spec.Template.Spec.NodeSelector
		require.Len(t, selector, 2, "%s pod should carry both node selector entries", name)
		assert.Equal(t, "performance", selector["node-type"], "%s pod", name)
		assert.Equal(t, "us-west-2a", selector["topology.kubernetes.io/zone"], "%s pod", name)
	}
}

// An empty or absent nodeSelector must leave the field unset rather than
// serialize an empty map, which would otherwise show up as spurious drift on
// every generated Job.
func TestBuildNodeSelector_UnsetLeavesFieldNil(t *testing.T) {
	tests := []struct {
		name       string
		scheduling *locustv2.SchedulingConfig
	}{
		{name: "nil scheduling", scheduling: nil},
		{name: "scheduling without nodeSelector", scheduling: &locustv2.SchedulingConfig{}},
		{name: "explicitly empty nodeSelector", scheduling: &locustv2.SchedulingConfig{NodeSelector: map[string]string{}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newTestLocustTest()
			lt.Spec.Scheduling = tt.scheduling
			cfg := newTestConfig()

			assert.Nil(t, BuildMasterJob(lt, cfg, logr.Discard()).Spec.Template.Spec.NodeSelector)
			assert.Nil(t, BuildWorkerJob(lt, cfg, logr.Discard()).Spec.Template.Spec.NodeSelector)
		})
	}
}

// nodeSelector is intentionally not gated by the affinity/toleration feature
// flags. Regression guard: wiring it behind EnableAffinityCRInjection would
// make every existing CR's nodeSelector stop taking effect on upgrade.
func TestBuildNodeSelector_NotGatedByInjectionFlags(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		NodeSelector: map[string]string{"node-type": "performance"},
	}
	cfg := newTestConfig()
	cfg.EnableAffinityCRInjection = false
	cfg.EnableTolerationsCRInjection = false

	job := BuildMasterJob(lt, cfg, logr.Discard())

	assert.Equal(t, "performance", job.Spec.Template.Spec.NodeSelector["node-type"],
		"nodeSelector must apply regardless of the affinity/toleration injection flags")
}

func TestBuildRuntimeClassName_FromCR(t *testing.T) {
	gvisor := "gvisor"
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		RuntimeClassName: &gvisor,
	}
	cfg := newTestConfig() // no operator default

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	require.NotNil(t, master.Spec.Template.Spec.RuntimeClassName)
	assert.Equal(t, "gvisor", *master.Spec.Template.Spec.RuntimeClassName)
	require.NotNil(t, worker.Spec.Template.Spec.RuntimeClassName)
	assert.Equal(t, "gvisor", *worker.Spec.Template.Spec.RuntimeClassName)
}

func TestBuildRuntimeClassName_FromOperatorDefault(t *testing.T) {
	lt := newTestLocustTest() // no scheduling config
	cfg := newTestConfig()
	cfg.DefaultRuntimeClassName = "kata"

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	require.NotNil(t, master.Spec.Template.Spec.RuntimeClassName)
	assert.Equal(t, "kata", *master.Spec.Template.Spec.RuntimeClassName)
	require.NotNil(t, worker.Spec.Template.Spec.RuntimeClassName)
	assert.Equal(t, "kata", *worker.Spec.Template.Spec.RuntimeClassName)
}

func TestBuildRuntimeClassName_CRPrecedenceOverDefault(t *testing.T) {
	gvisor := "gvisor"
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		RuntimeClassName: &gvisor,
	}
	cfg := newTestConfig()
	cfg.DefaultRuntimeClassName = "kata" // must be overridden by the CR value

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	require.NotNil(t, master.Spec.Template.Spec.RuntimeClassName)
	assert.Equal(t, "gvisor", *master.Spec.Template.Spec.RuntimeClassName)
	require.NotNil(t, worker.Spec.Template.Spec.RuntimeClassName)
	assert.Equal(t, "gvisor", *worker.Spec.Template.Spec.RuntimeClassName)
}

func TestBuildRuntimeClassName_NilScheduling(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = nil
	cfg := newTestConfig() // no operator default

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	assert.Nil(t, master.Spec.Template.Spec.RuntimeClassName, "RuntimeClassName should be nil when scheduling is nil and no default is set")
	assert.Nil(t, worker.Spec.Template.Spec.RuntimeClassName, "RuntimeClassName should be nil when scheduling is nil and no default is set")
}

func TestBuildRuntimeClassName_Unset(t *testing.T) {
	lt := newTestLocustTest()
	// Scheduling present but runtimeClassName omitted.
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{}
	cfg := newTestConfig() // no operator default

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	assert.Nil(t, master.Spec.Template.Spec.RuntimeClassName, "RuntimeClassName should be nil when unset and no default is set")
	assert.Nil(t, worker.Spec.Template.Spec.RuntimeClassName, "RuntimeClassName should be nil when unset and no default is set")
}

func TestBuildRuntimeClassName_EmptyStringOptsOutOfDefault(t *testing.T) {
	empty := ""
	lt := newTestLocustTest()
	// An explicitly empty value means "use the cluster default runtime" and must not fall back
	// to the operator-wide default.
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		RuntimeClassName: &empty,
	}
	cfg := newTestConfig()
	cfg.DefaultRuntimeClassName = "gvisor"

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	assert.Nil(t, master.Spec.Template.Spec.RuntimeClassName, "explicit empty runtimeClassName must opt out of the operator default")
	assert.Nil(t, worker.Spec.Template.Spec.RuntimeClassName, "explicit empty runtimeClassName must opt out of the operator default")
}

func TestBuildRuntimeClassName_DoesNotAliasCRField(t *testing.T) {
	gvisor := "gvisor"
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		RuntimeClassName: &gvisor,
	}
	cfg := newTestConfig()

	master := BuildMasterJob(lt, cfg, logr.Discard())
	worker := BuildWorkerJob(lt, cfg, logr.Discard())

	require.NotNil(t, master.Spec.Template.Spec.RuntimeClassName)
	require.NotNil(t, worker.Spec.Template.Spec.RuntimeClassName)
	assert.NotSame(t, lt.Spec.Scheduling.RuntimeClassName, master.Spec.Template.Spec.RuntimeClassName,
		"pod spec must not alias the CR field")
	assert.NotSame(t, master.Spec.Template.Spec.RuntimeClassName, worker.Spec.Template.Spec.RuntimeClassName,
		"master and worker pod specs must not share a pointer")
}

func TestBuildMasterJob_EmptyImagePullPolicy(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.ImagePullPolicy = "" // Empty should default to IfNotPresent
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	assert.Equal(t, corev1.PullIfNotPresent, container.ImagePullPolicy)
}

func TestBuildMasterJob_NoConfigMap(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.TestFiles = nil // No test files config
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	assert.Empty(t, job.Spec.Template.Spec.Volumes)
	assert.Empty(t, job.Spec.Template.Spec.Containers[0].VolumeMounts)
}

func TestBuildMasterJob_KafkaEnvVars(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()
	cfg.KafkaSecurityEnabled = true
	cfg.KafkaBootstrapServers = "kafka.example.com:9092"
	cfg.KafkaSecurityProtocol = "SASL_SSL"
	cfg.KafkaUsername = "user"
	cfg.KafkaPassword = "secret"

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	envMap := make(map[string]string)
	for _, env := range container.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "kafka.example.com:9092", envMap["KAFKA_BOOTSTRAP_SERVERS"])
	assert.Equal(t, "SASL_SSL", envMap["KAFKA_SECURITY_PROTOCOL_CONFIG"])
	assert.Equal(t, "user", envMap["KAFKA_USERNAME"])
	assert.Equal(t, "secret", envMap["KAFKA_PASSWORD"])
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
		BuildMasterJob(lt, cfg, logr.Discard()),
		BuildWorkerJob(lt, cfg, logr.Discard()),
	} {
		manifest, err := json.Marshal(job)
		require.NoError(t, err)
		assert.Contains(t, string(manifest), `"secretKeyRef":{"name":"kafka-credentials","key":"password"}`)
		assert.NotContains(t, string(manifest), "plain-user")
		assert.NotContains(t, string(manifest), "plain-pass")
	}
}

func TestBuildAffinity_NilScheduling(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = nil
	cfg := newTestConfig()
	cfg.EnableAffinityCRInjection = true

	job := BuildMasterJob(lt, cfg, logr.Discard())

	assert.Nil(t, job.Spec.Template.Spec.Affinity)
}

func TestBuildAffinity_NilAffinity(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Scheduling = &locustv2.SchedulingConfig{
		Affinity: nil,
	}
	cfg := newTestConfig()
	cfg.EnableAffinityCRInjection = true

	job := BuildMasterJob(lt, cfg, logr.Discard())

	assert.Nil(t, job.Spec.Template.Spec.Affinity)
}

func TestBuildMasterJob_Completions(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Master job should not have Completions set (nil means run to completion)
	assert.Nil(t, job.Spec.Completions)
}

func TestBuildMasterJob_BackoffLimit(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.NotNil(t, job.Spec.BackoffLimit)
	assert.Equal(t, int32(0), *job.Spec.BackoffLimit)
}

func TestBuildMasterJob_WithEnvConfigMapRef(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		ConfigMapRefs: []locustv2.ConfigMapEnvSource{
			{Name: "app-config", Prefix: "APP_"},
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	require.Len(t, container.EnvFrom, 1)
	assert.NotNil(t, container.EnvFrom[0].ConfigMapRef)
	assert.Equal(t, "app-config", container.EnvFrom[0].ConfigMapRef.Name)
	assert.Equal(t, "APP_", container.EnvFrom[0].Prefix)
}

func TestBuildMasterJob_WithEnvSecretRef(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		SecretRefs: []locustv2.SecretEnvSource{
			{Name: "api-credentials"},
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	require.Len(t, container.EnvFrom, 1)
	assert.NotNil(t, container.EnvFrom[0].SecretRef)
	assert.Equal(t, "api-credentials", container.EnvFrom[0].SecretRef.Name)
}

func TestBuildMasterJob_WithEnvVariables(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		Variables: []corev1.EnvVar{
			{Name: "TARGET_HOST", Value: "https://example.com"},
			{Name: "LOG_LEVEL", Value: "DEBUG"},
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	envMap := make(map[string]string)
	for _, env := range container.Env {
		envMap[env.Name] = env.Value
	}

	// User vars should be present
	assert.Equal(t, "https://example.com", envMap["TARGET_HOST"])
	assert.Equal(t, "DEBUG", envMap["LOG_LEVEL"])

	// Kafka vars should still be present
	assert.Contains(t, envMap, "KAFKA_BOOTSTRAP_SERVERS")
}

func TestBuildMasterJob_WithSecretMount(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		SecretMounts: []locustv2.SecretMount{
			{Name: "tls-certs", MountPath: "/etc/locust/certs", ReadOnly: true},
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Check volume exists
	var secretVolumeFound bool
	for _, v := range job.Spec.Template.Spec.Volumes {
		if v.Name == secretTLSCertsVolumeName {
			secretVolumeFound = true
			assert.NotNil(t, v.Secret)
			assert.Equal(t, "tls-certs", v.Secret.SecretName)
		}
	}
	assert.True(t, secretVolumeFound, "Secret volume should exist")

	// Check volume mount exists
	container := job.Spec.Template.Spec.Containers[0]
	var secretMountFound bool
	for _, m := range container.VolumeMounts {
		if m.Name == secretTLSCertsVolumeName {
			secretMountFound = true
			assert.Equal(t, "/etc/locust/certs", m.MountPath)
			assert.True(t, m.ReadOnly)
		}
	}
	assert.True(t, secretMountFound, "Secret volume mount should exist")
}

func TestBuildMasterJob_EnvCombinesKafkaAndUser(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		Variables: []corev1.EnvVar{
			{Name: "USER_VAR", Value: "user-value"},
		},
	}
	cfg := newTestConfig()
	cfg.KafkaBootstrapServers = "kafka:9092"

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]

	// Should have 7 Kafka vars + 1 user var = 8 total
	assert.Len(t, container.Env, 8)

	// Kafka vars come first
	assert.Equal(t, "KAFKA_BOOTSTRAP_SERVERS", container.Env[0].Name)
	assert.Equal(t, "kafka:9092", container.Env[0].Value)

	// User var comes last
	assert.Equal(t, "USER_VAR", container.Env[7].Name)
	assert.Equal(t, "user-value", container.Env[7].Value)
}

func TestBuildWorkerJob_WithEnvConfig(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		ConfigMapRefs: []locustv2.ConfigMapEnvSource{
			{Name: "app-config"},
		},
		Variables: []corev1.EnvVar{
			{Name: "TARGET_HOST", Value: "https://example.com"},
		},
		SecretMounts: []locustv2.SecretMount{
			{Name: "tls-certs", MountPath: "/etc/certs"},
		},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]

	// EnvFrom should have ConfigMapRef
	require.Len(t, container.EnvFrom, 1)
	assert.Equal(t, "app-config", container.EnvFrom[0].ConfigMapRef.Name)

	// Env should have Kafka + user vars
	envMap := make(map[string]string)
	for _, env := range container.Env {
		envMap[env.Name] = env.Value
	}
	assert.Equal(t, "https://example.com", envMap["TARGET_HOST"])
	assert.Contains(t, envMap, "KAFKA_BOOTSTRAP_SERVERS")

	// Secret mount should exist
	var secretMountFound bool
	for _, m := range container.VolumeMounts {
		if m.Name == secretTLSCertsVolumeName {
			secretMountFound = true
		}
	}
	assert.True(t, secretMountFound)
}

// ============================================
// User Volume Tests
// ============================================

func TestBuildMasterJob_WithUserVolumes(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Volumes = []corev1.Volume{
		{Name: "results", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
		{Name: "shared", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
	}
	lt.Spec.VolumeMounts = []locustv2.TargetedVolumeMount{
		{VolumeMount: corev1.VolumeMount{Name: "results", MountPath: "/results"}, Target: "master"},
		{VolumeMount: corev1.VolumeMount{Name: "shared", MountPath: "/shared"}, Target: "both"},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Check volumes
	volumeNames := make(map[string]bool)
	for _, v := range job.Spec.Template.Spec.Volumes {
		volumeNames[v.Name] = true
	}
	assert.True(t, volumeNames["results"], "results volume should be in master")
	assert.True(t, volumeNames["shared"], "shared volume should be in master")

	// Check mounts
	container := job.Spec.Template.Spec.Containers[0]
	mountPaths := make(map[string]bool)
	for _, m := range container.VolumeMounts {
		mountPaths[m.MountPath] = true
	}
	assert.True(t, mountPaths["/results"], "results mount should be in master")
	assert.True(t, mountPaths["/shared"], "shared mount should be in master")
}

func TestBuildWorkerJob_WithUserVolumes(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Volumes = []corev1.Volume{
		{Name: "results", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
		{Name: "shared", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
		{Name: "certs", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
	}
	lt.Spec.VolumeMounts = []locustv2.TargetedVolumeMount{
		{VolumeMount: corev1.VolumeMount{Name: "results", MountPath: "/results"}, Target: "master"},
		{VolumeMount: corev1.VolumeMount{Name: "shared", MountPath: "/shared"}, Target: "both"},
		{VolumeMount: corev1.VolumeMount{Name: "certs", MountPath: "/certs"}, Target: "worker"},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	// Check volumes - worker should NOT have results
	volumeNames := make(map[string]bool)
	for _, v := range job.Spec.Template.Spec.Volumes {
		volumeNames[v.Name] = true
	}
	assert.False(t, volumeNames["results"], "results volume should NOT be in worker")
	assert.True(t, volumeNames["shared"], "shared volume should be in worker")
	assert.True(t, volumeNames["certs"], "certs volume should be in worker")

	// Check mounts
	container := job.Spec.Template.Spec.Containers[0]
	mountPaths := make(map[string]bool)
	for _, m := range container.VolumeMounts {
		mountPaths[m.MountPath] = true
	}
	assert.False(t, mountPaths["/results"], "results mount should NOT be in worker")
	assert.True(t, mountPaths["/shared"], "shared mount should be in worker")
	assert.True(t, mountPaths["/certs"], "certs mount should be in worker")
}

func TestBuildMasterJob_WithUserVolumeMounts_TargetWorker(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Volumes = []corev1.Volume{
		{Name: "worker-only", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
	}
	lt.Spec.VolumeMounts = []locustv2.TargetedVolumeMount{
		{VolumeMount: corev1.VolumeMount{Name: "worker-only", MountPath: "/worker-data"}, Target: "worker"},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Master should NOT have worker-only volume
	volumeNames := make(map[string]bool)
	for _, v := range job.Spec.Template.Spec.Volumes {
		volumeNames[v.Name] = true
	}
	assert.False(t, volumeNames["worker-only"], "worker-only volume should NOT be in master")

	// Master should NOT have worker-only mount
	container := job.Spec.Template.Spec.Containers[0]
	mountPaths := make(map[string]bool)
	for _, m := range container.VolumeMounts {
		mountPaths[m.MountPath] = true
	}
	assert.False(t, mountPaths["/worker-data"], "worker-only mount should NOT be in master")
}

func TestBuildJob_UserVolumesWithSecretVolumes(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Env = &locustv2.EnvConfig{
		SecretMounts: []locustv2.SecretMount{
			{Name: "api-keys", MountPath: "/etc/api-keys"},
		},
	}
	lt.Spec.Volumes = []corev1.Volume{
		{Name: "user-data", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
	}
	lt.Spec.VolumeMounts = []locustv2.TargetedVolumeMount{
		{VolumeMount: corev1.VolumeMount{Name: "user-data", MountPath: "/data"}, Target: "both"},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Both secret and user volumes should exist
	volumeNames := make(map[string]bool)
	for _, v := range job.Spec.Template.Spec.Volumes {
		volumeNames[v.Name] = true
	}
	assert.True(t, volumeNames["secret-api-keys"], "secret volume should exist")
	assert.True(t, volumeNames["user-data"], "user volume should exist")

	// Both mounts should exist
	container := job.Spec.Template.Spec.Containers[0]
	mountPaths := make(map[string]bool)
	for _, m := range container.VolumeMounts {
		mountPaths[m.MountPath] = true
	}
	assert.True(t, mountPaths["/etc/api-keys"], "secret mount should exist")
	assert.True(t, mountPaths["/data"], "user mount should exist")
}

// ============================================
// OTel Support Tests
// ============================================

func TestBuildMasterJob_OTelDisabled_HasSidecar(t *testing.T) {
	lt := newTestLocustTest()
	// No OTel config = disabled
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	containers := job.Spec.Template.Spec.Containers
	assert.Len(t, containers, 1, "Master should have 1 main container (locust); metrics exporter is a native sidecar")

	initContainers := job.Spec.Template.Spec.InitContainers
	assert.Len(t, initContainers, 1, "Metrics exporter should be a native sidecar (initContainer) when OTel disabled")
	assert.Equal(t, MetricsExporterContainerName, initContainers[0].Name)
}

func TestBuildMasterJob_OTelEnabled_NoSidecar(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector:4317",
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	containers := job.Spec.Template.Spec.Containers
	assert.Len(t, containers, 1, "Master should have 1 container only when OTel enabled")
	assert.Equal(t, "my-test-master", containers[0].Name)
	assert.Empty(t, job.Spec.Template.Spec.InitContainers, "No native-sidecar exporter should be added when OTel enabled")
}

func TestBuildMasterJob_NoObservability_HasSidecar(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = nil
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	containers := job.Spec.Template.Spec.Containers
	assert.Len(t, containers, 1, "Master should have 1 main container (locust) when observability is nil")

	initContainers := job.Spec.Template.Spec.InitContainers
	assert.Len(t, initContainers, 1, "Metrics exporter should be a native sidecar (initContainer) when observability is nil")
	assert.Equal(t, MetricsExporterContainerName, initContainers[0].Name)
}

func TestBuildWorkerJob_OTelEnabled_NoSidecar(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector:4317",
		},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	containers := job.Spec.Template.Spec.Containers
	assert.Len(t, containers, 1, "Worker should always have 1 container")
}

func TestBuildMasterJob_OTelEnabled_HasEnvVars(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector.monitoring:4317",
			Protocol: "grpc",
			Insecure: true,
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	envMap := make(map[string]string)
	for _, env := range container.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "otlp", envMap["OTEL_TRACES_EXPORTER"])
	assert.Equal(t, "otlp", envMap["OTEL_METRICS_EXPORTER"])
	assert.Equal(t, "otel-collector.monitoring:4317", envMap["OTEL_EXPORTER_OTLP_ENDPOINT"])
	assert.Equal(t, "grpc", envMap["OTEL_EXPORTER_OTLP_PROTOCOL"])
	assert.Equal(t, "true", envMap["OTEL_EXPORTER_OTLP_INSECURE"])
}

func TestBuildWorkerJob_OTelEnabled_HasEnvVars(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector:4317",
		},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	envMap := make(map[string]string)
	for _, env := range container.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "otlp", envMap["OTEL_TRACES_EXPORTER"])
	assert.Equal(t, "otel-collector:4317", envMap["OTEL_EXPORTER_OTLP_ENDPOINT"])
}

func TestBuildMasterJob_OTelEnabled_CommandHasFlag(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector:4317",
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	assert.Contains(t, container.Args, "--otel", "Command should include --otel flag")
}

func TestBuildWorkerJob_OTelEnabled_CommandHasFlag(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector:4317",
		},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	assert.Contains(t, container.Args, "--otel", "Command should include --otel flag")
}

func TestBuildMasterJob_OTelDisabled_CommandNoFlag(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = nil
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	assert.NotContains(t, container.Args, "--otel", "Command should NOT include --otel flag when disabled")
}

func TestBuildMasterJob_OTelEnabled_ExtraEnvVars(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Observability = &locustv2.ObservabilityConfig{
		OpenTelemetry: &locustv2.OpenTelemetryConfig{
			Enabled:  true,
			Endpoint: "otel-collector:4317",
			ExtraEnvVars: map[string]string{
				"OTEL_RESOURCE_ATTRIBUTES": "service.name=locust-load-test",
			},
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	envMap := make(map[string]string)
	for _, env := range container.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "service.name=locust-load-test", envMap["OTEL_RESOURCE_ATTRIBUTES"])
}

// ============================================
// Integration Tests - ExtraArgs and Resource Precedence
// ============================================

func TestBuildMasterJob_WithExtraArgs(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Master.ExtraArgs = []string{"--csv=results", "--users=100"}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	args := container.Args

	// Verify extraArgs are present
	assert.Contains(t, args, "--csv=results")
	assert.Contains(t, args, "--users=100")

	// Verify position: extraArgs should appear AFTER --only-summary
	onlySummaryIndex := -1
	csvIndex := -1
	for i, arg := range args {
		if arg == "--only-summary" {
			onlySummaryIndex = i
		}
		if arg == "--csv=results" {
			csvIndex = i
		}
	}
	assert.Greater(t, csvIndex, onlySummaryIndex, "extraArgs should appear after operator-managed flags")
}

func TestBuildWorkerJob_WithExtraArgs(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Worker.ExtraArgs = []string{"--csv=results"}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	args := container.Args

	// Verify extraArgs are present
	assert.Contains(t, args, "--csv=results")
}

func TestBuildMasterJob_ExtraArgsNil(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Master.ExtraArgs = nil
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	args := container.Args

	// Verify command output matches current behavior
	assert.Contains(t, args, "locust")
	assert.Contains(t, args, "--master")
	assert.Contains(t, args, "--only-summary")
	assert.NotContains(t, args, "--csv=results")
}

func TestBuildMasterJob_WithCRResources(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Master.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("500m"),
			corev1.ResourceMemory: mustParseQuantity("256Mi"),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("2000m"),
			corev1.ResourceMemory: mustParseQuantity("2Gi"),
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	resources := container.Resources

	// Verify CR resources are used exactly (complete override)
	assert.Equal(t, "500m", resources.Requests.Cpu().String())
	assert.Equal(t, "256Mi", resources.Requests.Memory().String())
	assert.Equal(t, "2", resources.Limits.Cpu().String())
	assert.Equal(t, "2Gi", resources.Limits.Memory().String())

	// Verify ephemeral storage NOT present (CR didn't specify it)
	_, hasEphemeralRequest := resources.Requests[corev1.ResourceEphemeralStorage]
	_, hasEphemeralLimit := resources.Limits[corev1.ResourceEphemeralStorage]
	assert.False(t, hasEphemeralRequest, "CR resources should not include operator defaults for unspecified fields")
	assert.False(t, hasEphemeralLimit, "CR resources should not include operator defaults for unspecified fields")
}

func TestBuildWorkerJob_WithCRResources(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Worker.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("250m"),
			corev1.ResourceMemory: mustParseQuantity("128Mi"),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("1000m"),
			corev1.ResourceMemory: mustParseQuantity("1Gi"),
		},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	resources := container.Resources

	// Verify worker CR resources are used
	assert.Equal(t, "250m", resources.Requests.Cpu().String())
	assert.Equal(t, "128Mi", resources.Requests.Memory().String())
	assert.Equal(t, "1", resources.Limits.Cpu().String())
	assert.Equal(t, "1Gi", resources.Limits.Memory().String())
}

func TestBuildMasterJob_NoCRResources_UsesDefaults(t *testing.T) {
	lt := newTestLocustTest()
	// Leave Resources empty (default)
	lt.Spec.Master.Resources = corev1.ResourceRequirements{}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	resources := container.Resources

	// Verify operator defaults are used
	assert.Equal(t, "250m", resources.Requests.Cpu().String())
	assert.Equal(t, "128Mi", resources.Requests.Memory().String())
	assert.Equal(t, "30M", resources.Requests.StorageEphemeral().String())
	assert.Equal(t, "1", resources.Limits.Cpu().String())
	assert.Equal(t, "1Gi", resources.Limits.Memory().String())
	assert.Equal(t, "50M", resources.Limits.StorageEphemeral().String())
}

func TestBuildMasterJob_CRResources_WorkerUnaffected(t *testing.T) {
	lt := newTestLocustTest()
	// Set master resources only
	lt.Spec.Master.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("500m"),
			corev1.ResourceMemory: mustParseQuantity("256Mi"),
		},
	}
	// Leave worker resources empty
	lt.Spec.Worker.Resources = corev1.ResourceRequirements{}
	cfg := newTestConfig()

	masterJob := BuildMasterJob(lt, cfg, logr.Discard())
	workerJob := BuildWorkerJob(lt, cfg, logr.Discard())

	masterContainer := masterJob.Spec.Template.Spec.Containers[0]
	workerContainer := workerJob.Spec.Template.Spec.Containers[0]

	// Master uses CR resources
	assert.Equal(t, "500m", masterContainer.Resources.Requests.Cpu().String())
	assert.Equal(t, "256Mi", masterContainer.Resources.Requests.Memory().String())

	// Worker uses operator defaults (independent)
	assert.Equal(t, "250m", workerContainer.Resources.Requests.Cpu().String())
	assert.Equal(t, "128Mi", workerContainer.Resources.Requests.Memory().String())
}

// Helper function for tests
func mustParseQuantity(s string) resource.Quantity {
	q, err := resource.ParseQuantity(s)
	if err != nil {
		panic(err)
	}
	return q
}

// ============================================
// Integration Tests - Helm Role-Specific Resources and 3-Level Precedence
// ============================================

func TestBuildMasterJob_WithHelmMasterResources(t *testing.T) {
	lt := newTestLocustTest()
	// NO CR resources (empty ResourceRequirements)
	lt.Spec.Master.Resources = corev1.ResourceRequirements{}

	cfg := newTestConfig()
	cfg.MasterResources = testResources("500m", "512Mi", "31M", "2000m", "2Gi", "51M")

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	resources := container.Resources

	// Assert container resources use master-specific values
	assert.Equal(t, "500m", resources.Requests.Cpu().String())
	assert.Equal(t, "512Mi", resources.Requests.Memory().String())
	assert.Equal(t, "2", resources.Limits.Cpu().String())
	assert.Equal(t, "2Gi", resources.Limits.Memory().String())

	assert.Equal(t, "31M", resources.Requests.StorageEphemeral().String())
	assert.Equal(t, "51M", resources.Limits.StorageEphemeral().String())
}

func TestBuildWorkerJob_WithHelmWorkerResources(t *testing.T) {
	lt := newTestLocustTest()
	// NO CR resources
	lt.Spec.Worker.Resources = corev1.ResourceRequirements{}

	cfg := newTestConfig()
	cfg.WorkerResources = testResources("300m", "256Mi", "30M", "1500m", "1536Mi", "50M")

	workerJob := BuildWorkerJob(lt, cfg, logr.Discard())
	masterJob := BuildMasterJob(lt, cfg, logr.Discard())

	workerContainer := workerJob.Spec.Template.Spec.Containers[0]
	workerResources := workerContainer.Resources

	// Verify worker-specific resources used
	assert.Equal(t, "300m", workerResources.Requests.Cpu().String())
	assert.Equal(t, "256Mi", workerResources.Requests.Memory().String())
	assert.Equal(t, "1500m", workerResources.Limits.Cpu().String())
	assert.Equal(t, "1536Mi", workerResources.Limits.Memory().String())

	// Build master job with same config, verify master does not use the worker values
	masterContainer := masterJob.Spec.Template.Spec.Containers[0]
	masterResources := masterContainer.Resources

	assert.Equal(t, "250m", masterResources.Requests.Cpu().String())
	assert.Equal(t, "128Mi", masterResources.Requests.Memory().String())
}

func TestBuildMasterJob_CROverridesHelmRoleSpecific(t *testing.T) {
	lt := newTestLocustTest()
	// Set CR resources
	lt.Spec.Master.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("1000m"),
			corev1.ResourceMemory: mustParseQuantity("1Gi"),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    mustParseQuantity("3000m"),
			corev1.ResourceMemory: mustParseQuantity("3Gi"),
		},
	}

	cfg := newTestConfig()
	cfg.MasterResources = testResources("500m", "512Mi", "30M", "2000m", "2Gi", "50M")

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	resources := container.Resources

	// Assert CR resources win (Level 1 > Level 2)
	assert.Equal(t, "1", resources.Requests.Cpu().String())
	assert.Equal(t, "1Gi", resources.Requests.Memory().String())
	assert.Equal(t, "3", resources.Limits.Cpu().String())
	assert.Equal(t, "3Gi", resources.Limits.Memory().String())
}

func TestBuildMasterJob_HelmRoleSpecific_PrecedenceOverUnified(t *testing.T) {
	lt := newTestLocustTest()
	// NO CR resources
	lt.Spec.Master.Resources = corev1.ResourceRequirements{}

	// Set only the CPU request for the master
	t.Setenv("MASTER_POD_CPU_REQUEST", "500m")
	cfg, err := config.LoadConfig()
	require.NoError(t, err)

	job := BuildMasterJob(lt, cfg, logr.Discard())

	container := job.Spec.Template.Spec.Containers[0]
	resources := container.Resources

	// Assert CPU is "500m" (from master-specific)
	assert.Equal(t, "500m", resources.Requests.Cpu().String())
	// Assert memory is "128Mi" (falls through to unified)
	assert.Equal(t, "128Mi", resources.Requests.Memory().String())
	// Assert ephemeral is "30M" (falls through to unified)
	assert.Equal(t, "30M", resources.Requests.StorageEphemeral().String())
}

// ============================================
// SecurityContext Tests
// ============================================

func TestBuildMasterJob_HasSecurityContext(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Verify SecurityContext is set
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext, "SecurityContext should be set")

	// Verify SeccompProfile is RuntimeDefault
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext.SeccompProfile, "SeccompProfile should be set")
	assert.Equal(t, corev1.SeccompProfileTypeRuntimeDefault, job.Spec.Template.Spec.SecurityContext.SeccompProfile.Type, "SeccompProfile should be RuntimeDefault")
}

func TestBuildWorkerJob_HasSecurityContext(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	// Verify SecurityContext is set
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext, "SecurityContext should be set")

	// Verify SeccompProfile is RuntimeDefault
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext.SeccompProfile, "SeccompProfile should be set")
	assert.Equal(t, corev1.SeccompProfileTypeRuntimeDefault, job.Spec.Template.Spec.SecurityContext.SeccompProfile.Type, "SeccompProfile should be RuntimeDefault")
}

func TestBuildPodSecurityContext_Default(t *testing.T) {
	lt := newTestLocustTest()
	// Security is nil by default

	sc := buildPodSecurityContext(lt)

	require.NotNil(t, sc)
	require.NotNil(t, sc.SeccompProfile)
	assert.Equal(t, corev1.SeccompProfileTypeRuntimeDefault, sc.SeccompProfile.Type)
	assert.Nil(t, sc.RunAsUser, "RunAsUser should not be set by default")
	assert.Nil(t, sc.RunAsGroup, "RunAsGroup should not be set by default")
	assert.Nil(t, sc.FSGroup, "FSGroup should not be set by default")
}

func TestBuildPodSecurityContext_CustomOverride(t *testing.T) {
	lt := newTestLocustTest()
	uid := int64(1000)
	gid := int64(1000)
	lt.Spec.Security = &locustv2.SecurityConfig{
		PodSecurityContext: &corev1.PodSecurityContext{
			RunAsUser:  &uid,
			RunAsGroup: &gid,
			FSGroup:    &gid,
		},
	}

	sc := buildPodSecurityContext(lt)

	require.NotNil(t, sc)
	// Custom values applied
	require.NotNil(t, sc.RunAsUser)
	assert.Equal(t, int64(1000), *sc.RunAsUser)
	require.NotNil(t, sc.RunAsGroup)
	assert.Equal(t, int64(1000), *sc.RunAsGroup)
	require.NotNil(t, sc.FSGroup)
	assert.Equal(t, int64(1000), *sc.FSGroup)
	// SeccompProfile is NOT set (complete override, user didn't include it)
	assert.Nil(t, sc.SeccompProfile)
}

func TestBuildPodSecurityContext_SecurityConfigNilFields(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Security = &locustv2.SecurityConfig{
		// Both fields nil
	}

	sc := buildPodSecurityContext(lt)

	// Should fall back to default
	require.NotNil(t, sc)
	require.NotNil(t, sc.SeccompProfile)
	assert.Equal(t, corev1.SeccompProfileTypeRuntimeDefault, sc.SeccompProfile.Type)
}

func TestBuildLocustContainer_CustomContainerSecurityContext(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Security = &locustv2.SecurityConfig{
		ContainerSecurityContext: &corev1.SecurityContext{
			AllowPrivilegeEscalation: boolPtr(false),
			Capabilities: &corev1.Capabilities{
				Drop: []corev1.Capability{"ALL"},
			},
			ReadOnlyRootFilesystem: boolPtr(true),
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Locust container should have the security context
	locustContainer := job.Spec.Template.Spec.Containers[0]
	require.NotNil(t, locustContainer.SecurityContext)
	require.NotNil(t, locustContainer.SecurityContext.AllowPrivilegeEscalation)
	assert.False(t, *locustContainer.SecurityContext.AllowPrivilegeEscalation)
	require.NotNil(t, locustContainer.SecurityContext.ReadOnlyRootFilesystem)
	assert.True(t, *locustContainer.SecurityContext.ReadOnlyRootFilesystem)
	require.NotNil(t, locustContainer.SecurityContext.Capabilities)
	assert.Equal(t, []corev1.Capability{"ALL"}, locustContainer.SecurityContext.Capabilities.Drop)
}

func TestBuildMasterJob_MetricsExporter_NoUserSecurityContext(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Security = &locustv2.SecurityConfig{
		ContainerSecurityContext: &corev1.SecurityContext{
			AllowPrivilegeEscalation: boolPtr(false),
		},
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Master job has 1 main container (locust); metrics exporter is now a native sidecar initContainer.
	require.Len(t, job.Spec.Template.Spec.Containers, 1)
	require.Len(t, job.Spec.Template.Spec.InitContainers, 1)

	// Metrics exporter sidecar should have its own hardcoded security context, NOT the user's
	metricsContainer := job.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, MetricsExporterContainerName, metricsContainer.Name)
	require.NotNil(t, metricsContainer.SecurityContext, "Metrics exporter should have its own hardcoded security context")
	// Verify it has the hardcoded values, not the user's AllowPrivilegeEscalation=false
	assert.False(t, *metricsContainer.SecurityContext.AllowPrivilegeEscalation)
	assert.True(t, *metricsContainer.SecurityContext.ReadOnlyRootFilesystem)
	assert.Equal(t, []corev1.Capability{"ALL"}, metricsContainer.SecurityContext.Capabilities.Drop)
}

func TestBuildWorkerJob_CustomSecurityContext(t *testing.T) {
	lt := newTestLocustTest()
	uid := int64(1000670000)
	runAsNonRoot := true
	lt.Spec.Security = &locustv2.SecurityConfig{
		PodSecurityContext: &corev1.PodSecurityContext{
			RunAsUser:    &uid,
			RunAsNonRoot: &runAsNonRoot,
		},
		ContainerSecurityContext: &corev1.SecurityContext{
			AllowPrivilegeEscalation: boolPtr(false),
		},
	}
	cfg := newTestConfig()

	job := BuildWorkerJob(lt, cfg, logr.Discard())

	// Pod security context uses custom values
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext)
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext.RunAsUser)
	assert.Equal(t, int64(1000670000), *job.Spec.Template.Spec.SecurityContext.RunAsUser)
	assert.True(t, *job.Spec.Template.Spec.SecurityContext.RunAsNonRoot)

	// Container security context applied to locust container
	locustContainer := job.Spec.Template.Spec.Containers[0]
	require.NotNil(t, locustContainer.SecurityContext)
	assert.False(t, *locustContainer.SecurityContext.AllowPrivilegeEscalation)
}

func TestBuildMasterJob_ContainerSecurityOnly_PodGetsDefault(t *testing.T) {
	lt := newTestLocustTest()
	lt.Spec.Security = &locustv2.SecurityConfig{
		ContainerSecurityContext: &corev1.SecurityContext{
			AllowPrivilegeEscalation: boolPtr(false),
		},
		// PodSecurityContext intentionally nil
	}
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	// Pod should still get the default seccomp profile
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext)
	require.NotNil(t, job.Spec.Template.Spec.SecurityContext.SeccompProfile)
	assert.Equal(t, corev1.SeccompProfileTypeRuntimeDefault,
		job.Spec.Template.Spec.SecurityContext.SeccompProfile.Type)

	// Container should have the custom context
	locustContainer := job.Spec.Template.Spec.Containers[0]
	require.NotNil(t, locustContainer.SecurityContext)
	require.NotNil(t, locustContainer.SecurityContext.AllowPrivilegeEscalation)
	assert.False(t, *locustContainer.SecurityContext.AllowPrivilegeEscalation)
}

func TestBuildMetricsExporterSidecar_HasHardenedSecurityContext(t *testing.T) {
	cfg := newTestConfig()

	container := buildMetricsExporterSidecar(cfg)

	require.NotNil(t, container.SecurityContext)
	require.NotNil(t, container.SecurityContext.AllowPrivilegeEscalation)
	assert.False(t, *container.SecurityContext.AllowPrivilegeEscalation)
	require.NotNil(t, container.SecurityContext.Capabilities)
	assert.Equal(t, []corev1.Capability{"ALL"}, container.SecurityContext.Capabilities.Drop)
	require.NotNil(t, container.SecurityContext.ReadOnlyRootFilesystem)
	assert.True(t, *container.SecurityContext.ReadOnlyRootFilesystem)
}

// Regression guard: the metrics exporter must remain a native sidecar.
// Dropping RestartPolicy: Always silently degrades it back to a one-shot init container,
// which blocks Job completion and reintroduces the bug this PR fixes.
func TestBuildMasterJob_MetricsExporterIsNativeSidecar(t *testing.T) {
	lt := newTestLocustTest()
	cfg := newTestConfig()

	job := BuildMasterJob(lt, cfg, logr.Discard())

	require.Len(t, job.Spec.Template.Spec.InitContainers, 1, "exporter must be in InitContainers")
	exporter := job.Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, MetricsExporterContainerName, exporter.Name)
	require.NotNil(t, exporter.RestartPolicy, "exporter must have RestartPolicy set")
	assert.Equal(t, corev1.ContainerRestartPolicyAlways, *exporter.RestartPolicy,
		"exporter must be a native sidecar (restartPolicy: Always); without this, the initContainer blocks Job completion")
	assert.True(t, IsNativeSidecar(exporter),
		"IsNativeSidecar must accept the container the builder produces; pod health relies on it to exempt the exporter")
}

// The chart's PodMonitor selects the exporter by container port name, and the
// API server rejects names longer than 15 characters.
func TestBuildMetricsExporterSidecar_NamedPort(t *testing.T) {
	cfg := newTestConfig()

	container := buildMetricsExporterSidecar(cfg)

	require.Len(t, container.Ports, 1)
	assert.Equal(t, "locust-metrics", container.Ports[0].Name)
	assert.Equal(t, cfg.MetricsExporterPort, container.Ports[0].ContainerPort)
	assert.Empty(t, validation.IsValidPortName(container.Ports[0].Name))
}

func boolPtr(b bool) *bool {
	return &b
}
