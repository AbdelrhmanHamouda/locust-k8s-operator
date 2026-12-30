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
	"sync"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

const (
	finalizerName  = "locust.io/cleanup"
	kindJob        = "Job"
	kindService    = "Service"
	kindLocustTest = "LocustTest"

	// waitForDeletionInterval is how often to look for an object of an earlier
	// test that is being deleted. Its deletion event normally comes first.
	waitForDeletionInterval = 5 * time.Second

	// maxConcurrentReconciles is how many tests the operator works on at once. A
	// request that the API server answers slowly, for example because of an admission
	// webhook, then holds up only the tests that start in the same namespace, unless
	// they are so many that the operator works on nothing else.
	maxConcurrentReconciles = 10
)

// LocustTestReconciler reconciles a LocustTest object
type LocustTestReconciler struct {
	client.Client
	// APIReader reads from the API server. The cache behind Client can be behind,
	// so it is not enough to conclude that a Job does not exist.
	APIReader client.Reader
	Scheme    *runtime.Scheme
	Config    *config.OperatorConfig
	Recorder  record.EventRecorder

	// deletedJobs is filled by the Job and pod watches. Its zero value is ready to use.
	deletedJobs deletedJobs

	// starting has a *sync.Mutex for each namespace, see lockNamespace. Its zero value
	// is ready to use.
	starting sync.Map
}

// +kubebuilder:rbac:groups=locust.io,resources=locusttests,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=locust.io,resources=locusttests/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=locust.io,resources=locusttests/finalizers,verbs=update
// +kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;patch;delete
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch

// Reconcile handles LocustTest CR events.
// It observes the test's Jobs, creates what has not been created yet and writes
// the status that nextStatus derives from the observation. Jobs are created once:
// a Job that disappears fails the test instead of running the load again. The only
// change to a Job is to start workers that wait for the master.
// On update: NO-OP by design (tests are immutable). Only an edit between the
// creation of the two Jobs matters: it fails the test.
// On deletion: Finalizer emits log + Event, then cleanup via owner references.
func (r *LocustTestReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	// Fetch the LocustTest CR
	locustTest := &locustv2.LocustTest{}
	if err := r.Get(ctx, req.NamespacedName, locustTest); err != nil {
		if apierrors.IsNotFound(err) {
			// CR deleted - nothing to do (cleanup via owner references)
			log.V(1).Info("LocustTest not found, likely deleted")
			r.deletedJobs.forget(req.NamespacedName)
			return ctrl.Result{}, nil
		}
		log.Error(err, "Failed to fetch LocustTest")
		return ctrl.Result{}, err
	}

	// Handle deletion: finalizer ensures visible logs and events
	if !locustTest.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(locustTest, finalizerName) {
			log.Info("LocustTest deleted, cleaning up resources via owner references",
				"name", locustTest.Name,
				"namespace", locustTest.Namespace)
			r.Recorder.Event(locustTest, corev1.EventTypeNormal, "Deleting",
				"LocustTest and owned resources being cleaned up")
			if err := r.patchFinalizers(ctx, locustTest, controllerutil.RemoveFinalizer); err != nil {
				log.Error(err, "Failed to remove finalizer")
				return ctrl.Result{}, fmt.Errorf("failed to remove finalizer: %w", err)
			}
		}
		return ctrl.Result{}, nil
	}

	// Add finalizer on first reconcile if not present. A test that cannot be decoded
	// gets no resources, and the webhook would refuse the change.
	if locustTest.DecodeError == "" && !controllerutil.ContainsFinalizer(locustTest, finalizerName) {
		if err := r.patchFinalizers(ctx, locustTest, controllerutil.AddFinalizer); err != nil {
			log.Error(err, "Failed to add finalizer")
			return ctrl.Result{}, fmt.Errorf("failed to add finalizer: %w", err)
		}
	}

	// Initialize status on first reconcile
	if locustTest.Status.Phase == "" {
		if err := r.updateStatus(ctx, locustTest, observation{now: metav1.Now()}); err != nil {
			log.Error(err, "Failed to initialize status")
			return ctrl.Result{}, fmt.Errorf("failed to initialize status: %w", err)
		}
	}

	// A finished test never changes again, whatever happens to its resources
	if isTerminal(locustTest.Status.Phase) {
		r.deletedJobs.forget(req.NamespacedName)
		return ctrl.Result{}, nil
	}

	// A cached LocustTest may be older than the Jobs this operator created for
	// it. Read the current one before deciding that a Job still has to be created,
	// or that waiting workers still have to be started.
	if locustTest.Status.Phase == locustv2.PhasePending {
		// Before the check, because the test can be deleted while it waits here
		defer r.lockNamespace(req.Namespace)()

		current := &locustv2.LocustTest{}
		if err := r.APIReader.Get(ctx, req.NamespacedName, current); err != nil {
			return ctrl.Result{}, client.IgnoreNotFound(err)
		}
		if current.UID != locustTest.UID || !current.DeletionTimestamp.IsZero() || isTerminal(current.Status.Phase) {
			// The watch event for this change is still to come
			return ctrl.Result{}, nil
		}
		locustTest = current
	}

	return r.reconcileTest(ctx, locustTest)
}

