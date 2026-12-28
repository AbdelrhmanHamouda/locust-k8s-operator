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
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

var testNow = metav1.NewTime(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))

// findCondition finds a condition by type in a slice of conditions.
func findCondition(conditions []metav1.Condition, condType string) *metav1.Condition {
	for i := range conditions {
		if conditions[i].Type == condType {
			return &conditions[i]
		}
	}
	return nil
}

func jobWith(active int32, conditions ...batchv1.JobConditionType) *batchv1.Job {
	job := &batchv1.Job{Status: batchv1.JobStatus{Active: active}}
	for _, c := range conditions {
		job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{Type: c, Status: corev1.ConditionTrue})
	}
	return job
}

func terminating(job *batchv1.Job) *batchv1.Job {
	job.DeletionTimestamp = &testNow
	return job
}

// Observations of a single Job, named after its state.
func present(name string, job *batchv1.Job) observedJob {
	return observedJob{name: name, created: true, job: job}
}
func gone(name string, last *batchv1.Job) observedJob {
	return observedJob{name: name, created: true, gone: true, job: last}
}
func missing(name string) observedJob    { return observedJob{name: name, created: true} }
func notCreated(name string) observedJob { return observedJob{name: name} }

func unhealthyPods(reason string) *PodHealthStatus {
	return &PodHealthStatus{Reason: reason, Message: reason + ": 1 pod(s) affected [test-worker-xyz]"}
}

// newStatusTestCR returns a test with the initial status, moved to the given phase.
func newStatusTestCR(phase locustv2.Phase) *locustv2.LocustTest {
	lt := newTestLocustTestCR("test", "default")
	lt.Status = nextStatus(lt, observation{now: testNow})
	lt.Status.Phase = phase
	if phase == locustv2.PhaseRunning {
		lt.Status.StartTime = &testNow
	}
	return lt
}

func TestNextStatus_Initial(t *testing.T) {
	lt := newTestLocustTestCR("test", "default")
	status := nextStatus(lt, observation{now: testNow})

	assert.Equal(t, locustv2.LocustTestStatus{}, lt.Status, "nextStatus must not change its input")
	assert.Equal(t, locustv2.PhasePending, status.Phase)
	assert.Equal(t, int32(3), status.ExpectedWorkers)
	assert.Equal(t, int32(0), status.ConnectedWorkers)
	assert.Equal(t, lt.Generation, status.ObservedGeneration)
	assert.Nil(t, status.StartTime)
	assert.Nil(t, status.CompletionTime)

	require.Len(t, status.Conditions, 4)
	for condType, want := range map[string]struct {
		status metav1.ConditionStatus
		reason string
	}{
		locustv2.ConditionTypeReady:            {metav1.ConditionFalse, locustv2.ReasonResourcesCreating},
		locustv2.ConditionTypeWorkersConnected: {metav1.ConditionFalse, locustv2.ReasonWaitingForWorkers},
		locustv2.ConditionTypeTestCompleted:    {metav1.ConditionFalse, locustv2.ReasonTestInProgress},
		locustv2.ConditionTypePodsHealthy:      {metav1.ConditionTrue, locustv2.ReasonPodsStarting},
	} {
		cond := findCondition(status.Conditions, condType)
		require.NotNil(t, cond, condType)
		assert.Equal(t, want.status, cond.Status, condType)
		assert.Equal(t, want.reason, cond.Reason, condType)
		assert.Equal(t, testNow, cond.LastTransitionTime, condType)
	}
}

func TestNextStatus_MessageWhileNotCompleted(t *testing.T) {
	message := func(lt *locustv2.LocustTest, obs observation) string {
		obs.now = testNow
		return findCondition(nextStatus(lt, obs).Conditions, locustv2.ConditionTypeTestCompleted).Message
	}
	for _, tt := range []struct {
		name   string
		master locustv2.MasterSpec
		want   string
	}{
		{"default", locustv2.MasterSpec{}, "Test is running"},
		{"no autostart", locustv2.MasterSpec{Autostart: ptr.To(false)}, "You start the load in Locust's web UI"},
		{"no autostart, but headless", locustv2.MasterSpec{Autostart: ptr.To(false), ExtraArgs: []string{"--headless"}}, "Test is running"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lt := newStatusTestCR(locustv2.PhasePending)
			lt.Spec.Master = tt.master
			owned := ownedResources(t, lt)
			master, worker := present("test-master", owned[1].(*batchv1.Job)), present("test-worker", owned[2].(*batchv1.Job))

			assert.Equal(t, "Test has not started", message(lt, observation{master: master, worker: notCreated("test-worker")}))
			assert.Equal(t, tt.want, message(lt, observation{master: master, worker: worker}))
			// As an earlier operator left it
			lt.Status.Phase = locustv2.PhaseRunning
			assert.Equal(t, tt.want, message(lt, observation{master: master, worker: worker}))
		})
	}
}

