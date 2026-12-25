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
	"unicode"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/go-logr/logr"
)

const (
	flagAutostart   = "--autostart"
	flagOtel        = "--otel"
	flagWorker      = "--worker"
	flagOnlySummary = "--only-summary"
)

// operatorManagedFlags is the registry of flags managed by the operator.
// Users should not override these in extraArgs, but if they do, their value takes precedence.
var operatorManagedFlags = map[string]bool{
	"--master":             true,
	flagWorker:             true,
	"--master-port":        true,
	"--master-host":        true,
	"--expect-workers":     true,
	flagAutostart:          true,
	"--autoquit":           true,
	flagOtel:               true,
	"--enable-rebalancing": true,
	flagOnlySummary:        true,
}

// splitCommand splits a command into arguments at whitespace. A single or double
// quote at the start of an argument, or directly after a '=', keeps the text up
// to the matching quote together, and both quotes are removed. Any other quote
// is an ordinary character, so don't and {"user":"a"} stay as they are. Nothing
// else is special, not even a backslash or '#', so this is not a shell parser.
// If a quote is never closed, it is taken literally and the command is split at
// whitespace only.
func splitCommand(command string) []string {
	args := []string{}
	var arg strings.Builder
	inArg := false   // true once the current argument started, even if it is empty
	quote := rune(0) // the open quote character, or 0
	prev := rune(0)

	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			arg.WriteRune(r)
		case (r == '"' || r == '\'') && (!inArg || prev == '='):
			quote = r
			inArg = true
		case unicode.IsSpace(r):
			if inArg {
				args = append(args, arg.String())
				arg.Reset()
				inArg = false
			}
		default:
			arg.WriteRune(r)
			inArg = true
		}
		prev = r
	}

	if quote != 0 {
		return strings.Fields(command)
	}
	if inArg {
		args = append(args, arg.String())
	}
	return args
}

// detectFlagConflicts checks if extraArgs contain operator-managed flags.
// Returns a slice of conflicting arguments.
func detectFlagConflicts(extraArgs []string) []string {
	var conflicts []string
	for _, arg := range extraArgs {
		// Check if arg matches a known operator-managed flag
		// Handle both "--flag=value" and "--flag value" forms
		for flag := range operatorManagedFlags {
			if arg == flag || strings.HasPrefix(arg, flag+"=") {
				conflicts = append(conflicts, arg)
				break
			}
		}
	}
	return conflicts
}

// BuildMasterCommand constructs the command arguments for the master node.
// Uses MasterSpec configuration and appends extraArgs after operator-managed flags.
func BuildMasterCommand(masterSpec *locustv2.MasterSpec, workerReplicas int32, otelEnabled bool, logger logr.Logger) []string {
	var cmdParts []string
	// Split command seed into individual args at append time
	cmdParts = append(cmdParts, splitCommand(masterSpec.Command)...)

	// Add --otel flag if enabled (must come before other flags)
	if otelEnabled {
		cmdParts = append(cmdParts, flagOtel)
	}

	cmdParts = append(cmdParts,
		"--master",
		fmt.Sprintf("--master-port=%d", MasterPort),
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

	// Append extraArgs after operator-managed flags (user flags take precedence via POSIX last-occurrence-wins)
	if len(masterSpec.ExtraArgs) > 0 {
		conflicts := detectFlagConflicts(masterSpec.ExtraArgs)
		if len(conflicts) > 0 {
			logger.Info("User-provided extraArgs override operator-managed flags",
				"conflicts", conflicts,
				"behavior", "user value takes precedence")
		}
		cmdParts = append(cmdParts, masterSpec.ExtraArgs...)
	}

	return cmdParts
}

// BuildWorkerCommand constructs the command arguments for worker nodes.
// Template: "{seed} [--otel] --worker --master-port=5557 --master-host={master-name} [extraArgs...]"
func BuildWorkerCommand(commandSeed string, masterHost string, otelEnabled bool, extraArgs []string, logger logr.Logger) []string {
	var cmdParts []string
	// Split command seed into individual args at append time
	cmdParts = append(cmdParts, splitCommand(commandSeed)...)

	// Add --otel flag if enabled (must come before other flags)
	if otelEnabled {
		cmdParts = append(cmdParts, flagOtel)
	}

	cmdParts = append(cmdParts,
		flagWorker,
		fmt.Sprintf("--master-port=%d", MasterPort),
		fmt.Sprintf("--master-host=%s", masterHost),
	)

	// Append extraArgs after operator-managed flags (user flags take precedence via POSIX last-occurrence-wins)
	if len(extraArgs) > 0 {
		conflicts := detectFlagConflicts(extraArgs)
		if len(conflicts) > 0 {
			logger.Info("User-provided extraArgs override operator-managed flags",
				"mode", "worker",
				"conflicts", conflicts,
				"behavior", "user value takes precedence")
		}
		cmdParts = append(cmdParts, extraArgs...)
	}

	return cmdParts
}
