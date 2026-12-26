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

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/locustargs"
)

// What the operator adds to the master pod of a test with thresholds. A test
// that has them cannot use these names itself.
const (
	// AnnotationThresholds holds the limits, as JSON.
	AnnotationThresholds = "locust.io/thresholds"
	// AnnotationThresholdsScript holds the script that checks them.
	AnnotationThresholdsScript = "locust.io/thresholds-script"
	// ThresholdsVolumeName is the volume that turns the annotations into files.
	ThresholdsVolumeName = "locust-operator"
	// ThresholdsMountPath is where the Locust container of the master has them.
	ThresholdsMountPath = "/locust-operator"
)

// ParsePercentage returns the ratio that a string such as "1.5%" stands for.
func ParsePercentage(text string) (float64, error) {
	number, isPercentage := strings.CutSuffix(text, "%")
	// Moving the decimal point gives the same number as a division of the
	// counts. Dividing the result by 100 would not always do so.
	ratio, err := strconv.ParseFloat(number+"e-2", 64)
	if !isPercentage || err != nil || !(ratio >= 0 && ratio <= 1) {
		return 0, fmt.Errorf("%q is not a percentage from 0%% to 100%%", text)
	}
	return ratio, nil
}

// ValidateThresholds returns an error if the thresholds of a test cannot be
// checked. The webhook uses it, and the operator does too, because the webhook
// is optional.
func ValidateThresholds(lt *LocustTest) error {
	if lt.Spec.Thresholds == nil {
		return nil
	}
	for _, check := range []func(*LocustTest) error{
		validateLimits, validateLocustfileArgument, validateThresholdNames, validateThresholdPaths,
	} {
		if err := check(lt); err != nil {
			return err
		}
	}
	return nil
}

// validateLimits repeats the rules of the CRD, in case the cluster has an
// incomplete one.
func validateLimits(lt *LocustTest) error {
	limits := lt.Spec.Thresholds
	if *limits == (ThresholdsConfig{}) {
		return errors.New("thresholds needs at least one of p50, p95, p99 and failureRatio")
	}
	for _, limit := range limits.Durations() {
		if limit.Value != nil && limit.Value.Duration < time.Millisecond {
			return fmt.Errorf("thresholds.%s must be at least 1ms", limit.Name)
		}
	}
	if limits.FailureRatio != "" {
		if _, err := ParsePercentage(limits.FailureRatio); err != nil {
			return fmt.Errorf("thresholds.failureRatio: %w", err)
		}
	}
	return nil
}

// validateLocustfileArgument checks that the operator can add its script to the
// files that Locust loads on the master.
func validateLocustfileArgument(lt *LocustTest) error {
	err := locustargs.CheckLocustfile(masterArgs(&lt.Spec.Master))
	switch {
	case errors.Is(err, locustargs.ErrNoLocustfile):
		return errors.New("thresholds need the test script on the command line: " +
			"add \"-f <path of the test script>\" to master.command")
	case err != nil:
		return fmt.Errorf("thresholds cannot be used with this master.command or master.extraArgs: %w", err)
	}
	return nil
}

// masterArgs returns what the spec adds to the command line of the master.
func masterArgs(master *MasterSpec) []string {
	// The operator puts its own options between the two
	return slices.Concat(locustargs.Split(master.Command), []string{"--master"}, master.ExtraArgs)
}

func validateThresholdNames(lt *LocustTest) error {
	for _, name := range []string{AnnotationThresholds, AnnotationThresholdsScript} {
		if _, taken := lt.Spec.Master.Annotations[name]; taken {
			return fmt.Errorf("annotation %q in master.annotations is reserved for thresholds", name)
		}
	}
	for _, vol := range lt.Spec.Volumes {
		if vol.Name == ThresholdsVolumeName {
			return fmt.Errorf("volume name %q is reserved for thresholds", vol.Name)
		}
	}
	return nil
}

func validateThresholdPaths(lt *LocustTest) error {
	paths := map[string][]string{}
	if files := lt.Spec.TestFiles; files != nil {
		paths["testFiles"] = []string{files.SrcMountPath, files.LibMountPath}
	}
	if lt.Spec.Env != nil {
		for _, mount := range lt.Spec.Env.SecretMounts {
			paths["secretMount"] = append(paths["secretMount"], mount.MountPath)
		}
	}
	for _, mount := range lt.Spec.VolumeMounts {
		paths["volumeMount"] = append(paths["volumeMount"], mount.MountPath)
	}

	for _, kind := range []string{"testFiles", "secretMount", "volumeMount"} {
		for _, path := range paths[kind] {
			if path != "" && PathConflicts(path, ThresholdsMountPath) {
				return fmt.Errorf("%s path %q conflicts with %q, which is reserved for thresholds",
					kind, path, ThresholdsMountPath)
			}
		}
	}
	return nil
}
