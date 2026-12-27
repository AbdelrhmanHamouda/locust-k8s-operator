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
	"regexp"
	"slices"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

// podStartupGracePeriod is the time to wait before reporting pod failures.
// This prevents false positives during normal startup (scheduling, image pull, volume mount).
const podStartupGracePeriod = 2 * time.Minute

// Container waiting reasons surfaced by the kubelet on the Pod status.
// These are string contracts from the K8s API, not constants exposed by client-go.
const (
	reasonCreateContainerConfigError = "CreateContainerConfigError"
	reasonCrashLoopBackOff           = "CrashLoopBackOff"
	msgAllPodsHealthy                = "All pods are healthy"
	msgLocustFailed                  = "No problem with the pods. See TestCompleted for how Locust ended"
)

// maxNamedPods limits how many pods a condition message names. A test can have
// hundreds of workers, and Kubernetes rejects messages over 32768 bytes.
const maxNamedPods = 5

// secretRegex matches the kubelet's messages about a missing Secret or key.
var secretRegex = regexp.MustCompile(`(?:^secrets? "|in Secret )`)

// configMapRegex finds the name in messages such as `configmap "name" not found`.
var configMapRegex = regexp.MustCompile(`[Cc]onfig[Mm]ap\s+"([^"]+)"`)

// PodHealthStatus represents the aggregated health status of all pods for a LocustTest.
type PodHealthStatus struct {
	Healthy       bool
	Reason        string
	Message       string
	FailedPods    []PodFailureInfo
	InGracePeriod bool
	// LocustFailed is set if Locust ended with an error on the master. That is the
	// result of the test, not a problem of the pod.
	LocustFailed bool
}

// PodFailureInfo contains details about a failed pod.
type PodFailureInfo struct {
	Name         string
	Job          string // name of the Job that the pod belongs to
	FailureType  string
	ErrorMessage string
}

// checkPodHealth analyzes the pods of the test and returns their health status, and
// how long the startup grace period still lasts. If the worker Job failed or the master
// Job finished, there is no grace period: no pod is starting up any more, and the pods
// can say why.
func checkPodHealth(ctx context.Context, lt *locustv2.LocustTest, obs observation, pods testPods) (PodHealthStatus, time.Duration) {
	if pods.err != nil {
		// Return healthy status to avoid blocking on transient errors
		return PodHealthStatus{
			Healthy: true,
			Reason:  locustv2.ReasonPodsHealthy,
			Message: "Pod health check pending",
		}, 0
	}

	// No pods yet - this is normal during initial creation
	if len(pods.master)+len(pods.worker) == 0 {
		return PodHealthStatus{
			Healthy: true,
			Reason:  locustv2.ReasonPodsStarting,
			Message: "Waiting for pods to be created",
		}, 0
	}

	// Check if we're still in the grace period
	gracePeriodRemaining := podStartupGracePeriod - obs.now.Sub(findGracePeriodStart(pods.master, pods.worker))

	if gracePeriodRemaining > 0 && obs.worker.finished() != batchv1.JobFailed &&
		obs.master.finished() == "" && !allStarted(lt, obs, pods) {
		logf.FromContext(ctx).V(1).Info("Pods in startup grace period", "remaining", gracePeriodRemaining)
		return PodHealthStatus{
			Healthy:       true,
			Reason:        locustv2.ReasonPodsStarting,
			Message:       "Pods are starting up",
			InGracePeriod: true,
		}, gracePeriodRemaining
	}

	// Analyze each pod for failures
	var failedPods []PodFailureInfo
	for _, pod := range slices.Concat(pods.master, pods.worker) {
		if failure := analyzePodFailure(&pod, lt); failure != nil {
			failure.Job = metav1.GetControllerOfNoCopy(&pod).Name
			failedPods = append(failedPods, *failure)
		}
	}

	// If no failures, all pods are healthy
	if len(failedPods) == 0 {
		return PodHealthStatus{
			Healthy:      true,
			Reason:       locustv2.ReasonPodsHealthy,
			Message:      msgAllPodsHealthy,
			LocustFailed: locustFailed(lt, pods),
		}, 0
	}

	// Categorize and prioritize failures
	failureType, message := buildFailureMessage(failedPods)

	return PodHealthStatus{
		Healthy:      false,
		Reason:       failureType,
		Message:      message,
		FailedPods:   failedPods,
		LocustFailed: locustFailed(lt, pods),
	}, 0
}

