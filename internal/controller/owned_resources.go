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
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/validation"
)

// observeJobs finds out what happened to the two Jobs of a test. It returns an
// observation with a problem if one of the names is taken by another object, or
// if the worker Job can no longer be built from the same spec as the master Job.
func (r *LocustTestReconciler) observeJobs(ctx context.Context, lt *locustv2.LocustTest) (observation, error) {
	obs := observation{now: metav1.Now()}

	// The worker comes first: the master Job is always created before it, so an
	// existing worker Job proves that the master Job was created too.
	var err error
	obs.worker, obs.problem, err = r.observeJob(ctx, lt, resources.Worker, jobsCreated(lt), obs.now)
	if err != nil {
		return obs, err
	}

	var masterProblem *problem
	obs.master, masterProblem, err = r.observeJob(ctx, lt, resources.Master, masterJobCreated(lt) || obs.worker.created, obs.now)
	if err != nil {
		return obs, err
	}
	// A permanent problem is the more important one to report
	if masterProblem != nil && (obs.problem == nil || masterProblem.permanent) {
		obs.problem = masterProblem
	}
	if (obs.problem == nil || !obs.problem.permanent) && specChangedBetweenJobs(lt, obs) {
		obs.problem = &problem{
			reason: locustv2.ReasonSpecChanged,
			message: fmt.Sprintf("The spec was changed after Job %q was created, but before Job %q was. Both must be created from the same spec.",
				obs.master.name, obs.worker.name),
			permanent: true,
			advice:    "To run the test with the new spec, delete the LocustTest and create it again.",
		}
	}
	return obs, nil
}

// specChangedBetweenJobs reports whether the spec is no longer the one that the
// master Job was built from, while the worker Job still has to be built.
func specChangedBetweenJobs(lt *locustv2.LocustTest, obs observation) bool {
	if obs.worker.created || obs.master.gone || obs.master.job == nil {
		return false
	}
	// Operators before 2.4 did not record the generation
	generation, recorded := obs.master.job.Annotations[resources.AnnotationGeneration]
	return recorded && generation != strconv.FormatInt(lt.Generation, 10)
}

// observeJob looks for one Job of the test. created says whether the operator is
// known to have created it before, which tells a deleted Job from one that does
// not exist yet.
func (r *LocustTestReconciler) observeJob(
	ctx context.Context,
	lt *locustv2.LocustTest,
	mode resources.OperationalMode,
	created bool,
	now metav1.Time,
) (observedJob, *problem, error) {
	key := client.ObjectKey{Namespace: lt.Namespace, Name: resources.NodeName(lt.Name, mode)}
	// The deletion event of a Job proves that it was created, even if recording
	// that in the status failed.
	created = created || r.deletedJobs.has(client.ObjectKeyFromObject(lt), lt.UID, key.Name)
	observed := observedJob{name: key.Name, created: created}

	job := &batchv1.Job{}
	err := r.Get(ctx, key, job)
	if client.IgnoreNotFound(err) != nil {
		return observed, nil, fmt.Errorf("failed to get Job %s: %w", key.Name, err)
	}
	if err != nil || !metav1.IsControlledBy(job, lt) {
		// The cache may not have the Job yet, or still have that of an earlier
		// test. Only the API server can say that the Job does not exist.
		job = &batchv1.Job{}
		err = r.APIReader.Get(ctx, key, job)
		if client.IgnoreNotFound(err) != nil {
			return observed, nil, fmt.Errorf("failed to get Job %s: %w", key.Name, err)
		}
	}
	if err == nil && metav1.IsControlledBy(job, lt) {
		observed.created, observed.job = true, job
		return observed, nil, nil
	}

	if err == nil {
		// If an earlier test's Job holds the name of a Job this test already
		// had, what matters is that the test's own Job is gone.
		if conflict := nameProblem(lt, job, kindJob); conflict.permanent || !created {
			return observed, conflict, nil
		}
	}
	if created {
		observed.job, observed.gone = r.deletedJobs.lookup(client.ObjectKeyFromObject(lt), lt.UID, key.Name, now.Time)
	}
	return observed, nil, nil
}

