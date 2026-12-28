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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

const testReason = "p95 910 ms is above 800 ms"

// podOf returns the pod that the Job controller creates for a Job, with the
// Locust container in the given state. The other containers have failed too, to
// show that they are not mistaken for Locust.
func podOf(job *batchv1.Job, state corev1.ContainerState) *corev1.Pod {
	other := corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 99, Message: "not Locust"}}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:            job.Name + "-x7k2p",
			Namespace:       job.Namespace,
			Labels:          job.Spec.Template.Labels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind(kindJob))},
		},
		Spec: *job.Spec.Template.Spec.DeepCopy(),
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{{Name: resources.MetricsExporterContainerName, State: other}},
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "injected", State: other},
				{Name: job.Name, State: state},
			},
		},
	}
}

var stillRunning = corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}

func exited(code int32, reason, message string) corev1.ContainerState {
	return corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: code, Reason: reason, Message: message}}
}

func TestContainerExit_Describe(t *testing.T) {
	tests := []struct {
		name  string
		state corev1.ContainerState
		pod   corev1.PodStatus
		want  string
	}{
		{name: "code and message", state: exited(1, "Error", testReason),
			want: "Locust exited with code 1: p95 910 ms is above 800 ms"},
		{name: "code only", state: exited(1, "Error", ""), want: "Locust exited with code 1"},
		{name: "code 2 is not explained", state: exited(2, "Error", ""), want: "Locust exited with code 2"},
		{name: "out of memory", state: exited(137, "OOMKilled", ""), want: "Locust exited with code 137 (OOMKilled, out of memory)"},
		{name: "out of memory in a child process", state: exited(1, "OOMKilled", ""), want: "Locust exited with code 1 (OOMKilled, out of memory)"},
		{name: "killed", state: exited(137, "Error", ""), want: "Locust exited with code 137 (SIGKILL)"},
		{name: "terminated", state: exited(143, "Error", ""), want: "Locust exited with code 143 (SIGTERM)"},
		{name: "a reason the operator does not know", state: exited(3, "Odd", ""), want: "Locust exited with code 3 (Odd)"},
		{name: "container lost, the code is made up",
			state: exited(137, "ContainerStatusUnknown", "The container could not be located when the pod was terminated"),
			want:  "Locust ended with an unknown exit code: The container could not be located when the pod was terminated"},
		{name: "container never ran", state: exited(128, "StartError", "exec: \"locus\": executable file not found in $PATH"),
			want: `Locust could not be started: exec: "locus": executable file not found in $PATH`},
		{name: "evicted", state: exited(137, "Error", ""),
			pod:  corev1.PodStatus{Reason: "Evicted", Message: "The node was low on resource: memory. "},
			want: "Locust exited with code 137 (SIGKILL). The pod failed with reason Evicted: The node was low on resource: memory."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pod := &corev1.Pod{Status: tt.pod}
			assert.Equal(t, tt.want, newContainerExit(pod, "locust", tt.state.Terminated).describe("Locust"))
		})
	}
}

// Logs can contain secrets, so they must not get into the status.
func TestNewContainerExit_DropsLogs(t *testing.T) {
	withPolicy := func(policy corev1.TerminationMessagePolicy) *corev1.Pod {
		return &corev1.Pod{Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "init", TerminationMessagePolicy: policy}},
			Containers:     []corev1.Container{{Name: "main", TerminationMessagePolicy: policy}},
		}}
	}
	state := exited(1, "Error", "token=hunter2").Terminated
	for _, name := range []string{"init", "main"} {
		assert.Equal(t, "token=hunter2", newContainerExit(withPolicy(""), name, state).message)
		assert.Equal(t, "token=hunter2", newContainerExit(withPolicy(corev1.TerminationMessageReadFile), name, state).message)
		assert.Empty(t, newContainerExit(withPolicy(corev1.TerminationMessageFallbackToLogsOnError), name, state).message)
	}
}

func TestSanitise(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"empty", "", ""},
		{"only white space", " \r\n\t ", ""},
		{"trimmed", "  slow\n", "slow"},
		{"one line", "slow\r\n\r\n\terrors", "slow errors"},
		{"control characters", "a\x00b\x1b[31mred\u0085c", "a b [31mred c"},
		{"other languages", "Fehlerquote über 1 %", "Fehlerquote über 1 %"},
		{"longest", strings.Repeat("ü", maxQuotedLength), strings.Repeat("ü", maxQuotedLength)},
		{"too long", strings.Repeat("ü", maxQuotedLength+1), strings.Repeat("ü", maxQuotedLength) + "..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { assert.Equal(t, tt.want, sanitise(tt.in)) })
	}
}