// locustFailed reports whether Locust ended with an error on the master.
func locustFailed(lt *locustv2.LocustTest, pods testPods) bool {
	return slices.ContainsFunc(pods.master, func(pod corev1.Pod) bool {
		return isFailedResult(&pod, locustStatus(&pod), lt)
	})
}

// isFailedResult reports whether this is the container that runs Locust on the master,
// and Locust ended with an error by itself.
func isFailedResult(pod *corev1.Pod, status corev1.ContainerStatus, lt *locustv2.LocustTest) bool {
	if status.State.Terminated == nil || !isLocust(pod, status.Name) || status.Name != resources.NodeName(lt.Name, resources.Master) {
		return false
	}
	exit := newContainerExit(pod, status.Name, status.State.Terminated)
	return exit.ownError()
}

// allStarted reports whether the test has all its pods, and Locust became ready in
// each of them or has ended without an error.
func allStarted(lt *locustv2.LocustTest, obs observation, pods testPods) bool {
	if len(pods.master) == 0 || locustFailed(lt, pods) || obs.worker.job == nil || len(pods.worker) < int(ptr.Deref(obs.worker.job.Spec.Parallelism, 1)) {
		return false
	}
	return !slices.ContainsFunc(slices.Concat(pods.master, pods.worker), func(pod corev1.Pod) bool {
		locust := locustStatus(&pod)
		return !locust.Ready && locust.State.Terminated == nil || analyzePodFailure(&pod, lt) != nil
	})
}

// analyzePodFailure examines a single pod and returns failure info if the pod is unhealthy.
// Returns nil if the pod is healthy.
func analyzePodFailure(pod *corev1.Pod, lt *locustv2.LocustTest) *PodFailureInfo {
	// Check pod conditions for scheduling failures
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse {
			return &PodFailureInfo{
				Name:         pod.Name,
				FailureType:  locustv2.ReasonPodSchedulingError,
				ErrorMessage: sanitise(condition.Message),
			}
		}
	}

	nativeSidecars := make(map[string]bool)
	for _, c := range pod.Spec.InitContainers {
		if resources.IsNativeSidecar(c) {
			nativeSidecars[c.Name] = true
		}
	}

	// Check init containers
	for _, initStatus := range pod.Status.InitContainerStatuses {
		if failure := analyzeContainerStatus(pod, initStatus, true, nativeSidecars[initStatus.Name], lt); failure != nil {
			return failure
		}
	}

	// Check main containers
	for _, containerStatus := range pod.Status.ContainerStatuses {
		if isFailedResult(pod, containerStatus, lt) {
			continue
		}
		if failure := analyzeContainerStatus(pod, containerStatus, false, false, lt); failure != nil {
			return failure
		}
	}

	// Pod is healthy
	return nil
}

// analyzeContainerStatus checks a container status for failures.
// isNativeSidecar=true means the container's RestartPolicy is Always (KEP-753 native sidecar).
// Native sidecars have their Terminated state ignored because kubelet SIGTERMs them at
// pod end-of-life; genuine failures still surface via the Waiting checks (CrashLoopBackOff,
// ImagePullBackOff, CreateContainerConfigError), which run for all containers.
func analyzeContainerStatus(pod *corev1.Pod, status corev1.ContainerStatus, isInitContainer bool, isNativeSidecar bool, lt *locustv2.LocustTest) *PodFailureInfo {
	failure := func(failureType, message string) *PodFailureInfo {
		return &PodFailureInfo{Name: pod.Name, FailureType: failureType, ErrorMessage: message}
	}

	if waiting := status.State.Waiting; waiting != nil {
		message := sanitise(waiting.Message)
		switch {
		case waiting.Reason == reasonCreateContainerConfigError:
			return failure(locustv2.ReasonPodConfigError, extractConfigMapError(message, lt))
		case strings.Contains(waiting.Reason, "ImagePull"):
			return failure(locustv2.ReasonPodImagePullError, message)
		case waiting.Reason == reasonCrashLoopBackOff:
			if last := status.LastTerminationState.Terminated; last != nil {
				message += ". " + newContainerExit(pod, status.Name, last).describe("Container "+status.Name)
			}
			return failure(locustv2.ReasonPodCrashLoop, message)
		}
	}

	if terminated := status.State.Terminated; terminated != nil && terminated.ExitCode != 0 && !isNativeSidecar {
		failureType := locustv2.ReasonPodCrashLoop
		if isInitContainer {
			failureType = locustv2.ReasonPodInitError
		}
		return failure(failureType, newContainerExit(pod, status.Name, terminated).describe("Container "+status.Name))
	}
	return nil
}

