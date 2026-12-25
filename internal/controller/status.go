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
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

const (
	msgTestFailed = "Test failed"
	// msgRunAgain ends the messages of failures that need a new LocustTest.
	msgRunAgain = "To run the test again, delete the LocustTest and create it again."
)

// observation is what the operator knows about a test at one moment. Together
// with the current LocustTest it is the whole input of nextStatus.
type observation struct {
	now            metav1.Time
	master, worker observedJob
	pods           *PodHealthStatus // nil if not checked
	problem        *problem         // why a resource could not be created, if so
}

// observedJob describes one of the two Jobs of a test.
type observedJob struct {
	name    string
	created bool         // the operator created it at some point
	gone    bool         // it no longer exists
	job     *batchv1.Job // last known state, nil if unknown
}

// problem says why the operator could not create a resource.
type problem struct {
	reason    string
	message   string
	permanent bool   // retrying cannot help, so the test fails
	advice    string // what to do about it once the test has failed
}

// finished returns JobComplete or JobFailed, or "" if the Job is not known to
// have finished.
func (j observedJob) finished() batchv1.JobConditionType {
	if c := j.finalCondition(); c != nil {
		return c.Type
	}
	return ""
}

func (j observedJob) finalCondition() *batchv1.JobCondition {
	if j.job == nil {
		return nil
	}
	for i, c := range j.job.Status.Conditions {
		if (c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed) && c.Status == corev1.ConditionTrue {
			return &j.job.Status.Conditions[i]
		}
	}
	return nil
}

// deleted reports whether the Job was removed without being seen to finish.
func (j observedJob) deleted() bool {
	if !j.created || j.finished() != "" {
		return false
	}
	return j.gone || (j.job != nil && !j.job.DeletionTimestamp.IsZero())
}

// missing reports whether the Job cannot be found but may still have a deletion
// event on its way that carries its last state.
func (j observedJob) missing() bool {
	return j.created && !j.gone && j.job == nil
}

// failureMessage describes a Job that failed.
func (j observedJob) failureMessage() string {
	message := fmt.Sprintf("Job %q failed", j.name)
	if j.gone {
		message += " and was then deleted"
	}
	if c := j.finalCondition(); c != nil && c.Message != "" {
		message += ": " + c.Message
	}
	return message
}

// jobUIDs returns the UIDs of the test's Jobs.
func (o observation) jobUIDs() []types.UID {
	var uids []types.UID
	for _, j := range []observedJob{o.master, o.worker} {
		if j.job != nil {
			uids = append(uids, j.job.UID)
		}
	}
	return uids
}

// isTerminal reports whether a test in this phase has finished for good.
func isTerminal(phase locustv2.Phase) bool {
	return phase == locustv2.PhaseSucceeded || phase == locustv2.PhaseFailed
}

// jobsCreated reports whether the status records that both Jobs were created.
// Operators before 2.4 set the start time at that same point, but could move the
// phase back to Pending later.
func jobsCreated(lt *locustv2.LocustTest) bool {
	return lt.Status.Phase == locustv2.PhaseRunning ||
		lt.Status.StartTime != nil ||
		meta.IsStatusConditionTrue(lt.Status.Conditions, locustv2.ConditionTypeJobsCreated)
}

// masterJobCreated reports whether the status records that the master Job was
// created. The JobsCreated condition appears together with that Job.
func masterJobCreated(lt *locustv2.LocustTest) bool {
	return jobsCreated(lt) ||
		meta.FindStatusCondition(lt.Status.Conditions, locustv2.ConditionTypeJobsCreated) != nil
}

// outcome is the end of a test: a terminal phase, and the reason and message of
// the Ready condition that goes with it.
type outcome struct {
	phase   locustv2.Phase
	reason  string
	message string
}

// decideOutcome returns how the test ended, or false if it has not. The order
// matters: a finished master Job is the result of the test, whatever else went
// wrong around it.
func decideOutcome(obs observation) (outcome, bool) {
	failed := func(reason, message string) (outcome, bool) {
		return outcome{phase: locustv2.PhaseFailed, reason: reason, message: message}, true
	}

	if result := obs.master.finished(); result == batchv1.JobComplete {
		return outcome{phase: locustv2.PhaseSucceeded}, true
	} else if result == batchv1.JobFailed {
		return failed(locustv2.ReasonResourcesFailed, msgTestFailed)
	}

	if obs.problem != nil && obs.problem.permanent {
		return failed(obs.problem.reason, strings.TrimSpace(obs.problem.message+" "+obs.problem.advice))
	}

	for _, j := range []observedJob{obs.master, obs.worker} {
		if !j.deleted() {
			continue
		}
		if j.job == nil {
			return failed(locustv2.ReasonResultUnknown, fmt.Sprintf(
				"Job %q no longer exists. It may have finished before it was deleted, so the result is unknown. %s", j.name, msgRunAgain))
		}
		return failed(locustv2.ReasonJobDeleted, fmt.Sprintf(
			"Job %q was deleted before the test finished. %s", j.name, msgRunAgain))
	}

	// The pod health check may not see this: the pods can be gone, for example
	// after a node drain.
	if obs.worker.finished() == batchv1.JobFailed {
		return failed(locustv2.ReasonResourcesFailed, obs.worker.failureMessage())
	}

	if obs.pods != nil && !obs.pods.Healthy && !obs.pods.InGracePeriod {
		return failed(locustv2.ReasonResourcesFailed, msgTestFailed)
	}
	return outcome{}, false
}