// createMissing creates the master Service and the Jobs that were never created,
// in that order, and adds the result to the observation. It stops at the first
// failure. Resources get owner references for automatic garbage collection.
func (r *LocustTestReconciler) createMissing(ctx context.Context, lt *locustv2.LocustTest, obs *observation) error {
	log := logf.FromContext(ctx)

	// Without the spec, no Job can be built. A test that has both does not need it.
	if lt.DecodeError != "" && (!obs.master.created || !obs.worker.created) {
		obs.problem = invalidTest(locustv2.ReasonResourceInvalid, errors.New(lt.DecodeError))
		return nil
	}

	// Before the Service, because an invalid test gets nothing. Once the Job exists,
	// edits of the spec do not count. The webhook, which is optional, checks the same.
	master := obs.master.job
	var err error
	if !obs.master.created {
		if err = validation.ValidateWorkerStartup(lt); err != nil {
			obs.problem = invalidTest(locustv2.ReasonWorkerStartupInvalid, err)
			return nil
		}
		if err = validation.ValidateThresholds(lt); err == nil {
			master, err = resources.BuildMasterJob(lt, r.Config, log)
		}
		if err != nil {
			obs.problem = invalidTest(locustv2.ReasonThresholdsInvalid, err)
			return nil
		}
	}

	service := resources.BuildMasterService(lt, r.Config)
	if job := obs.master.job; job != nil && job.Spec.Template.Labels[resources.LabelTestUID] != string(lt.UID) {
		// Operators before 2.4 did not set this label on the master pod, but the user could
		delete(service.Spec.Selector, resources.LabelTestUID)
	}
	if obs.worker.job != nil {
		service.Spec.ClusterIP = resources.MasterIP(obs.worker.job, service.Name)
	}
	if service, obs.problem, err = r.ensureMasterService(ctx, lt, service, obs.master.created && obs.worker.created); obs.problem != nil || err != nil {
		return err
	}
	if obs.master.created && obs.worker.created {
		// A running test comes here on every reconcile, only for its Service
		return nil
	}

	for _, target := range []struct {
		observed *observedJob
		desired  *batchv1.Job
	}{
		{&obs.master, master},
		{&obs.worker, resources.BuildWorkerJob(lt, r.Config, service.Spec.ClusterIP, log)},
	} {
		if target.observed.created {
			continue
		}
		var job *batchv1.Job
		if job, obs.problem, err = createOwned(ctx, r, lt, kindJob, target.desired, &batchv1.Job{}); obs.problem != nil || err != nil {
			return err
		}
		target.observed.created, target.observed.job = true, job
	}
	return nil
}

// deleteMasterWithoutWorker deletes the master Job of a test that fails before it
// ever had a worker Job. The master would wait for its workers forever.
//
// This is the only place that deletes a Job. A test that fails because its master
// pod does not start keeps the Job, so that the pod can be examined.
func (r *LocustTestReconciler) deleteMasterWithoutWorker(ctx context.Context, lt *locustv2.LocustTest, obs observation) error {
	if obs.problem == nil || !obs.problem.permanent || obs.worker.created {
		return nil
	}
	master := obs.master
	if master.job == nil || master.finished() != "" || master.deleted() || !metav1.IsControlledBy(master.job, lt) {
		return nil
	}

	err := r.Delete(ctx, master.job,
		client.PropagationPolicy(metav1.DeletePropagationBackground),
		client.Preconditions{UID: &master.job.UID})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete Job %s: %w", master.name, err)
	}
	r.Recorder.Event(lt, corev1.EventTypeNormal, "Deleted",
		fmt.Sprintf("Deleted Job %s, because the test failed before Job %s was created", master.name, obs.worker.name))
	logf.FromContext(ctx).Info("Deleted the master Job of a test without a worker Job", "name", master.name)
	return nil
}

