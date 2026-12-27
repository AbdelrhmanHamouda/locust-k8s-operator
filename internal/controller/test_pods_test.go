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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

const nodeLost = "The pod failed with reason DeletionByTaintManager: Taint manager: deleting due to NoExecute taint"

// stoppingPod returns the pod of a Job that has to be gone at the given time.
func stoppingPod(job *batchv1.Job, state corev1.ContainerState, deadline time.Time) *corev1.Pod {
	pod := beingDeleted(livePodOf(job, state, true))
	pod.DeletionTimestamp = &metav1.Time{Time: deadline}
	pod.Status.Conditions = append(pod.Status.Conditions, corev1.PodCondition{
		Type: corev1.DisruptionTarget, Status: corev1.ConditionTrue, Reason: "DeletionByTaintManager",
		Message: "Taint manager: deleting due to NoExecute taint", LastTransitionTime: metav1.NewTime(time.Now().Add(-time.Minute))})
	return pod
}

func TestReconcile_MasterPodIsStopped(t *testing.T) {
	soon, longAgo := time.Now().Add(30*time.Second), time.Now().Add(-time.Hour)
	tests := []struct {
		name  string
		setup func(master, worker *batchv1.Job) *corev1.Pod
		want  string // message of the end, "" if the test goes on
	}{
		{"Locust still stops", func(m, _ *batchv1.Job) *corev1.Pod {
			return stoppingPod(m, stillRunning, soon)
		}, ""},
		{"Locust still stops, but the Job failed, as before Kubernetes 1.31", func(m, _ *batchv1.Job) *corev1.Pod {
			failedJob(m)
			return stoppingPod(m, stillRunning, soon)
		}, ""},
		{"Locust still stops, but the worker Job failed", func(m, w *batchv1.Job) *corev1.Pod {
			failedJob(w)
			return stoppingPod(m, stillRunning, soon)
		}, ""},
		{"the node is lost", func(m, _ *batchv1.Job) *corev1.Pod {
			return stoppingPod(m, stillRunning, longAgo)
		}, "Test failed. " + nodeLost},
		{"the pod garbage collector gave up", func(m, _ *batchv1.Job) *corev1.Pod {
			pod := stoppingPod(m, stillRunning, soon)
			pod.Status.Phase = corev1.PodFailed
			return pod
		}, "Test failed. " + nodeLost},
		{"Locust ended", func(m, _ *batchv1.Job) *corev1.Pod {
			failedJob(m)
			return stoppingPod(m, exited(1, "Error", ""), soon)
		}, "Locust exited with code 1. " + nodeLost},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			objs := ownedResources(t, lt)
			pod := tt.setup(objs[1].(*batchv1.Job), objs[2].(*batchv1.Job))
			r, _ := newTestReconciler(append(objs, lt, pod)...)

			current, result, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			if tt.want == "" {
				assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
				healthy := findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy)
				assert.Equal(t, locustv2.ReasonMasterDisrupted, healthy.Reason)
				assert.Equal(t, nodeLost, healthy.Message)
				assert.InDelta(t, 90*time.Second, result.RequeueAfter, float64(10*time.Second))
				return
			}
			assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
			assert.Equal(t, locustv2.ReasonMasterDisrupted, readyOf(t, current).Reason)
			assert.Contains(t, readyOf(t, current).Message, tt.want)
		})
	}
}

// The deletion of the Job is the cause, and its pod goes with it.
func TestReconcile_MasterJobDeletedWithItsPod(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	objs := ownedResources(t, lt)
	master := objs[1].(*batchv1.Job)
	master.DeletionTimestamp, master.Finalizers = &testNow, []string{metav1.FinalizerDeleteDependents}
	r, _ := newTestReconciler(append(objs, lt, stoppingPod(master, stillRunning, time.Now()))...)

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.ReasonJobDeleted, readyOf(t, current).Reason)
}

