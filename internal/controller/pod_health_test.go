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

package controller

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

var containerRunning = corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}

func containerWaiting(reason, message string) corev1.ContainerState {
	return corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: message}}
}

func TestAnalyzePodFailure(t *testing.T) {
	lt := newTestLocustTestCR("my-test", "default")
	lt.Spec.TestFiles.ConfigMapRef = "my-configmap"

	container := func(name string, state corev1.ContainerState) []corev1.ContainerStatus {
		return []corev1.ContainerStatus{{Name: name, State: state}}
	}
	scheduled := func(status corev1.ConditionStatus, message string) []corev1.PodCondition {
		return []corev1.PodCondition{{Type: corev1.PodScheduled, Status: status, Message: message}}
	}

	for _, tt := range []struct {
		name        string
		status      corev1.PodStatus
		wantReason  string // "" if the pod is healthy
		wantMessage string
	}{
		{name: "running", status: corev1.PodStatus{
			Conditions: scheduled(corev1.ConditionTrue, ""), ContainerStatuses: container("locust", containerRunning)}},
		{name: "completed", status: corev1.PodStatus{
			ContainerStatuses: container("locust", exited(0, "Completed", ""))}},
		{name: "not scheduled",
			status:     corev1.PodStatus{Conditions: scheduled(corev1.ConditionFalse, "0/3 nodes are available: insufficient cpu")},
			wantReason: locustv2.ReasonPodSchedulingError, wantMessage: "0/3 nodes are available: insufficient cpu"},

		{name: "missing ConfigMap",
			status: corev1.PodStatus{ContainerStatuses: container("locust",
				containerWaiting("CreateContainerConfigError", `configmap "my-configmap" not found`))},
			wantReason:  locustv2.ReasonPodConfigError,
			wantMessage: `ConfigMap not found (expected: my-configmap). configmap "my-configmap" not found`},
		{name: "ImagePullBackOff",
			status:     corev1.PodStatus{ContainerStatuses: container("locust", containerWaiting("ImagePullBackOff", "Back-off pulling image"))},
			wantReason: locustv2.ReasonPodImagePullError, wantMessage: "Back-off pulling image"},
		{name: "ErrImagePull",
			status:     corev1.PodStatus{ContainerStatuses: container("locust", containerWaiting("ErrImagePull", "Failed to pull image"))},
			wantReason: locustv2.ReasonPodImagePullError, wantMessage: "Failed to pull image"},
		{name: "CrashLoopBackOff",
			status:     corev1.PodStatus{ContainerStatuses: container("locust", containerWaiting("CrashLoopBackOff", "back-off 5m0s"))},
			wantReason: locustv2.ReasonPodCrashLoop, wantMessage: "back-off 5m0s"},

		{name: "exit code",
			status:     corev1.PodStatus{ContainerStatuses: container("locust", exited(137, "OOMKilled", ""))},
			wantReason: locustv2.ReasonPodCrashLoop, wantMessage: "Container locust exited with code 137 (OOMKilled, out of memory)"},
		{name: "exit code with a message",
			status:     corev1.PodStatus{ContainerStatuses: container("locust", exited(3, "Error", "bad\nconfig"))},
			wantReason: locustv2.ReasonPodCrashLoop, wantMessage: "Container locust exited with code 3: bad config"},
		{name: "exit code of an init container",
			status:     corev1.PodStatus{InitContainerStatuses: container("setup", exited(1, "Error", ""))},
			wantReason: locustv2.ReasonPodInitError, wantMessage: "Container setup exited with code 1"},

		// The kubelet stops native sidecars when Locust has ended. Their exit codes come
		// before the Job is complete and must not fail a successful test. That includes
		// sidecars that somebody else adds, such as the proxy of a service mesh.
		{name: "metrics exporter stopped at the end", status: corev1.PodStatus{
			InitContainerStatuses: container(resources.MetricsExporterContainerName, exited(2, "Error", "")),
			ContainerStatuses:     container("locust", exited(0, "Completed", ""))}},
		{name: "injected sidecar stopped at the end", status: corev1.PodStatus{
			InitContainerStatuses: container("istio-proxy", exited(137, "Error", ""))}},
		{name: "sidecar that keeps failing",
			status: corev1.PodStatus{InitContainerStatuses: []corev1.ContainerStatus{{
				Name:                 resources.MetricsExporterContainerName,
				State:                containerWaiting("CrashLoopBackOff", "back-off 10s"),
				LastTerminationState: exited(3, "Error", "bad\nconfig"),
			}}},
			wantReason:  locustv2.ReasonPodCrashLoop,
			wantMessage: "back-off 10s. Container locust-metrics-exporter exited with code 3: bad config"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: "my-pod"},
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{
						{Name: "setup"},
						{Name: resources.MetricsExporterContainerName, RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways)},
						{Name: "istio-proxy", RestartPolicy: ptr.To(corev1.ContainerRestartPolicyAlways)},
					},
					Containers: []corev1.Container{{Name: "locust"}},
				},
				Status: tt.status,
			}
			var want *PodFailureInfo
			if tt.wantReason != "" {
				want = &PodFailureInfo{Name: "my-pod", FailureType: tt.wantReason, ErrorMessage: tt.wantMessage}
			}
			assert.Equal(t, want, analyzePodFailure(pod, lt))
		})
	}
}

