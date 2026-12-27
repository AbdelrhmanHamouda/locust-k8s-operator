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
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/event"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

const (
	waitingMessage  = "The workers start when the master accepts connections, at the latest 5m0s after its container started"
	timedOutMessage = "The master pod was not ready within 5m0s after its container started. The workers were started anyway."
)

func masterReadyTest() *locustv2.LocustTest {
	lt := testInPhase("")
	lt.Spec.Worker.Startup = &locustv2.WorkerStartupConfig{Policy: locustv2.StartupPolicyMasterReady}
	return lt
}

// runningSince returns the state of a container that started some time ago.
func runningSince(age time.Duration) corev1.ContainerState {
	return corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(time.Now().Add(-age))}}
}

// livePodOf returns a new pod of a Job without failed containers.
func livePodOf(job *batchv1.Job, state corev1.ContainerState, ready bool) *corev1.Pod {
	pod := locustPodOf(job, state)
	pod.CreationTimestamp = metav1.Now()
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}
	return pod
}

// waitingTest returns a reconciler that has created the Jobs of a test whose
// workers wait for the master.
func waitingTest(t *testing.T) (*LocustTestReconciler, *locustv2.LocustTest) {
	t.Helper()
	lt := masterReadyTest()
	r, _ := newTestReconciler(append(ownedResources(t, lt), lt)...)
	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	return r, lt
}

func jobNamed(t *testing.T, r *LocustTestReconciler, name string) *batchv1.Job {
	t.Helper()
	job := &batchv1.Job{}
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: name}, job))
	return job
}

func eventsOf(r *LocustTestReconciler) []string {
	return collectEvents(r.Recorder.(*record.FakeRecorder))
}

func setMasterPod(t *testing.T, r *LocustTestReconciler, state corev1.ContainerState, ready bool) {
	t.Helper()
	pod := livePodOf(jobNamed(t, r, "my-test-master"), state, ready)
	require.NoError(t, client.IgnoreNotFound(r.Delete(context.Background(), pod.DeepCopy())))
	require.NoError(t, r.Create(context.Background(), pod))
}

func assertWaiting(t *testing.T, r *LocustTestReconciler, lt *locustv2.LocustTest) {
	t.Helper()
	assert.Equal(t, locustv2.PhasePending, lt.Status.Phase)
	assert.Nil(t, lt.Status.StartTime)
	assert.Equal(t, ptr.To(true), jobNamed(t, r, "my-test-worker").Spec.Suspend)
	for condType, want := range map[string]metav1.Condition{
		locustv2.ConditionTypeReady: {Status: metav1.ConditionFalse, Reason: locustv2.ReasonWaitingForMaster, Message: waitingMessage},
		locustv2.ConditionTypeWorkersConnected: {Status: metav1.ConditionFalse, Reason: locustv2.ReasonWaitingForMaster,
			Message: "The workers have not been started yet"},
		locustv2.ConditionTypeJobsCreated: {Status: metav1.ConditionTrue, Reason: locustv2.ReasonJobsCreated,
			Message: "Master and worker Jobs created"},
	} {
		cond := findCondition(lt.Status.Conditions, condType)
		require.NotNil(t, cond, condType)
		assert.Equal(t, want.Status, cond.Status, condType)
		assert.Equal(t, want.Reason, cond.Reason, condType)
		assert.Equal(t, want.Message, cond.Message, condType)
	}
}

func assertStarted(t *testing.T, r *LocustTestReconciler, lt *locustv2.LocustTest, timedOut bool) {
	t.Helper()
	assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)
	assert.NotNil(t, lt.Status.StartTime)
	assert.Equal(t, ptr.To(false), jobNamed(t, r, "my-test-worker").Spec.Suspend)
	ready := readyOf(t, lt)
	assert.Equal(t, metav1.ConditionTrue, ready.Status)
	events := []string{"Normal TestStarted Load test execution started"}
	if timedOut {
		assert.Equal(t, locustv2.ReasonWorkerStartupTimeout, ready.Reason)
		assert.Equal(t, timedOutMessage, ready.Message)
		events = append(events, "Warning WorkerStartupTimeout "+timedOutMessage)
	} else {
		assert.Equal(t, locustv2.ReasonResourcesCreated, ready.Reason)
	}
	assert.Equal(t, events, eventsOf(r))
}

