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

package v2

// Condition types for LocustTest.
const (
	// ConditionTypeReady indicates all resources are created and ready.
	ConditionTypeReady = "Ready"

	// ConditionTypeWorkersConnected indicates that all worker pods became ready.
	// The operator cannot see whether they have connected to the master.
	ConditionTypeWorkersConnected = "WorkersConnected"

	// ConditionTypeTestCompleted indicates the test has finished.
	ConditionTypeTestCompleted = "TestCompleted"

	// ConditionTypeSpecDrifted indicates the CR spec was modified after creation but changes are ignored.
	ConditionTypeSpecDrifted = "SpecDrifted"

	// ConditionTypePodsHealthy indicates whether pods are healthy and running.
	ConditionTypePodsHealthy = "PodsHealthy"

	// ConditionTypeJobsCreated records which Jobs the operator has created. It
	// appears once the master Job exists. The operator uses it to tell a deleted
	// Job from one that was never created.
	ConditionTypeJobsCreated = "JobsCreated"
)

// Condition reasons for Ready condition.
const (
	ReasonResourcesCreating = "ResourcesCreating"
	ReasonResourcesCreated  = "ResourcesCreated"
	ReasonResourcesFailed   = "ResourcesFailed"

	// ReasonWaitingForDeletion means that an object of an earlier LocustTest with
	// the same name still has to be deleted.
	ReasonWaitingForDeletion = "WaitingForDeletion"
	// ReasonResourceForbidden means that the API server refused a resource for a
	// reason that may pass, such as a quota or an admission policy. The operator
	// keeps trying.
	ReasonResourceForbidden = "ResourceForbidden"
	// ReasonResourceCreateFailed means that creating a resource, or starting
	// workers that waited for the master, failed for any other reason, such as an
	// admission webhook that does not answer. The operator keeps trying.
	ReasonResourceCreateFailed = "ResourceCreateFailed"
	// ReasonResourceInvalid means that a field of a resource has a value the API
	// server does not accept, or that the LocustTest itself has one that the operator
	// cannot decode, or is too large. The test has failed, unless both Jobs already
	// exist and only the master Service is affected.
	ReasonResourceInvalid = "ResourceInvalid"
	// ReasonNameConflict means that an object the test needs already exists and
	// belongs to something else. The test has failed, unless both Jobs already
	// exist and only the master Service is affected.
	ReasonNameConflict = "NameConflict"
	// ReasonSpecChanged means that the spec was edited after the master Job was
	// created, but before the worker Job was. The test has failed.
	ReasonSpecChanged = "SpecChanged"
	// ReasonJobDeleted means that a Job was deleted before it finished. The test
	// has failed.
	ReasonJobDeleted = "JobDeleted"
	// ReasonResultUnknown means that a Job no longer exists and the operator does
	// not know whether it finished. The test has failed.
	ReasonResultUnknown = "ResultUnknown"
	// ReasonWorkerStartupInvalid means that worker.startup is not valid, or does not
	// fit the rest of the spec. The test has failed without running.
	ReasonWorkerStartupInvalid = "WorkerStartupInvalid"
	// ReasonWorkerStartupTimeout means that all resources are created, and that the
	// workers were started although the master was not ready in time.
	ReasonWorkerStartupTimeout = "WorkerStartupTimeout"
)

// Condition reasons for both the Ready and the WorkersConnected condition.
const (
	// ReasonWaitingForMaster means that the workers start once the master is ready.
	ReasonWaitingForMaster = "WaitingForMaster"
)

// Condition reasons for WorkersConnected condition.
const (
	ReasonWaitingForWorkers   = "WaitingForWorkers"
	ReasonAllWorkersConnected = "AllWorkersConnected"
	ReasonWorkersMissing      = "WorkersMissing"
)

// Condition reasons for TestCompleted condition.
const (
	ReasonTestInProgress = "TestInProgress"
	ReasonTestSucceeded  = "TestSucceeded"
	ReasonTestFailed     = "TestFailed"
)

// Condition reasons for both the TestCompleted and the Ready condition.
const (
	// ReasonMasterDisrupted means that Kubernetes or somebody else stopped the
	// master before Locust ended by itself, for instance with an eviction. The test
	// has failed. PodsHealthy has this reason too, already while the pod stops.
	ReasonMasterDisrupted = "MasterDisrupted"
	// ReasonThresholdsInvalid means that the operator cannot check the thresholds
	// of this test, for instance because the master has no -f argument. The test
	// has failed without running.
	ReasonThresholdsInvalid = "ThresholdsInvalid"
	// ReasonThresholdsFailed means that a result is above its limit.
	ReasonThresholdsFailed = "ThresholdsFailed"
	// ReasonThresholdsNotEvaluated means that Locust ended without a usable
	// result, so nobody knows whether the thresholds were met.
	ReasonThresholdsNotEvaluated = "ThresholdsNotEvaluated"
)

// Condition reasons for SpecDrifted condition.
const (
	ReasonSpecChangeIgnored = "SpecChangeIgnored"
)

// Condition reasons for PodsHealthy condition.
const (
	ReasonPodsStarting       = "PodsStarting"
	ReasonPodsHealthy        = "PodsHealthy"
	ReasonPodImagePullError  = "ImagePullError"
	ReasonPodConfigError     = "ConfigurationError"
	ReasonPodSchedulingError = "SchedulingError"
	ReasonPodCrashLoop       = "CrashLoopBackOff"
	ReasonPodInitError       = "InitializationError"
)

// Condition reasons for JobsCreated condition.
const (
	ReasonJobsCreated         = "JobsCreated"
	ReasonWorkerJobNotCreated = "WorkerJobNotCreated"
)

// Phase represents the current lifecycle phase of a LocustTest.
type Phase string

// Phase constants for LocustTest status.
const (
	PhasePending   Phase = "Pending"
	PhaseRunning   Phase = "Running"
	PhaseSucceeded Phase = "Succeeded"
	PhaseFailed    Phase = "Failed"
)
