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
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

const (
	msgTestRunning = "Test is running"
	// msgStartedByHand is for autostart: false. The operator can't see whether
	// somebody has started the load.
	msgStartedByHand = "You start the load in Locust's web UI"
	msgTestSucceeded = "Test completed successfully"
	msgTestFailed    = "Test failed"
	// msgWorkersNotStarted is for a test whose workers still wait for the master.
	msgWorkersNotStarted = "Locust ended before the workers were started"
	subjectLocust        = "Locust"
	// msgRunAgain ends the messages of failures that need a new LocustTest.
	msgRunAgain = "To run the test again, delete the LocustTest and create it again."
)

// observation is what the operator knows about a test at one moment. Together
// with the current LocustTest it is the whole input of nextStatus.
type observation struct {
	now            metav1.Time
	master, worker observedJob
	masterExit     *containerExit   // how Locust or its pod ended on the master, nil if unknown
	masterStop     *masterStop      // set while the master pod is being stopped
	stopped        string           // why the master pod was stopped before Locust ended, "" if it was not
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
	return message + j.finalMessage()
}

// finalMessage returns what the final condition of the Job says, after a colon,
// or "" if it says nothing.
func (j observedJob) finalMessage() string {
	if c := j.finalCondition(); c != nil && c.Message != "" {
		return ": " + sanitise(c.Message)
	}
	return ""
}