func TestReconcile_WorkersWaitForMaster(t *testing.T) {
	r, lt := waitingTest(t)
	assertWaiting(t, r, lt)

	// No pod, then an image pull: the timeout has not begun
	lt, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertWaiting(t, r, lt)
	assert.Zero(t, result)
	setMasterPod(t, r, corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}}, false)
	lt, result, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertWaiting(t, r, lt)
	assert.InDelta(t, podStartupGracePeriod, result.RequeueAfter, float64(5*time.Second), "only the grace period of the pod check")

	setMasterPod(t, r, runningSince(4*time.Minute), false)
	lt, result, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertWaiting(t, r, lt)
	assert.InDelta(t, time.Minute, result.RequeueAfter, float64(5*time.Second), "the rest of the timeout")
	assert.Empty(t, eventsOf(r))

	setMasterPod(t, r, runningSince(4*time.Minute), true)
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, false)

	// Not ready any more: nothing goes back
	setMasterPod(t, r, runningSince(time.Hour), false)
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)
	assert.Equal(t, ptr.To(false), jobNamed(t, r, "my-test-worker").Spec.Suspend)
	assert.Empty(t, eventsOf(r))
}

// The workers would start for a master that is about to stop.
func TestReconcile_WorkersIgnoreMasterPodBeingDeleted(t *testing.T) {
	r, lt := waitingTest(t)
	pod := livePodOf(jobNamed(t, r, "my-test-master"), runningSince(6*time.Minute), true)
	pod.Finalizers = []string{batchv1.JobTrackingFinalizer}
	require.NoError(t, r.Create(context.Background(), pod))
	require.NoError(t, r.Delete(context.Background(), pod))

	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertWaiting(t, r, lt)
}

func TestReconcile_WorkersStartAfterTimeout(t *testing.T) {
	r, lt := waitingTest(t)
	setMasterPod(t, r, runningSince(6*time.Minute), false)

	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, true)

	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, timedOutMessage, readyOf(t, lt).Message, "the message stays")
	assert.Empty(t, eventsOf(r), "the warning is not repeated")
}

// The workers were started, but the operator stopped before it wrote the status.
func TestReconcile_RestartAfterWorkersWereStarted(t *testing.T) {
	for _, timedOut := range []bool{false, true} {
		r, lt := waitingTest(t)
		setMasterPod(t, r, runningSince(6*time.Minute), !timedOut)
		working := r.Client
		r.Client = &conflictOnUpdateClient{Client: working, conflictCount: 10} // more than the operator tries
		lt, _, err := reconcileOnce(t, r, lt)
		require.Error(t, err)
		assert.Equal(t, locustv2.PhasePending, lt.Status.Phase)
		assert.Equal(t, ptr.To(false), jobNamed(t, r, "my-test-worker").Spec.Suspend)
		assert.Empty(t, eventsOf(r))

		// The master is ready by now, which must not hide the timeout
		r.Client = working
		setMasterPod(t, r, runningSince(6*time.Minute), true)
		lt, _, err = reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assertStarted(t, r, lt, timedOut)
	}
}

// A suspended worker Job of a running test is somebody else's decision, also if
// the cache still has the test from before its workers were started.
func TestReconcile_DoesNotResumeWorkersAgain(t *testing.T) {
	r, lt := waitingTest(t)
	waiting := lt.DeepCopy()
	setMasterPod(t, r, runningSince(time.Minute), true)
	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, false)

	worker := jobNamed(t, r, "my-test-worker")
	worker.Spec.Suspend = ptr.To(true)
	require.NoError(t, r.Update(context.Background(), worker))

	api := r.Client
	for _, c := range []client.Client{api, &laggingCache{Client: api, oldTest: waiting}} {
		r.Client = c
		lt, _, err = reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)
		assert.Equal(t, ptr.To(true), jobNamed(t, r, "my-test-worker").Spec.Suspend)
	}
}

// A Job that somebody else suspended does not hold up a test without this feature.
func TestReconcile_ParallelIgnoresSuspend(t *testing.T) {
	lt := testInPhase(locustv2.PhasePending)
	owned := ownedResources(t, lt)
	owned[2].(*batchv1.Job).Spec.Suspend = ptr.To(true)
	r, _ := newTestReconciler(append(owned, lt)...)

	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)
	assert.Equal(t, ptr.To(true), jobNamed(t, r, "my-test-worker").Spec.Suspend)
}