func TestNextStatus_Phase(t *testing.T) {
	const master, worker = "test-master", "test-worker"
	running := func() *batchv1.Job { return jobWith(1) }
	complete := func() *batchv1.Job { return jobWith(0, batchv1.JobComplete) }
	failed := func() *batchv1.Job { return jobWith(0, batchv1.JobFailed) }
	failedBecause := func(message string) *batchv1.Job {
		job := failed()
		job.Status.Conditions[0].Message = message
		return job
	}
	forbidden := &problem{reason: locustv2.ReasonResourceForbidden, message: "exceeded quota"}

	tests := []struct {
		name    string
		phase   locustv2.Phase
		obs     observation
		want    locustv2.Phase
		reason  string // of the Ready condition
		message string // part of the Ready message
	}{
		// Not finished
		{
			name:   "nothing created yet",
			phase:  locustv2.PhasePending,
			obs:    observation{master: notCreated(master), worker: notCreated(worker)},
			want:   locustv2.PhasePending,
			reason: locustv2.ReasonResourcesCreating,
		},
		{
			name:   "only the master Job created",
			phase:  locustv2.PhasePending,
			obs:    observation{master: present(master, running()), worker: notCreated(worker)},
			want:   locustv2.PhasePending,
			reason: locustv2.ReasonResourcesCreating,
		},
		{
			name:   "both Jobs created, no active pod yet",
			phase:  locustv2.PhasePending,
			obs:    observation{master: present(master, jobWith(0)), worker: present(worker, jobWith(0))},
			want:   locustv2.PhaseRunning,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:   "running test without an active pod stays Running",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: present(master, jobWith(0)), worker: present(worker, jobWith(0))},
			want:   locustv2.PhaseRunning,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:   "Jobs missing but not confirmed as deleted",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: missing(master), worker: missing(worker)},
			want:   locustv2.PhaseRunning,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:   "worker Job finished and deleted, master Job still ending",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: present(master, running()), worker: gone(worker, complete())},
			want:   locustv2.PhaseRunning,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:    "temporary problem while Pending",
			phase:   locustv2.PhasePending,
			obs:     observation{master: notCreated(master), worker: notCreated(worker), problem: forbidden},
			want:    locustv2.PhasePending,
			reason:  locustv2.ReasonResourceForbidden,
			message: "exceeded quota",
		},
		{
			name:    "temporary problem while Running",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, running()), worker: present(worker, running()), problem: forbidden},
			want:    locustv2.PhaseRunning,
			reason:  locustv2.ReasonResourceForbidden,
			message: "exceeded quota",
		},
		{
			name:  "pods in grace period",
			phase: locustv2.PhaseRunning,
			obs: observation{master: present(master, running()), worker: present(worker, running()),
				pods: &PodHealthStatus{InGracePeriod: true, Reason: locustv2.ReasonPodsStarting}},
			want:   locustv2.PhaseRunning,
			reason: locustv2.ReasonResourcesCreated,
		},

		// Result of the master Job
		{
			name:   "master Job complete",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: present(master, complete()), worker: present(worker, running())},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:   "master Job complete before the test was seen Running",
			phase:  locustv2.PhasePending,
			obs:    observation{master: present(master, complete()), worker: present(worker, complete())},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:    "master Job failed",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, failed()), worker: present(worker, running())},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonResourcesFailed,
			message: "Test failed",
		},
		{
			// Conditions are scanned in order, so a Job carrying both must resolve
			// to Succeeded.
			name:  "master Job complete and failed - Complete wins",
			phase: locustv2.PhaseRunning,
			obs: observation{
				master: present(master, jobWith(0, batchv1.JobComplete, batchv1.JobFailed)), worker: present(worker, running())},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:   "master Job finished and was deleted by its TTL",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: gone(master, complete()), worker: gone(worker, complete())},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:   "finished master Job wins over a deleted worker Job",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: present(master, terminating(complete())), worker: gone(worker, nil)},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},
		{
			name:  "finished master Job wins over unhealthy pods",
			phase: locustv2.PhaseRunning,
			obs: observation{master: present(master, complete()), worker: present(worker, running()),
				pods: unhealthyPods(locustv2.ReasonPodCrashLoop)},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},

		// Deleted Jobs
		{
			name:    "master Job deleted while running",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: gone(master, running()), worker: present(worker, running())},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonJobDeleted,
			message: `Job "test-master" was deleted before the test finished`,
		},
		{
			name:    "worker Job deleted while running",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, running()), worker: gone(worker, running())},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonJobDeleted,
			message: `Job "test-worker" was deleted before the test finished`,
		},
		{
			name:    "master Job on its way out",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, terminating(running())), worker: present(worker, running())},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonJobDeleted,
			message: `Job "test-master" was deleted before the test finished`,
		},
		{
			name:    "Job deleted with unknown result",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: gone(master, nil), worker: gone(worker, nil)},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonResultUnknown,
			message: `Job "test-master" no longer exists. It may have finished before it was deleted, so the result is unknown`,
		},
		{
			name:    "master Job deleted while the worker Job cannot be created",
			phase:   locustv2.PhasePending,
			obs:     observation{master: gone(master, running()), worker: notCreated(worker)},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonJobDeleted,
			message: `Job "test-master"`,
		},
		{
			name:    "worker Job failed and was deleted by its TTL",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, running()), worker: gone(worker, failed())},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonResourcesFailed,
			message: `Job "test-worker" failed`,
		},

		{
			name:    "worker Job failed and still exists",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, running()), worker: present(worker, failedBecause("backoff limit reached"))},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonResourcesFailed,
			message: `Job "test-worker" failed: backoff limit reached`,
		},
		{
			name:    "worker Job failed, was deleted, and left its reason",
			phase:   locustv2.PhaseRunning,
			obs:     observation{master: present(master, running()), worker: gone(worker, failedBecause("backoff limit reached"))},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonResourcesFailed,
			message: `Job "test-worker" failed and was then deleted: backoff limit reached`,
		},
		{
			name:   "finished master Job wins over a failed worker Job",
			phase:  locustv2.PhaseRunning,
			obs:    observation{master: present(master, complete()), worker: present(worker, failed())},
			want:   locustv2.PhaseSucceeded,
			reason: locustv2.ReasonResourcesCreated,
		},

		// Other failures
		{
			name:  "permanent problem",
			phase: locustv2.PhasePending,
			obs: observation{master: notCreated(master), worker: notCreated(worker),
				problem: &problem{reason: locustv2.ReasonNameConflict, message: "Taken.", permanent: true, advice: "Rename it."}},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonNameConflict,
			message: "Taken. Rename it.",
		},
		{
			name:  "unhealthy pods after the grace period",
			phase: locustv2.PhaseRunning,
			obs: observation{master: present(master, running()), worker: present(worker, running()),
				pods: unhealthyPods(locustv2.ReasonPodImagePullError)},
			want:    locustv2.PhaseFailed,
			reason:  locustv2.ReasonResourcesFailed,
			message: "ImagePullError: 1 pod(s) affected [test-worker-xyz]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newStatusTestCR(tt.phase)
			tt.obs.now = metav1.NewTime(testNow.Add(time.Minute))

			status := nextStatus(lt, tt.obs)

			assert.Equal(t, tt.want, status.Phase)
			ready := findCondition(status.Conditions, locustv2.ConditionTypeReady)
			require.NotNil(t, ready)
			assert.Equal(t, tt.reason, ready.Reason)
			assert.Contains(t, ready.Message, tt.message)
			assert.Equal(t, tt.reason == locustv2.ReasonResourcesCreated, ready.Status == metav1.ConditionTrue)

			completed := findCondition(status.Conditions, locustv2.ConditionTypeTestCompleted)
			require.NotNil(t, completed)
			switch tt.want {
			case locustv2.PhaseSucceeded:
				assert.Equal(t, metav1.ConditionTrue, completed.Status)
				assert.Equal(t, locustv2.ReasonTestSucceeded, completed.Reason)
				assert.Equal(t, &tt.obs.now, status.CompletionTime)
			case locustv2.PhaseFailed:
				assert.Equal(t, metav1.ConditionTrue, completed.Status)
				assert.Equal(t, locustv2.ReasonTestFailed, completed.Reason)
				assert.Equal(t, ready.Message, completed.Message)
				assert.Equal(t, &tt.obs.now, status.CompletionTime)
			case locustv2.PhasePending, locustv2.PhaseRunning:
				assert.Equal(t, metav1.ConditionFalse, completed.Status)
				assert.Equal(t, locustv2.ReasonTestInProgress, completed.Reason)
				assert.Nil(t, status.CompletionTime)
			}

			if tt.phase == locustv2.PhaseRunning {
				assert.Equal(t, &testNow, status.StartTime, "the start time must not move")
			}

			// The same observation again must not change anything
			lt.Status = status
			assert.Equal(t, status, nextStatus(lt, tt.obs))
		})
	}
}

