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
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

// testPods are the pods of a test at one moment, by the Job that controls them.
// They include pods that are being deleted. They can share memory with the cache, so
// they must not be changed.
type testPods struct {
	master, worker []corev1.Pod
	masterGone     bool  // master is the last state of a pod that no longer exists
	err            error // why they could not be listed
}

// stopTimeout is how long to wait for the end of a master pod after its grace
// period. The kubelet needs a moment, and it never answers if the node is lost.
const stopTimeout = time.Minute

// masterStop says that the master pod is being deleted, and that nobody knows yet
// how Locust ended.
type masterStop struct {
	why  string        // a sentence
	left time.Duration // how long to wait for the end of Locust, 0 if there is no point
}

// masterStop returns nil if the master pod is not being deleted or Locust has ended.
// Only a deletion cannot be undone: the condition DisruptionTarget comes just before
// it, and Kubernetes takes it back if the deletion does not happen.
func (p testPods) masterStop(now metav1.Time) *masterStop {
	for _, pod := range p.master {
		if pod.DeletionTimestamp == nil || locustStatus(&pod).State.Terminated != nil {
			continue
		}
		stop := &masterStop{why: newUnknownExit(&pod).describeStop()}
		if !p.masterGone && pod.Status.Phase != corev1.PodFailed && pod.Status.Phase != corev1.PodSucceeded {
			stop.left = max(0, pod.DeletionTimestamp.Add(stopTimeout).Sub(now.Time))
		}
		return stop
	}
	return nil
}

// listPods returns the listed pods that the Jobs of the test control. The labels
// are not enough: leftover pods of an earlier test with the same name have them,
// and anybody can create a pod with them. The cache has no pods without the label
// LabelTestName.
func (o observation) listPods(ctx context.Context, reader client.Reader, opts ...client.ListOption) testPods {
	list := &corev1.PodList{}
	if err := reader.List(ctx, list, opts...); err != nil {
		logf.FromContext(ctx).Error(err, "Failed to list the pods of the test")
		return testPods{err: err}
	}
	var pods testPods
	for _, pod := range list.Items {
		switch {
		case o.master.controls(&pod):
			pods.master = append(pods.master, pod)
		case o.worker.controls(&pod):
			pods.worker = append(pods.worker, pod)
		}
	}
	return pods
}

func (j observedJob) controls(pod *corev1.Pod) bool {
	return j.job != nil && metav1.IsControlledBy(pod, j.job)
}

// isLocust reports whether a container of a test's pod is the one that runs
// Locust. It has the same name as the Job.
func isLocust(pod *corev1.Pod, container string) bool {
	owner := metav1.GetControllerOfNoCopy(pod)
	return owner != nil && owner.Name == container
}

// locustStatus returns the status of the Locust container, or an empty one if the
// pod has none yet.
func locustStatus(pod *corev1.Pod) corev1.ContainerStatus {
	for _, status := range pod.Status.ContainerStatuses {
		if isLocust(pod, status.Name) {
			return status
		}
	}
	return corev1.ContainerStatus{}
}