// countingReader counts the lists it answers.
type countingReader struct {
	client.Client
	lists int
	err   error
}

func (c *countingReader) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	c.lists++
	if c.err != nil {
		return c.err
	}
	return c.Client.List(ctx, list, opts...)
}

func TestFindMasterExit(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	master, worker := owned[1].(*batchv1.Job), owned[2].(*batchv1.Job)
	earlier := master.DeepCopy()
	earlier.UID = "earlier-uid"

	done := podOf(master, exited(1, "Error", testReason))
	running := podOf(master, stillRunning)
	want := &containerExit{code: 1, reason: "Error", message: testReason}

	// The API server is asked for the pods with a label that this one lost
	unlabelled := func(pod *corev1.Pod) *corev1.Pod {
		pod = pod.DeepCopy()
		delete(pod.Labels, resources.LabelPodName)
		return pod
	}

	refused := podOf(master, corev1.ContainerState{})
	refused.Status = corev1.PodStatus{Phase: corev1.PodFailed, Reason: "OutOfcpu", Message: "Node didn't have enough\nresource: cpu"}
	disruption := func(pod *corev1.Pod, status corev1.ConditionStatus) *corev1.Pod {
		pod = pod.DeepCopy()
		pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.DisruptionTarget, Status: status,
			Reason: "DeletionByTaintManager", Message: "node is\ngone", LastTransitionTime: testNow}}
		return pod
	}
	lost := disruption(running, corev1.ConditionTrue)
	notDisrupted := disruption(running, corev1.ConditionFalse)
	// The end of the container, relative to the disruption
	ended := func(after time.Duration) *corev1.Pod {
		pod := disruption(done, corev1.ConditionTrue)
		pod.Status.ContainerStatuses[1].State.Terminated.FinishedAt = metav1.NewTime(testNow.Add(after))
		return pod
	}
	// The kubelet sets the time again when the containers have ended
	shutdown := ended(-time.Minute)
	shutdown.Status.Conditions[0].Reason = corev1.PodReasonTerminationByKubelet
	wantDisrupted := &containerExit{code: 1, reason: "Error", message: testReason, podFailure: "DeletionByTaintManager: node is gone"}

	tests := []struct {
		name        string
		cache, api  []client.Object
		cacheErr    error
		apiErr      error
		want        *containerExit
		wantAPIRead int
		wantErr     bool
	}{
		{name: "in the cache", cache: []client.Object{done}, api: []client.Object{done}, want: want},
		{name: "being deleted", cache: []client.Object{beingDeleted(done)}, want: want},
		{name: "deleted, but still in the cache", cache: []client.Object{done}, want: want},
		{name: "cache behind, pod still running there", cache: []client.Object{running}, api: []client.Object{done}, want: want, wantAPIRead: 1},
		{name: "cache behind, no pod there", api: []client.Object{done}, want: want, wantAPIRead: 1},
		{name: "cache fails", cacheErr: errors.New("no"), api: []client.Object{done}, want: want, wantAPIRead: 1},
		{name: "pod gone", wantAPIRead: 1},
		{name: "pod gone, but still in the cache", cache: []client.Object{running}, wantAPIRead: 1, wantErr: true},
		{name: "label removed", cache: []client.Object{unlabelled(running)}, api: []client.Object{unlabelled(done)}, want: want, wantAPIRead: 1},
		{name: "label removed, still running", cache: []client.Object{unlabelled(running)}, api: []client.Object{unlabelled(running)}, wantAPIRead: 1},
		{name: "API server fails", apiErr: errors.New("no"), wantAPIRead: 1, wantErr: true},
		{name: "API server fails, but the cache has the state", cache: []client.Object{done}, apiErr: errors.New("no"), want: want},
		{name: "cache fails, pod gone", cacheErr: errors.New("no"), wantAPIRead: 1},
		{name: "pods of the worker Job and of an earlier test", wantAPIRead: 1, api: []client.Object{
			podOf(worker, exited(1, "Error", "worker")), podOf(earlier, exited(1, "Error", "earlier"))}},
		{name: "refused by the kubelet", cache: []client.Object{refused}, api: []client.Object{refused}, wantAPIRead: 1,
			want: &containerExit{unknown: true, podFailure: "OutOfcpu: Node didn't have enough resource: cpu"}},
		{name: "node lost", cache: []client.Object{running}, api: []client.Object{lost}, wantAPIRead: 1,
			want: &containerExit{unknown: true, podFailure: "DeletionByTaintManager: node is gone"}},
		{name: "node lost, pod gone since", cache: []client.Object{lost}, wantAPIRead: 1,
			want: &containerExit{unknown: true, podFailure: "DeletionByTaintManager: node is gone"}},
		{name: "disrupted in the cache, but ended", cache: []client.Object{lost}, api: []client.Object{done}, want: want, wantAPIRead: 1},
		{name: "disrupted, then ended", cache: []client.Object{ended(time.Second)}, want: wantDisrupted},
		{name: "disrupted and ended in the same second", cache: []client.Object{ended(0)}, want: wantDisrupted},
		{name: "disrupted, time of the end unknown", cache: []client.Object{disruption(done, corev1.ConditionTrue)}, want: wantDisrupted},
		{name: "ended, then disrupted", cache: []client.Object{ended(-time.Second)}, want: want},
		{name: "ended by the kubelet", cache: []client.Object{shutdown},
			want: &containerExit{code: 1, reason: "Error", message: testReason, podFailure: "TerminationByKubelet: node is gone"}},
		{name: "disruption that did not happen", cache: []client.Object{notDisrupted}, api: []client.Object{notDisrupted}, wantAPIRead: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			build := func(objs []client.Object, err error) *countingReader {
				return &countingReader{Client: fake.NewClientBuilder().WithScheme(newTestScheme()).WithObjects(objs...).Build(), err: err}
			}
			api := build(tt.api, tt.apiErr)
			r := &LocustTestReconciler{Client: build(tt.cache, tt.cacheErr), APIReader: api}

			obs := observation{master: present(master.Name, master), worker: present(worker.Name, worker)}
			cached := obs.listPods(context.Background(), r.Client)
			exit, err := r.findMasterExit(context.Background(), lt, obs, cached)
			assert.Equal(t, tt.want, exit)
			assert.Equal(t, tt.wantErr, err != nil)
			assert.Equal(t, tt.wantAPIRead, api.lists)
		})
	}

	r := &LocustTestReconciler{}
	exit, err := r.findMasterExit(context.Background(), lt, observation{master: gone(master.Name, nil)}, testPods{})
	require.NoError(t, err)
	assert.Nil(t, exit)
}

