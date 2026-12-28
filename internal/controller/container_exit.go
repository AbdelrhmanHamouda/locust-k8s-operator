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
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

// maxQuotedLength limits how much text from elsewhere goes into a condition, in
// characters. A container can leave 4096 bytes, and the API server can quote
// large parts of a rejected object.
const maxQuotedLength = 1024

// Reasons in the terminated state of a container. They are string contracts of
// the kubelet and the container runtimes.
const (
	reasonOOMKilled = "OOMKilled"
	// The kubelet lost track of the container. The exit code is made up.
	reasonContainerStatusUnknown = "ContainerStatusUnknown"
	// The container never ran. The message says why.
	reasonStartError         = "StartError"
	reasonContainerCannotRun = "ContainerCannotRun"
)

// errPodEventPending means that the deletion event of the master pod, which has its
// last state, is still to come.
var errPodEventPending = errors.New("the deletion event of the master pod has not arrived yet")

const msgPodDeleted = "The pod was deleted before Locust ended"

// Exit codes of a process that was ended by a signal: 128 plus its number.
const (
	exitCodeSIGKILL = 137
	exitCodeSIGTERM = 143
)

// containerExit is how a container ended, as far as the status may show it.
type containerExit struct {
	unknown    bool // there is no exit code, only podFailure or stopped
	code       int32
	reason     string
	message    string // the termination message, sanitised
	podFailure string // why Kubernetes ended the whole pod, such as an eviction
	stopped    string // if podFailure is empty: a sentence that says why the pod was stopped

	// Only for the Locust container of a test with thresholds
	report      *thresholds.Report // what the operator's script found out
	reportError error              // why there is no report
}

func newContainerExit(pod *corev1.Pod, name string, state *corev1.ContainerStateTerminated) containerExit {
	exit := containerExit{code: state.ExitCode, reason: sanitise(state.Reason), podFailure: podFailure(pod, state.FinishedAt)}
	if !showsLogs(pod, name) {
		exit.message = sanitise(state.Message)
	}
	if thresholds.HasScript(pod) && isLocust(pod, name) {
		exit.report, exit.reportError = thresholds.ParseReport(state.Message)
		if exit.report != nil {
			exit.message = sanitise(exit.report.UserMessage)
		} else if strings.HasPrefix(exit.message, "{") {
			// A damaged result, which is of no use to anybody
			exit.message = ""
		}
	}
	return exit
}

// newUnknownExit returns why the pod failed when its containers do not tell, or
// nil. The kubelet can refuse a pod before any container exists. When a node is
// lost, the containers stay Running in the status.
func newUnknownExit(pod *corev1.Pod) *containerExit {
	if failure := podFailure(pod, metav1.Time{}); failure != "" {
		return &containerExit{unknown: true, podFailure: failure}
	}
	if pod.DeletionTimestamp != nil {
		return &containerExit{unknown: true, stopped: msgPodDeleted}
	}
	return nil
}

// disrupted reports whether the pod was stopped before Locust ended by itself.
func (e *containerExit) disrupted() bool {
	return e != nil && (e.podFailure != "" || e.stopped != "")
}

// ownError reports whether the process ended with an error by itself: it was started,
// and neither killed nor out of memory. It can choose codes above 128 too: Locust ends
// with 255 for some errors.
func (e *containerExit) ownError() bool {
	return e != nil && !e.disrupted() && (e.reason == "" || e.reason == "Error") &&
		e.code != 0 && e.code != exitCodeSIGKILL && e.code != exitCodeSIGTERM
}

// withStop adds why the pod was stopped, if it was, unless the exit says more. The
// pod may have disappeared since.
func (e *containerExit) withStop(why string) *containerExit {
	switch {
	case why == "" || e.disrupted():
		return e
	case e == nil:
		return &containerExit{unknown: true, stopped: why}
	}
	exit := *e
	exit.stopped = why
	return &exit
}

// podFailure returns why Kubernetes ended the pod of a container that ended at the
// given time, or never if that is zero.
//
// An eviction through the API, a preemption and a lost node only leave a condition.
// Pods that had already finished get it too, so it only counts if it came first.
// Times have a resolution of one second. The kubelet never adds it to a finished
// pod, and sets its time again after the containers have ended.
func podFailure(pod *corev1.Pod, finishedAt metav1.Time) string {
	failure := joinReason(pod.Status.Reason, pod.Status.Message)
	for _, c := range pod.Status.Conditions {
		if failure == "" && c.Type == corev1.DisruptionTarget && c.Status == corev1.ConditionTrue &&
			(finishedAt.IsZero() || c.Reason == corev1.PodReasonTerminationByKubelet || !c.LastTransitionTime.After(finishedAt.Time)) {
			failure = joinReason(c.Reason, c.Message)
		}
	}
	return failure
}

