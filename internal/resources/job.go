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
	"slices"
	"strconv"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
	"github.com/go-logr/logr"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

// BuildMasterJob creates a Kubernetes Job for the Locust master node. It
// fails if the thresholds of the test cannot be added.
func BuildMasterJob(lt *locustv2.LocustTest, cfg *config.OperatorConfig, logger logr.Logger) (*batchv1.Job, error) {
	nodeName := NodeName(lt.Name, Master)
	otelEnabled := isOTelEnabled(lt)
	command := buildMasterCommand(&lt.Spec.Master, lt.Spec.Worker.Replicas, otelEnabled, logger)

	job := buildJob(lt, cfg, Master, nodeName, command)
	job.Annotations = map[string]string{AnnotationGeneration: strconv.FormatInt(lt.Generation, 10)}
	if lt.Spec.Worker.WaitsForMaster() {
		job.Spec.Template.Spec.Containers[0].ReadinessProbe = masterReadinessProbe()
	}
	if lt.Spec.Thresholds != nil {
		if err := thresholds.AddTo(job, lt.Spec.Thresholds); err != nil {
			return nil, err
		}
	}
	return job, nil
}

// BuildWorkerJob creates a Kubernetes Job for the Locust worker nodes. masterIP is the
// cluster IP of the master Service. Without one, the workers look it up in the DNS.
func BuildWorkerJob(lt *locustv2.LocustTest, cfg *config.OperatorConfig, masterIP string, logger logr.Logger) *batchv1.Job {
	nodeName := NodeName(lt.Name, Worker)
	masterHost := NodeName(lt.Name, Master)
	otelEnabled := isOTelEnabled(lt)
	command := buildWorkerCommand(lt.Spec.Worker.Command, masterHost, otelEnabled, lt.Spec.Worker.ExtraArgs, logger)

	job := buildJob(lt, cfg, Worker, nodeName, command)
	if masterIP != "" && masterIP != corev1.ClusterIPNone {
		// If a test is created again with the same name, the DNS can still have the
		// address of the old Service. A worker would hang there for up to 2 minutes.
		job.Spec.Template.Spec.HostAliases = []corev1.HostAlias{{IP: masterIP, Hostnames: []string{masterHost}}}
	}
	if lt.Spec.Worker.WaitsForMaster() {
		holdWorkersBack(job, lt.Spec.Worker.Startup)
	}
	return job
}

// MasterIP returns the address of the master that a worker Job was built with, or "".
func MasterIP(worker *batchv1.Job, masterHost string) string {
	for _, alias := range worker.Spec.Template.Spec.HostAliases {
		if slices.Contains(alias.Hostnames, masterHost) {
			return alias.IP
		}
	}
	return ""
}

// buildJob is the internal function that constructs a Job for either master or worker.
func buildJob(lt *locustv2.LocustTest, cfg *config.OperatorConfig, mode OperationalMode, nodeName string, command []string) *batchv1.Job {
	parallelism := lt.Spec.Worker.Replicas
	ports := workerPorts()
	if mode == Master {
		parallelism = masterReplicaCount
		ports = masterPorts()
	}

	// Build containers
	containers := []corev1.Container{
		buildLocustContainer(lt, nodeName, command, ports, cfg, mode),
	}

	// Build native sidecar containers (initContainers with restartPolicy: Always)
	// Native sidecars (k8s 1.29+) auto-terminate when main containers complete
	var initContainers []corev1.Container
	if mode == Master && !isOTelEnabled(lt) {
		initContainers = append(initContainers, buildMetricsExporterSidecar(cfg))
	}

	scheduling := ptr.Deref(lt.Spec.Scheduling, locustv2.SchedulingConfig{})
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      nodeName,
			Namespace: lt.Namespace,
		},
		Spec: batchv1.JobSpec{
			TTLSecondsAfterFinished: cfg.TTLSecondsAfterFinished,
			Parallelism:             &parallelism,
			BackoffLimit:            ptr.To[int32](backoffLimit),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      buildLabels(lt, mode),
					Annotations: buildAnnotations(lt, mode, cfg),
				},
				Spec: corev1.PodSpec{
					RestartPolicy:    corev1.RestartPolicyNever,
					ImagePullSecrets: lt.Spec.ImagePullSecrets,
					InitContainers:   initContainers,
					Containers:       containers,
					Volumes:          buildVolumes(lt, nodeName, mode),
					RuntimeClassName: buildRuntimeClassName(lt, cfg),
					SecurityContext:  buildPodSecurityContext(lt),
				},
			},
		},
	}
	if cfg.EnableAffinityCRInjection {
		job.Spec.Template.Spec.Affinity = scheduling.Affinity
	}
	if cfg.EnableTolerationsCRInjection {
		job.Spec.Template.Spec.Tolerations = scheduling.Tolerations
	}
	if len(scheduling.NodeSelector) > 0 {
		job.Spec.Template.Spec.NodeSelector = scheduling.NodeSelector
	}
	return job
}