// The pod is gone when the operator sees that its Job has finished.
func TestReconcile_LastStateOfMasterPod(t *testing.T) {
	tests := []struct {
		name       string
		pod        func(master *batchv1.Job) *corev1.Pod
		complete   bool
		wantReason string
		want       string
	}{
		{"finished, as with a TTL of 0", func(m *batchv1.Job) *corev1.Pod {
			return beingDeleted(livePodOf(m, exited(0, "Completed", "all good"), false))
		}, true, locustv2.ReasonTestSucceeded, "Test completed successfully: all good"},
		{"deleted by force", func(m *batchv1.Job) *corev1.Pod {
			return beingDeleted(livePodOf(m, stillRunning, true))
		}, false, locustv2.ReasonMasterDisrupted, "Test failed. The pod was deleted before Locust ended"},
		{"the watch missed the end", func(m *batchv1.Job) *corev1.Pod {
			return livePodOf(m, stillRunning, true)
		}, false, locustv2.ReasonTestFailed, "Test failed: Job has reached the specified backoff limit"},
		{"pod of an earlier test", func(m *batchv1.Job) *corev1.Pod {
			earlier := m.DeepCopy()
			earlier.UID = "earlier-uid"
			return beingDeleted(livePodOf(earlier, exited(1, "Error", "earlier"), false))
		}, false, locustv2.ReasonTestFailed, "Test failed: Job has reached the specified backoff limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			objs := ownedResources(t, lt)
			master := objs[1].(*batchv1.Job)
			failedJob(master)
			if tt.complete {
				master.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			}
			r, _ := newTestReconciler(append(objs, lt)...)
			r.deletedJobs.recordPod(event.DeleteEvent{Object: tt.pod(master)})

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			completed := findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted)
			assert.Equal(t, tt.wantReason, completed.Reason)
			assert.Equal(t, tt.want, completed.Message)
			assert.Empty(t, r.deletedJobs.masterPods, "a finished test needs no memory")
		})
	}
}

// The Job and its pod come from two watches, and that of the pods can be behind.
func TestReconcile_WaitsForTheLastStateOfTheMasterPod(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	objs := ownedResources(t, lt)
	master := objs[1].(*batchv1.Job)
	failedJob(master)
	r, _ := newTestReconciler(append(objs, lt)...)
	api := r.Client
	r.Client = &oldPods{Client: api, pod: livePodOf(master, stillRunning, true)}

	current, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Equal(t, time.Second, result.RequeueAfter)

	r.Client = api
	r.deletedJobs.recordPod(event.DeleteEvent{Object: beingDeleted(livePodOf(master, exited(3, "Error", ""), false))})
	current, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, "Locust exited with code 3", readyOf(t, current).Message)
}

// oldPods is a client whose cache still has a pod that no longer exists.
type oldPods struct {
	client.Client
	pod *corev1.Pod
}

func (c *oldPods) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if pods, ok := list.(*corev1.PodList); ok {
		pods.Items = []corev1.Pod{*c.pod}
		return nil
	}
	return c.Client.List(ctx, list, opts...)
}

// A pod that is gone must not hold back or start anything.
func TestReconcile_DeletedMasterPodStartsNoWorkers(t *testing.T) {
	r, lt := waitingTest(t)
	pod := beingDeleted(livePodOf(jobNamed(t, r, "my-test-master"), runningSince(time.Hour), true))
	r.deletedJobs.recordPod(event.DeleteEvent{Object: pod})

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.ReasonMasterDisrupted, readyOf(t, current).Reason)
	assert.True(t, *jobNamed(t, r, "my-test-worker").Spec.Suspend)
}