func TestNextStatus_CompletedMessage(t *testing.T) {
	const (
		reason  = "p95 910 ms is above 800 ms"
		evicted = "Test failed, but Locust exited with code 0. The pod failed with reason Evicted: low on memory"
	)
	running := jobWith(1)
	tests := []struct {
		name   string
		master *batchv1.Job
		exit   *containerExit
		pods   *PodHealthStatus
		worker batchv1.JobConditionType
		want   string
		// The reason of both conditions is that the master was disrupted
		disrupted bool
	}{
		{name: "failed", master: jobWith(0, batchv1.JobFailed), exit: &containerExit{code: 1, message: reason},
			want: "Locust exited with code 1: " + reason},
		{name: "failed, exit unknown", master: jobWith(0, batchv1.JobFailed), want: "Test failed"},
		{name: "out of memory", master: jobWith(0, batchv1.JobFailed), exit: &containerExit{code: 137, reason: "OOMKilled"},
			want: "Locust exited with code 137 (OOMKilled, out of memory)"},
		{name: "failed, but Locust did not", master: jobWith(0, batchv1.JobFailed), exit: &containerExit{podFailure: "Evicted: low on memory"},
			want: evicted, disrupted: true},
		{name: "complete", master: jobWith(0, batchv1.JobComplete), exit: &containerExit{}, want: "Test completed successfully"},
		{name: "complete, exit unknown", master: jobWith(0, batchv1.JobComplete), want: "Test completed successfully"},
		{name: "complete with a message", master: jobWith(0, batchv1.JobComplete), exit: &containerExit{message: "p95 310 ms"},
			want: "Test completed successfully: p95 310 ms"},
		{name: "complete, but the pod was evicted", master: jobWith(0, batchv1.JobComplete), exit: &containerExit{podFailure: "Evicted: low on memory"},
			want: evicted, disrupted: true},
		{name: "master evicted, its Job has not ended", master: running, exit: &containerExit{podFailure: "Evicted: low on memory"},
			pods: unhealthyPods(locustv2.ReasonPodCrashLoop), want: evicted, disrupted: true},
		{name: "node lost, its Job has not ended", master: running, exit: &containerExit{unknown: true, podFailure: "NodeLost"},
			pods: unhealthyPods(locustv2.ReasonPodCrashLoop), want: "Test failed. The pod failed with reason NodeLost", disrupted: true},
		{name: "master pod deleted, the worker Job failed", master: running, exit: &containerExit{stopped: msgPodDeleted}, worker: batchv1.JobFailed,
			want: "Test failed, but Locust exited with code 0. " + msgPodDeleted + ". The worker Job also failed", disrupted: true},
		{name: "worker Job failed, master ended well", master: running, exit: &containerExit{}, worker: batchv1.JobFailed, want: `Job "w" failed`},
		{name: "master pod failed before its Job", master: running, exit: &containerExit{code: 1, message: reason},
			pods: unhealthyPods(locustv2.ReasonPodCrashLoop), want: "Locust exited with code 1: " + reason},
		{name: "worker pod failed, master ended well", master: running, exit: &containerExit{},
			pods: unhealthyPods(locustv2.ReasonPodCrashLoop), want: "CrashLoopBackOff: 1 pod(s) affected [test-worker-xyz]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			worker := jobWith(1)
			if tt.worker != "" {
				worker = jobWith(0, tt.worker)
			}
			status := nextStatus(newStatusTestCR(locustv2.PhaseRunning), observation{now: testNow,
				master: present("m", tt.master), worker: present("w", worker), masterExit: tt.exit, pods: tt.pods})
			completed := findCondition(status.Conditions, locustv2.ConditionTypeTestCompleted)
			assert.Equal(t, tt.want, completed.Message)
			assert.Equal(t, tt.disrupted, completed.Reason == locustv2.ReasonMasterDisrupted)
			if status.Phase == locustv2.PhaseFailed {
				ready := findCondition(status.Conditions, locustv2.ConditionTypeReady)
				assert.Equal(t, tt.want, ready.Message)
				assert.Equal(t, tt.disrupted, ready.Reason == locustv2.ReasonMasterDisrupted)
			}
		})
	}
}