// buildLocustContainer creates the main Locust container.
func buildLocustContainer(lt *locustv2.LocustTest, name string, command []string, ports []corev1.ContainerPort, cfg *config.OperatorConfig, mode OperationalMode) corev1.Container {
	container := corev1.Container{
		Name:            name,
		Image:           lt.Spec.Image,
		ImagePullPolicy: lt.Spec.ImagePullPolicy,
		Args:            command,
		Ports:           ports,
		Resources:       buildResources(lt, cfg, mode),
		Env:             buildEnvVars(lt, cfg),
		EnvFrom:         buildEnvFrom(lt),
		VolumeMounts:    buildVolumeMounts(lt, name, mode),
	}

	if lt.Spec.Security != nil {
		container.SecurityContext = lt.Spec.Security.ContainerSecurityContext
	}

	// Default to IfNotPresent if not specified
	if container.ImagePullPolicy == "" {
		container.ImagePullPolicy = corev1.PullIfNotPresent
	}

	return container
}

// buildMetricsExporterSidecar creates a native sidecar (k8s 1.29+) for the metrics exporter.
// Native sidecars are initContainers with restartPolicy: Always that auto-terminate when main containers complete.
func buildMetricsExporterSidecar(cfg *config.OperatorConfig) corev1.Container {
	return corev1.Container{
		Name:            MetricsExporterContainerName,
		Image:           cfg.MetricsExporterImage,
		ImagePullPolicy: corev1.PullPolicy(cfg.MetricsExporterPullPolicy),
		RestartPolicy:   ptr.To(corev1.ContainerRestartPolicyAlways),
		Ports: []corev1.ContainerPort{
			{Name: metricsContainerPortName, ContainerPort: cfg.MetricsExporterPort},
		},
		Resources: *cfg.MetricsExporterResources.DeepCopy(),
		Env: []corev1.EnvVar{
			{
				Name:  exporterURIEnvVar,
				Value: fmt.Sprintf("http://localhost:%d", webUIPort),
			},
			{
				Name:  exporterPortEnvVar,
				Value: fmt.Sprintf(":%d", cfg.MetricsExporterPort),
			},
		},
		SecurityContext: &corev1.SecurityContext{
			AllowPrivilegeEscalation: ptr.To(false),
			Capabilities: &corev1.Capabilities{
				Drop: []corev1.Capability{"ALL"}, //nolint:goconst // idiomatic K8s security context literal
			},
			ReadOnlyRootFilesystem: ptr.To(true),
		},
	}
}

// IsNativeSidecar reports whether the container is a native sidecar (KEP-753
// initContainer with restartPolicy: Always). The pod-health checker exempts
// native sidecars' Terminated state — kubelet SIGTERMs them at pod
// end-of-life, and that applies equally to sidecars injected by third parties
// (e.g. a service mesh), so the check is deliberately structural rather than
// scoped to the operator's own metrics exporter. Genuine mid-run failures
// still surface as CrashLoopBackOff, which is never exempted. A test verifies
// the built metrics exporter satisfies this predicate.
func IsNativeSidecar(c corev1.Container) bool {
	return c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways
}