// No reconcile saw the pod between its deletion and the end of Locust. Only the
// watch did.
func TestReconcile_StopSeenOnlyByTheWatch(t *testing.T) {
	const succeeded = msgTestSucceeded + ": all good"
	done := exited(0, "Completed", "all good")
	stopping := func(m *batchv1.Job) *corev1.Pod { return beingDeleted(livePodOf(m, stillRunning, true)) }
	tests := []struct {
		name  string
		event func(master *batchv1.Job) *corev1.Pod
		gone  bool // the pod no longer exists
		want  string
	}{
		{"stopped", stopping, false, "Test failed, but Locust exited with code 0: all good. " + msgPodDeleted},
		{"stopped, pod gone", stopping, true, "Test failed, but Locust exited with code 0: all good. " + msgPodDeleted},
		{"evicted", func(m *batchv1.Job) *corev1.Pod { return stoppingPod(m, stillRunning, time.Now()) }, false,
			"Test failed, but Locust exited with code 0: all good. " + nodeLost},
		{"not stopped", func(m *batchv1.Job) *corev1.Pod { return livePodOf(m, stillRunning, true) }, false, succeeded},
		{"deleted after Locust ended", func(m *batchv1.Job) *corev1.Pod { return beingDeleted(livePodOf(m, done, false)) }, false, succeeded},
		{"pod of an earlier test", func(m *batchv1.Job) *corev1.Pod {
			earlier := m.DeepCopy()
			earlier.UID = "earlier-uid"
			return stopping(earlier)
		}, false, succeeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			objs := ownedResources(t, lt)
			master := objs[1].(*batchv1.Job)
			master.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			pod := beingDeleted(livePodOf(master, done, false))
			objs = append(objs, lt)
			if !tt.gone {
				objs = append(objs, pod)
			}
			r, _ := newTestReconciler(objs...)
			r.deletedJobs.recordStop(tt.event(master))
			r.deletedJobs.recordStop(pod)
			if tt.gone {
				r.deletedJobs.recordPod(event.DeleteEvent{Object: pod})
			}

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			completed := findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted)
			healthy := findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy)
			assert.Equal(t, tt.want, completed.Message)
			if tt.want == succeeded {
				assert.Equal(t, metav1.ConditionTrue, healthy.Status)
			} else {
				assert.Equal(t, locustv2.ReasonMasterDisrupted, completed.Reason)
				assert.Equal(t, metav1.ConditionFalse, healthy.Status)
				assert.Equal(t, locustv2.ReasonMasterDisrupted, healthy.Reason)
			}
			assert.Empty(t, r.deletedJobs.stops, "a finished test needs no memory")
		})
	}
}

// What an earlier reconcile wrote down counts if the pod no longer tells.
func TestNextStatus_RecordedStop(t *testing.T) {
	complete, failed := jobWith(0, batchv1.JobComplete), jobWith(0, batchv1.JobFailed)
	tests := []struct {
		name   string
		master *batchv1.Job
		exit   *containerExit
		want   string // of the TestCompleted condition
	}{
		{"pod gone", failed, nil, "Test failed. " + msgPodDeleted},
		{"pod gone, Job complete", complete, nil, "Test failed. " + msgPodDeleted},
		{"exit code known", complete, &containerExit{}, "Test failed, but Locust exited with code 0. " + msgPodDeleted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newStatusTestCR(locustv2.PhaseRunning)
			obs := observation{now: testNow, master: present("m", jobWith(1)), worker: present("w", jobWith(1)),
				pods: &PodHealthStatus{Healthy: true}, masterStop: &masterStop{why: msgPodDeleted, left: time.Minute}, stopped: msgPodDeleted}
			lt.Status = nextStatus(lt, obs)
			require.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)

			obs.masterStop, obs.stopped, obs.master, obs.masterExit = nil, "", present("m", tt.master), tt.exit
			status := nextStatus(lt, obs)
			assert.Equal(t, tt.want, findCondition(status.Conditions, locustv2.ConditionTypeTestCompleted).Message)
			assert.Equal(t, locustv2.ReasonMasterDisrupted, findCondition(status.Conditions, locustv2.ConditionTypePodsHealthy).Reason)
		})
	}
}
