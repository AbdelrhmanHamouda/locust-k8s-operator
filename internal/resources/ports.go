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
	corev1 "k8s.io/api/core/v1"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

// masterPorts returns the container ports for the master node.
// Ports: 5557 (master), 5558 (bind), 8089 (web UI)
func masterPorts() []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{ContainerPort: locustv2.MasterPort},
		{ContainerPort: masterBindPort},
		{ContainerPort: webUIPort},
	}
}

// workerPorts returns the container ports for worker nodes.
// Ports: 8080 (worker)
func workerPorts() []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{ContainerPort: workerPort},
	}
}