// A failed list of the cached pods does not end the test. It only has to be tried
// again if workers wait for the master.
func TestReconcile_PodsCannotBeListed(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		t.Run(fmt.Sprintf("workers wait: %v", waiting), func(t *testing.T) {
			lt, phase := testInPhase(locustv2.PhaseRunning), locustv2.PhaseRunning
			if waiting {
				lt, phase = masterReadyTest(), locustv2.PhasePending
			}
			r, _ := newTestReconciler(append(ownedResources(t, lt), lt)...)
			cache := &countingReader{Client: r.Client, err: errors.New("connection refused")}
			r.Client = cache

			current, _, err := reconcileOnce(t, r, lt)
			if waiting {
				require.ErrorIs(t, err, cache.err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, phase, current.Status.Phase)
			assert.Equal(t, "Pod health check pending", findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy).Message)
			assert.Equal(t, 1, cache.lists)
		})
	}
}

// After the grace period a failed pod ends the test, often before the Job has
// been marked as failed. Within it, the failed Job does. If Locust ended with an error
// on the master, that is the result of the test and not a pod failure.
func TestReconcile_FailedPodEndsTest(t *testing.T) {
	tests := []struct {
		name          string
		master        corev1.ContainerState
		worker        corev1.ContainerState
		wantCompleted string
		wantHealth    string
	}{
		{
			name:          "master",
			master:        exited(1, "Error", testReason),
			worker:        stillRunning,
			wantCompleted: "Locust exited with code 1: " + testReason,
			wantHealth:    msgLocustFailed,
		},
		{
			name:          "master with sys.exit(-1)",
			master:        exited(255, "Error", ""),
			worker:        stillRunning,
			wantCompleted: "Locust exited with code 255",
			wantHealth:    msgLocustFailed,
		},
		{
			name:          "master killed",
			master:        exited(137, "Error", ""),
			worker:        stillRunning,
			wantCompleted: "Locust exited with code 137 (SIGKILL)",
			wantHealth:    "Container my-test-master exited with code 137 (SIGKILL)",
		},
		{
			name:          "master terminated",
			master:        exited(143, "Error", ""),
			worker:        stillRunning,
			wantCompleted: "Locust exited with code 143 (SIGTERM)",
			wantHealth:    "Container my-test-master exited with code 143 (SIGTERM)",
		},
		{
			name:          "master could not be started",
			master:        exited(127, "ContainerCannotRun", ""),
			worker:        stillRunning,
			wantCompleted: "Locust could not be started",
			wantHealth:    "Container my-test-master could not be started",
		},
		{
			name:          "master out of memory",
			master:        exited(137, "OOMKilled", ""),
			worker:        stillRunning,
			wantCompleted: "Locust exited with code 137 (OOMKilled, out of memory)",
			wantHealth:    "Container my-test-master exited with code 137 (OOMKilled, out of memory)",
		},
		{
			name:          "child process of the master out of memory",
			master:        exited(1, "OOMKilled", ""),
			worker:        stillRunning,
			wantCompleted: "Locust exited with code 1 (OOMKilled, out of memory)",
			wantHealth:    "Container my-test-master exited with code 1 (OOMKilled, out of memory)",
		},
		{
			name:          "master and worker",
			master:        exited(1, "Error", testReason),
			worker:        exited(3, "Error", ""),
			wantCompleted: "Locust exited with code 1: " + testReason,
			wantHealth:    "1 pod(s) affected [my-test-worker-x7k2p]: Container my-test-worker exited with code 3",
		},
		{
			name:          "worker",
			master:        stillRunning,
			worker:        exited(137, "OOMKilled", ""),
			wantCompleted: "[my-test-worker-x7k2p]: Container my-test-worker exited with code 137 (OOMKilled, out of memory)",
			wantHealth:    "Container my-test-worker exited with code 137 (OOMKilled, out of memory)",
		},
	}
	for _, tt := range tests {
		for name, jobsFailed := range map[string]bool{"after the grace period": false, "within it": true} {
			t.Run(tt.name+" "+name, func(t *testing.T) {
				lt := testInPhase(locustv2.PhaseRunning)
				objs := append(ownedResources(t, lt), lt)
				for i, state := range []corev1.ContainerState{tt.master, tt.worker} {
					job := objs[i+1].(*batchv1.Job)
					pod := locustPodOf(job, state)
					if jobsFailed {
						pod.CreationTimestamp = metav1.Now()
						if state.Terminated != nil {
							failedJob(job)
						}
					}
					objs = append(objs, pod)
				}
				r, recorder := newTestReconciler(objs...)

				current, _, err := reconcileOnce(t, r, lt)
				require.NoError(t, err)
				assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
				completed := findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted)
				assert.Contains(t, completed.Message, tt.wantCompleted)
				healthy := findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy)
				assert.Contains(t, healthy.Message, tt.wantHealth)
				assert.Equal(t, tt.wantHealth == msgLocustFailed, healthy.Status == metav1.ConditionTrue)
				events := collectEvents(recorder)
				assert.Contains(t, events, "Warning TestFailed Load test execution failed: "+completed.Message)
				assert.Equal(t, healthy.Status == metav1.ConditionFalse, slices.Contains(events, "Warning PodFailure "+healthy.Message))
			})
		}
	}
}

