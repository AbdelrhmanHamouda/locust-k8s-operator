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
	"slices"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	corev1 "k8s.io/api/core/v1"
)

// TargetBoth makes a volume mount apply to the master and the workers.
const TargetBoth = "both"

// buildUserVolumes returns user-defined volumes filtered for the given mode.
// Only volumes that have at least one mount targeting this mode are included.
func buildUserVolumes(lt *locustv2.LocustTest, mode OperationalMode) []corev1.Volume {
	var volumes []corev1.Volume
	for _, vol := range lt.Spec.Volumes {
		if shouldIncludeVolume(vol.Name, lt.Spec.VolumeMounts, mode) {
			volumes = append(volumes, vol)
		}
	}
	return volumes
}

// buildUserVolumeMounts returns user-defined volume mounts filtered for the given mode.
func buildUserVolumeMounts(lt *locustv2.LocustTest, mode OperationalMode) []corev1.VolumeMount {
	var mounts []corev1.VolumeMount
	for _, tvm := range lt.Spec.VolumeMounts {
		if shouldApplyMount(tvm, mode) {
			// Convert TargetedVolumeMount to VolumeMount (strip Target field)
			mounts = append(mounts, tvm.VolumeMount)
		}
	}
	return mounts
}

// shouldApplyMount checks if a mount applies to the given operational mode.
func shouldApplyMount(mount locustv2.TargetedVolumeMount, mode OperationalMode) bool {
	return mount.Target == "" || mount.Target == TargetBoth || mount.Target == string(mode)
}

// shouldIncludeVolume checks if a volume has any mounts for the given mode.
func shouldIncludeVolume(volumeName string, mounts []locustv2.TargetedVolumeMount, mode OperationalMode) bool {
	return slices.ContainsFunc(mounts, func(mount locustv2.TargetedVolumeMount) bool {
		return mount.Name == volumeName && shouldApplyMount(mount, mode)
	})
}