// invalidTest is the problem of a test that the operator refuses to start.
func invalidTest(reason string, err error) *problem {
	return &problem{
		reason:    reason,
		message:   fmt.Sprintf("The test was not started: %s. %s", sanitise(err.Error()), msgRunAgain),
		permanent: true,
	}
}

// ensureMasterService creates the master Service unless the test has one, and returns
// it. The only state of the Service is its cluster IP, which the workers know. So it is
// also created again when it was deleted, if possible with the same IP. The test is
// then already running, and no problem with the Service can fail it. If the test was
// deleted too, nothing is created and nil is returned.
func (r *LocustTestReconciler) ensureMasterService(ctx context.Context, lt *locustv2.LocustTest, desired *corev1.Service, recreate bool) (*corev1.Service, *problem, error) {
	existing := &corev1.Service{}
	err := r.Get(ctx, client.ObjectKeyFromObject(desired), existing)
	if client.IgnoreNotFound(err) != nil {
		return nil, createFailed(kindService, desired.Name, err), fmt.Errorf("failed to get Service %s: %w", desired.Name, err)
	}
	if err == nil && metav1.IsControlledBy(existing, lt) {
		return existing, nil, nil
	}

	if recreate {
		// The deletion of the Service can be seen before that of its test
		current := &locustv2.LocustTest{}
		err = r.APIReader.Get(ctx, client.ObjectKeyFromObject(lt), current)
		if client.IgnoreNotFound(err) != nil {
			return nil, createFailed(kindService, desired.Name, err), fmt.Errorf("failed to get LocustTest %s: %w", lt.Name, err)
		}
		if err != nil || current.UID != lt.UID || !current.DeletionTimestamp.IsZero() {
			return nil, nil, nil
		}
	}

	service, blocked, err := createOwned(ctx, r, lt, kindService, desired, &corev1.Service{})
	if blocked != nil && desired.Spec.ClusterIP != "" &&
		(blocked.reason == locustv2.ReasonResourceInvalid || blocked.reason == locustv2.ReasonResourceForbidden || apierrors.IsBadRequest(err)) {
		// Another Service can have the IP by now, or a policy does not allow to choose
		// it. Some webhooks refuse with the code 400.
		desired.Spec.ClusterIP = ""
		service, blocked, err = createOwned(ctx, r, lt, kindService, desired, &corev1.Service{})
	}
	if blocked != nil && recreate {
		blocked.permanent = false
	}
	if err == nil && blocked == nil && recreate && service == desired {
		r.Recorder.Event(lt, corev1.EventTypeWarning, "ResourceDeleted",
			fmt.Sprintf("Service %s was deleted and has been created again", desired.Name))
	}
	return service, blocked, err
}

// createOwned creates a resource that belongs to the test. If the name is taken,
// it reads the holder into existing and returns it when it belongs to this test,
// which happens after a crash or with a stale cache. An object of anybody else is
// neither used nor deleted.
//
// A returned problem goes into the status. If the error is also set, the request
// is retried with backoff.
func createOwned[T client.Object](
	ctx context.Context,
	r *LocustTestReconciler,
	lt *locustv2.LocustTest,
	kind string,
	desired, existing T,
) (T, *problem, error) {
	log := logf.FromContext(ctx).WithValues("kind", kind, "name", desired.GetName())

	if err := controllerutil.SetControllerReference(lt, desired, r.Scheme); err != nil {
		log.Error(err, "Failed to set owner reference")
		return desired, nil, err
	}

	err := r.Create(ctx, desired)
	switch {
	case err == nil:
		r.Recorder.Event(lt, corev1.EventTypeNormal, "Created", fmt.Sprintf("Created %s %s", kind, desired.GetName()))
		log.Info("Created resource", "namespace", desired.GetNamespace())
		return desired, nil, nil

	case apierrors.IsAlreadyExists(err):
		if getErr := r.APIReader.Get(ctx, client.ObjectKeyFromObject(desired), existing); getErr != nil {
			return desired, createFailed(kind, desired.GetName(), getErr),
				fmt.Errorf("failed to get existing %s %s: %w", kind, desired.GetName(), getErr)
		}
		if metav1.IsControlledBy(existing, lt) {
			return existing, nil, nil
		}
		return existing, nameProblem(lt, existing, kind), nil

	case isInvalidField(err):
		return desired, &problem{
			reason:    locustv2.ReasonResourceInvalid,
			message:   rejectedMessage(kind, desired.GetName(), err),
			permanent: true,
		}, nil

	case apierrors.IsForbidden(err), apierrors.IsInvalid(err):
		return desired, &problem{
			reason:  locustv2.ReasonResourceForbidden,
			message: rejectedMessage(kind, desired.GetName(), err),
		}, err

	default:
		log.Error(err, "Failed to create resource")
		return desired, createFailed(kind, desired.GetName(), err), err
	}
}