// failedJob gives a Job the state that the Job controller writes for a failure.
func failedJob(job *batchv1.Job) {
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue,
		Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit"}}
}

// beingDeleted returns the pod as it is while something still holds it back.
func beingDeleted(pod *corev1.Pod) *corev1.Pod {
	pod = pod.DeepCopy()
	pod.DeletionTimestamp, pod.Finalizers = &testNow, []string{batchv1.JobTrackingFinalizer}
	return pod
}

// locustPodOf is podOf with only the Locust container, older than the grace period.
func locustPodOf(job *batchv1.Job, state corev1.ContainerState) *corev1.Pod {
	pod := podOf(job, state)
	pod.CreationTimestamp = metav1.NewTime(time.Now().Add(-podStartupGracePeriod - time.Minute))
	pod.Status.InitContainerStatuses = nil
	pod.Status.ContainerStatuses = pod.Status.ContainerStatuses[1:]
	return pod
}

// Master and workers can fail together, and either can be the cause.
func TestReconcile_MasterAndWorkerFail(t *testing.T) {
	const refused = "Test failed. The pod failed with reason OutOfcpu: no cpu left"
	const oom = "CrashLoopBackOff: 1 pod(s) affected [my-test-worker-x7k2p]: Container my-test-worker exited with code 137 (OOMKilled, out of memory)"
	unschedulable := func(job *batchv1.Job, suffix string) *corev1.Pod {
		pod := podOf(job, corev1.ContainerState{})
		pod.Name = job.Name + suffix
		pod.Status = corev1.PodStatus{Phase: corev1.PodPending, Conditions: []corev1.PodCondition{
			{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Message: "0/3 nodes are available"}}}
		return pod
	}
	tests := []struct {
		name  string
		setup func(master, worker *batchv1.Job) []client.Object
		want  string
	}{
		{"worker crashed, master unschedulable", func(m, w *batchv1.Job) []client.Object {
			failedJob(w)
			return []client.Object{unschedulable(m, "-a"), locustPodOf(w, exited(137, "OOMKilled", ""))}
		}, "SchedulingError: 1 pod(s) affected [my-test-master-a]: 0/3 nodes are available. The worker Job also failed: " + oom},
		{"worker crashed, master and another worker unschedulable", func(m, w *batchv1.Job) []client.Object {
			failedJob(w)
			return []client.Object{unschedulable(m, "-a"), unschedulable(w, "-b"), locustPodOf(w, exited(137, "OOMKilled", ""))}
		}, "SchedulingError: 2 pod(s) affected [my-test-master-a, my-test-worker-b]: 0/3 nodes are available. The worker Job also failed: " + oom},
		{"worker crashed, its pod is gone, master unschedulable", func(m, w *batchv1.Job) []client.Object {
			failedJob(w)
			return []client.Object{unschedulable(m, "-a")}
		}, "SchedulingError: 1 pod(s) affected [my-test-master-a]: 0/3 nodes are available. The worker Job also failed: Job has reached the specified backoff limit"},
		{"worker out of memory, master pod exited", func(m, w *batchv1.Job) []client.Object {
			failedJob(w)
			return []client.Object{locustPodOf(m, exited(1, "Error", "")), locustPodOf(w, exited(137, "OOMKilled", ""))}
		}, "Locust exited with code 1. The worker Job also failed: " + oom},
		{"worker out of memory, master Job failed", func(m, w *batchv1.Job) []client.Object {
			failedJob(m)
			failedJob(w)
			return []client.Object{locustPodOf(m, exited(1, "Error", "")), locustPodOf(w, exited(137, "OOMKilled", ""))}
		}, "Locust exited with code 1. The worker Job also failed: " + oom},
		{"worker ended after the master, its Job has not failed", func(m, w *batchv1.Job) []client.Object {
			failedJob(m)
			return []client.Object{locustPodOf(m, exited(1, "Error", "")), locustPodOf(w, exited(1, "Error", ""))}
		}, "Locust exited with code 1"},
		{"only the worker crashed, named once", func(m, w *batchv1.Job) []client.Object {
			failedJob(w)
			return []client.Object{locustPodOf(m, stillRunning), locustPodOf(w, exited(137, "OOMKilled", ""))}
		}, oom},
		{"master Job failed, its pod is gone", func(m, _ *batchv1.Job) []client.Object {
			failedJob(m)
			return nil
		}, "Test failed: Job has reached the specified backoff limit"},
		{"master refused by the kubelet", func(m, _ *batchv1.Job) []client.Object {
			failedJob(m)
			pod := locustPodOf(m, stillRunning)
			pod.Status = corev1.PodStatus{Phase: corev1.PodFailed, Reason: "OutOfcpu", Message: "no cpu left"}
			return []client.Object{pod}
		}, refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			objs := ownedResources(t, lt)
			objs = append(objs, tt.setup(objs[1].(*batchv1.Job), objs[2].(*batchv1.Job))...)
			r, _ := newTestReconciler(append(objs, lt)...)

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
			assert.Equal(t, tt.want, findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted).Message)
			assert.Equal(t, tt.want, readyOf(t, current).Message)
			wantReason := locustv2.ReasonResourcesFailed
			if tt.want == refused {
				wantReason = locustv2.ReasonMasterDisrupted
			}
			assert.Equal(t, wantReason, readyOf(t, current).Reason)
		})
	}
}