// extractConfigMapError enhances ConfigMap error messages with the expected ConfigMap name from spec.
func extractConfigMapError(errorMsg string, lt *locustv2.LocustTest) string {
	// The ConfigMap from the spec has nothing to do with a Secret problem
	if lt.Spec.TestFiles == nil || mentionsSecret(errorMsg) {
		return errorMsg
	}

	expected := cmp.Or(lt.Spec.TestFiles.ConfigMapRef, lt.Spec.TestFiles.LibConfigMapRef)
	named := configMapRegex.FindStringSubmatch(errorMsg)
	if expected == "" || (named != nil && named[1] != expected) {
		// Nothing to add, or the message is about another ConfigMap
		return errorMsg
	}
	return fmt.Sprintf("ConfigMap not found (expected: %s). %s", expected, errorMsg)
}

// buildFailureMessage creates a user-friendly message from pod failures.
// Returns failure type (reason) and formatted message.
func buildFailureMessage(failures []PodFailureInfo) (string, string) {
	if len(failures) == 0 {
		return locustv2.ReasonPodsHealthy, msgAllPodsHealthy
	}

	// Group failures by type
	failuresByType := make(map[string][]PodFailureInfo)
	for _, f := range failures {
		failuresByType[f.FailureType] = append(failuresByType[f.FailureType], f)
	}

	// Prioritize failure types (most critical first)
	priorityOrder := []string{
		locustv2.ReasonPodConfigError,
		locustv2.ReasonPodImagePullError,
		locustv2.ReasonPodSchedulingError,
		locustv2.ReasonPodCrashLoop,
		locustv2.ReasonPodInitError,
	}

	var primaryType string
	var primaryFailures []PodFailureInfo

	for _, failureType := range priorityOrder {
		if pods, exists := failuresByType[failureType]; exists {
			primaryType = failureType
			primaryFailures = pods
			break
		}
	}

	// Build message for primary failure type. The cache returns the pods in any
	// order, so sort them to always name the same ones.
	slices.SortFunc(primaryFailures, func(a, b PodFailureInfo) int { return strings.Compare(a.Name, b.Name) })
	var podNames []string
	for _, f := range primaryFailures[:min(len(primaryFailures), maxNamedPods)] {
		podNames = append(podNames, f.Name)
	}
	names := strings.Join(podNames, ", ")
	if more := len(primaryFailures) - len(podNames); more > 0 {
		names += fmt.Sprintf(" and %d more", more)
	}

	// Get first error message as example
	exampleError := primaryFailures[0].ErrorMessage

	message := fmt.Sprintf("%s: %d pod(s) affected [%s]: %s",
		primaryType,
		len(primaryFailures),
		names,
		exampleError,
	)

	// Say what to do about config errors. The kubelet would start the pods once
	// the object exists, but by then the test has failed for good.
	if primaryType == locustv2.ReasonPodConfigError {
		object := "ConfigMap"
		if mentionsSecret(exampleError) {
			object = "Secret"
		}
		message += fmt.Sprintf(". Delete the LocustTest, create or correct the %s, then create the LocustTest again.", object)
	}

	return primaryType, message
}

// mentionsSecret reports whether a kubelet message is about a Secret, such as
// `secret "x" not found` or "couldn't find key a in Secret default/x".
func mentionsSecret(message string) bool {
	return secretRegex.MatchString(message)
}

// findGracePeriodStart returns when the grace period of a test began. The pods of
// each Job get the whole period: workers that wait for the master are created long
// after its pod.
func findGracePeriodStart(jobs ...[]corev1.Pod) time.Time {
	var start time.Time
	for _, pods := range jobs {
		var oldest time.Time
		for i := range pods {
			if created := pods[i].CreationTimestamp.Time; i == 0 || created.Before(oldest) {
				oldest = created
			}
		}
		if oldest.After(start) {
			start = oldest
		}
	}
	return start
}