// A finished test never changes again, whatever is observed later.
func TestNextStatus_TerminalPhasesAreFinal(t *testing.T) {
	observations := map[string]observation{
		"empty":            {},
		"jobs running":     {master: present("m", jobWith(1)), worker: present("w", jobWith(1))},
		"master complete":  {master: present("m", jobWith(0, batchv1.JobComplete)), worker: present("w", jobWith(0))},
		"master failed":    {master: present("m", jobWith(0, batchv1.JobFailed)), worker: present("w", jobWith(0))},
		"jobs gone":        {master: gone("m", nil), worker: gone("w", nil)},
		"unhealthy pods":   {pods: unhealthyPods(locustv2.ReasonPodCrashLoop)},
		"permanent denial": {problem: &problem{reason: locustv2.ReasonResourceInvalid, permanent: true}},
	}
	for _, phase := range []locustv2.Phase{locustv2.PhaseSucceeded, locustv2.PhaseFailed} {
		for name, obs := range observations {
			t.Run(string(phase)+"/"+name, func(t *testing.T) {
				lt := newStatusTestCR(phase)
				lt.Generation = 7
				obs.now = metav1.NewTime(testNow.Add(time.Hour))
				assert.Equal(t, lt.Status, nextStatus(lt, obs))
			})
		}
	}
}