// An operator that does not know this feature sets the phase to Running, but does
// not start the workers. The next one that does has to start them.
func TestReconcile_WorkersWaitAfterRollback(t *testing.T) {
	for _, timedOut := range []bool{false, true} {
		r, lt := waitingTest(t)
		started := metav1.NewTime(time.Now().Add(-time.Hour).Truncate(time.Second))
		lt.Status.Phase, lt.Status.StartTime = locustv2.PhaseRunning, &started
		require.NoError(t, r.Status().Update(context.Background(), lt))

		setMasterPod(t, r, runningSince(4*time.Minute), false)
		lt, result, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase, "the phase never goes back")
		assert.Equal(t, ptr.To(true), jobNamed(t, r, "my-test-worker").Spec.Suspend)
		for _, condType := range []string{locustv2.ConditionTypeReady, locustv2.ConditionTypeWorkersConnected} {
			cond := findCondition(lt.Status.Conditions, condType)
			assert.Equal(t, metav1.ConditionFalse, cond.Status)
			assert.Equal(t, locustv2.ReasonWaitingForMaster, cond.Reason)
		}
		assert.InDelta(t, time.Minute, result.RequeueAfter, float64(5*time.Second), "the rest of the timeout")

		setMasterPod(t, r, runningSince(6*time.Minute), !timedOut)
		lt, _, err = reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)
		assert.True(t, started.Equal(lt.Status.StartTime))
		assert.Equal(t, ptr.To(false), jobNamed(t, r, "my-test-worker").Spec.Suspend)
		ready := readyOf(t, lt)
		assert.Equal(t, metav1.ConditionTrue, ready.Status)
		assert.Equal(t, map[bool]string{false: locustv2.ReasonResourcesCreated, true: locustv2.ReasonWorkerStartupTimeout}[timedOut], ready.Reason)
		assert.Equal(t, locustv2.ReasonWorkersMissing, findCondition(lt.Status.Conditions, locustv2.ConditionTypeWorkersConnected).Reason)
	}
}

// The cache still has the worker Job from before its workers were started.
func TestReconcile_StaleWorkerJobAfterStart(t *testing.T) {
	r, lt := waitingTest(t)
	old := jobNamed(t, r, "my-test-worker")
	setMasterPod(t, r, runningSince(time.Minute), true)
	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, false)
	r.Client = &laggingCache{Client: r.Client, oldJobs: map[types.UID]*batchv1.Job{old.UID: old}}

	// A running test does not seem to wait again
	setMasterPod(t, r, runningSince(time.Minute), false)
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.ReasonResourcesCreated, readyOf(t, lt).Reason)

	endMaster(t, r, batchv1.JobComplete)
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseSucceeded, lt.Status.Phase)
}

func endMaster(t *testing.T, r *LocustTestReconciler, how batchv1.JobConditionType) {
	t.Helper()
	job := jobNamed(t, r, "my-test-master")
	job.Status = jobWith(0, how).Status
	job.Status.StartTime = &testNow
	require.NoError(t, r.Status().Update(context.Background(), job))
}

func TestReconcile_LocustEndsBeforeWorkersStart(t *testing.T) {
	const requests = `{"version":1,"requests":%d,"failures":0,"failureRatio":0,"requestsPerSecond":0,"p50":null,"p95":null,"p99":null,` +
		`"exceptions":0,"masterException":false,"terminated":false,"userExitCode":0,"exitCode":%d}`
	for name, tc := range map[string]struct {
		thresholds *locustv2.ThresholdsConfig
		job        batchv1.JobConditionType
		state      corev1.ContainerState
		message    string
	}{
		"complete": {nil, batchv1.JobComplete, exited(0, "Completed", "all good"), msgWorkersNotStarted},
		"failed":   {nil, batchv1.JobFailed, exited(1, "Error", "bad locustfile"), "Locust exited with code 1: bad locustfile"},
		"thresholds met": {&locustv2.ThresholdsConfig{FailureRatio: "1%"}, batchv1.JobComplete,
			exited(0, "Completed", fmt.Sprintf(requests, 5, 0)), msgWorkersNotStarted},
		"thresholds without requests": {&locustv2.ThresholdsConfig{FailureRatio: "1%"}, batchv1.JobFailed,
			exited(1, "Error", fmt.Sprintf(requests, 0, 1)), "Test failed: no requests were made. " + msgWorkersNotStarted},
	} {
		t.Run(name, func(t *testing.T) {
			lt := masterReadyTest()
			lt.Spec.Thresholds = tc.thresholds
			r, lt, _ := createdJobs(t, lt)
			require.NoError(t, r.Create(context.Background(), livePodOf(jobNamed(t, r, "my-test-master"), tc.state, false)))
			endMaster(t, r, tc.job)

			lt, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseFailed, lt.Status.Phase)
			assert.Nil(t, lt.Status.StartTime, "the load never started")
			for condType, reason := range map[string]string{
				locustv2.ConditionTypeReady:         locustv2.ReasonResourcesFailed,
				locustv2.ConditionTypeTestCompleted: locustv2.ReasonTestFailed,
			} {
				cond := findCondition(lt.Status.Conditions, condType)
				assert.Equal(t, reason, cond.Reason)
				assert.Equal(t, tc.message, cond.Message)
			}
			assert.Equal(t, ptr.To(true), jobNamed(t, r, "my-test-worker").Spec.Suspend)
		})
	}
}