func TestExtractConfigMapError(t *testing.T) {
	tests := &locustv2.TestFilesConfig{ConfigMapRef: "tests"}

	for _, tt := range []struct {
		name    string
		files   *locustv2.TestFilesConfig
		message string
		want    string
	}{
		{"the ConfigMap of the test", tests, `configmap "tests" not found`,
			`ConfigMap not found (expected: tests). configmap "tests" not found`},
		{"another ConfigMap", tests, `configmap "other" not found`, `configmap "other" not found`},
		{"a Secret", tests, `secret "login" not found`, `secret "login" not found`},
		{"a key of a Secret", tests, "couldn't find key token in Secret default/login", "couldn't find key token in Secret default/login"},
		{"no name", tests, "config error", "ConfigMap not found (expected: tests). config error"},
		{"no name, only a library", &locustv2.TestFilesConfig{LibConfigMapRef: "lib"}, "config error",
			"ConfigMap not found (expected: lib). config error"},
		{"no name, no ConfigMap in the test", &locustv2.TestFilesConfig{}, "config error", "config error"},
		{"no name, no test files", nil, "config error", "config error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lt := &locustv2.LocustTest{Spec: locustv2.LocustTestSpec{TestFiles: tt.files}}
			assert.Equal(t, tt.want, extractConfigMapError(tt.message, lt))
		})
	}
}

func TestBuildFailureMessage(t *testing.T) {
	config := PodFailureInfo{Name: "pod-config", FailureType: locustv2.ReasonPodConfigError, ErrorMessage: "no ConfigMap"}
	secret := PodFailureInfo{Name: "pod-secret", FailureType: locustv2.ReasonPodConfigError, ErrorMessage: `secret "my-configmap-login" not found`}
	secretKey := PodFailureInfo{Name: "pod-key", FailureType: locustv2.ReasonPodConfigError, ErrorMessage: "couldn't find key password in Secret load/kafka"}
	image := PodFailureInfo{Name: "pod-image", FailureType: locustv2.ReasonPodImagePullError, ErrorMessage: "no image"}
	image2 := PodFailureInfo{Name: "pod-image-2", FailureType: locustv2.ReasonPodImagePullError, ErrorMessage: "no image"}
	scheduling := PodFailureInfo{Name: "pod-scheduling", FailureType: locustv2.ReasonPodSchedulingError, ErrorMessage: "no node"}
	crash := PodFailureInfo{Name: "pod-crash", FailureType: locustv2.ReasonPodCrashLoop, ErrorMessage: "back-off"}
	initError := PodFailureInfo{Name: "pod-init", FailureType: locustv2.ReasonPodInitError, ErrorMessage: "exit code 1"}

	for _, tt := range []struct {
		name        string
		failures    []PodFailureInfo
		wantReason  string
		wantMessage string
	}{
		{"none", nil, locustv2.ReasonPodsHealthy, "All pods are healthy"},
		{"one pod", []PodFailureInfo{crash}, locustv2.ReasonPodCrashLoop,
			"CrashLoopBackOff: 1 pod(s) affected [pod-crash]: back-off"},
		{"two pods with the same reason", []PodFailureInfo{image, image2}, locustv2.ReasonPodImagePullError,
			"ImagePullError: 2 pod(s) affected [pod-image, pod-image-2]: no image"},
		{"missing Secret", []PodFailureInfo{secret}, locustv2.ReasonPodConfigError,
			`ConfigurationError: 1 pod(s) affected [pod-secret]: secret "my-configmap-login" not found. ` +
				"Delete the LocustTest, create or correct the Secret, then create the LocustTest again."},
		{"missing key of a Secret", []PodFailureInfo{secretKey}, locustv2.ReasonPodConfigError,
			"ConfigurationError: 1 pod(s) affected [pod-key]: couldn't find key password in Secret load/kafka. " +
				"Delete the LocustTest, create or correct the Secret, then create the LocustTest again."},

		// Only the most important reason is reported
		{"config before image", []PodFailureInfo{image, config}, locustv2.ReasonPodConfigError,
			"ConfigurationError: 1 pod(s) affected [pod-config]: no ConfigMap. " +
				"Delete the LocustTest, create or correct the ConfigMap, then create the LocustTest again."},
		{"image before scheduling", []PodFailureInfo{scheduling, image}, locustv2.ReasonPodImagePullError,
			"ImagePullError: 1 pod(s) affected [pod-image]: no image"},
		{"scheduling before crash", []PodFailureInfo{crash, scheduling}, locustv2.ReasonPodSchedulingError,
			"SchedulingError: 1 pod(s) affected [pod-scheduling]: no node"},
		{"crash before init container", []PodFailureInfo{initError, crash}, locustv2.ReasonPodCrashLoop,
			"CrashLoopBackOff: 1 pod(s) affected [pod-crash]: back-off"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reason, message := buildFailureMessage(tt.failures)
			assert.Equal(t, tt.wantReason, reason)
			assert.Equal(t, tt.wantMessage, message)
		})
	}
}