func TestNextStatus_JobsCreatedCondition(t *testing.T) {
	lt := newStatusTestCR(locustv2.PhasePending)
	assert.False(t, masterJobCreated(lt))
	assert.False(t, jobsCreated(lt))

	lt.Status = nextStatus(lt, observation{now: testNow, master: present("m", jobWith(1)), worker: notCreated("w")})
	cond := findCondition(lt.Status.Conditions, locustv2.ConditionTypeJobsCreated)
	require.NotNil(t, cond)
	assert.Equal(t, metav1.ConditionFalse, cond.Status)
	assert.Equal(t, locustv2.ReasonWorkerJobNotCreated, cond.Reason)
	assert.True(t, masterJobCreated(lt))
	assert.False(t, jobsCreated(lt))

	lt.Status = nextStatus(lt, observation{now: testNow, master: present("m", jobWith(1)), worker: present("w", jobWith(0))})
	cond = findCondition(lt.Status.Conditions, locustv2.ConditionTypeJobsCreated)
	require.NotNil(t, cond)
	assert.Equal(t, metav1.ConditionTrue, cond.Status)
	assert.Equal(t, locustv2.ReasonJobsCreated, cond.Reason)
	assert.Equal(t, &testNow, lt.Status.StartTime)
	assert.True(t, jobsCreated(lt))

	// Status written by an operator that did not have the condition
	old := newStatusTestCR(locustv2.PhasePending)
	old.Status.StartTime = &testNow
	assert.True(t, jobsCreated(old))
}

