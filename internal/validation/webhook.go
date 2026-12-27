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

// Package validation has the admission webhook of LocustTest and its rules. The
// operator checks some of them itself too, because the webhook is optional.
package validation

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

// log is for logging in this package.
var locusttestlog = logf.Log.WithName("locusttest-resource")

// locustTestCustomValidator handles validation for LocustTest resources.
type locustTestCustomValidator struct{}

// SetupWebhookWithManager sets up the webhook with the Manager.
func SetupWebhookWithManager(mgr ctrl.Manager) error {
	return ctrl.NewWebhookManagedBy(mgr, &locustv2.LocustTest{}).
		WithValidator(&locustTestCustomValidator{}).
		Complete()
}

// +kubebuilder:webhook:path=/validate-locust-io-v2-locusttest,mutating=false,failurePolicy=fail,sideEffects=None,groups=locust.io,resources=locusttests,verbs=create;update,versions=v2,name=vlocusttest-v2.kb.io,admissionReviewVersions=v1

// admission.Validator is the typed replacement for the now-deprecated
// admission.CustomValidator (= Validator[runtime.Object]). Binding to
// *LocustTest lets the builder decode into the concrete type, so the old
// runtime.Object type assertions — and the "expected LocustTest but got %T"
// error path they guarded — are enforced by the compiler instead.
var _ admission.Validator[*locustv2.LocustTest] = &locustTestCustomValidator{}

// ValidateCreate implements admission.Validator.
func (v *locustTestCustomValidator) ValidateCreate(ctx context.Context, lt *locustv2.LocustTest) (admission.Warnings, error) {
	locusttestlog.Info("validate create", "name", lt.Name)
	return validateLocustTest(lt)
}

// ValidateUpdate implements admission.Validator.
func (v *locustTestCustomValidator) ValidateUpdate(ctx context.Context, oldLt, newLt *locustv2.LocustTest) (admission.Warnings, error) {
	locusttestlog.Info("validate update", "name", newLt.Name)
	if !newLt.DeletionTimestamp.IsZero() {
		// Only finalizers are left to remove. A test that was created while the
		// webhook was off must not be stuck because of its spec.
		return nil, nil
	}
	return validateLocustTest(newLt)
}

// ValidateDelete implements admission.Validator.
func (v *locustTestCustomValidator) ValidateDelete(ctx context.Context, lt *locustv2.LocustTest) (admission.Warnings, error) {
	locusttestlog.Info("validate delete", "name", lt.Name)
	return nil, nil
}

// validateSecretMounts checks that secret mount paths don't conflict with reserved paths.
func validateSecretMounts(lt *locustv2.LocustTest) error {
	if lt.Spec.Env == nil {
		return nil
	}

	reservedPaths := getReservedPaths(lt)

	for _, sm := range lt.Spec.Env.SecretMounts {
		for _, reserved := range reservedPaths {
			if pathConflicts(sm.MountPath, reserved) {
				return fmt.Errorf(
					"secretMount path %q conflicts with reserved path %q; "+
						"operator uses this path for test files",
					sm.MountPath, reserved)
			}
		}
	}

	return nil
}

// getReservedPaths returns the paths that are reserved by the operator.
// It dynamically calculates based on testFiles configuration.
func getReservedPaths(lt *locustv2.LocustTest) []string {
	files := ptr.Deref(lt.Spec.TestFiles, locustv2.TestFilesConfig{})
	srcPath, libPath := files.MountPaths()

	var paths []string
	if files.ConfigMapRef != "" {
		paths = append(paths, srcPath)
	}
	if files.LibConfigMapRef != "" {
		paths = append(paths, libPath)
	}
	if len(paths) == 0 {
		// Without test files, still protect the default paths: users might add them later
		return []string{srcPath, libPath}
	}
	return paths
}

