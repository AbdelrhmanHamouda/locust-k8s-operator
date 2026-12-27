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

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// BuildMasterService creates a Kubernetes Service for the Locust master node.
// The service exposes ports 5557 (master), 5558 (bind), and the metrics port.
// Port 8089 (web UI) is NOT exposed via the service.
// The labels let a Prometheus Operator ServiceMonitor select the service.
func BuildMasterService(lt *locustv2.LocustTest, master *batchv1.Job, cfg *config.OperatorConfig) *corev1.Service {
	nodeName := NodeName(lt.Name, Master)

	var servicePorts []corev1.ServicePort
	for _, port := range []int32{locustv2.MasterPort, masterBindPort} {
		servicePorts = append(servicePorts, corev1.ServicePort{
			Name:     fmt.Sprintf("%s%d", portNamePrefix, port),
			Protocol: corev1.ProtocolTCP,
			Port:     port,
		})
	}

	// Add metrics port ONLY if OTel is disabled (sidecar will be deployed)
	if !isOTelEnabled(lt) {
		servicePorts = append(servicePorts, corev1.ServicePort{
			Name:     metricsPortName,
			Protocol: corev1.ProtocolTCP,
			Port:     cfg.MetricsExporterPort,
		})
	}

	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      nodeName,
			Namespace: lt.Namespace,
			Labels: map[string]string{
				labelAppManagedBy: managedByValue,
				LabelTestName:     lt.Name,
				labelRole:         Master.String(),
			},
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{
				LabelPodName: nodeName,
			},
			Ports: servicePorts,
			// Workers must reach a master with a readiness probe even if it is not ready:
			// they may start without it, and a probe can fail under load. The Job decides,
			// because the spec may have changed since it was created.
			PublishNotReadyAddresses: hasMasterProbe(master),
		},
	}
}