func TestNextStatus_Workers(t *testing.T) {
	job := func(active int32, ready *int32, succeeded int32, uncounted ...types.UID) *batchv1.Job {
		return &batchv1.Job{Status: batchv1.JobStatus{Active: active, Ready: ready, Succeeded: succeeded,
			UncountedTerminatedPods: &batchv1.UncountedTerminatedPods{Succeeded: uncounted}}}
	}
	tests := []struct {
		name    string
		before  int32
		worker  observedJob
		want    int32
		reason  string
		message string
	}{
		{"all pods pending", 0, present("w", jobWith(3)), 0, locustv2.ReasonWorkersMissing, "0/3 workers became ready"},
		{"some ready", 0, present("w", job(3, ptr.To(int32(2)), 0)), 2, locustv2.ReasonWorkersMissing, "2/3 workers became ready"},
		{"all ready", 2, present("w", job(3, ptr.To(int32(3)), 0)), 3, locustv2.ReasonAllWorkersConnected, "3/3 workers became ready"},
		{"some have ended", 0, present("w", job(1, ptr.To(int32(1)), 1, "uid")), 3, locustv2.ReasonAllWorkersConnected, "3/3 workers became ready"},
		{"not ready any more, not counted yet", 3, present("w", job(3, ptr.To(int32(0)), 0)), 3, locustv2.ReasonAllWorkersConnected, "3/3 workers became ready"},
		{"crashed", 3, present("w", jobWith(0, batchv1.JobFailed)), 3, locustv2.ReasonAllWorkersConnected, "3/3 workers became ready"},
		{"Job deleted, last state known", 0, gone("w", job(0, nil, 3)), 3, locustv2.ReasonAllWorkersConnected, "3/3 workers became ready"},
		{"Job not found", 2, missing("w"), 2, locustv2.ReasonWaitingForWorkers, "Waiting for workers to become ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newStatusTestCR(locustv2.PhaseRunning)
			lt.Status.ConnectedWorkers = tt.before
			status := nextStatus(lt, observation{now: testNow, master: present("m", jobWith(1)), worker: tt.worker})
			assert.Equal(t, tt.want, status.ConnectedWorkers)
			cond := findCondition(status.Conditions, locustv2.ConditionTypeWorkersConnected)
			require.NotNil(t, cond)
			assert.Equal(t, tt.reason, cond.Reason)
			assert.Equal(t, tt.message, cond.Message)
			assert.Equal(t, tt.reason == locustv2.ReasonAllWorkersConnected, cond.Status == metav1.ConditionTrue)
		})
	}
}

func TestNextStatus_PodsHealthy(t *testing.T) {
	obs := observation{now: testNow, master: present("m", jobWith(0, batchv1.JobComplete)), worker: present("w", jobWith(0)),
		pods: unhealthyPods(locustv2.ReasonPodCrashLoop)}

	status := nextStatus(newStatusTestCR(locustv2.PhaseRunning), obs)

	// Informational once the master Job has finished
	assert.Equal(t, locustv2.PhaseSucceeded, status.Phase)
	cond := findCondition(status.Conditions, locustv2.ConditionTypePodsHealthy)
	require.NotNil(t, cond)
	assert.Equal(t, metav1.ConditionFalse, cond.Status)
	assert.Equal(t, locustv2.ReasonPodCrashLoop, cond.Reason)
	assert.Contains(t, cond.Message, "test-worker-xyz")
}

// The failure of Locust is left out without changing what the operator saw. The Job of
// the master can be gone by then.
func TestPodsHealthy_LocustFailed(t *testing.T) {
	failures := []PodFailureInfo{
		{Name: "m-1", Job: "m", FailureType: locustv2.ReasonPodCrashLoop, ErrorMessage: "code 1"},
		{Name: "w-1", Job: "w", FailureType: locustv2.ReasonPodImagePullError, ErrorMessage: "no image"},
	}
	obs := observation{master: missing("m"), worker: present("w", jobWith(1)), masterExit: &containerExit{code: 1},
		pods: &PodHealthStatus{Reason: locustv2.ReasonPodImagePullError, FailedPods: failures}}

	status, reason, message := podsHealthy(obs)

	assert.Equal(t, metav1.ConditionFalse, status)
	assert.Equal(t, locustv2.ReasonPodImagePullError, reason)
	assert.Equal(t, "ImagePullError: 1 pod(s) affected [w-1]: no image", message)
	assert.Equal(t, "m-1", obs.pods.FailedPods[0].Name)
	assert.Equal(t, "w-1", obs.pods.FailedPods[1].Name)
}

