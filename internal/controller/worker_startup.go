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
	"fmt"
	"slices"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

// heldBack reports whether this is a worker Job whose pods were never created,
// because they wait for the master.
func (j observedJob) heldBack() bool {
	return j.job != nil && resources.WorkersHeldBack(j.job)
}

func waitingForMasterMessage(worker *batchv1.Job) string {
	return fmt.Sprintf("The workers start when the master accepts connections, at the latest %s after its container started",
		resources.WorkerStartupTimeout(worker))
}

func startupTimedOutMessage(worker *batchv1.Job) string {
	return fmt.Sprintf("The master pod was not ready within %s after its container started. The workers were started anyway.",
		resources.WorkerStartupTimeout(worker))
}

// currentWorkerJob reads the cached worker Job from the API server. It returns nil
// if the Job cannot be found.
func (r *LocustTestReconciler) currentWorkerJob(ctx context.Context, cached *batchv1.Job) (*batchv1.Job, error) {
	job := &batchv1.Job{}
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(cached), job); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get Job %s: %w", cached.Name, err)
	}
	if job.UID != cached.UID {
		return nil, nil
	}
	return job, nil
}

// startWaitingWorkers resumes the worker Job if the master is ready or the timeout
// has passed, and puts the changed Job into the observation. Otherwise it returns
// how long to wait for the timeout. A change of the master pod is an event.
//
// The Job itself records that and why its workers were started, so nothing is
// lost if the operator stops before it has written the status.
func (r *LocustTestReconciler) startWaitingWorkers(ctx context.Context, lt *locustv2.LocustTest, obs *observation) (time.Duration, error) {
	if obs.master.job == nil {
		return 0, nil
	}
	started, ready, err := r.findMasterPod(ctx, obs.master.job)
	if err != nil || started == nil {
		return 0, err
	}
	if wait := started.Add(resources.WorkerStartupTimeout(obs.worker.job)).Sub(obs.now.Time); !ready && wait > 0 {
		return wait, nil
	}

	job := obs.worker.job.DeepCopy()
	resources.StartWorkers(job, !ready)
	if err := r.Patch(ctx, job, client.MergeFromWithOptions(obs.worker.job, client.MergeFromWithOptimisticLock{})); err != nil {
		switch {
		case apierrors.IsForbidden(err), apierrors.IsInvalid(err):
			obs.problem = &problem{
				reason:  locustv2.ReasonResourceForbidden,
				message: fmt.Sprintf("The API server did not allow the operator to start the workers: %s", truncate(err.Error())),
			}
		case !apierrors.IsConflict(err) && !apierrors.IsNotFound(err):
			obs.problem = &problem{
				reason:  locustv2.ReasonResourceCreateFailed,
				message: fmt.Sprintf("Failed to start the workers, will try again: %s", truncate(err.Error())),
			}
		}
		return 0, fmt.Errorf("failed to start the workers of Job %s: %w", job.Name, err)
	}
	logf.FromContext(ctx).Info("Started the workers", "locustTest", lt.Name, "masterReady", ready)
	obs.worker.job = job
	return 0, nil
}

// findMasterPod returns when the Locust container of the master Job started, or nil
// if it is not running, and whether its pod is ready. Cached pods are good enough:
// a change is a new event.
func (r *LocustTestReconciler) findMasterPod(ctx context.Context, master *batchv1.Job) (started *metav1.Time, ready bool, err error) {
	pods := &corev1.PodList{}
	if err := r.List(ctx, pods, client.InNamespace(master.Namespace),
		client.MatchingLabels{resources.LabelPodName: master.Name}); err != nil {
		return nil, false, fmt.Errorf("failed to list the pods of Job %s: %w", master.Name, err)
	}
	for _, pod := range pods.Items {
		if !metav1.IsControlledBy(&pod, master) || !pod.DeletionTimestamp.IsZero() {
			continue
		}
		for _, status := range pod.Status.ContainerStatuses {
			// The Locust container has the same name as the Job
			if status.Name == master.Name && status.State.Running != nil {
				return &status.State.Running.StartedAt, isPodReady(&pod), nil
			}
		}
	}
	return nil, false, nil
}

func isPodReady(pod *corev1.Pod) bool {
	return slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}