func TestBuildFailureMessage_ManyPods(t *testing.T) {
	failures := func(count int) []PodFailureInfo {
		var list []PodFailureInfo
		for i := count; i > 0; i-- { // not sorted by name
			list = append(list, PodFailureInfo{Name: fmt.Sprintf("pod-%03d", i),
				FailureType: locustv2.ReasonPodCrashLoop, ErrorMessage: fmt.Sprintf("error %d", i)})
		}
		return list
	}
	_, message := buildFailureMessage(failures(5))
	assert.Equal(t, "CrashLoopBackOff: 5 pod(s) affected [pod-001, pod-002, pod-003, pod-004, pod-005]: error 1", message)
	_, message = buildFailureMessage(failures(500))
	assert.Equal(t, "CrashLoopBackOff: 500 pod(s) affected [pod-001, pod-002, pod-003, pod-004, pod-005 and 495 more]: error 1", message)
}

func TestFindGracePeriodStart(t *testing.T) {
	now := time.Now()
	aged := func(ages ...time.Duration) []corev1.Pod {
		pods := make([]corev1.Pod, len(ages))
		for i, age := range ages {
			pods[i].CreationTimestamp = metav1.NewTime(now.Add(-age))
		}
		return pods
	}

	t.Run("the oldest pod of a Job counts", func(t *testing.T) {
		assert.Equal(t, now.Add(-30*time.Minute), findGracePeriodStart(aged(15*time.Minute, 30*time.Minute, 5*time.Minute), nil))
	})

	t.Run("the Job that started last counts", func(t *testing.T) {
		assert.Equal(t, now.Add(-10*time.Minute), findGracePeriodStart(aged(30*time.Minute), aged(5*time.Minute, 10*time.Minute)))
		assert.Equal(t, now.Add(-10*time.Minute), findGracePeriodStart(aged(5*time.Minute, 10*time.Minute), aged(30*time.Minute)))
	})
}

