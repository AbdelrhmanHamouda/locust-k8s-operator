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
	"fmt"
	"slices"
	"strings"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

const (
	msgResultsNotAvailable = "The results are not available because the master pod could not be read"
	msgNotEvaluated        = "The thresholds could not be evaluated"
	msgTerminated          = "Locust was told to stop (SIGTERM) before it ended by itself"
	msgLimitsDamaged       = msgNotEvaluated + ": the annotation " + locustv2.AnnotationThresholds + " of the Job was changed and is not valid"
	msgPodGone             = msgNotEvaluated + ": the master pod was gone before its results could be read"
	msgCreatedWithout      = msgNotEvaluated + ": the Job was created without them, probably by an older version of the operator"
)

// applyThresholds returns how a test with thresholds ended. end is how it ended
// without a look at the thresholds. The exit code of Locust normally takes them into
// account, but an entrypoint of the image can hide it. So a test only passes with a
// result that says so, and never if its pod could not be read.
func applyThresholds(end outcome, limits thresholds.Limits, exit *containerExit) outcome {
	passed := end.phase == locustv2.PhaseSucceeded
	fail := func(reason, message string) outcome {
		end.phase, end.reason, end.message = locustv2.PhaseFailed, reason, message
		return end
	}

	switch {
	case exit == nil && passed:
		return fail(locustv2.ReasonThresholdsNotEvaluated, msgPodGone+". "+msgRunAgain)
	case exit == nil:
		end.message += ". " + msgResultsNotAvailable
		return end
	case exit.unknown:
		return end // says why the pod failed
	}
	report := exit.report
	if report == nil {
		switch {
		case passed:
			return fail(locustv2.ReasonThresholdsNotEvaluated, withText(fmt.Sprintf(
				"%s: Locust exited with code 0, but %s", msgNotEvaluated, exit.reportError), exit.message))
		case exit.code == thresholds.ExitNotEvaluated && !exit.crashed():
			return fail(locustv2.ReasonThresholdsNotEvaluated, withText(
				msgNotEvaluated+", see the logs of the master pod", exit.message))
		}
		return end
	}

	end.results = report.Results()
	if report.Terminated {
		message := withText(msgTerminated, exit.message) + exit.describePodFailure()
		return fail(locustv2.ReasonMasterDisrupted, strings.TrimSuffix(message, ".")+". "+msgRunAgain)
	}
	if !passed && (exit.crashed() || exit.code != report.ExitCode) {
		// Something else ended Locust after the thresholds were evaluated
		return end
	}

	problems := report.Problems()
	if report.Error != "" {
		message := strings.Join(append([]string{msgNotEvaluated + ": " + sanitise(report.Error)}, problems...), "; ")
		return fail(locustv2.ReasonThresholdsNotEvaluated, withText(message, exit.message))
	}
	exceeded, unknown := report.Exceeded(limits), report.Unknown(limits)
	if len(exceeded) > 0 {
		return fail(locustv2.ReasonThresholdsFailed, withText(strings.Join(slices.Concat(exceeded, unknown, problems), "; "), exit.message))
	}
	if len(unknown) > 0 {
		return fail(locustv2.ReasonThresholdsNotEvaluated, withText(
			msgNotEvaluated+": "+strings.Join(append(unknown, problems...), "; "), exit.message))
	}
	if len(problems) > 0 {
		return fail(locustv2.ReasonResourcesFailed, withText(msgTestFailed+": "+strings.Join(problems, "; "), exit.message))
	}
	if !passed {
		return end
	}
	if report.ExitCode != 0 {
		return fail(locustv2.ReasonThresholdsNotEvaluated, withText(fmt.Sprintf(
			"%s: Locust exited with code 0, but the result has code %d", msgNotEvaluated, report.ExitCode), exit.message))
	}
	end.message = withText(msgTestSucceeded+": "+report.Summary(), exit.message)
	return end
}

// crashed reports whether something other than Locust itself ended the container.
func (e containerExit) crashed() bool {
	return e.explanation() != "" || e.podFailure != ""
}

// withText adds what the test script had to say.
func withText(message, text string) string {
	if text == "" {
		return message
	}
	return message + ". Message of the test script: " + text
}