func TestPodsHealthy_MasterEvicted(t *testing.T) {
	obs := observation{master: present("m", jobWith(0, batchv1.JobFailed)), worker: present("w", jobWith(1)),
		masterExit: &containerExit{code: 1, reason: "Error", podFailure: "Evicted"},
		pods:       &PodHealthStatus{Reason: locustv2.ReasonPodCrashLoop, Message: "code 1", FailedPods: []PodFailureInfo{{Name: "m-1", Job: "m"}}}}

	status, reason, message := podsHealthy(obs)

	assert.Equal(t, metav1.ConditionFalse, status)
	assert.Equal(t, locustv2.ReasonPodCrashLoop, reason)
	assert.Equal(t, "code 1", message)
}

func TestNextStatus_SpecDrifted(t *testing.T) {
	tests := []struct {
		name       string
		generation int64
		worker     observedJob
		drifted    bool
	}{
		{"spec never edited", 1, present("w", jobWith(1)), false},
		{"spec edited while running", 3, present("w", jobWith(1)), true},
		{"spec edited while pending", 3, notCreated("w"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newStatusTestCR(locustv2.PhasePending)
			lt.Generation = tt.generation
			status := nextStatus(lt, observation{now: testNow, master: present("m", jobWith(1)), worker: tt.worker})
			assert.Equal(t, tt.generation, status.ObservedGeneration)
			cond := findCondition(status.Conditions, locustv2.ConditionTypeSpecDrifted)
			if !tt.drifted {
				assert.Nil(t, cond)
				return
			}
			require.NotNil(t, cond)
			assert.Equal(t, metav1.ConditionTrue, cond.Status)
			assert.Equal(t, locustv2.ReasonSpecChangeIgnored, cond.Reason)
			assert.Contains(t, cond.Message, "Delete and recreate")
		})
	}
}