// withWorkerFailure adds to the message of a failed test that the worker Job has
// failed too. Either can be the cause of the other: Locust fails without its
// workers, and workers can fail without the master. The order of events does not
// settle that, so the text does not claim it. shown is the type of pod failure
// that the message already covers.
func (o observation) withWorkerFailure(message, shown string) string {
	if o.worker.finished() != batchv1.JobFailed {
		return message
	}
	var workers, notShown []PodFailureInfo
	if o.pods != nil {
		for _, f := range o.pods.FailedPods {
			if f.Job != o.worker.name {
				continue
			}
			workers = append(workers, f)
			if f.FailureType != shown {
				notShown = append(notShown, f)
			}
		}
	}
	cause := o.worker.finalMessage()
	if len(notShown) > 0 {
		_, text := buildFailureMessage(notShown)
		cause = ": " + truncate(text)
	} else if len(workers) > 0 {
		return message // it names them already
	}
	return strings.TrimSuffix(message, ".") + ". The worker Job also failed" + cause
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

// workersReady returns how many workers became ready, as far as the Job tells. A
// worker that ended well was ready before.
func (j observedJob) workersReady() int32 {
	status := j.job.Status
	count := ptr.Deref(status.Ready, 0) + status.Succeeded
	if status.UncountedTerminatedPods != nil {
		count += int32(len(status.UncountedTerminatedPods.Succeeded)) //nolint:gosec // G115: limited by the number of workers
	}
	return count
}

// outcome is the end of a test: a terminal phase, the message of the
// TestCompleted condition, and for a failure the reason of the Ready condition.
type outcome struct {
	phase   locustv2.Phase
	reason  string
	message string
	results *locustv2.TestResults // only for tests with thresholds
}

// completedReason returns the reason of the TestCompleted condition for a failure.
func (o outcome) completedReason() string {
	switch o.reason {
	case locustv2.ReasonMasterDisrupted, locustv2.ReasonThresholdsInvalid,
		locustv2.ReasonThresholdsFailed, locustv2.ReasonThresholdsNotEvaluated:
		return o.reason
	}
	return locustv2.ReasonTestFailed
}

// decideOutcome returns how the test ended, or false if it has not. The order
// matters: a finished master is the result of the test, whatever else went wrong
// around it.
func decideOutcome(lt *locustv2.LocustTest, obs observation) (outcome, bool) {
	failed := func(reason, message string) (outcome, bool) {
		return outcome{phase: locustv2.PhaseFailed, reason: reason, message: message}, true
	}

	// The Job can count its pod as failed while Locust still stops and writes its
	// result (before Kubernetes 1.31)
	stopping := obs.masterStop != nil && obs.masterStop.left > 0
	obs.masterExit = obs.masterExit.withStop(obs.stopped)

	if result := obs.master.finished(); result != "" && !stopping {
		return masterOutcome(lt, obs, result == batchv1.JobComplete), true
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

	if stopping {
		return outcome{}, false
	}
	if obs.masterStop != nil {
		// From Kubernetes 1.31, the Job of a pod on a lost node does not finish
		return masterOutcome(lt, obs, false), true
	}

	podsFailed := obs.pods != nil && !obs.pods.Healthy && !obs.pods.InGracePeriod
	if !podsFailed && obs.worker.finished() != batchv1.JobFailed {
		return outcome{}, false
	}
	end := outcome{phase: locustv2.PhaseFailed, reason: locustv2.ReasonResourcesFailed}
	if exit := obs.masterExit; exit != nil {
		// The pod of a failed master is often seen before its Job fails
		if exit.code != 0 || exit.disrupted() {
			return masterOutcome(lt, obs, false), true
		}
		if exit.report != nil {
			end.results = exit.report.Results()
		}
	}
	// The pods know more than the Job. They can be gone, for example after a node
	// drain.
	end.message = obs.worker.failureMessage()
	if podsFailed {
		end.message = obs.withWorkerFailure(obs.pods.Message, obs.pods.Reason)
	}
	return end, true
}

// recordedStop returns why the master pod was stopped, or "" if no earlier reconcile
// wrote that down.
func recordedStop(lt *locustv2.LocustTest) string {
	c := meta.FindStatusCondition(lt.Status.Conditions, locustv2.ConditionTypePodsHealthy)
	if c == nil || c.Reason != locustv2.ReasonMasterDisrupted {
		return ""
	}
	return c.Message
}

// masterOutcome returns how a test ended whose master is done. complete says
// whether its Job is.
func masterOutcome(lt *locustv2.LocustTest, obs observation, complete bool) outcome {
	reason := locustv2.ReasonResourcesFailed
	if obs.masterExit.disrupted() {
		// Locust was stopped early, so its results are not those of the whole test.
		// If it exits with 0, its Job can still be Failed or Complete: that depends
		// on what the Job controller sees first.
		complete, reason = false, locustv2.ReasonMasterDisrupted
	}
	end := outcome{phase: locustv2.PhaseSucceeded, message: successMessage(obs.masterExit)}
	if !complete {
		end = outcome{
			phase:   locustv2.PhaseFailed,
			reason:  reason,
			message: failureMessage(obs.masterExit, obs.master),
		}
	}
	if obs.master.job != nil {
		if limits := thresholds.LimitsOf(obs.master.job); limits != nil {
			end = applyThresholds(end, limits, obs.masterExit)
			if end.phase == locustv2.PhaseSucceeded && len(limits) == 0 {
				end.phase, end.reason, end.message = locustv2.PhaseFailed, locustv2.ReasonThresholdsNotEvaluated, msgLimitsDamaged
			}
		} else if complete && lt.Spec.Thresholds != nil && lt.Generation == 1 {
			// An operator that does not know thresholds created the Job. In a later
			// generation somebody may have added them, which has no effect.
			end = outcome{phase: locustv2.PhaseFailed, reason: locustv2.ReasonThresholdsNotEvaluated, message: msgCreatedWithout}
		}
	}
	if obs.worker.heldBack() {
		// Whatever Locust says, this was not the load that the test asks for. If it
		// failed without a result, its own error says more.
		switch {
		case end.phase == locustv2.PhaseSucceeded:
			end.phase, end.reason, end.message = locustv2.PhaseFailed, locustv2.ReasonResourcesFailed, msgWorkersNotStarted
		case complete || end.results != nil:
			end.message = strings.TrimSuffix(end.message, ".") + ". " + msgWorkersNotStarted
		}
	}
	if end.phase == locustv2.PhaseFailed {
		end.message = obs.withWorkerFailure(end.message, "")
	}
	return end
}

func runningMessage(master *batchv1.Job) string {
	if resources.StartsLoad(master) {
		return msgTestRunning
	}
	return msgStartedByHand
}

func successMessage(exit *containerExit) string {
	if exit == nil || exit.message == "" {
		return msgTestSucceeded
	}
	return msgTestSucceeded + ": " + exit.message
}

// failureMessage says why the master failed. Locust can exit with 0 and the test
// still fail, for instance when the pod is evicted.
func failureMessage(exit *containerExit, master observedJob) string {
	switch {
	case exit == nil:
		return msgTestFailed + master.finalMessage()
	case exit.unknown:
		return msgTestFailed + exit.describePodFailure()
	case exit.code == 0:
		return msgTestFailed + ", but " + exit.describe(subjectLocust)
	default:
		return exit.describe(subjectLocust)
	}
}

// podsHealthy returns the new PodsHealthy condition, without a reason if it does not
// change.
func podsHealthy(obs observation) (status metav1.ConditionStatus, reason, message string) {
	switch {
	case obs.stopped != "":
		// The pod can be gone before its Job finishes, and the operator can restart in
		// between. So write down why now.
		return metav1.ConditionFalse, locustv2.ReasonMasterDisrupted, obs.stopped
	case obs.pods == nil:
		return "", "", ""
	case obs.pods.Reason != locustv2.ReasonPodsStarting && obs.masterExit.ownError():
		// That is the result of the test, not a failure of the master pod
		others := slices.DeleteFunc(slices.Clone(obs.pods.FailedPods), func(f PodFailureInfo) bool { return f.Job == obs.master.name })
		if len(others) == 0 {
			return metav1.ConditionTrue, locustv2.ReasonPodsHealthy, msgLocustFailed
		}
		reason, message = buildFailureMessage(others)
		return metav1.ConditionFalse, reason, message
	case obs.pods.Healthy:
		return metav1.ConditionTrue, obs.pods.Reason, obs.pods.Message
	}
	return metav1.ConditionFalse, obs.pods.Reason, obs.pods.Message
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
		set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionFalse, locustv2.ReasonWaitingForWorkers, "Waiting for workers to become ready")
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

	// Here, because lt can be newer than the observation
	obs.stopped = cmp.Or(obs.stopped, recordedStop(lt))
	end, ended := decideOutcome(lt, obs)
	// The Job decides, not the phase: an operator that does not know this feature
	// sets the phase to Running without starting the workers.
	waiting := !ended && obs.worker.heldBack()
	switch {
	case ended:
		st.Phase = end.phase
		st.CompletionTime = &obs.now
		st.Results = end.results
		if st.StartTime == nil && obs.master.job != nil && !obs.worker.heldBack() {
			st.StartTime = obs.master.job.Status.StartTime
		}
		if end.phase == locustv2.PhaseSucceeded {
			set(locustv2.ConditionTypeTestCompleted, metav1.ConditionTrue, locustv2.ReasonTestSucceeded, end.message)
		} else {
			set(locustv2.ConditionTypeTestCompleted, metav1.ConditionTrue, end.completedReason(), end.message)
			set(locustv2.ConditionTypeReady, metav1.ConditionFalse, end.reason, end.message)
		}
	case bothCreated && !waiting:
		st.Phase = locustv2.PhaseRunning
		if st.StartTime == nil {
			st.StartTime = &obs.now
		}
		if obs.master.job != nil {
			set(locustv2.ConditionTypeTestCompleted, metav1.ConditionFalse, locustv2.ReasonTestInProgress, runningMessage(obs.master.job))
		}
	}

	switch {
	case st.Phase == locustv2.PhaseFailed:
		// Set above
	case obs.problem != nil:
		set(locustv2.ConditionTypeReady, metav1.ConditionFalse, obs.problem.reason, obs.problem.message)
	case waiting:
		set(locustv2.ConditionTypeReady, metav1.ConditionFalse, locustv2.ReasonWaitingForMaster, waitingForMasterMessage(obs.worker.job))
	case bothCreated && obs.worker.job != nil && resources.WorkerStartupTimedOut(obs.worker.job):
		set(locustv2.ConditionTypeReady, metav1.ConditionTrue, locustv2.ReasonWorkerStartupTimeout, startupTimedOutMessage(obs.worker.job))
	case bothCreated:
		set(locustv2.ConditionTypeReady, metav1.ConditionTrue, locustv2.ReasonResourcesCreated, "All resources created")
	default:
		set(locustv2.ConditionTypeReady, metav1.ConditionFalse, locustv2.ReasonResourcesCreating, "Creating resources")
	}

	// Whether a worker has connected to the master is not visible from outside, so
	// this is about ready pods. The number never goes down: workers end before the
	// master does, and a finished test should still say how many there were.
	if waiting {
		set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionFalse, locustv2.ReasonWaitingForMaster, "The workers have not been started yet")
	} else if obs.worker.job != nil {
		st.ConnectedWorkers = max(st.ConnectedWorkers, obs.worker.workersReady())
		message := fmt.Sprintf("%d/%d workers became ready", st.ConnectedWorkers, st.ExpectedWorkers)
		if st.ConnectedWorkers >= st.ExpectedWorkers {
			set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionTrue, locustv2.ReasonAllWorkersConnected, message)
		} else {
			set(locustv2.ConditionTypeWorkersConnected, metav1.ConditionFalse, locustv2.ReasonWorkersMissing, message)
		}
	}

	if status, reason, message := podsHealthy(obs); reason != "" {
		set(locustv2.ConditionTypePodsHealthy, status, reason, message)
	}

	// Set SpecDrifted condition when spec was modified on an immutable test (STAB-03)
	if lt.Generation > 1 && (bothCreated || st.Phase != locustv2.PhasePending) {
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

// testFailedMessage is the message of the TestFailed event. It includes that of
// the TestCompleted condition if it says more than that the test failed.
func testFailedMessage(conditions []metav1.Condition) string {
	const message = "Load test execution failed"
	completed := meta.FindStatusCondition(conditions, locustv2.ConditionTypeTestCompleted)
	if completed == nil || completed.Message == "" || completed.Message == msgTestFailed {
		return message
	}
	return message + ": " + completed.Message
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
			if ready := meta.FindStatusCondition(lt.Status.Conditions, locustv2.ConditionTypeReady); ready != nil &&
				ready.Reason == locustv2.ReasonWorkerStartupTimeout {
				r.Recorder.Event(lt, corev1.EventTypeWarning, ready.Reason, ready.Message)
			}
		case locustv2.PhaseSucceeded:
			r.Recorder.Event(lt, corev1.EventTypeNormal, "TestCompleted", "Load test completed successfully")
		case locustv2.PhaseFailed:
			r.Recorder.Event(lt, corev1.EventTypeWarning, "TestFailed", testFailedMessage(lt.Status.Conditions))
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
			locustv2.ReasonResourceCreateFailed, locustv2.ReasonThresholdsInvalid,
			locustv2.ReasonWorkerStartupInvalid:
			r.Recorder.Event(lt, corev1.EventTypeWarning, ready.Reason, ready.Message)
			log.Info("Test has a problem", "reason", ready.Reason, "message", ready.Message)
		}
	}

	if pods := changedTo(locustv2.ConditionTypePodsHealthy); pods != nil {
		r.Recorder.Event(lt, corev1.EventTypeWarning, "PodFailure", pods.Message)
		log.Info("Pod health check failed", "reason", pods.Reason)
	}
}
