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

package resources

import (
	"fmt"
	"slices"
	"strings"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/locustargs"
	"github.com/go-logr/logr"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

const (
	flagAutostart   = "--autostart"
	flagOtel        = "--otel"
	flagWorker      = "--worker"
	flagOnlySummary = "--only-summary"
)

// operatorManagedFlags are the flags that the operator sets itself. Users should not
// repeat them in extraArgs, but if they do, their value takes precedence.
var operatorManagedFlags = []string{
	"--master",
	flagWorker,
	"--master-port",
	"--master-host",
	"--expect-workers",
	flagAutostart,
	"--autoquit",
	flagOtel,
	"--enable-rebalancing",
	flagOnlySummary,
}

// detectFlagConflicts returns the extraArgs that override a flag of the operator.
func detectFlagConflicts(extraArgs []string) []string {
	var conflicts []string
	for _, arg := range extraArgs {
		if flag, _, _ := strings.Cut(arg, "="); slices.Contains(operatorManagedFlags, flag) {
			conflicts = append(conflicts, arg)
		}
	}
	return conflicts
}

// appendExtraArgs puts the arguments of the user last, because Locust uses the last
// occurrence of a flag.
func appendExtraArgs(args, extraArgs []string, logger logr.Logger) []string {
	if conflicts := detectFlagConflicts(extraArgs); len(conflicts) > 0 {
		logger.Info("User-provided extraArgs override operator-managed flags",
			"conflicts", conflicts,
			"behavior", "user value takes precedence")
	}
	return append(args, extraArgs...)
}

// StartsLoad reports whether Locust starts the load without anybody using its web UI.
func StartsLoad(master *batchv1.Job) bool {
	return slices.ContainsFunc(master.Spec.Template.Spec.Containers, func(c corev1.Container) bool {
		return slices.Contains(c.Args, flagAutostart) || slices.Contains(c.Args, "--headless")
	})
}

// buildMasterCommand constructs the command arguments for the master node.
// Uses MasterSpec configuration and appends extraArgs after operator-managed flags.
func buildMasterCommand(masterSpec *locustv2.MasterSpec, workerReplicas int32, otelEnabled bool, logger logr.Logger) []string {
	cmdParts := locustargs.Split(masterSpec.Command)

	// Add --otel flag if enabled (must come before other flags)
	if otelEnabled {
		cmdParts = append(cmdParts, flagOtel)
	}

	cmdParts = append(cmdParts,
		"--master",
		fmt.Sprintf("--master-port=%d", locustv2.MasterPort),
		fmt.Sprintf("--expect-workers=%d", workerReplicas),
	)

	// Add --autostart if enabled (default: true)
	if masterSpec.Autostart == nil || *masterSpec.Autostart {
		cmdParts = append(cmdParts, flagAutostart)
	}

	// Add --autoquit if enabled (default: enabled with 60s timeout). Locust exits
	// with an error if it gets --autoquit without --autostart. Users can also pass
	// --autostart themselves, and then still need --autoquit for the test to end.
	autostart := slices.Contains(cmdParts, flagAutostart) || slices.Contains(masterSpec.ExtraArgs, flagAutostart)
	if autostart && (masterSpec.Autoquit == nil || masterSpec.Autoquit.Enabled) {
		timeout := int32(60) // default
		if masterSpec.Autoquit != nil && masterSpec.Autoquit.Timeout >= 0 {
			timeout = masterSpec.Autoquit.Timeout
		}
		cmdParts = append(cmdParts, "--autoquit", fmt.Sprintf("%d", timeout))
	}

	cmdParts = append(cmdParts,
		"--enable-rebalancing",
		flagOnlySummary,
	)

	return appendExtraArgs(cmdParts, masterSpec.ExtraArgs, logger)
}

// buildWorkerCommand constructs the command arguments for worker nodes.
// Template: "{seed} [--otel] --worker --master-port=5557 --master-host={master-name} [extraArgs...]"
func buildWorkerCommand(commandSeed string, masterHost string, otelEnabled bool, extraArgs []string, logger logr.Logger) []string {
	cmdParts := locustargs.Split(commandSeed)

	// Add --otel flag if enabled (must come before other flags)
	if otelEnabled {
		cmdParts = append(cmdParts, flagOtel)
	}

	cmdParts = append(cmdParts,
		flagWorker,
		fmt.Sprintf("--master-port=%d", locustv2.MasterPort),
		fmt.Sprintf("--master-host=%s", masterHost),
	)

	return appendExtraArgs(cmdParts, extraArgs, logger.WithValues("mode", "worker"))
}
