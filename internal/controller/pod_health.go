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
	"regexp"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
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
)

// maxNamedPods limits how many pods a condition message names. A test can have
// hundreds of workers, and Kubernetes rejects messages over 32768 bytes.
const maxNamedPods = 5

// secretRegex matches the kubelet's messages about a missing Secret or key.
var secretRegex = regexp.MustCompile(`(?:^secrets? "|in Secret )`)

// PodHealthStatus represents the aggregated health status of all pods for a LocustTest.
type PodHealthStatus struct {
	Healthy       bool
	Reason        string
	Message       string
	FailedPods    []PodFailureInfo
	InGracePeriod bool
}

// PodFailureInfo contains details about a failed pod.
type PodFailureInfo struct {
	Name         string
	Job          string // name of the Job that the pod belongs to
	FailureType  string
	ErrorMessage string
}

// checkPodHealth analyzes all pods owned by the LocustTest and returns their health status.
// jobs are the UIDs of the test's Jobs. Pods of other Jobs carry the same label when
// they are left over from an earlier test with the same name, and are ignored.
// workerFailed says that the worker Job failed, which ends the grace period: its
// pods can say why.
// Returns PodHealthStatus and optional requeue duration (for grace period handling).
func (r *LocustTestReconciler) checkPodHealth(ctx context.Context, lt *locustv2.LocustTest, jobs []types.UID, workerFailed bool) (PodHealthStatus, time.Duration) {
	log := logf.FromContext(ctx)

	// List all pods owned by this LocustTest
	podList := &corev1.PodList{}
	listOpts := []client.ListOption{
		client.InNamespace(lt.Namespace),
		client.MatchingLabels{
			resources.LabelTestName: lt.Name,
		},
	}

	if err := r.List(ctx, podList, listOpts...); err != nil {
		log.Error(err, "Failed to list pods for health check")
		// Return healthy status to avoid blocking on transient errors
		return PodHealthStatus{
			Healthy: true,
			Reason:  locustv2.ReasonPodsHealthy,
			Message: "Pod health check pending",
		}, 0
	}

	podList.Items = slices.DeleteFunc(podList.Items, func(pod corev1.Pod) bool {
		owner := metav1.GetControllerOf(&pod)
		return owner != nil && owner.Kind == kindJob && !slices.Contains(jobs, owner.UID)
	})

	// No pods yet - this is normal during initial creation
	if len(podList.Items) == 0 {
		return PodHealthStatus{
			Healthy: true,
			Reason:  locustv2.ReasonPodsStarting,
			Message: "Waiting for pods to be created",
		}, 0
	}

	// Check if we're still in the grace period
	gracePeriodRemaining := podStartupGracePeriod - time.Since(findGracePeriodStart(podList.Items))

	if gracePeriodRemaining > 0 && !workerFailed {
		log.V(1).Info("Pods in startup grace period", "remaining", gracePeriodRemaining)
		return PodHealthStatus{
			Healthy:       true,
			Reason:        locustv2.ReasonPodsStarting,
			Message:       "Pods are starting up",
			InGracePeriod: true,
		}, gracePeriodRemaining
	}

	// Analyze each pod for failures
	var failedPods []PodFailureInfo
	for _, pod := range podList.Items {
		if failure := analyzePodFailure(&pod, lt); failure != nil {
			if owner := metav1.GetControllerOf(&pod); owner != nil {
				failure.Job = owner.Name
			}
			failedPods = append(failedPods, *failure)
		}
	}

	// If no failures, all pods are healthy
	if len(failedPods) == 0 {
		return PodHealthStatus{
			Healthy: true,
			Reason:  locustv2.ReasonPodsHealthy,
			Message: msgAllPodsHealthy,
		}, 0
	}

	// Categorize and prioritize failures
	failureType, message := buildFailureMessage(failedPods)

	return PodHealthStatus{
		Healthy:    false,
		Reason:     failureType,
		Message:    message,
		FailedPods: failedPods,
	}, 0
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

	// Identify native sidecars (initContainers with restartPolicy: Always, KEP-753).
	// Kubelet SIGTERMs these when the main containers exit; that termination is expected
	// and must not race the JobComplete signal to incorrectly mark the test Failed.
	// Deliberately structural (not scoped to the operator's exporter): injected sidecars
	// such as a service mesh proxy get the same end-of-life SIGTERM, and genuine mid-run
	// failures still surface as CrashLoopBackOff, which is never exempted.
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
	// Check waiting state
	if status.State.Waiting != nil {
		waiting := status.State.Waiting
		reason := waiting.Reason
		message := sanitise(waiting.Message)

		switch {
		case reason == reasonCreateContainerConfigError:
			// Extract ConfigMap name if this is a config error
			enhancedMsg := extractConfigMapError(message, lt)
			return &PodFailureInfo{
				Name:         pod.Name,
				FailureType:  locustv2.ReasonPodConfigError,
				ErrorMessage: enhancedMsg,
			}

		case reason == "ImagePullBackOff" || reason == "ErrImagePull" || strings.Contains(reason, "ImagePull"):
			return &PodFailureInfo{
				Name:         pod.Name,
				FailureType:  locustv2.ReasonPodImagePullError,
				ErrorMessage: message,
			}

		case reason == reasonCrashLoopBackOff:
			if last := status.LastTerminationState.Terminated; last != nil {
				message += ". " + newContainerExit(pod, status.Name, last).describe("Container "+status.Name)
			}
			return &PodFailureInfo{
				Name:         pod.Name,
				FailureType:  locustv2.ReasonPodCrashLoop,
				ErrorMessage: message,
			}
		}
	}

	// Check terminated state (for init containers or recently failed containers).
	// Skip for native sidecars: kubelet SIGTERMs them when main containers exit, so
	// their non-zero terminated exit is expected and would otherwise race the
	// JobComplete signal and flag a successful test as Failed.
	if !isNativeSidecar && status.State.Terminated != nil {
		terminated := status.State.Terminated
		if terminated.ExitCode != 0 {
			failureType := locustv2.ReasonPodInitError
			if !isInitContainer {
				failureType = locustv2.ReasonPodCrashLoop
			}
			return &PodFailureInfo{
				Name:         pod.Name,
				FailureType:  failureType,
				ErrorMessage: newContainerExit(pod, status.Name, terminated).describe("Container " + status.Name),
			}
		}
	}

	return nil
}

