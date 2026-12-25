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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

// deleteJob removes a Job of a running test and delivers the deletion event with
// the Job's last state, as the watch does.
func deleteJob(t *testing.T, r *LocustTestReconciler, name string, last batchv1.JobStatus, stateUnknown bool) {
	t.Helper()
	job := &batchv1.Job{}
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: name}, job))
	require.NoError(t, r.Delete(context.Background(), job))
	job.Status = last
	r.deletedJobs.record(event.DeleteEvent{Object: job, DeleteStateUnknown: stateUnknown})
}

func TestReconcile_DeletedJob(t *testing.T) {
	const master, worker = "my-test-master", "my-test-worker"
	finished := func(c batchv1.JobConditionType) batchv1.JobStatus {
		return batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: c, Status: corev1.ConditionTrue}}}
	}
	active := batchv1.JobStatus{Active: 1}

	tests := []struct {
		name         string
		job          string
		last         batchv1.JobStatus
		stateUnknown bool
		wantPhase    locustv2.Phase
		wantReason   string
		wantMessage  string
	}{
		{name: "running master", job: master, last: active,
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonJobDeleted, wantMessage: `Job "my-test-master" was deleted before the test finished`},
		{name: "running worker", job: worker, last: active,
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonJobDeleted, wantMessage: `Job "my-test-worker" was deleted before the test finished`},
		{name: "complete master", job: master, last: finished(batchv1.JobComplete),
			wantPhase: locustv2.PhaseSucceeded, wantReason: locustv2.ReasonResourcesCreated},
		{name: "failed master", job: master, last: finished(batchv1.JobFailed),
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonResourcesFailed, wantMessage: "Test failed"},
		{name: "complete worker", job: worker, last: finished(batchv1.JobComplete),
			wantPhase: locustv2.PhaseRunning, wantReason: locustv2.ReasonResourcesCreated},
		{name: "failed worker", job: worker, last: finished(batchv1.JobFailed),
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonResourcesFailed,
			wantMessage: `Job "my-test-worker" failed and was then deleted`},
		{name: "deletion missed by the watch", job: master, last: active, stateUnknown: true,
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonResultUnknown, wantMessage: "so the result is unknown"},
		{name: "deletion missed by the watch, result known", job: master, last: finished(batchv1.JobComplete), stateUnknown: true,
			wantPhase: locustv2.PhaseSucceeded, wantReason: locustv2.ReasonResourcesCreated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			r, _ := newTestReconciler(append(ownedResources(t, lt), lt)...)
			deleteJob(t, r, tt.job, tt.last, tt.stateUnknown)

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, tt.wantPhase, current.Status.Phase)
			ready := readyOf(t, current)
			assert.Equal(t, tt.wantReason, ready.Reason)
			assert.Contains(t, ready.Message, tt.wantMessage)
			assert.NotContains(t, jobUIDsByName(t, r), tt.job, "a deleted Job must not be created again")
			assert.Equal(t, isTerminal(tt.wantPhase), len(r.deletedJobs.jobs) == 0, "memory is freed when the test ends")
		})
	}
}

// After a restart no deletion event comes for a Job that is already gone. The
// first reconcile waits, in case the event is only late.
func TestReconcile_JobDeletedWhileOperatorWasDown(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	r, _ := newTestReconciler(lt)

	current, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Equal(t, missingJobGracePeriod, result.RequeueAfter)

	// Let the grace period pass
	for name, entry := range r.deletedJobs.jobs[keyOf(lt)] {
		entry.missingSince = entry.missingSince.Add(-missingJobGracePeriod)
		r.deletedJobs.jobs[keyOf(lt)][name] = entry
	}

	current, _, err = reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	ready := readyOf(t, current)
	assert.Equal(t, locustv2.ReasonResultUnknown, ready.Reason)
	assert.Contains(t, ready.Message, "It may have finished before it was deleted, so the result is unknown")
	assert.Empty(t, jobUIDsByName(t, r))
}

// The master Job can be lost while the worker Job is not there yet, for example
// because of a quota. The status, or the worker Job itself, shows that the master
// Job existed.
func TestReconcile_MasterJobLostWhilePending(t *testing.T) {
	t.Run("recorded in the status", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		lt.Status = nextStatus(lt, observation{now: testNow, master: present("my-test-master", jobWith(1)), worker: notCreated("my-test-worker")})
		r, _ := newTestReconciler(lt)

		current, result, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhasePending, current.Status.Phase)
		assert.Equal(t, missingJobGracePeriod, result.RequeueAfter)
		assert.Empty(t, jobUIDsByName(t, r))
	})
	t.Run("both Jobs lost before they were recorded", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		r, _ := newTestReconciler(append(ownedResources(t, lt), lt)...)
		deleteJob(t, r, "my-test-master", batchv1.JobStatus{Active: 1}, false)
		deleteJob(t, r, "my-test-worker", batchv1.JobStatus{Active: 1}, false)

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Empty(t, jobUIDsByName(t, r))
	})
	t.Run("shown by the worker Job", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		owned := ownedResources(t, lt)
		r, _ := newTestReconciler(owned[0], owned[2], lt)

		// The deletion event has not arrived, so only the worker Job shows it
		_, result, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, missingJobGracePeriod, result.RequeueAfter)
		assert.NotContains(t, jobUIDsByName(t, r), "my-test-master")

		r.deletedJobs.record(event.DeleteEvent{Object: owned[1]})
		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.NotContains(t, jobUIDsByName(t, r), "my-test-master")
	})
}

// A deletion event can arrive while a reconcile looks for the same Job. Whichever
// comes first, the result it carries must be kept.
func TestDeletedJobs_RecordDuringLookup(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	job := ownedResources(t, lt)[1].(*batchv1.Job)
	for range 50000 {
		d := deletedJobs{}
		var wg sync.WaitGroup
		wg.Go(func() { d.record(event.DeleteEvent{Object: job}) })
		wg.Go(func() { d.lookup(keyOf(lt), lt.UID, job.Name, time.Now()) })
		wg.Wait()
		last, gone := d.lookup(keyOf(lt), lt.UID, job.Name, time.Now())
		require.True(t, gone)
		require.Equal(t, job.UID, last.UID)
	}
}

func TestDeletedJobs(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	job := ownedResources(t, lt)[1].(*batchv1.Job)
	now := time.Now()

	d := deletedJobs{}
	last, gone := d.lookup(keyOf(lt), lt.UID, job.Name, now)
	assert.Nil(t, last)
	assert.False(t, gone, "the deletion event may still come")
	_, gone = d.lookup(keyOf(lt), lt.UID, job.Name, now.Add(missingJobGracePeriod-time.Second))
	assert.False(t, gone)
	_, gone = d.lookup(keyOf(lt), lt.UID, job.Name, now.Add(missingJobGracePeriod))
	assert.True(t, gone)

	d.record(event.DeleteEvent{Object: job})
	last, gone = d.lookup(keyOf(lt), lt.UID, job.Name, now)
	assert.Equal(t, job, last)
	assert.True(t, gone)

	_, gone = d.lookup(keyOf(lt), "uid-of-a-later-test", job.Name, now)
	assert.False(t, gone, "a test must not see the Jobs of an earlier one")

	d.forget(keyOf(lt))
	assert.Empty(t, d.jobs)

	// Jobs of anybody else are not remembered
	stranger := job.DeepCopy()
	stranger.OwnerReferences = nil
	d.record(event.DeleteEvent{Object: stranger})
	d.record(event.DeleteEvent{Object: client.Object(&corev1.Pod{})})
	assert.Empty(t, d.jobs)
}