// buildVolumes creates the volumes for ConfigMap, LibConfigMap, Secrets, and user volumes.
func buildVolumes(lt *locustv2.LocustTest, nodeName string, mode OperationalMode) []corev1.Volume {
	var volumes []corev1.Volume

	if files := lt.Spec.TestFiles; files != nil {
		if files.ConfigMapRef != "" {
			volumes = append(volumes, configMapVolume(nodeName, files.ConfigMapRef))
		}
		if files.LibConfigMapRef != "" {
			volumes = append(volumes, configMapVolume(LibVolumeName, files.LibConfigMapRef))
		}
	}
	volumes = append(volumes, buildSecretVolumes(lt)...)
	return append(volumes, buildUserVolumes(lt, mode)...)
}

func configMapVolume(name, configMap string) corev1.Volume {
	return corev1.Volume{
		Name: name,
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: configMap},
			},
		},
	}
}

// buildVolumeMounts creates the volume mounts for ConfigMap, LibConfigMap, Secrets, and user mounts.
func buildVolumeMounts(lt *locustv2.LocustTest, nodeName string, mode OperationalMode) []corev1.VolumeMount {
	var mounts []corev1.VolumeMount

	if files := lt.Spec.TestFiles; files != nil {
		srcPath, libPath := files.MountPaths()
		if files.ConfigMapRef != "" {
			mounts = append(mounts, corev1.VolumeMount{Name: nodeName, MountPath: srcPath})
		}
		if files.LibConfigMapRef != "" {
			mounts = append(mounts, corev1.VolumeMount{Name: LibVolumeName, MountPath: libPath})
		}
	}
	mounts = append(mounts, buildSecretVolumeMounts(lt)...)
	return append(mounts, buildUserVolumeMounts(lt, mode)...)
}

// buildResources returns the resources of a Locust container. What the test asks for
// replaces the defaults of the operator completely. The defaults are copied, because
// all Jobs use them, and the client writes the answer of the API server into the Job.
func buildResources(lt *locustv2.LocustTest, cfg *config.OperatorConfig, mode OperationalMode) corev1.ResourceRequirements {
	own, defaults := lt.Spec.Worker.Resources, cfg.WorkerResources
	if mode == Master {
		own, defaults = lt.Spec.Master.Resources, cfg.MasterResources
	}
	if len(own.Requests) > 0 || len(own.Limits) > 0 {
		return own
	}
	return *defaults.DeepCopy()
}

// buildPodSecurityContext returns the PodSecurityContext for managed pods.
// If the CR specifies a security context, it is used as a complete override.
// Otherwise, the operator applies a minimal default (SeccompProfile: RuntimeDefault).
func buildPodSecurityContext(lt *locustv2.LocustTest) *corev1.PodSecurityContext {
	if lt.Spec.Security != nil && lt.Spec.Security.PodSecurityContext != nil {
		return lt.Spec.Security.PodSecurityContext
	}
	return &corev1.PodSecurityContext{
		SeccompProfile: &corev1.SeccompProfile{
			Type: corev1.SeccompProfileTypeRuntimeDefault,
		},
	}
}

// buildRuntimeClassName determines the pod runtimeClassName for master and worker pods.
// The CR takes precedence over the operator-wide default. An empty name in the CR opts out
// of that default, so that the pod uses the default runtime of the cluster.
func buildRuntimeClassName(lt *locustv2.LocustTest, cfg *config.OperatorConfig) *string {
	name := cfg.DefaultRuntimeClassName
	if s := lt.Spec.Scheduling; s != nil && s.RuntimeClassName != nil {
		name = *s.RuntimeClassName
	}
	if name == "" {
		return nil
	}
	return &name
}