// The master is done, and the worker Job is gone from the API server. Whether its
// workers were started is known when the deletion event arrives.
func TestReconcile_WorkerJobGoneWhenLocustEnds(t *testing.T) {
	for _, started := range []bool{false, true} {
		r, lt := waitingTest(t)
		last := jobNamed(t, r, "my-test-worker")
		stale := &laggingCache{Client: r.Client, oldJobs: map[types.UID]*batchv1.Job{last.UID: last.DeepCopy()}}
		current := r.Client
		endMaster(t, r, batchv1.JobComplete)
		require.NoError(t, r.Delete(context.Background(), last.DeepCopy()))

		for _, step := range []struct {
			client client.Client
			phase  locustv2.Phase
		}{{stale, locustv2.PhasePending}, {current, locustv2.PhasePending}, {stale, locustv2.PhaseRunning}} {
			if step.phase == locustv2.PhaseRunning { // written by an operator that does not know this feature
				lt.Status.Phase, lt.Status.StartTime = step.phase, &testNow
				require.NoError(t, current.Status().Update(context.Background(), lt))
			}
			r.Client = step.client
			var result ctrl.Result
			var err error
			lt, result, err = reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, step.phase, lt.Status.Phase)
			assert.Equal(t, missingJobGracePeriod, result.RequeueAfter)
		}
		r.Client = current

		want := locustv2.PhaseFailed
		if started {
			resources.StartWorkers(last, false)
			want = locustv2.PhaseSucceeded
		}
		r.deletedJobs.record(event.DeleteEvent{Object: last})
		lt, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, want, lt.Status.Phase)
	}
}

func TestReconcile_WorkerJobUnreadableWhenLocustEnds(t *testing.T) {
	r, lt := waitingTest(t)
	endMaster(t, r, batchv1.JobComplete)
	working, lost := r.APIReader, errors.New("connection lost")
	r.APIReader = &getErrorForTypeClient{Client: r.Client, failOn: &batchv1.Job{}, err: lost}
	lt, _, err := reconcileOnce(t, r, lt)
	require.ErrorIs(t, err, lost)
	assert.Equal(t, locustv2.PhasePending, lt.Status.Phase)

	r.APIReader = working
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseFailed, lt.Status.Phase)
}

// The cached worker Job is held back and the master is ready, but the Job on the
// API server is not the one to start.
func TestReconcile_StartsOnlyTheCurrentWorkerJob(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		change func(*testing.T, *LocustTestReconciler, *batchv1.Job)
		phase  locustv2.Phase
	}{
		"started, then suspended by somebody": {func(t *testing.T, r *LocustTestReconciler, job *batchv1.Job) {
			resources.StartWorkers(job, false)
			job.Spec.Suspend = ptr.To(true)
			require.NoError(t, r.Update(ctx, job))
		}, locustv2.PhaseRunning},
		"replaced": {func(t *testing.T, r *LocustTestReconciler, job *batchv1.Job) {
			require.NoError(t, r.Delete(ctx, job.DeepCopy()))
			job.UID, job.ResourceVersion = "another", ""
			require.NoError(t, r.Create(ctx, job))
		}, locustv2.PhasePending},
		"being deleted": {func(t *testing.T, r *LocustTestReconciler, job *batchv1.Job) {
			job.Finalizers = []string{"foregroundDeletion"}
			require.NoError(t, r.Update(ctx, job))
			require.NoError(t, r.Delete(ctx, job))
		}, locustv2.PhaseFailed},
	} {
		t.Run(name, func(t *testing.T) {
			r, lt := waitingTest(t)
			setMasterPod(t, r, runningSince(time.Minute), true)
			old := jobNamed(t, r, "my-test-worker")
			tc.change(t, r, old.DeepCopy())
			api := r.Client
			r.Client = &laggingCache{Client: api, oldJobs: map[types.UID]*batchv1.Job{old.UID: old}}

			lt, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, tc.phase, lt.Status.Phase)
			r.Client = api
			assert.Equal(t, ptr.To(true), jobNamed(t, r, "my-test-worker").Spec.Suspend)
		})
	}
}

