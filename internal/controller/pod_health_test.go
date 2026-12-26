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
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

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
	pod := func(job types.UID, age time.Duration) corev1.Pod {
		return corev1.Pod{ObjectMeta: metav1.ObjectMeta{
			CreationTimestamp: metav1.NewTime(now.Add(-age)),
			OwnerReferences:   []metav1.OwnerReference{{UID: job, Controller: ptr.To(true)}},
		}}
	}

	t.Run("the oldest pod of a Job counts", func(t *testing.T) {
		pods := []corev1.Pod{pod("master", 15*time.Minute), pod("master", 30*time.Minute), pod("master", 5*time.Minute)}
		assert.Equal(t, now.Add(-30*time.Minute), findGracePeriodStart(pods))
	})

	t.Run("the Job that started last counts", func(t *testing.T) {
		pods := []corev1.Pod{pod("worker", 5*time.Minute), pod("master", 30*time.Minute), pod("worker", 10*time.Minute)}
		assert.Equal(t, now.Add(-10*time.Minute), findGracePeriodStart(pods))
	})
}

// podOfTest returns a pod with the label of the test "my-test".
func podOfTest(name string, age time.Duration, locust corev1.ContainerState) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			Namespace:         "default",
			CreationTimestamp: metav1.NewTime(time.Now().Add(-age)),
			Labels:            map[string]string{"performance-test-name": "my-test"},
		},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "locust", State: locust}}},
	}
}

func TestCheckPodHealth(t *testing.T) {
	failing := containerWaiting("CreateContainerConfigError", `configmap "test-configmap" not found`)
	message := `ConfigMap not found (expected: test-configmap). configmap "test-configmap" not found`

	for _, tt := range []struct {
		name        string
		pods        []client.Object
		want        PodHealthStatus
		wantRequeue bool
	}{
		{name: "no pods",
			want: PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsStarting, Message: "Waiting for pods to be created"}},
		{name: "failing in the grace period", pods: []client.Object{podOfTest("a", 0, failing)},
			want:        PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsStarting, Message: "Pods are starting up", InGracePeriod: true},
			wantRequeue: true},
		{name: "healthy after the grace period", pods: []client.Object{podOfTest("a", 5*time.Minute, containerRunning)},
			want: PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsHealthy, Message: "All pods are healthy"}},
		{name: "failing after the grace period",
			pods: []client.Object{podOfTest("a", 5*time.Minute, containerRunning), podOfTest("b", 5*time.Minute, failing)},
			want: PodHealthStatus{
				Reason: locustv2.ReasonPodConfigError,
				Message: "ConfigurationError: 1 pod(s) affected [b]: " + message +
					". Delete the LocustTest, create or correct the ConfigMap, then create the LocustTest again.",
				FailedPods: []PodFailureInfo{{Name: "b", FailureType: locustv2.ReasonPodConfigError, ErrorMessage: message}},
			}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reconciler, _ := newTestReconciler(tt.pods...)

			status, requeueAfter := reconciler.checkPodHealth(t.Context(), newTestLocustTestCR("my-test", "default"), nil, false)

			assert.Equal(t, tt.want, status)
			if tt.wantRequeue {
				assert.InDelta(t, podStartupGracePeriod, requeueAfter, float64(10*time.Second))
			} else {
				assert.Zero(t, requeueAfter)
			}
		})
	}
}

// Pods of a deleted test keep its labels until garbage collection is done with
// them. They must not fail a new test with the same name.
func TestCheckPodHealth_IgnoresPodsOfOtherJobs(t *testing.T) {
	crashedPodOf := func(name string, job types.UID) *corev1.Pod {
		pod := podOfTest(name, 5*time.Minute, exited(1, "Error", ""))
		pod.OwnerReferences = []metav1.OwnerReference{
			{APIVersion: "batch/v1", Kind: "Job", Name: "my-test-worker", UID: job, Controller: ptr.To(true)},
		}
		return pod
	}
	lt := newTestLocustTestCR("my-test", "default")
	reconciler, _ := newTestReconciler(crashedPodOf("old", "old-job"), crashedPodOf("own", "own-job"))

	status, _ := reconciler.checkPodHealth(t.Context(), lt, []types.UID{"new-job"}, false)
	assert.True(t, status.Healthy)

	status, _ = reconciler.checkPodHealth(t.Context(), lt, []types.UID{"own-job"}, false)
	require.Len(t, status.FailedPods, 1)
	assert.Equal(t, "own", status.FailedPods[0].Name)
	assert.Equal(t, "my-test-worker", status.FailedPods[0].Job)
}

type listErrorClient struct{ client.Client }

func (listErrorClient) List(context.Context, client.ObjectList, ...client.ListOption) error {
	return errors.New("connection refused")
}

// An error that may pass must not fail the test.
func TestCheckPodHealth_ListError(t *testing.T) {
	reconciler, _ := newTestReconciler()
	reconciler.Client = listErrorClient{reconciler.Client}

	status, requeueAfter := reconciler.checkPodHealth(t.Context(), newTestLocustTestCR("my-test", "default"), nil, false)

	assert.Equal(t, PodHealthStatus{Healthy: true, Reason: locustv2.ReasonPodsHealthy, Message: "Pod health check pending"}, status)
	assert.Zero(t, requeueAfter)
}