// pathConflicts checks if two paths would conflict.
// Conflict occurs if one path is a prefix of the other.
func pathConflicts(path1, path2 string) bool {
	// As the kubelet sees them, and without the slash at the end that only "/" has then
	p1 := strings.TrimSuffix(path.Clean("/"+path1), "/")
	p2 := strings.TrimSuffix(path.Clean("/"+path2), "/")

	// Check if either is a prefix of the other
	return p1 == p2 ||
		strings.HasPrefix(p1, p2+"/") ||
		strings.HasPrefix(p2, p1+"/")
}

// validateLocustTest runs all validation checks.
func validateLocustTest(lt *locustv2.LocustTest) (admission.Warnings, error) {
	// Nothing else can be checked without the spec
	if lt.DecodeError != "" {
		return nil, errors.New(lt.DecodeError)
	}

	for _, validate := range []func(*locustv2.LocustTest) error{
		validateCRName,
		validateSecretMounts,
		validateVolumes,
		validateOTelConfig,
		ValidateThresholds,
		ValidateWorkerStartup,
	} {
		if err := validate(lt); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// validateCRName validates that the CR name won't cause generated resource names to exceed K8s limits.
// Kubernetes resource names (including Jobs) must be <= 63 characters (DNS label limit).
// The operator generates names like "{cr-name}-worker", so we need to ensure total length fits.
func validateCRName(lt *locustv2.LocustTest) error {
	const maxNameSuffixLen = 7 // "-worker" is the longest suffix
	const maxK8sNameLen = 63   // Kubernetes DNS label limit

	if len(lt.Name)+maxNameSuffixLen > maxK8sNameLen {
		return fmt.Errorf(
			"name %q is too long: generated Job names would exceed 63 characters (max CR name length is %d)",
			lt.Name,
			maxK8sNameLen-maxNameSuffixLen,
		)
	}

	return nil
}

// validateOTelConfig validates OpenTelemetry configuration.
func validateOTelConfig(lt *locustv2.LocustTest) error {
	if otelCfg := lt.EnabledOTel(); otelCfg != nil && otelCfg.Endpoint == "" {
		return errors.New("observability.openTelemetry.endpoint is required when OpenTelemetry is enabled")
	}
	return nil
}

// validateVolumes checks for volume name and mount path conflicts.
func validateVolumes(lt *locustv2.LocustTest) error {
	volumeNames := map[string]bool{}
	for _, vol := range lt.Spec.Volumes {
		if err := validateVolumeName(lt, vol.Name); err != nil {
			return err
		}
		volumeNames[vol.Name] = true
	}

	reservedPaths := getReservedPaths(lt)
	for _, mount := range lt.Spec.VolumeMounts {
		for _, reserved := range reservedPaths {
			if pathConflicts(mount.MountPath, reserved) {
				return fmt.Errorf("volumeMount path %q conflicts with reserved path %q", mount.MountPath, reserved)
			}
		}
	}

	for _, mount := range lt.Spec.VolumeMounts {
		if !volumeNames[mount.Name] {
			return fmt.Errorf("volumeMount %q references undefined volume", mount.Name)
		}
	}
	return nil
}

// validateVolumeName checks if a volume name conflicts with operator-managed names.
func validateVolumeName(lt *locustv2.LocustTest, name string) error {
	// Check for reserved prefix
	if strings.HasPrefix(name, resources.SecretVolumePrefix) {
		return fmt.Errorf("volume name %q uses reserved prefix %q", name, resources.SecretVolumePrefix)
	}

	// Check for lib volume name
	if name == resources.LibVolumeName {
		return fmt.Errorf("volume name %q is reserved by the operator", name)
	}

	// Check for CR-based names. These must be built with NodeName:
	// the operator names its ConfigMap volume after the sanitized node name, so
	// comparing against the raw CR name misses the conflict for dotted CR names.
	masterName := resources.NodeName(lt.Name, resources.Master)
	workerName := resources.NodeName(lt.Name, resources.Worker)
	if name == masterName || name == workerName {
		return fmt.Errorf("volume name %q conflicts with operator-generated name", name)
	}

	return nil
}