// nextStatus returns the status that follows from the current one and an
// observation. It is the only place that decides the phase and the conditions,
// and it has no side effects.
//
// The phase only moves forward: Pending, Running, then Succeeded or Failed.
func nextStatus(lt *locustv2.LocustTest, obs observation) locustv2.LocustTestStatus {
	st := *lt.Status.DeepCopy()
	if isTerminal(st.Phase) {
		return st
	}

	set := func(condType string, status metav1.ConditionStatus, reason, message string) {
		meta.SetStatusCondition(&st.Conditions, metav1.Condition{
			Type:               condType,
			Status:             status,
			Reason:             reason,
			Message:            message,
			LastTransitionTime: obs.now,
			ObservedGeneration: lt.Generation,
		})
	}

	if st.Phase == "" {
		st.Phase = locustv2.PhasePending
		st.ExpectedWorkers = lt.Spec.Worker.Replicas
		set(locustv2.ConditionTypeReady, metav1.ConditionFalse, locustv2.ReasonResourcesCreating, "Creating resources")
		set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionFalse, locustv2.ReasonWaitingForWorkers, "Waiting for workers to connect")
		set(locustv2.ConditionTypeTestCompleted, metav1.ConditionFalse, locustv2.ReasonTestInProgress, "Test has not started")
		set(locustv2.ConditionTypePodsHealthy, metav1.ConditionTrue, locustv2.ReasonPodsStarting, "Waiting for pods to start")
	}
	st.ObservedGeneration = lt.Generation

	bothCreated := obs.master.created && obs.worker.created
	if bothCreated {
		set(locustv2.ConditionTypeJobsCreated, metav1.ConditionTrue, locustv2.ReasonJobsCreated, "Master and worker Jobs created")
	} else if obs.master.created {
		set(locustv2.ConditionTypeJobsCreated, metav1.ConditionFalse, locustv2.ReasonWorkerJobNotCreated, "Master Job created, worker Job not created yet")
	}

	end, ended := decideOutcome(obs)
	switch {
	case ended:
		st.Phase = end.phase
		st.CompletionTime = &obs.now
		if st.StartTime == nil && obs.master.job != nil {
			st.StartTime = obs.master.job.Status.StartTime
		}
		if end.phase == locustv2.PhaseSucceeded {
			set(locustv2.ConditionTypeTestCompleted, metav1.ConditionTrue, locustv2.ReasonTestSucceeded, "Test completed successfully")
		} else {
			set(locustv2.ConditionTypeTestCompleted, metav1.ConditionTrue, locustv2.ReasonTestFailed, end.message)
			set(locustv2.ConditionTypeReady, metav1.ConditionFalse, end.reason, end.message)
		}
	case bothCreated:
		st.Phase = locustv2.PhaseRunning
		if st.StartTime == nil {
			st.StartTime = &obs.now
		}
	}

	switch {
	case st.Phase == locustv2.PhaseFailed:
		// Set above
	case obs.problem != nil:
		set(locustv2.ConditionTypeReady, metav1.ConditionFalse, obs.problem.reason, obs.problem.message)
	case bothCreated:
		set(locustv2.ConditionTypeReady, metav1.ConditionTrue, locustv2.ReasonResourcesCreated, "All resources created")
	default:
		set(locustv2.ConditionTypeReady, metav1.ConditionFalse, locustv2.ReasonResourcesCreating, "Creating resources")
	}

	// Worker connection status (approximation from the worker Job)
	if obs.worker.job != nil && !obs.worker.gone {
		st.ConnectedWorkers = obs.worker.job.Status.Active
		message := fmt.Sprintf("%d/%d workers connected", st.ConnectedWorkers, st.ExpectedWorkers)
		if st.ConnectedWorkers >= st.ExpectedWorkers {
			set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionTrue, locustv2.ReasonAllWorkersConnected, message)
		} else {
			set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionFalse, locustv2.ReasonWorkersMissing, message)
		}
	}

	if obs.pods != nil {
		healthy := metav1.ConditionTrue
		if !obs.pods.Healthy {
			healthy = metav1.ConditionFalse
		}
		set(locustv2.ConditionTypePodsHealthy, healthy, obs.pods.Reason, obs.pods.Message)
	}

	// Set SpecDrifted condition when spec was modified on an immutable test (STAB-03)
	if lt.Generation > 1 && st.Phase != locustv2.PhasePending {
		set(locustv2.ConditionTypeSpecDrifted, metav1.ConditionTrue, locustv2.ReasonSpecChangeIgnored,
			"Spec changes after creation are ignored. Delete and recreate the CR to apply changes.")
	}

	return st
}