// extractConfigMapError enhances ConfigMap error messages with the expected ConfigMap name from spec.
func extractConfigMapError(errorMsg string, lt *locustv2.LocustTest) string {
	// The ConfigMap from the spec has nothing to do with a Secret problem
	if mentionsSecret(errorMsg) {
		return errorMsg
	}

	// Try to extract ConfigMap name from error message
	// Common patterns:
	// - "configmap \"name\" not found"
	// - "couldn't find key ... in ConfigMap ..."
	configMapRegex := regexp.MustCompile(`[Cc]onfig[Mm]ap\s+"([^"]+)"`)
	matches := configMapRegex.FindStringSubmatch(errorMsg)

	var expectedConfigMap string
	if lt.Spec.TestFiles != nil {
		if lt.Spec.TestFiles.ConfigMapRef != "" {
			expectedConfigMap = lt.Spec.TestFiles.ConfigMapRef
		} else if lt.Spec.TestFiles.LibConfigMapRef != "" {
			expectedConfigMap = lt.Spec.TestFiles.LibConfigMapRef
		}
	}

	if len(matches) > 1 {
		// ConfigMap name found in error
		foundName := matches[1]
		if expectedConfigMap != "" && foundName == expectedConfigMap {
			return fmt.Sprintf("ConfigMap not found (expected: %s). %s", expectedConfigMap, errorMsg)
		}
		return errorMsg
	}

	// Generic config error - add expected ConfigMap if known
	if expectedConfigMap != "" {
		return fmt.Sprintf("ConfigMap not found (expected: %s). %s", expectedConfigMap, errorMsg)
	}

	return errorMsg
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
func findGracePeriodStart(pods []corev1.Pod) time.Time {
	oldest := map[types.UID]time.Time{}
	for i := range pods {
		var job types.UID
		if owner := metav1.GetControllerOfNoCopy(&pods[i]); owner != nil {
			job = owner.UID
		}
		created := pods[i].CreationTimestamp.Time
		if first, seen := oldest[job]; !seen || created.Before(first) {
			oldest[job] = created
		}
	}
	var start time.Time
	for _, created := range oldest {
		if created.After(start) {
			start = created
		}
	}
	return start
}