// isInvalidField reports whether the API server's own validation refused a field
// of the object, which no retry can change. Admission policies and webhooks also
// answer "Invalid", but an administrator can change them, or what they check.
func isInvalidField(err error) bool {
	var refused apierrors.APIStatus
	if !apierrors.IsInvalid(err) || !errors.As(err, &refused) {
		return false
	}
	status := refused.Status()
	// A webhook can name fields too. The API server adds this prefix.
	if status.Details == nil || strings.HasPrefix(status.Message, "admission webhook ") {
		return false
	}
	return slices.ContainsFunc(status.Details.Causes, func(c metav1.StatusCause) bool { return c.Field != "" })
}

// createFailed describes a failure that may pass, such as a timeout or an admission
// webhook that does not answer.
func createFailed(kind, name string, err error) *problem {
	return &problem{
		reason:  locustv2.ReasonResourceCreateFailed,
		message: fmt.Sprintf("Failed to create %s %q, will try again: %s", kind, name, truncate(err.Error())),
	}
}

// nameProblem describes an object that has a name the test needs but does not
// belong to it.
func nameProblem(lt *locustv2.LocustTest, obj client.Object, kind string) *problem {
	owner := metav1.GetControllerOf(obj)

	// Two LocustTests cannot have the same name, so an owner with this name and
	// another UID no longer exists. Garbage collection will delete its objects.
	if owner != nil && owner.Name == lt.Name && isLocustTest(owner) {
		return &problem{
			reason: locustv2.ReasonWaitingForDeletion,
			message: fmt.Sprintf("Waiting for the deletion of %s %q, which belongs to an earlier LocustTest with the same name",
				kind, obj.GetName()),
		}
	}

	holder := "has no owner"
	if owner != nil {
		holder = "belongs to " + truncate(fmt.Sprintf("%s %q", owner.Kind, owner.Name))
	}
	if !obj.GetDeletionTimestamp().IsZero() {
		return &problem{
			reason:  locustv2.ReasonWaitingForDeletion,
			message: fmt.Sprintf("Waiting for the deletion of %s %q, which %s", kind, obj.GetName(), holder),
		}
	}
	return &problem{
		reason:    locustv2.ReasonNameConflict,
		message:   fmt.Sprintf("%s %q already exists and %s.", kind, obj.GetName(), holder),
		permanent: true,
		advice:    fmt.Sprintf("Create the LocustTest again under another name, or after that %s is gone.", kind),
	}
}

func isLocustTest(ref *metav1.OwnerReference) bool {
	gv, err := schema.ParseGroupVersion(ref.APIVersion)
	return err == nil && gv.Group == locustv2.GroupVersion.Group && ref.Kind == kindLocustTest
}

// rejectedMessage describes a create request that the API server refused.
func rejectedMessage(kind, name string, err error) string {
	return fmt.Sprintf("The API server rejected %s %q: %s", kind, name, truncate(err.Error()))
}