// Somebody changes the worker Job between the read and the patch.
func TestReconcile_WorkerJobChangesDuringStart(t *testing.T) {
	r, lt := waitingTest(t)
	setMasterPod(t, r, runningSince(time.Minute), true)
	working := r.Client
	r.Client = interceptor.NewClient(working.(client.WithWatch), interceptor.Funcs{
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			job := jobNamed(t, r, "my-test-worker")
			job.Labels = map[string]string{"changed": "true"}
			require.NoError(t, c.Update(ctx, job))
			return c.Patch(ctx, obj, patch, opts...)
		}})
	lt, _, err := reconcileOnce(t, r, lt)
	require.True(t, apierrors.IsConflict(err), "%v", err)
	assertWaiting(t, r, lt)

	r.Client = working
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, false)
}

func TestReconcile_TestEndsWhileWorkersWait(t *testing.T) {
	tests := []struct {
		name       string
		change     func(*testing.T, *LocustTestReconciler)
		wantReason string
	}{
		{"master Job failed", func(t *testing.T, r *LocustTestReconciler) {
			endMaster(t, r, batchv1.JobFailed)
		}, locustv2.ReasonResourcesFailed},
		{"master Job deleted", func(t *testing.T, r *LocustTestReconciler) {
			deleteJob(t, r, "my-test-master", batchv1.JobStatus{Active: 1, StartTime: &testNow}, false)
		}, locustv2.ReasonJobDeleted},
		{"worker Job deleted", func(t *testing.T, r *LocustTestReconciler) {
			deleteJob(t, r, "my-test-worker", batchv1.JobStatus{}, false)
		}, locustv2.ReasonJobDeleted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, lt := waitingTest(t)
			// The cached pod is still from before, and ready by now
			setMasterPod(t, r, runningSince(time.Minute), true)
			tt.change(t, r)

			for range 2 {
				var err error
				lt, _, err = reconcileOnce(t, r, lt)
				require.NoError(t, err)
				assert.Equal(t, locustv2.PhaseFailed, lt.Status.Phase)
				assert.Nil(t, lt.Status.StartTime, "the load never started")
				assert.Equal(t, tt.wantReason, readyOf(t, lt).Reason)
				jobs := &batchv1.JobList{}
				require.NoError(t, r.List(context.Background(), jobs))
				for _, job := range jobs.Items {
					if job.Name == "my-test-worker" {
						assert.Equal(t, ptr.To(true), job.Spec.Suspend)
					}
				}
			}
		})
	}
}

// The worker Job cannot be found, and its deletion event has not arrived.
func TestReconcile_WorkerJobMissingWhileWaiting(t *testing.T) {
	r, lt := waitingTest(t)
	setMasterPod(t, r, runningSince(time.Minute), true)
	require.NoError(t, r.Delete(context.Background(), jobNamed(t, r, "my-test-worker")))

	lt, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhasePending, lt.Status.Phase)
	assert.Nil(t, lt.Status.StartTime)
	assert.Equal(t, missingJobGracePeriod, result.RequeueAfter)
}

func TestReconcile_SpecEditedWhileWorkersWait(t *testing.T) {
	r, lt := waitingTest(t)
	before := jobNamed(t, r, "my-test-worker")
	setMasterPod(t, r, runningSince(4*time.Minute), false)

	lt.Generation = 2
	lt.Spec.Image = "locustio/locust:new"
	lt.Spec.Worker.Startup = nil
	require.NoError(t, r.Update(context.Background(), lt))
	service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "my-test-master"}}
	require.NoError(t, r.Delete(context.Background(), service))

	lt, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertWaiting(t, r, lt)
	assert.InDelta(t, time.Minute, result.RequeueAfter, float64(5*time.Second), "the timeout of the original spec counts")
	assert.NotNil(t, findCondition(lt.Status.Conditions, locustv2.ConditionTypeSpecDrifted))
	require.NoError(t, r.Get(context.Background(), keyOf(service), service))
	assert.True(t, service.Spec.PublishNotReadyAddresses, "the new Service has to fit the existing master")
	eventsOf(r)

	setMasterPod(t, r, runningSince(4*time.Minute), true)
	lt, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, false)
	assert.Equal(t, before.Spec.Template, jobNamed(t, r, "my-test-worker").Spec.Template)
}