// Kubernetes rejects a status with a longer message, and the test would stay
// Running. Every text from elsewhere is as long as it can be here.
func TestReconcile_ConditionMessagesFit(t *testing.T) {
	const limit = 32768
	long := strings.Repeat("\U0001F997", 10000)
	waiting := func(reason string) corev1.ContainerState {
		return corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: long}}
	}
	crashLoop := func(pod *corev1.Pod) {
		pod.Status.Reason, pod.Status.Message = long, long
		pod.Status.ContainerStatuses[0].State = waiting(reasonCrashLoopBackOff)
		pod.Status.ContainerStatuses[0].LastTerminationState = exited(1, long, long)
	}
	tests := []struct {
		name  string
		setup func(master, worker *batchv1.Job, masterPod, workerPod *corev1.Pod)
	}{
		{"image", func(_, _ *batchv1.Job, _, pod *corev1.Pod) {
			pod.Status.ContainerStatuses[0].State = waiting("ErrImagePull")
		}},
		{"config", func(_, _ *batchv1.Job, _, pod *corev1.Pod) {
			pod.Status.ContainerStatuses[0].State = waiting(reasonCreateContainerConfigError)
		}},
		{"scheduling", func(_, _ *batchv1.Job, _, pod *corev1.Pod) {
			pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Message: long}}
		}},
		{"crash loop", func(_, _ *batchv1.Job, _, pod *corev1.Pod) { crashLoop(pod) }},
		{"worker Job", func(_, w *batchv1.Job, _, _ *corev1.Pod) {
			failedJob(w)
			w.Status.Conditions[0].Message = long
		}},
		{"master Job", func(m, _ *batchv1.Job, _, _ *corev1.Pod) {
			failedJob(m)
			m.Status.Conditions[0].Message = long
		}},
		{"both Jobs and pods", func(m, w *batchv1.Job, masterPod, workerPod *corev1.Pod) {
			failedJob(m)
			failedJob(w)
			masterPod.Status.ContainerStatuses[0].State = exited(1, long, long)
			masterPod.Status.Reason, masterPod.Status.Message = long, long
			crashLoop(workerPod)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			objs := ownedResources(t, lt)
			master, worker := objs[1].(*batchv1.Job), objs[2].(*batchv1.Job)
			template := locustPodOf(worker, stillRunning)
			masterPod := locustPodOf(master, stillRunning)
			tt.setup(master, worker, masterPod, template)
			objs = append(objs, lt, masterPod)
			for i := range maxNamedPods + 2 {
				pod := template.DeepCopy()
				pod.Name = fmt.Sprintf("%s-%03d", strings.Repeat("n", 200), i)
				objs = append(objs, pod)
			}
			r, _ := newTestReconciler(objs...)

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
			for _, c := range current.Status.Conditions {
				assert.LessOrEqual(t, len(c.Message), limit, c.Type)
			}
		})
	}
}

