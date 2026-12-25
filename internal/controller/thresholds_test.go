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
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

// resultOf returns a termination message of the operator's script. Changes come
// in pairs of a part of the message and what replaces it.
func resultOf(exitCode string, changes ...string) string {
	result := `{"version":1,"userExitCode":0,"terminated":false,"requests":48210,"failures":58,"failureRatio":0.0012,"requestsPerSecond":160.7,` +
		`"p50":85,"p95":312,"p99":480,"exceptions":0,"masterException":false,"exitCode":` + exitCode + `}`
	return strings.NewReplacer(changes...).Replace(result)
}

// withThresholds returns a test whose limits are a p95 of 500ms and 1% errors.
func withThresholds() *locustv2.LocustTest {
	lt := testInPhase(locustv2.PhaseRunning)
	lt.Spec.Thresholds = &locustv2.ThresholdsConfig{P95: &metav1.Duration{Duration: 500 * time.Millisecond}, FailureRatio: "1%"}
	return lt
}

// disruptedAt returns the status of a pod that was evicted some time after its
// container ended.
func disruptedAt(afterEnd time.Duration) corev1.PodStatus {
	return corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.DisruptionTarget, Status: corev1.ConditionTrue,
		Reason: "EvictionByEvictionAPI", Message: "Eviction API: evicting", LastTransitionTime: metav1.NewTime(testNow.Add(afterEnd))}}}
}