// updateStatus writes the status that follows from the observation, if it
// differs from the current one, and emits the events for what changed. On a
// conflict it starts again from the stored LocustTest, so a phase written in the
// meantime is never overwritten. lt is updated in place.
func (r *LocustTestReconciler) updateStatus(ctx context.Context, lt *locustv2.LocustTest, obs observation) error {
	var previous locustv2.LocustTestStatus

	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		previous = lt.Status
		next := nextStatus(lt, obs)
		if equality.Semantic.DeepEqual(lt.Status, next) {
			return nil
		}

		updated := lt.DeepCopy()
		updated.Status = next
		if err := r.Status().Update(ctx, updated); err != nil {
			if apierrors.IsConflict(err) {
				current := &locustv2.LocustTest{}
				if getErr := r.APIReader.Get(ctx, client.ObjectKeyFromObject(lt), current); getErr != nil {
					return getErr
				}
				if current.UID != lt.UID {
					return fmt.Errorf("LocustTest %s was replaced by a new one", lt.Name)
				}
				if !current.DeletionTimestamp.IsZero() {
					// Its Jobs go with it. That is not a failure of the test.
					return nil
				}
				*lt = *current
			}
			return err
		}
		*lt = *updated
		return nil
	})
	if err != nil {
		return client.IgnoreNotFound(err)
	}
	r.emitStatusEvents(ctx, lt, previous)
	return nil
}

// emitStatusEvents emits one event for each notable change between the previous
// and the current status.
func (r *LocustTestReconciler) emitStatusEvents(ctx context.Context, lt *locustv2.LocustTest, previous locustv2.LocustTestStatus) {
	log := logf.FromContext(ctx)

	if lt.Status.Phase != previous.Phase {
		log.Info("Phase transition", "from", string(previous.Phase), "to", string(lt.Status.Phase), "locustTest", lt.Name)
		switch lt.Status.Phase {
		case locustv2.PhaseRunning:
			r.Recorder.Event(lt, corev1.EventTypeNormal, "TestStarted", "Load test execution started")
		case locustv2.PhaseSucceeded:
			r.Recorder.Event(lt, corev1.EventTypeNormal, "TestCompleted", "Load test completed successfully")
		case locustv2.PhaseFailed:
			r.Recorder.Event(lt, corev1.EventTypeWarning, "TestFailed", "Load test execution failed")
		case locustv2.PhasePending:
			// No event for Pending - it's the initial state
		}
	}

	// changedTo returns the condition if it is False with a reason it did not
	// have before. A new message alone is not worth another event.
	changedTo := func(condType string) *metav1.Condition {
		now := meta.FindStatusCondition(lt.Status.Conditions, condType)
		before := meta.FindStatusCondition(previous.Conditions, condType)
		if now == nil || now.Status != metav1.ConditionFalse || (before != nil && before.Reason == now.Reason) {
			return nil
		}
		return now
	}

	if ready := changedTo(locustv2.ConditionTypeReady); ready != nil {
		switch ready.Reason {
		case locustv2.ReasonJobDeleted, locustv2.ReasonResultUnknown,
			locustv2.ReasonSpecChanged, locustv2.ReasonNameConflict,
			locustv2.ReasonResourceInvalid, locustv2.ReasonResourceForbidden,
			locustv2.ReasonResourceCreateFailed:
			r.Recorder.Event(lt, corev1.EventTypeWarning, ready.Reason, ready.Message)
			log.Info("Test has a problem", "reason", ready.Reason, "message", ready.Message)
		}
	}

	if pods := changedTo(locustv2.ConditionTypePodsHealthy); pods != nil {
		r.Recorder.Event(lt, corev1.EventTypeWarning, "PodFailure", pods.Message)
		log.Info("Pod health check failed", "reason", pods.Reason)
	}
}