// The termination message can be the end of the logs, whichever way the message
// of the pod is built. Logs must not get into any condition.
func TestReconcile_NoLogsInConditions(t *testing.T) {
	const secret = "token=hunter2"
	last := exited(1, "Error", secret)
	states := map[string]corev1.ContainerStatus{
		"terminated": {State: last},
		"crash loop": {LastTerminationState: last, State: corev1.ContainerState{
			Waiting: &corev1.ContainerStateWaiting{Reason: reasonCrashLoopBackOff, Message: "back-off 10s"}}},
	}
	for name, status := range states {
		for _, injected := range []bool{false, true} {
			for _, jobFailed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, injected=%t, worker Job failed=%t", name, injected, jobFailed), func(t *testing.T) {
					lt := testInPhase(locustv2.PhaseRunning)
					objs := ownedResources(t, lt)
					master, worker := objs[1].(*batchv1.Job), objs[2].(*batchv1.Job)
					masterState := stillRunning
					if jobFailed {
						failedJob(worker)
						masterState = exited(1, "Error", "")
					}
					pod := locustPodOf(worker, stillRunning)
					container := &pod.Spec.Containers[0]
					if injected {
						pod.Spec.Containers = append(pod.Spec.Containers, corev1.Container{Name: "injected"})
						container = &pod.Spec.Containers[len(pod.Spec.Containers)-1]
					}
					container.TerminationMessagePolicy = corev1.TerminationMessageFallbackToLogsOnError
					failed := status
					failed.Name = container.Name
					pod.Status.ContainerStatuses = []corev1.ContainerStatus{failed}
					r, recorder := newTestReconciler(append(objs, lt, locustPodOf(master, masterState), pod)...)

					current, _, err := reconcileOnce(t, r, lt)
					require.NoError(t, err)
					assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
					assert.Contains(t, findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted).Message,
						"Container "+container.Name+" exited with code 1")
					for _, c := range current.Status.Conditions {
						assert.NotContains(t, c.Message, secret, c.Type)
					}
					assert.NotContains(t, strings.Join(collectEvents(recorder), "\n"), secret)
				})
			}
		}
	}
}
