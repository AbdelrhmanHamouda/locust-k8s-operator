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
	"slices"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

// Annotations of a worker Job whose pods wait for the master. The Job is created
// suspended and keeps what the operator needs to start it, so that later changes
// of the LocustTest have no effect.
const (
	// annotationWorkerStartupTimeout is how long the workers wait at most. It also
	// tells a Job that the operator suspended from one that somebody else did.
	annotationWorkerStartupTimeout = "locust.io/worker-startup-timeout"
	// annotationWorkersStarted records that the operator has started the workers,
	// and why. Whoever suspends the Job after that is left alone.
	annotationWorkersStarted = "locust.io/workers-started"

	startedMasterReady = "MasterReady"
	startedTimeout     = "Timeout" // the master was not ready
)

// masterProbePeriodSeconds is how often the kubelet connects to the master port.
const masterProbePeriodSeconds = 5

// holdWorkersBack makes a worker Job wait for StartWorkers.
func holdWorkersBack(job *batchv1.Job, startup *locustv2.WorkerStartupConfig) {
	timeout := locustv2.DefaultStartupTimeout
	if startup.Timeout != nil {
		timeout = startup.Timeout.Duration
	}
	job.Annotations = map[string]string{annotationWorkerStartupTimeout: timeout.String()}
	job.Spec.Suspend = ptr.To(true)
}

// WorkersHeldBack reports whether the pods of a worker Job still wait for the
// master.
func WorkersHeldBack(job *batchv1.Job) bool {
	_, waits := job.Annotations[annotationWorkerStartupTimeout]
	_, started := job.Annotations[annotationWorkersStarted]
	return waits && !started && ptr.Deref(job.Spec.Suspend, false)
}

// WorkerStartupTimeout returns how long the workers of a Job wait at most.
func WorkerStartupTimeout(job *batchv1.Job) time.Duration {
	timeout, err := time.ParseDuration(job.Annotations[annotationWorkerStartupTimeout])
	if err != nil {
		return locustv2.DefaultStartupTimeout
	}
	return timeout
}

// StartWorkers changes a worker Job so that its pods are created.
func StartWorkers(job *batchv1.Job, timedOut bool) {
	job.Spec.Suspend = ptr.To(false)
	reason := startedMasterReady
	if timedOut {
		reason = startedTimeout
	}
	metav1.SetMetaDataAnnotation(&job.ObjectMeta, annotationWorkersStarted, reason)
}

// WorkerStartupTimedOut reports whether the workers were started although the
// master was not ready.
func WorkerStartupTimedOut(job *batchv1.Job) bool {
	return job.Annotations[annotationWorkersStarted] == startedTimeout
}

// masterReadinessProbe succeeds once Locust listens for workers.
func masterReadinessProbe() *corev1.Probe {
	return &corev1.Probe{
		ProbeHandler:  corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(locustv2.MasterPort)}},
		PeriodSeconds: masterProbePeriodSeconds,
	}
}

// hasMasterProbe reports whether the Locust container of a master Job has a
// readiness probe.
func hasMasterProbe(job *batchv1.Job) bool {
	return slices.ContainsFunc(job.Spec.Template.Spec.Containers, func(c corev1.Container) bool {
		// The Locust container has the same name as the Job
		return c.Name == job.Name && c.ReadinessProbe != nil
	})
}