func TestCheckPodHealth(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	worker := owned[2].(*batchv1.Job)
	obs := observation{now: testNow, master: present("my-test-master", owned[1].(*batchv1.Job)), worker: present("my-test-worker", worker)}
	workerPod := func(name string, age time.Duration, state corev1.ContainerState) corev1.Pod {
		pod := locustPodOf(worker, state)
		pod.Name, pod.CreationTimestamp = name, metav1.NewTime(testNow.Add(-age))
		return *pod
	}
	failing := containerWaiting("CreateContainerConfigError", `configmap "test-configmap" not found`)
	message := `ConfigMap not found (expected: test-configmap). configmap "test-configmap" not found`
	deleted := workerPod("b", podStartupGracePeriod, failing)
	failed := PodHealthStatus{
		Reason: locustv2.ReasonPodConfigError,
		Message: "ConfigurationError: 1 pod(s) affected [b]: " + message +
			". Delete the LocustTest, create or correct the ConfigMap, then create the LocustTest again.",
		FailedPods: []PodFailureInfo{{Name: "b", Job: "my-test-worker", FailureType: locustv2.ReasonPodConfigError, ErrorMessage: message}},
	}

	for _, tt := range []struct {
		name        string
		pods        testPods
		want        PodHealthStatus
		wantRequeue time.Duration
	}{
		{name: "no pods",
			want: PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsStarting, Message: "Waiting for pods to be created"}},
		{name: "an error that may pass", pods: testPods{err: errors.New("connection refused")},
			want: PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsHealthy, Message: "Pod health check pending"}},
		{name: "failing in the grace period", pods: testPods{worker: []corev1.Pod{workerPod("b", podStartupGracePeriod-time.Second, failing)}},
			want:        PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsStarting, Message: "Pods are starting up", InGracePeriod: true},
			wantRequeue: time.Second},
		{name: "healthy after the grace period", pods: testPods{worker: []corev1.Pod{workerPod("a", podStartupGracePeriod, containerRunning)}},
			want: PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsHealthy, Message: "All pods are healthy"}},
		{name: "failing after the grace period", want: failed, pods: testPods{worker: []corev1.Pod{
			workerPod("a", podStartupGracePeriod, containerRunning), workerPod("b", podStartupGracePeriod, failing)}}},
		{name: "failing while it is being deleted", want: failed, pods: testPods{worker: []corev1.Pod{*beingDeleted(&deleted)}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, requeueAfter := checkPodHealth(t.Context(), lt, obs, tt.pods)

			assert.Equal(t, tt.want, status)
			assert.Equal(t, tt.wantRequeue, requeueAfter)
		})
	}
}