// lockNamespace waits until no other test of the namespace is getting its Service and
// its Jobs, and returns the function that lets the next one in. Two tests that share a
// quota could otherwise get only a master Job each, and wait for workers forever.
//
// It blocks, because a reconcile that ends without an error resets the backoff. A test
// that a quota refuses would then ask the API server again and again.
func (r *LocustTestReconciler) lockNamespace(namespace string) (unlock func()) {
	lock, _ := r.starting.LoadOrStore(namespace, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

// reconcileTest moves an unfinished test forward: observe, create, record.
func (r *LocustTestReconciler) reconcileTest(ctx context.Context, lt *locustv2.LocustTest) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	obs, err := r.observeJobs(ctx, lt)
	if err != nil {
		log.Error(err, "Failed to read the Jobs of the test")
		return ctrl.Result{}, err
	}
	held := obs.worker.heldBack() && !obs.worker.gone
	if held {
		// The cached Job may be from before the workers were started
		if obs.worker.job, err = r.currentWorkerJob(ctx, obs.worker.job); err != nil {
			return ctrl.Result{}, err
		}
	}
	if obs.worker.missing() && (held || lt.Status.StartTime == nil) {
		// Its deletion event will say whether the workers were started
		return ctrl.Result{RequeueAfter: missingJobGracePeriod}, nil
	}

	// Create nothing for a test that has ended, or may have: a worker Job without
	// its master Job would be of no use.
	jobMissing := obs.master.missing() || obs.worker.missing()
	_, ended := decideOutcome(lt, obs)
	var resourceErr error
	if !ended && !jobMissing && obs.problem == nil {
		resourceErr = r.createMissing(ctx, lt, &obs)
	}

	var pods testPods
	var podsRequeue time.Duration
	if obs.master.created {
		pods = obs.listPods(ctx, r.Client, client.InNamespace(lt.Namespace), client.MatchingLabels{resources.LabelTestName: lt.Name})
		r.deletedJobs.addMasterPod(client.ObjectKeyFromObject(lt), obs.master, &pods)
		if obs.masterStop = pods.masterStop(obs.now); obs.masterStop != nil {
			obs.stopped = obs.masterStop.why
		} else {
			obs.stopped = r.deletedJobs.whyStopped(client.ObjectKeyFromObject(lt), obs.master)
		}
		health, requeueAfter := checkPodHealth(ctx, lt, obs, pods)
		obs.pods, podsRequeue = &health, requeueAfter
	}
	_, ended = decideOutcome(lt, obs)
	var startupRequeue time.Duration
	if ended {
		obs.masterExit, err = r.findMasterExit(ctx, lt, obs, pods)
		if errors.Is(err, errPodEventPending) {
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		if err != nil && obs.master.finished() != "" && thresholds.LimitsOf(obs.master.job) != nil {
			// An entrypoint of the image can hide the exit code of Locust. Then only the
			// result in the pod says that a limit was exceeded.
			return ctrl.Result{}, fmt.Errorf("failed to read the results of the test: %w", err)
		}
	} else if resourceErr == nil && obs.problem == nil && obs.worker.heldBack() {
		startupRequeue, resourceErr = r.startWaitingWorkers(ctx, lt, &obs, pods)
	}

	// Before the status, because a finished test is not looked at again
	if err := r.deleteMasterWithoutWorker(ctx, lt, obs); err != nil {
		log.Error(err, "Failed to delete the master Job")
		return ctrl.Result{}, err
	}

	if err := r.updateStatus(ctx, lt, obs); err != nil {
		log.Error(err, "Failed to update status")
		return ctrl.Result{}, errors.Join(resourceErr, fmt.Errorf("failed to update status: %w", err))
	}
	if isTerminal(lt.Status.Phase) {
		r.deletedJobs.forget(client.ObjectKeyFromObject(lt))
		return ctrl.Result{}, nil
	}
	if resourceErr != nil {
		// Returning the error retries with exponential backoff
		return ctrl.Result{}, resourceErr
	}

	switch {
	case obs.problem != nil:
		return ctrl.Result{RequeueAfter: waitForDeletionInterval}, nil
	case jobMissing:
		return ctrl.Result{RequeueAfter: missingJobGracePeriod}, nil
	default:
		// Set while pods are in their startup grace period, while workers wait for the
		// master, and while the master pod is being stopped
		requeue := earliest(podsRequeue, startupRequeue)
		if obs.masterStop != nil {
			requeue = earliest(requeue, obs.masterStop.left)
		}
		return ctrl.Result{RequeueAfter: requeue}, nil
	}
}

// earliest returns the shorter of two delays, where 0 means none.
func earliest(a, b time.Duration) time.Duration {
	if a == 0 || b == 0 {
		return max(a, b)
	}
	return min(a, b)
}

// patchFinalizers applies mutate to the operator's finalizer and sends only the
// metadata change. A full Update would write empty structs such as
// "resources: {}" back into the spec and bump the generation of a CR nobody
// edited. A merge patch replaces the whole finalizer list, so the optimistic
// lock is needed to keep finalizers other controllers add at the same time.
func (r *LocustTestReconciler) patchFinalizers(
	ctx context.Context,
	lt *locustv2.LocustTest,
	mutate func(client.Object, string) bool,
) error {
	patch := client.MergeFromWithOptions(lt.DeepCopy(), client.MergeFromWithOptimisticLock{})
	mutate(lt, finalizerName)
	return r.Patch(ctx, lt, patch)
}

// mapPodToLocustTest maps a Pod event to the test that the pod's label names. The
// cache holds only pods with this label. If there is no such test, the reconcile
// finds nothing and ends.
func mapPodToLocustTest(_ context.Context, pod client.Object) []reconcile.Request {
	return []reconcile.Request{{NamespacedName: client.ObjectKey{
		Namespace: pod.GetNamespace(),
		Name:      pod.GetLabels()[resources.LabelTestName],
	}}}
}

// replacedPredicate lets an update through when it brings another object with the
// same name. After a lost watch, a deletion and a creation arrive as one update,
// and both objects can have the same generation.
var replacedPredicate = predicate.Funcs{
	CreateFunc:  func(event.CreateEvent) bool { return false },
	DeleteFunc:  func(event.DeleteEvent) bool { return false },
	GenericFunc: func(event.GenericEvent) bool { return false },
	UpdateFunc: func(e event.UpdateEvent) bool {
		return e.ObjectOld != nil && e.ObjectNew != nil && e.ObjectOld.GetUID() != e.ObjectNew.GetUID()
	},
}

// SetupWithManager sets up the controller with the Manager.
func (r *LocustTestReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		// Ignore the operator's own status writes. Without this, a server message
		// that differs on every attempt would bypass the retry backoff.
		For(&locustv2.LocustTest{}, builder.WithPredicates(predicate.Or(
			predicate.GenerationChangedPredicate{}, replacedPredicate))).
		// Watch owned Jobs for status updates. The predicate lets every event
		// through; it keeps the last state of a deleted Job before the reconcile
		// that needs it is queued.
		Owns(&batchv1.Job{}, builder.WithPredicates(predicate.Funcs{
			DeleteFunc: func(e event.DeleteEvent) bool {
				r.deletedJobs.record(e)
				return true
			},
		})).
		Owns(&corev1.Service{}). // Watch owned Services
		Watches(                 // Watch pods via custom mapping (pods are owned by Jobs, not LocustTest)
			&corev1.Pod{},
			handler.EnqueueRequestsFromMapFunc(mapPodToLocustTest),
			builder.WithPredicates(predicate.Funcs{
				CreateFunc: func(e event.CreateEvent) bool { // also for each pod after a restart
					r.deletedJobs.recordStop(e.Object)
					return true
				},
				UpdateFunc: func(e event.UpdateEvent) bool {
					r.deletedJobs.recordStop(e.ObjectNew)
					return true
				},
				DeleteFunc: func(e event.DeleteEvent) bool {
					r.deletedJobs.recordPod(e)
					return true
				},
			}),
		).
		Named("locusttest").
		WithOptions(controller.Options{MaxConcurrentReconciles: maxConcurrentReconciles}).
		Complete(r)
}