func TestNextStatus_Thresholds(t *testing.T) {
	const (
		complete, failed = batchv1.JobComplete, batchv1.JobFailed
		notReadable      = ". The results are not available because the master pod could not be read"
		runAgain         = ". To run the test again, delete the LocustTest and create it again."
		stopped          = "Locust was told to stop (SIGTERM) before it ended by itself"
		damaged          = "The thresholds could not be evaluated: the annotation locust.io/thresholds of the Job was changed and is not valid"
		evicted          = ". The pod failed with reason EvictionByEvictionAPI: Eviction API: evicting"
		summary          = "Test completed successfully: 48210 requests, 0.12% failed, p50 85ms, p95 312ms, p99 480ms"
	)
	slow := []string{`"p95":312`, `"p95":910`}
	terminated := []string{`"terminated":false`, `"terminated":true`}
	untimed := []string{`"p50":85,"p95":312,"p99":480`, `"p50":null,"p95":null,"p99":null`}
	tests := []struct {
		name       string
		job        batchv1.JobConditionType // "" if the pod check comes first
		code       int32
		reason     string // of the container
		message    string
		pod        corev1.PodStatus
		policy     corev1.TerminationMessagePolicy
		noPod      bool
		lostPod    bool   // the pod failed, its containers do not tell how
		limits     string // instead of what the operator writes
		workerJob  batchv1.JobConditionType
		wantReason string // of the TestCompleted condition
		wantReady  string // of the Ready condition for a failure, if it is another one
		want       string
		noResults  bool
	}{
		{name: "passed", job: complete, message: resultOf("0"), wantReason: "TestSucceeded", want: summary},
		{name: "passed, with a message of the user", job: complete, message: resultOf("0", `}`, `,"userMessage":"all\n good"}`),
			wantReason: "TestSucceeded", want: summary + ". Message of the test script: all good"},
		{name: "one limit", job: failed, code: 1, message: resultOf("1", slow...),
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms"},
		{name: "both limits", job: failed, code: 1, message: resultOf("1", append(slow, "0.0012", "0.034")...),
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms; 3.4% of requests failed, the limit is 1%"},
		{name: "the pod is seen before its Job", code: 1, message: resultOf("1", slow...),
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms"},
		{name: "a limit and the user", job: failed, code: 3,
			message:    resultOf("3", append(slow, `"userExitCode":0`, `"userExitCode":3`, `}`, `,"userMessage":"checkout failed"}`)...),
			wantReason: "ThresholdsFailed",
			want:       "p95 910ms is above 500ms; the test script set exit code 3. Message of the test script: checkout failed"},
		{name: "only the user", job: failed, code: 3,
			message:    resultOf("3", `"userExitCode":0`, `"userExitCode":3`, `}`, `,"userMessage":"checkout failed"}`),
			wantReason: "TestFailed", wantReady: "ResourcesFailed",
			want: "Test failed: the test script set exit code 3. Message of the test script: checkout failed"},
		{name: "exception", job: failed, code: 1, message: resultOf("1", `"exceptions":0`, `"exceptions":2`),
			wantReason: "TestFailed", wantReady: "ResourcesFailed",
			want: "Test failed: Python exceptions occurred, see the logs of the pods"},
		{name: "exception in the master", job: failed, code: 1, message: resultOf("1", `"masterException":false`, `"masterException":true`),
			wantReason: "TestFailed", wantReady: "ResourcesFailed",
			want: "Test failed: Python exceptions occurred, see the logs of the pods"},
		{name: "failed, but the result does not say why", job: failed, code: 1, message: resultOf("1"),
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Locust exited with code 1"},
		{name: "damaged limits", job: failed, code: 1, message: resultOf("1", slow...), limits: "{",
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Locust exited with code 1"},
		{name: "damaged limits, but the exit code is 0", job: complete, message: resultOf("0"), limits: "{",
			wantReason: "ThresholdsNotEvaluated", want: damaged},
		{name: "limits of an unknown version", job: complete, message: resultOf("0"), limits: `{"version":2,"limits":{"p95":500}}`,
			wantReason: "ThresholdsNotEvaluated", want: damaged},
		{name: "damaged limits, stopped", job: failed, code: 1, message: resultOf("1", terminated...), limits: "{",
			wantReason: "MasterDisrupted", want: stopped + runAgain},

		{name: "no response times", job: failed, code: 1, message: resultOf("1", untimed...), wantReason: "ThresholdsNotEvaluated",
			want: "The thresholds could not be evaluated: p95 is unknown, because too few requests reported a response time"},
		{name: "no response times, and a limit", job: failed, code: 1, message: resultOf("1", slices.Concat(untimed, []string{"0.0012", "0.034"})...),
			wantReason: "ThresholdsFailed",
			want:       "3.4% of requests failed, the limit is 1%; p95 is unknown, because too few requests reported a response time"},
		{name: "no response times and no limit for them", job: complete, message: resultOf("0", untimed...), limits: `{"version":1,"limits":{"failureRatio":0.01}}`,
			wantReason: "TestSucceeded", want: "Test completed successfully: 48210 requests, 0.12% failed"},

		{name: "stopped", job: failed, code: 1, message: resultOf("1", terminated...), wantReason: "MasterDisrupted", want: stopped + runAgain},
		{name: "stopped, a limit and an exception", job: failed, code: 1,
			message:    resultOf("1", slices.Concat(slow, terminated, []string{`"exceptions":0`, `"exceptions":2`})...),
			wantReason: "MasterDisrupted", want: stopped + runAgain},
		{name: "stopped, the user", job: failed, code: 3,
			message:    resultOf("3", slices.Concat(terminated, []string{`"userExitCode":0`, `"userExitCode":3`, `}`, `,"userMessage":"checkout failed"}`})...),
			wantReason: "MasterDisrupted", want: stopped + ". Message of the test script: checkout failed" + runAgain},
		{name: "stopped by an eviction", job: failed, code: 1, message: resultOf("1", terminated...), pod: disruptedAt(-time.Second),
			wantReason: "MasterDisrupted", want: stopped + evicted + runAgain},
		{name: "stopped, then killed", job: failed, code: 137, message: resultOf("1", terminated...), wantReason: "MasterDisrupted", want: stopped + runAgain},
		{name: "stopped, exit code hidden", job: complete, message: resultOf("1", terminated...), wantReason: "MasterDisrupted", want: stopped + runAgain},
		{name: "stopped, and the script failed", job: failed, code: 70,
			message:    `{"version":1,"userExitCode":0,"terminated":true,"error":"ValueError: no thresholds","exitCode":70}`,
			wantReason: "MasterDisrupted", noResults: true, want: stopped + runAgain},

		{name: "no requests", job: failed, code: 1, message: resultOf("1", "48210", "0"),
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Test failed: no requests were made"},

		{name: "the script failed", job: failed, code: 70,
			message:    `{"version":1,"userExitCode":0,"terminated":false,"error":"ValueError: no\nthresholds","exitCode":70}`,
			wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: ValueError: no thresholds"},
		{name: "the script failed, but the exit code is 0", job: complete,
			message:    `{"version":1,"userExitCode":0,"terminated":false,"error":"ValueError: no thresholds","exitCode":0}`,
			wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: ValueError: no thresholds"},
		{name: "exception, but the exit code is 0", job: complete, message: resultOf("0", `"exceptions":0`, `"exceptions":2`),
			wantReason: "TestFailed", wantReady: "ResourcesFailed",
			want: "Test failed: Python exceptions occurred, see the logs of the pods"},
		{name: "a limit, exit code hidden", job: complete, message: resultOf("1", slow...),
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms"},
		{name: "the script could not write", job: failed, code: 70,
			wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated, see the logs of the master pod"},
		{name: "no result", job: complete, wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: Locust exited with code 0, but there is no result"},
		{name: "text instead of a result", job: complete, message: "all good", wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: Locust exited with code 0, but the result is not valid. " +
				"Message of the test script: all good"},
		{name: "damaged result", job: complete, message: resultOf("0")[:90], wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: Locust exited with code 0, but the result is not valid"},
		{name: "unknown version", job: complete, message: resultOf("0", `"version":1`, `"version":9`),
			wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: Locust exited with code 0, but the result has the unknown version 9"},
		{name: "result says failed, Locust does not", job: complete, message: resultOf("1"), wantReason: "ThresholdsNotEvaluated",
			want: "The thresholds could not be evaluated: Locust exited with code 0, but the result has code 1"},
		{name: "result hides a limit", job: complete, message: resultOf("0", slow...),
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms"},

		{name: "Locust did not start", job: failed, code: 1, wantReason: "TestFailed", wantReady: "ResourcesFailed", noResults: true,
			want: "Locust exited with code 1"},
		{name: "damaged result of a failed test", job: failed, code: 1, message: resultOf("1")[:90],
			wantReason: "TestFailed", wantReady: "ResourcesFailed", noResults: true, want: "Locust exited with code 1"},
		{name: "logs instead of a result", job: failed, code: 1, message: "token=hunter2", policy: corev1.TerminationMessageFallbackToLogsOnError,
			wantReason: "TestFailed", wantReady: "ResourcesFailed", noResults: true, want: "Locust exited with code 1"},
		{name: "out of memory", job: failed, code: 137, reason: "OOMKilled",
			wantReason: "TestFailed", wantReady: "ResourcesFailed", noResults: true,
			want: "Locust exited with code 137 (OOMKilled, out of memory)"},
		{name: "out of memory after the result", job: failed, code: 137, reason: "OOMKilled", message: resultOf("1", slow...),
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Locust exited with code 137 (OOMKilled, out of memory)"},
		{name: "crashed after the result", job: failed, code: 1, message: resultOf("0", `}`, `,"userMessage":"good"}`),
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Locust exited with code 1: good"},
		{name: "segmentation fault after the result", job: failed, code: 139, message: resultOf("1", slow...),
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Locust exited with code 139"},
		{name: "another code after the result", job: failed, code: 2, message: resultOf("1", slow...),
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "Locust exited with code 2"},
		{name: "the script could not write, evicted", job: failed, code: 70, pod: corev1.PodStatus{Reason: "Evicted"},
			wantReason: "MasterDisrupted", noResults: true,
			want: "Locust exited with code 70. The pod failed with reason Evicted"},
		{name: "drained, a limit", job: failed, code: 1, message: resultOf("1", slow...), pod: disruptedAt(-time.Second),
			wantReason: "MasterDisrupted", want: "Locust exited with code 1" + evicted},
		{name: "drained, passed so far", job: failed, message: resultOf("0"), pod: disruptedAt(-time.Second),
			wantReason: "MasterDisrupted", want: "Test failed, but Locust exited with code 0" + evicted},
		{name: "drained, but the Job is complete", job: complete, message: resultOf("0"), pod: disruptedAt(0),
			wantReason: "MasterDisrupted", want: "Test failed, but Locust exited with code 0" + evicted},
		{name: "drained after the end, a limit", job: failed, code: 1, message: resultOf("1", slow...), pod: disruptedAt(time.Second),
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms"},
		{name: "drained after the end, passed", job: complete, message: resultOf("0"), pod: disruptedAt(time.Second),
			wantReason: "TestSucceeded", want: summary},
		{name: "evicted after the result", job: failed, message: resultOf("0"), pod: corev1.PodStatus{Reason: "Evicted"},
			wantReason: "MasterDisrupted",
			want:       "Test failed, but Locust exited with code 0. The pod failed with reason Evicted"},

		{name: "complete, pod gone", job: complete, noPod: true, wantReason: "ThresholdsNotEvaluated", noResults: true,
			want: "The thresholds could not be evaluated: the master pod was gone before its results could be read" + runAgain},
		{name: "failed, pod gone", job: failed, noPod: true, wantReason: "TestFailed", wantReady: "ResourcesFailed", noResults: true,
			want: "Test failed" + notReadable},
		{name: "node lost", job: failed, lostPod: true, wantReason: "MasterDisrupted", noResults: true,
			want: "Test failed. The pod failed with reason NodeLost"},
		{name: "node lost, but the Job is complete", job: complete, lostPod: true, wantReason: "MasterDisrupted",
			noResults: true, want: "Test failed. The pod failed with reason NodeLost"},
		{name: "a limit, and the worker Job failed", job: failed, code: 1, message: resultOf("1", slow...), workerJob: failed,
			wantReason: "ThresholdsFailed", want: "p95 910ms is above 500ms. The worker Job also failed"},
		{name: "passed, but the worker was seen to fail first", message: resultOf("0"), workerJob: failed,
			wantReason: "TestFailed", wantReady: "ResourcesFailed", want: "CrashLoopBackOff: 1 pod(s) affected [test-worker-xyz]. The worker Job also failed"},
		{name: "passed, but the worker Job failed", job: complete, message: resultOf("0"), workerJob: failed,
			wantReason: "TestSucceeded", want: summary},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := withThresholds()
			job := resources.BuildMasterJob(lt, newTestOperatorConfig(), logr.Discard())
			require.NoError(t, thresholds.AddTo(job, lt.Spec.Thresholds))
			if tt.limits != "" {
				job.Annotations[locustv2.AnnotationThresholds] = tt.limits
			}
			// The spec does not count any more once the Job exists
			lt.Spec.Thresholds = nil

			obs := observation{now: testNow, worker: present("w", jobWith(1)), pods: unhealthyPods(locustv2.ReasonPodCrashLoop)}
			if tt.job != "" {
				job.Status = jobWith(0, tt.job).Status
			}
			obs.master = present(job.Name, job)
			if tt.workerJob != "" {
				obs.worker = present("w", jobWith(0, tt.workerJob))
			}
			if tt.lostPod {
				obs.masterExit = newUnknownExit(&corev1.Pod{Status: corev1.PodStatus{Reason: "NodeLost"}})
			} else if !tt.noPod {
				state := exited(tt.code, tt.reason, tt.message)
				state.Terminated.FinishedAt = testNow
				pod := podOf(job, state)
				pod.Spec.Containers[0].TerminationMessagePolicy = tt.policy
				pod.Status.Reason, pod.Status.Conditions = tt.pod.Reason, tt.pod.Conditions
				exit := newContainerExit(pod, job.Name, state.Terminated)
				obs.masterExit = &exit
				assert.NotContains(t, exit.describe("Container"), "version")
			}

			status := nextStatus(lt, obs)

			completed := findCondition(status.Conditions, locustv2.ConditionTypeTestCompleted)
			require.NotNil(t, completed)
			assert.Equal(t, metav1.ConditionTrue, completed.Status)
			assert.Equal(t, tt.wantReason, completed.Reason)
			assert.Equal(t, tt.want, completed.Message)
			if tt.wantReason == locustv2.ReasonTestSucceeded {
				assert.Equal(t, locustv2.PhaseSucceeded, status.Phase)
			} else {
				assert.Equal(t, locustv2.PhaseFailed, status.Phase)
				ready := findCondition(status.Conditions, locustv2.ConditionTypeReady)
				require.NotNil(t, ready)
				assert.Equal(t, metav1.ConditionFalse, ready.Status)
				wantReady := tt.wantReady
				if wantReady == "" {
					wantReady = tt.wantReason
				}
				assert.Equal(t, wantReady, ready.Reason)
				assert.Equal(t, tt.want, ready.Message)
			}
			if tt.noResults {
				assert.Nil(t, status.Results)
				return
			}
			require.NotNil(t, status.Results)
			assert.EqualValues(t, 58, status.Results.Failures)
			assert.Equal(t, "160.7", status.Results.RequestsPerSecond)
			if strings.Contains(tt.message, `"p50":null`) {
				assert.Nil(t, status.Results.P50Milliseconds)
			} else {
				assert.Equal(t, ptr.To[int64](85), status.Results.P50Milliseconds)
			}
		})
	}
}

// During an upgrade, an operator that does not know thresholds can create the Job.
func TestNextStatus_JobWithoutTheThresholds(t *testing.T) {
	const notEvaluated = "The thresholds could not be evaluated: the Job was created without them, probably by an older version of the operator"
	tests := []struct {
		name       string
		generation int64
		job        batchv1.JobConditionType
		wantReason string
		want       string
	}{
		{"complete", 1, batchv1.JobComplete, "ThresholdsNotEvaluated", notEvaluated},
		{"failed", 1, batchv1.JobFailed, "TestFailed", "Locust exited with code 1"},
		{"thresholds added later", 2, batchv1.JobComplete, "TestSucceeded", "Test completed successfully"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := withThresholds()
			lt.Generation = tt.generation
			exit := &containerExit{}
			if tt.job == batchv1.JobFailed {
				exit.code = 1
			}
			status := nextStatus(lt, observation{now: testNow, master: present("m", jobWith(0, tt.job)),
				worker: present("w", jobWith(1)), masterExit: exit})

			completed := findCondition(status.Conditions, locustv2.ConditionTypeTestCompleted)
			assert.Equal(t, tt.wantReason, completed.Reason)
			assert.Equal(t, tt.want, completed.Message)
			assert.Equal(t, tt.wantReason == locustv2.ReasonTestSucceeded, status.Phase == locustv2.PhaseSucceeded)
			if tt.wantReason == locustv2.ReasonThresholdsNotEvaluated {
				assert.Equal(t, tt.wantReason, findCondition(status.Conditions, locustv2.ConditionTypeReady).Reason)
			}
		})
	}
}

// What looks like a result is only a message if the test has no thresholds.
func TestNewContainerExit_WithoutThresholds(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	job := resources.BuildMasterJob(lt, newTestOperatorConfig(), logr.Discard())
	state := exited(0, "Completed", resultOf("0"))
	exit := newContainerExit(podOf(job, state), job.Name, state.Terminated)
	assert.Equal(t, containerExit{reason: "Completed", message: resultOf("0")}, exit)
}

func asJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}

func createdJobs(t *testing.T, lt *locustv2.LocustTest) (*LocustTestReconciler, *locustv2.LocustTest, map[string]batchv1.Job) {
	t.Helper()
	lt.Status = locustv2.LocustTestStatus{}
	r, _ := newTestReconciler(lt)
	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	list := &batchv1.JobList{}
	require.NoError(t, r.List(context.Background(), list))
	jobs := map[string]batchv1.Job{}
	for _, job := range list.Items {
		jobs[job.Name] = job
	}
	return r, current, jobs
}

func TestReconcile_ThresholdsOnlyChangeTheMaster(t *testing.T) {
	plain, lt := testInPhase(""), withThresholds()
	master := resources.BuildMasterJob(plain, newTestOperatorConfig(), logr.Discard())
	worker := resources.BuildWorkerJob(plain, newTestOperatorConfig(), logr.Discard())

	_, current, jobs := createdJobs(t, plain)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	require.Len(t, jobs, 2)
	assert.JSONEq(t, asJSON(t, master.Spec), asJSON(t, jobs["my-test-master"].Spec), "without thresholds nothing must change")
	assert.NotContains(t, jobs["my-test-master"].Annotations, "locust.io/thresholds")
	assert.JSONEq(t, asJSON(t, worker.Spec), asJSON(t, jobs["my-test-worker"].Spec))

	_, current, jobs = createdJobs(t, lt)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	require.Len(t, jobs, 2)
	withLimits := jobs["my-test-master"]
	assert.Equal(t, thresholds.Limits{"p95": 500, "failureRatio": 0.01}, thresholds.LimitsOf(&withLimits))
	assert.JSONEq(t, asJSON(t, worker.Spec), asJSON(t, jobs["my-test-worker"].Spec))
	assert.Empty(t, jobs["my-test-worker"].Annotations)
}

// The webhook that rejects such a test is optional.
func TestReconcile_ThresholdsInvalid(t *testing.T) {
	lt := withThresholds()
	lt.Spec.Master.Command = "--headless"

	r, current, jobs := createdJobs(t, lt)

	assert.Empty(t, jobs)
	services := &corev1.ServiceList{}
	require.NoError(t, r.List(context.Background(), services))
	assert.Empty(t, services.Items)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	ready := findCondition(current.Status.Conditions, locustv2.ConditionTypeReady)
	assert.Equal(t, locustv2.ReasonThresholdsInvalid, ready.Reason)
	assert.Equal(t, "The test was not started: thresholds need the test script on the command line: "+
		`add "-f <path of the test script>" to master.command. `+msgRunAgain, ready.Message)
	completed := findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted)
	assert.Equal(t, locustv2.ReasonThresholdsInvalid, completed.Reason)
	assert.Equal(t, ready.Message, completed.Message)
	assert.Contains(t, collectEvents(r.Recorder.(*record.FakeRecorder)), "Warning ThresholdsInvalid "+ready.Message)
}

// The message quotes the spec, and Kubernetes rejects a status with a longer one.
func TestReconcile_ThresholdsInvalid_LongMessage(t *testing.T) {
	lt := withThresholds()
	lt.Spec.VolumeMounts = []locustv2.TargetedVolumeMount{{VolumeMount: corev1.VolumeMount{
		Name: "data", MountPath: locustv2.ThresholdsMountPath + "/" + strings.Repeat("x", 40000)}}}

	_, current, _ := createdJobs(t, lt)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	message := readyOf(t, current).Message
	assert.Less(t, len(message), 2*maxQuotedLength)
	assert.Contains(t, message, "volumeMount path")
	assert.Contains(t, message, "... "+msgRunAgain)
}

// podlessCache does not have the pods yet.
type podlessCache struct{ client.Client }

func (c *podlessCache) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if _, pods := list.(*corev1.PodList); pods {
		return nil
	}
	return c.Client.List(ctx, list, opts...)
}

// An entrypoint of the image can hide the exit code of Locust. Then only the pod
// says that a limit was exceeded.
func TestReconcile_ResultsCannotBeReadAtFirst(t *testing.T) {
	setup := func(t *testing.T, lt *locustv2.LocustTest) (*LocustTestReconciler, *countingReader) {
		owned := ownedResources(t, lt)
		master := owned[1].(*batchv1.Job)
		if lt.Spec.Thresholds != nil {
			require.NoError(t, thresholds.AddTo(master, lt.Spec.Thresholds))
		}
		master.Status = jobWith(0, batchv1.JobComplete).Status
		pod := podOf(master, exited(0, "Completed", resultOf("1", `"p95":312`, `"p95":910`)))
		r, _ := newTestReconciler(append(owned, lt, pod)...)
		api := &countingReader{Client: r.Client, err: errors.New("etcdserver: request timed out")}
		r.Client, r.APIReader = &podlessCache{r.Client}, api
		return r, api
	}

	t.Run("with thresholds", func(t *testing.T) {
		lt := withThresholds()
		r, api := setup(t, lt)

		current, _, err := reconcileOnce(t, r, lt)
		require.ErrorIs(t, err, api.err)
		assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)

		api.err = nil
		current, _, err = reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonThresholdsFailed, readyOf(t, current).Reason)
	})
	t.Run("without thresholds", func(t *testing.T) {
		lt := testInPhase(locustv2.PhaseRunning)
		r, _ := setup(t, lt)

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseSucceeded, current.Status.Phase)
	})
	t.Run("pod gone", func(t *testing.T) {
		lt := withThresholds()
		r, api := setup(t, lt)
		api.err = nil
		require.NoError(t, r.DeleteAllOf(context.Background(), &corev1.Pod{}, client.InNamespace(lt.Namespace)))

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonThresholdsNotEvaluated, readyOf(t, current).Reason)
	})
	t.Run("the worker failed, the master runs", func(t *testing.T) {
		lt := withThresholds()
		r, _ := setup(t, lt)
		jobs := &batchv1.JobList{}
		require.NoError(t, r.List(context.Background(), jobs))
		for i := range jobs.Items {
			jobs.Items[i].Status = batchv1.JobStatus{Active: 1}
			if strings.HasSuffix(jobs.Items[i].Name, "-worker") {
				failedJob(&jobs.Items[i])
			}
			require.NoError(t, r.Status().Update(context.Background(), &jobs.Items[i]))
		}

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err, "nothing to wait for")
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	})
}

// Without the webhook, somebody can make the spec of a running test invalid.
func TestReconcile_ThresholdsOfARunningTestAreNotValidated(t *testing.T) {
	r, current, jobs := createdJobs(t, withThresholds())
	require.Len(t, jobs, 2)
	current.Spec.Master.Command = "--headless"
	current.Generation++
	require.NoError(t, r.Update(context.Background(), current))

	current, _, err := reconcileOnce(t, r, current)
	require.NoError(t, err)
	assert.Equal(t, "--headless", current.Spec.Master.Command)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
}