func joinReason(reason, message string) string {
	reason, message = sanitise(reason), sanitise(message)
	if reason == "" || message == "" {
		return reason
	}
	return reason + ": " + message
}

// showsLogs reports whether the termination message of a container can be the
// end of its logs. Logs can contain secrets, and more people can read a
// LocustTest than the logs of its pods. The operator never asks for this, but an
// admission webhook or an injected container can.
func showsLogs(pod *corev1.Pod, name string) bool {
	return slices.ContainsFunc(slices.Concat(pod.Spec.InitContainers, pod.Spec.Containers), func(c corev1.Container) bool {
		return c.Name == name && c.TerminationMessagePolicy == corev1.TerminationMessageFallbackToLogsOnError
	})
}

// describe says how the container ended. Codes that only mean something to
// Locust are not explained: it uses 1 for failed requests as well as for a
// broken locustfile, and 2 for wrong arguments as well as for internal errors.
func (e containerExit) describe(subject string) string {
	var text string
	switch e.reason {
	case reasonContainerStatusUnknown:
		text = subject + " ended with an unknown exit code"
	case reasonStartError, reasonContainerCannotRun:
		text = subject + " could not be started"
	default:
		text = fmt.Sprintf("%s exited with code %d%s", subject, e.code, e.explanation())
	}
	if e.message != "" {
		text += ": " + e.message
	}
	return text + e.describePodFailure()
}

func (e containerExit) describePodFailure() string {
	if stop := e.describeStop(); stop != "" {
		return ". " + stop
	}
	return ""
}

func (e containerExit) describeStop() string {
	if e.podFailure == "" {
		return e.stopped
	}
	return "The pod failed with reason " + e.podFailure
}

func (e containerExit) explanation() string {
	switch {
	case e.reason == reasonOOMKilled:
		return " (OOMKilled, out of memory)"
	case e.reason != "" && e.reason != "Error" && e.reason != "Completed":
		return fmt.Sprintf(" (%s)", e.reason)
	case e.code == exitCodeSIGKILL:
		return " (SIGKILL)"
	case e.code == exitCodeSIGTERM:
		return " (SIGTERM)"
	}
	return ""
}

// findMasterExit returns how the Locust container of the master pod ended. If
// that is unknown, it returns why the pod failed, or nil if that is unknown too.
//
// The Job can be seen to finish before the cache has the final state of its pod,
// and the phase that follows is final. So if the cache does not have the state,
// the API server is asked, once. The state can be missing there too, because the pod
// may be gone. If the API server could not be asked, the error is returned as well,
// and the caller decides whether to try again. If only the cache still has the pod,
// the error is errPodEventPending.
func (r *LocustTestReconciler) findMasterExit(ctx context.Context, lt *locustv2.LocustTest, obs observation, cached testPods) (*containerExit, error) {
	if obs.master.job == nil {
		return nil, nil
	}
	exit := cached.masterExit()
	if exit != nil && !exit.unknown {
		return exit, nil
	}
	current := obs.listPods(ctx, r.APIReader, client.InNamespace(lt.Namespace),
		client.MatchingLabels{resources.LabelPodName: obs.master.name})
	if current.err == nil && len(current.master) == 0 && len(cached.master) > 0 && !cached.masterGone {
		// The pod is gone, or it lost the label. The cache finds it by another one.
		pod := &corev1.Pod{}
		err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(&cached.master[0]), pod)
		switch {
		case err == nil:
			current.master = []corev1.Pod{*pod}
		case !apierrors.IsNotFound(err):
			current.err = err
		case exit == nil:
			return nil, errPodEventPending
		}
	}
	return cmp.Or(current.masterExit(), exit), current.err
}

// masterExit returns how Locust ended on the master as far as these pods tell, or
// else why the pod failed, or nil.
func (p testPods) masterExit() *containerExit {
	var unknown *containerExit
	for _, pod := range p.master {
		if locust := locustStatus(&pod); locust.State.Terminated != nil {
			exit := newContainerExit(&pod, locust.Name, locust.State.Terminated)
			return &exit
		}
		if exit := newUnknownExit(&pod); exit != nil {
			unknown = exit
		}
	}
	return unknown
}

// sanitise makes text from elsewhere fit for a condition message: one line, no
// control characters, limited length.
func sanitise(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	return truncate(strings.Join(words, " "))
}

// truncate cuts text to maxQuotedLength characters.
func truncate(text string) string {
	runes := []rune(text)
	if len(runes) <= maxQuotedLength {
		return text
	}
	return string(runes[:maxQuotedLength]) + "..."
}