func TestUpdateStatus_Events(t *testing.T) {
	running := observation{master: present("m", jobWith(1)), worker: present("w", jobWith(3))}
	with := func(change func(*observation)) observation {
		obs := running
		change(&obs)
		return obs
	}
	tests := []struct {
		name  string
		phase locustv2.Phase
		obs   observation
		want  []string
	}{
		{
			name: "Pending to Running", phase: locustv2.PhasePending, obs: running,
			want: []string{"Normal TestStarted Load test execution started"},
		},
		{
			name: "no phase change", phase: locustv2.PhaseRunning, obs: running,
		},
		{
			name: "Running to Succeeded", phase: locustv2.PhaseRunning,
			obs:  with(func(o *observation) { o.master = present("m", jobWith(0, batchv1.JobComplete)) }),
			want: []string{"Normal TestCompleted Load test completed successfully"},
		},
		{
			name: "Running to Failed", phase: locustv2.PhaseRunning,
			obs:  with(func(o *observation) { o.master = present("m", jobWith(0, batchv1.JobFailed)) }),
			want: []string{"Warning TestFailed Load test execution failed"},
		},
		{
			name: "Running to Failed, exit known", phase: locustv2.PhaseRunning,
			obs: with(func(o *observation) {
				o.master = present("m", jobWith(0, batchv1.JobFailed))
				o.masterExit = &containerExit{code: 1, message: "too slow"}
			}),
			want: []string{"Warning TestFailed Load test execution failed: Locust exited with code 1: too slow"},
		},
		{
			name: "Job deleted", phase: locustv2.PhaseRunning,
			obs: with(func(o *observation) { o.worker = gone("w", jobWith(3)) }),
			want: []string{
				`Warning TestFailed Load test execution failed: Job "w" was deleted before the test finished. ` + msgRunAgain,
				`Warning JobDeleted Job "w" was deleted before the test finished. ` + msgRunAgain,
			},
		},
		{
			name: "unhealthy pods", phase: locustv2.PhaseRunning,
			obs: with(func(o *observation) { o.pods = unhealthyPods(locustv2.ReasonPodConfigError) }),
			want: []string{
				"Warning TestFailed Load test execution failed: ConfigurationError: 1 pod(s) affected [test-worker-xyz]",
				"Warning PodFailure ConfigurationError: 1 pod(s) affected [test-worker-xyz]",
			},
		},
		{
			name: "temporary problem", phase: locustv2.PhasePending,
			obs:  observation{problem: &problem{reason: locustv2.ReasonResourceForbidden, message: "exceeded quota"}},
			want: []string{"Warning ResourceForbidden exceeded quota"},
		},
		{
			name: "resource not created", phase: locustv2.PhasePending,
			obs:  observation{problem: &problem{reason: locustv2.ReasonResourceCreateFailed, message: "timeout"}},
			want: []string{"Warning ResourceCreateFailed timeout"},
		},
		{
			name: "spec changed", phase: locustv2.PhasePending,
			obs: observation{problem: &problem{reason: locustv2.ReasonSpecChanged, message: "changed", permanent: true}},
			want: []string{
				"Warning TestFailed Load test execution failed: changed",
				"Warning SpecChanged changed",
			},
		},
		{
			name: "result unknown", phase: locustv2.PhaseRunning,
			obs: with(func(o *observation) { o.master = gone("m", nil) }),
			want: []string{
				`Warning TestFailed Load test execution failed: Job "m" no longer exists. It may have finished before it was deleted, so the result is unknown. ` + msgRunAgain,
				`Warning ResultUnknown Job "m" no longer exists. It may have finished before it was deleted, so the result is unknown. ` + msgRunAgain,
			},
		},
		{
			name: "waiting for a deletion", phase: locustv2.PhasePending,
			obs: observation{problem: &problem{reason: locustv2.ReasonWaitingForDeletion, message: "waiting"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newStatusTestCR(tt.phase)
			reconciler, recorder := newTestReconciler(lt)
			require.NoError(t, reconciler.Get(context.Background(), keyOf(lt), lt))
			tt.obs.now = testNow

			require.NoError(t, reconciler.updateStatus(context.Background(), lt, tt.obs))
			assert.Equal(t, tt.want, collectEvents(recorder))

			// Nothing new, so no second event. A changed message is not news either.
			if tt.obs.problem != nil {
				tt.obs.problem.message += " (request 2)"
			}
			require.NoError(t, reconciler.updateStatus(context.Background(), lt, tt.obs))
			assert.Empty(t, collectEvents(recorder))
		})
	}
}

// After a conflict the status is derived again from the stored test, so a
// terminal phase that was written in the meantime stays.
func TestUpdateStatus_ConflictKeepsTerminalPhase(t *testing.T) {
	stored := newStatusTestCR(locustv2.PhaseSucceeded)
	scheme := newTestScheme()
	cc := &conflictOnUpdateClient{
		Client: fake.NewClientBuilder().WithScheme(scheme).WithObjects(stored).
			WithStatusSubresource(&locustv2.LocustTest{}).Build(),
		conflictCount: 1,
	}
	recorder := record.NewFakeRecorder(10)
	reconciler := &LocustTestReconciler{Client: cc, APIReader: cc, Scheme: scheme, Recorder: recorder}

	stale := newStatusTestCR(locustv2.PhasePending)
	err := reconciler.updateStatus(context.Background(), stale,
		observation{now: testNow, master: present("m", jobWith(1)), worker: present("w", jobWith(1))})

	require.NoError(t, err)
	assert.Equal(t, 1, cc.updateCalls)
	assert.Equal(t, locustv2.PhaseSucceeded, stale.Status.Phase)
	assert.Empty(t, collectEvents(recorder))
}

// After a conflict the stored test can be a later one with the same name. The
// status of the earlier test must not be written to it.
func TestUpdateStatus_ConflictWithLaterTest(t *testing.T) {
	later := newStatusTestCR(locustv2.PhasePending)
	later.UID = "later-uid"
	reconciler, recorder := newTestReconciler(later)
	cc := &conflictOnUpdateClient{Client: reconciler.Client, conflictCount: 1}
	reconciler.Client = cc

	err := reconciler.updateStatus(context.Background(), newStatusTestCR(locustv2.PhasePending),
		observation{now: testNow, master: present("m", jobWith(1)), worker: present("w", jobWith(1))})

	require.ErrorContains(t, err, "was replaced by a new one")
	assert.Equal(t, 1, cc.updateCalls)
	stored := &locustv2.LocustTest{}
	require.NoError(t, reconciler.APIReader.Get(context.Background(), keyOf(later), stored))
	assert.Equal(t, locustv2.PhasePending, stored.Status.Phase)
	assert.Empty(t, collectEvents(recorder))
}