// The grace period hides failures while pods start. It has no purpose once they all
// have, or once the test is over. Then the exit code of Locust on the master is the
// result of the test, and says nothing about the pods.
func TestCheckPodHealth_GracePeriodEndsEarly(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	lt.Spec.Worker.Replicas = 2
	owned := ownedResources(t, lt)
	master, worker := owned[1].(*batchv1.Job), owned[2].(*batchv1.Job)
	pod := func(job *batchv1.Job, state corev1.ContainerState, ready bool) corev1.Pod {
		pod := locustPodOf(job, state)
		pod.CreationTimestamp = testNow
		pod.Status.ContainerStatuses[0].Ready = ready
		return *pod
	}
	ready := func(job *batchv1.Job) corev1.Pod { return pod(job, containerRunning, true) }
	starting := func(job *batchv1.Job) corev1.Pod { return pod(job, containerRunning, false) }
	ended := func(job *batchv1.Job, code int32) corev1.Pod { return pod(job, exited(code, "", ""), false) }
	masterEnded := func(code int32, reason string, other corev1.ContainerState) []corev1.Pod {
		pod := pod(master, exited(code, reason, ""), false)
		pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, corev1.ContainerStatus{Name: "injected", State: other})
		return []corev1.Pod{pod}
	}
	evicted := masterEnded(1, "Error", containerRunning)
	evicted[0].Status.Reason = "Evicted"
	done := master.DeepCopy()
	done.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}

	for _, tt := range []struct {
		name   string
		job    *batchv1.Job // of the master
		master []corev1.Pod
		worker []corev1.Pod
		want   string // reason
	}{
		{"all ready", master, []corev1.Pod{ready(master)}, []corev1.Pod{ready(worker), ready(worker)}, locustv2.ReasonPodsHealthy},
		{"workers ended well", master, []corev1.Pod{ready(master)}, []corev1.Pod{ended(worker, 0), ended(worker, 0)}, locustv2.ReasonPodsHealthy},
		{"master not ready", master, []corev1.Pod{starting(master)}, []corev1.Pod{ready(worker), ready(worker)}, locustv2.ReasonPodsStarting},
		{"a worker pod is missing", master, []corev1.Pod{ready(master)}, []corev1.Pod{ready(worker)}, locustv2.ReasonPodsStarting},
		{"the master pod is missing", master, nil, []corev1.Pod{ready(worker), ready(worker)}, locustv2.ReasonPodsStarting},
		{"a worker failed", master, []corev1.Pod{ready(master)}, []corev1.Pod{ready(worker), ended(worker, 1)}, locustv2.ReasonPodsStarting},
		{"Locust failed, the Job has not yet", master, []corev1.Pod{ended(master, 1)}, []corev1.Pod{ready(worker), ready(worker)}, locustv2.ReasonPodsStarting},
		{"Locust failed", done, masterEnded(1, "Error", containerRunning), []corev1.Pod{ready(worker), ready(worker)}, locustv2.ReasonPodsHealthy},
		{"Locust and a worker failed", done, masterEnded(1, "Error", containerRunning), []corev1.Pod{ready(worker), ended(worker, 1)}, locustv2.ReasonPodCrashLoop},
		{"Locust and its neighbour failed", done, masterEnded(1, "Error", exited(3, "Error", "")), []corev1.Pod{ready(worker), ready(worker)}, locustv2.ReasonPodCrashLoop},
		{"Locust failed, a worker has no image", done, masterEnded(1, "Error", containerRunning),
			[]corev1.Pod{pod(worker, containerWaiting("ImagePullBackOff", ""), false)}, locustv2.ReasonPodImagePullError},
		{"the master ran out of memory", done, masterEnded(137, "OOMKilled", containerRunning), nil, locustv2.ReasonPodCrashLoop},
		{"a child of the master ran out of memory", done, masterEnded(1, "OOMKilled", containerRunning), nil, locustv2.ReasonPodCrashLoop},
		{"the master was killed", done, masterEnded(137, "Error", containerRunning), nil, locustv2.ReasonPodCrashLoop},
		{"Locust could not be started", done, masterEnded(127, "ContainerCannotRun", containerRunning), nil, locustv2.ReasonPodCrashLoop},
		{"the master was evicted", done, evicted, nil, locustv2.ReasonPodCrashLoop},
	} {
		t.Run(tt.name, func(t *testing.T) {
			obs := observation{now: testNow, master: present(master.Name, tt.job), worker: present(worker.Name, worker)}

			status, requeueAfter := checkPodHealth(t.Context(), lt, obs, testPods{master: tt.master, worker: tt.worker})

			assert.Equal(t, tt.want, status.Reason)
			assert.Equal(t, tt.want == locustv2.ReasonPodsStarting, status.InGracePeriod)
			assert.Equal(t, status.InGracePeriod, requeueAfter > 0)
		})
	}

	// Something refuses the worker Job, such as a quota
	obs := observation{now: testNow, master: present(master.Name, master), worker: notCreated(worker.Name)}
	status, _ := checkPodHealth(t.Context(), lt, obs, testPods{master: []corev1.Pod{ready(master)}})
	assert.Equal(t, locustv2.ReasonPodsStarting, status.Reason)
}

// Pods of a deleted test keep its labels until garbage collection is done with
// them, and anybody can create a pod with these labels.
func TestReconcile_IgnoresFailedPodsOfOthers(t *testing.T) {
	for name, owners := range map[string][]metav1.OwnerReference{
		"no owner":               nil,
		"owner is not a Job":     {{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "a", UID: "a", Controller: ptr.To(true)}},
		"Job of an earlier test": {{APIVersion: "batch/v1", Kind: "Job", Name: "my-test-worker", UID: "earlier", Controller: ptr.To(true)}},
	} {
		t.Run(name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			owned := ownedResources(t, lt)
			objs := append(owned, lt)
			for _, job := range owned[1:3] {
				crashed := locustPodOf(job.(*batchv1.Job), exited(1, "Error", ""))
				crashed.Name += "-copy"
				crashed.OwnerReferences = owners
				objs = append(objs, locustPodOf(job.(*batchv1.Job), stillRunning), crashed)
			}
			r, _ := newTestReconciler(objs...)

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			healthy := findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy)
			require.NotNil(t, healthy)
			assert.Equal(t, msgAllPodsHealthy, healthy.Message)
		})
	}
}

// Without its Job, nobody can say whether a pod belongs to the test.
func TestReconcile_IgnoresPodsOfMissingJob(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	r, _ := newTestReconciler(owned[0], owned[1], lt, locustPodOf(owned[2].(*batchv1.Job), exited(1, "Error", "")))

	current, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Equal(t, missingJobGracePeriod, result.RequeueAfter)
}