func TestReconcile_StartingWorkersRefused(t *testing.T) {
	jobs := schema.GroupResource{Group: "batch", Resource: "jobs"}
	for name, tc := range map[string]struct {
		refusal         error
		reason, message string
	}{
		"forbidden": {
			apierrors.NewForbidden(jobs, "my-test-worker", errors.New("no patch")),
			locustv2.ReasonResourceForbidden, "did not allow the operator to start the workers",
		},
		"webhook without a code": {
			apierrors.NewBadRequest("no patch"),
			locustv2.ReasonResourceCreateFailed, "Failed to start the workers, will try again",
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, lt := waitingTest(t)
			setMasterPod(t, r, runningSince(time.Minute), true)
			working := r.Client
			r.Client = interceptor.NewClient(working.(client.WithWatch), interceptor.Funcs{
				Patch: func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
					return tc.refusal
				}})

			for range 2 {
				var err error
				lt, _, err = reconcileOnce(t, r, lt)
				require.ErrorIs(t, err, tc.refusal, "the error must be returned so that the request is retried with backoff")
				assert.Equal(t, locustv2.PhasePending, lt.Status.Phase)
				ready := readyOf(t, lt)
				assert.Equal(t, tc.reason, ready.Reason)
				assert.Contains(t, ready.Message, tc.message)
				assert.Contains(t, ready.Message, "no patch")
			}
			assert.Len(t, eventsOf(r), 1)

			r.Client = working
			lt, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assertStarted(t, r, lt, false)
		})
	}
}

// Workers are created long after the master pod here. An unschedulable worker
// must have the same time to get a node as in any other test.
func TestReconcile_GracePeriodOfLateWorkers(t *testing.T) {
	r, lt := waitingTest(t)
	master := livePodOf(jobNamed(t, r, "my-test-master"), runningSince(time.Hour), true)
	master.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
	require.NoError(t, r.Create(context.Background(), master))
	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assertStarted(t, r, lt, false)

	assertPhaseWithWorkerPod(t, r, lt, time.Minute, locustv2.PhaseRunning)
	assertPhaseWithWorkerPod(t, r, lt, 3*time.Minute, locustv2.PhaseFailed)
}

func assertPhaseWithWorkerPod(t *testing.T, r *LocustTestReconciler, lt *locustv2.LocustTest, age time.Duration, want locustv2.Phase) {
	t.Helper()
	pod := livePodOf(jobNamed(t, r, "my-test-worker"), corev1.ContainerState{}, false)
	pod.CreationTimestamp = metav1.NewTime(time.Now().Add(-age))
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Message: "no node"}}
	require.NoError(t, client.IgnoreNotFound(r.Delete(context.Background(), pod.DeepCopy())))
	require.NoError(t, r.Create(context.Background(), pod))
	lt, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, want, lt.Status.Phase)
}

// The webhook that rejects such a test is optional.
func TestReconcile_WorkerStartupInvalid(t *testing.T) {
	for want, change := range map[string]func(*locustv2.LocustTestSpec){
		"worker.startup.timeout needs worker.startup.policy MasterReady": func(spec *locustv2.LocustTestSpec) {
			spec.Worker.Startup = &locustv2.WorkerStartupConfig{Timeout: &metav1.Duration{Duration: time.Minute}}
		},
		"worker.startup.policy MasterReady needs a master that listens on port 5557, but --master-bind-port is 6000: " +
			"remove it from master.command and master.extraArgs": func(spec *locustv2.LocustTestSpec) {
			spec.Master.ExtraArgs = []string{"--master-bind-port=6000"}
		},
	} {
		t.Run(want, func(t *testing.T) {
			lt := masterReadyTest()
			change(&lt.Spec)
			lt.Spec.Thresholds = &locustv2.ThresholdsConfig{} // also invalid, but checked later

			r, lt, jobs := createdJobs(t, lt)

			assert.Empty(t, jobs)
			assert.Equal(t, locustv2.PhaseFailed, lt.Status.Phase)
			ready := readyOf(t, lt)
			assert.Equal(t, locustv2.ReasonWorkerStartupInvalid, ready.Reason)
			assert.Equal(t, "The test was not started: "+want+". "+msgRunAgain, ready.Message)
			assert.Contains(t, eventsOf(r), "Warning WorkerStartupInvalid "+ready.Message)
		})
	}
}
