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
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
)

// newTestScheme creates a scheme with all required types registered.
func newTestScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	_ = locustv2.AddToScheme(scheme)
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	return scheme
}

// newTestReconciler creates a reconciler with a fake client for testing.
func newTestReconciler(objs ...client.Object) (*LocustTestReconciler, *record.FakeRecorder) {
	scheme := newTestScheme()
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objs...).
		WithStatusSubresource(&locustv2.LocustTest{}).
		Build()
	recorder := record.NewFakeRecorder(20)

	return &LocustTestReconciler{
		Client:    fakeClient,
		APIReader: fakeClient,
		Scheme:    scheme,
		Config:    newTestOperatorConfig(),
		Recorder:  recorder,
	}, recorder
}

// newTestOperatorConfig creates a test operator configuration.
func newTestOperatorConfig() *config.OperatorConfig {
	resources := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("250m"), corev1.ResourceMemory: resource.MustParse("128Mi")},
		Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1000m"), corev1.ResourceMemory: resource.MustParse("1024Mi")},
	}
	return &config.OperatorConfig{
		MasterResources: resources,
		WorkerResources: resources,

		MetricsExporterImage:      "containersol/locust_exporter:v0.5.0",
		MetricsExporterPort:       9646,
		MetricsExporterPullPolicy: "Always",
		MetricsExporterResources:  resources,

		KafkaBootstrapServers: "localhost:9092",
		KafkaSecurityEnabled:  false,
	}
}

// collectEvents returns and removes the recorder's buffered events.
func collectEvents(recorder *record.FakeRecorder) []string {
	var events []string
	for {
		select {
		case event := <-recorder.Events:
			events = append(events, event)
		default:
			return events
		}
	}
}

// assertNoResourceDeletedEvent drains every buffered event and fails if any of
// them reports an external deletion. Draining all of them matters: a single
// non-blocking read inspects only the first buffered event and would miss a
// ResourceDeleted queued behind an unrelated one.
func assertNoResourceDeletedEvent(t *testing.T, recorder *record.FakeRecorder, msg string) {
	t.Helper()
	for _, event := range collectEvents(recorder) {
		assert.NotContains(t, event, "ResourceDeleted", msg)
	}
}

// newTestLocustTestCR creates a test LocustTest CR.
func newTestLocustTestCR(name, namespace string) *locustv2.LocustTest {
	return &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:       name,
			Namespace:  namespace,
			Generation: 1,
			UID:        "test-uid-12345",
		},
		Spec: locustv2.LocustTestSpec{
			Image: "locustio/locust:latest",
			Master: locustv2.MasterSpec{
				Command: "locust -f /lotest/src/test.py",
			},
			Worker: locustv2.WorkerSpec{
				Command:  "locust -f /lotest/src/test.py",
				Replicas: 3,
			},
			TestFiles: &locustv2.TestFilesConfig{
				ConfigMapRef: "test-configmap",
			},
		},
	}
}

func TestReconcile_NotFound(t *testing.T) {
	reconciler, _ := newTestReconciler()
	reconciler.deletedJobs.lookup(types.NamespacedName{Namespace: "default", Name: "nonexistent"}, "uid", "nonexistent-master", time.Now())

	result, err := reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "nonexistent",
			Namespace: "default",
		},
	})

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.Empty(t, reconciler.deletedJobs.jobs, "memory is freed when the test is gone")
}

func TestReconcile_CreateResources(t *testing.T) {
	lt := newTestLocustTestCR("my-test", "default")
	reconciler, recorder := newTestReconciler(lt)

	result, err := reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "my-test",
			Namespace: "default",
		},
	})

	assert.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)

	// Verify Service created
	svc := &corev1.Service{}
	err = reconciler.Get(context.Background(), types.NamespacedName{
		Name:      "my-test-master",
		Namespace: "default",
	}, svc)
	assert.NoError(t, err)
	assert.Equal(t, "my-test-master", svc.Name)

	// Verify master Job created
	masterJob := &batchv1.Job{}
	err = reconciler.Get(context.Background(), types.NamespacedName{
		Name:      "my-test-master",
		Namespace: "default",
	}, masterJob)
	assert.NoError(t, err)

	// Verify worker Job created
	workerJob := &batchv1.Job{}
	err = reconciler.Get(context.Background(), types.NamespacedName{
		Name:      "my-test-worker",
		Namespace: "default",
	}, workerJob)
	assert.NoError(t, err)

	// Verify events recorded (3 resources created, then the test started)
	assert.Equal(t, []string{
		"Normal Created Created Service my-test-master",
		"Normal Created Created Job my-test-master",
		"Normal Created Created Job my-test-worker",
		"Normal TestStarted Load test execution started",
	}, collectEvents(recorder))
}

func TestReconcile_OwnerReferences(t *testing.T) {
	lt := newTestLocustTestCR("my-test", "default")
	reconciler, _ := newTestReconciler(lt)
	_, err := reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
	require.NoError(t, err)

	want := []metav1.OwnerReference{{
		APIVersion:         "locust.io/v2",
		Kind:               "LocustTest",
		Name:               "my-test",
		UID:                lt.UID,
		Controller:         ptr.To(true),
		BlockOwnerDeletion: ptr.To(true),
	}}
	for _, tt := range []struct {
		name     string
		resource client.Object
	}{
		{"my-test-master", &corev1.Service{}},
		{"my-test-master", &batchv1.Job{}},
		{"my-test-worker", &batchv1.Job{}},
	} {
		require.NoError(t, reconciler.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: tt.name}, tt.resource))
		assert.Equal(t, want, tt.resource.GetOwnerReferences(), "%T %s", tt.resource, tt.name)
	}
}

// errorClient is a fake client that returns errors for testing error paths.
type errorClient struct {
	client.Client
	getError    error
	createError error
}

func (e *errorClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if e.getError != nil {
		return e.getError
	}
	return e.Client.Get(ctx, key, obj, opts...)
}

func (e *errorClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if e.createError != nil {
		return e.createError
	}
	return e.Client.Create(ctx, obj, opts...)
}

func TestReconcile_GetError(t *testing.T) {
	reconciler, _ := newTestReconciler()

	// Wrap with error client that returns an error on Get
	reconciler.Client = &errorClient{
		Client:   reconciler.Client,
		getError: apierrors.NewInternalError(fmt.Errorf("internal server error")),
	}

	result, err := reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "test",
			Namespace: "default",
		},
	})

	assert.Error(t, err)
	assert.Equal(t, ctrl.Result{}, result)
}

// sequentialErrorClient returns error only after N successful creates
type sequentialErrorClient struct {
	client.Client
	createCount      int
	errorAfterCreate int
	createError      error
}

func (s *sequentialErrorClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	s.createCount++
	if s.createCount > s.errorAfterCreate {
		return s.createError
	}
	return s.Client.Create(ctx, obj, opts...)
}

func TestCreateResource_SetControllerReferenceError(t *testing.T) {
	// Create a LocustTest without a UID - this causes SetControllerReference to fail
	lt := &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "no-uid-test",
			Namespace:  "default",
			Generation: 1,
			// UID intentionally not set
		},
		Spec: locustv2.LocustTestSpec{
			Image: "locustio/locust:latest",
			Master: locustv2.MasterSpec{
				Command: "locust -f /lotest/src/test.py",
			},
			Worker: locustv2.WorkerSpec{
				Command:  "locust -f /lotest/src/test.py",
				Replicas: 1,
			},
			TestFiles: &locustv2.TestFilesConfig{
				ConfigMapRef: "test-configmap",
			},
		},
	}

	// Use a scheme without LocustTest to cause SetControllerReference to fail
	badScheme := runtime.NewScheme()
	_ = batchv1.AddToScheme(badScheme)
	_ = corev1.AddToScheme(badScheme)
	// Note: NOT adding locustv2 to scheme

	fakeClient := fake.NewClientBuilder().
		WithScheme(badScheme).
		Build()
	recorder := record.NewFakeRecorder(10)

	reconciler := &LocustTestReconciler{
		Client:    fakeClient,
		APIReader: fakeClient,
		Scheme:    badScheme,
		Config:    newTestOperatorConfig(),
		Recorder:  recorder,
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-svc",
			Namespace: "default",
		},
	}

	_, _, err := createOwned(context.Background(), reconciler, lt, kindService, svc, &corev1.Service{})
	assert.Error(t, err)
}

// Regression test for the recovery loop with dotted CR names: resources are
// created via resources.NodeName (dots replaced with dashes), so the existence
// checks must look them up by the same sanitized name. Before the fix,
// the check used the raw CR name, saw NotFound on every reconcile, and reset a
// healthy Running test to Pending forever.
func TestReconcile_DottedName_NoSpuriousRecovery(t *testing.T) {
	lt := newTestLocustTestCR("my-test.v2", "default")
	reconciler, recorder := newTestReconciler(lt)
	ctx := context.Background()

	// First reconcile - creates resources and transitions to Running
	_, err := reconciler.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "my-test.v2",
			Namespace: "default",
		},
	})
	require.NoError(t, err)

	// Resources are created under the sanitized name
	masterService := &corev1.Service{}
	err = reconciler.Get(ctx, types.NamespacedName{
		Name:      "my-test-v2-master",
		Namespace: "default",
	}, masterService)
	require.NoError(t, err, "master Service should exist under the sanitized name")

	// Drain creation events from first reconcile
	collectEvents(recorder)

	// Mark the Jobs as actively running so status derivation keeps Running
	for _, jobName := range []string{"my-test-v2-master", "my-test-v2-worker"} {
		job := &batchv1.Job{}
		err = reconciler.Get(ctx, types.NamespacedName{
			Name:      jobName,
			Namespace: "default",
		}, job)
		require.NoError(t, err, "Job should exist under the sanitized name")
		job.Status.Active = 1
		require.NoError(t, reconciler.Status().Update(ctx, job))
		require.NoError(t, reconciler.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, job))
		require.Equal(t, int32(1), job.Status.Active, "job Active status must persist in fake client")
	}

	// Second reconcile - resources exist, so no recovery must be triggered
	result, err := reconciler.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "my-test.v2",
			Namespace: "default",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), result.RequeueAfter, "healthy test should not trigger recovery requeue")

	assertNoResourceDeletedEvent(t, recorder,
		"healthy dotted-name test must not be treated as externally deleted")

	// Phase must remain Running, not be reset to Pending
	err = reconciler.Get(ctx, types.NamespacedName{
		Name:      "my-test.v2",
		Namespace: "default",
	}, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase,
		"Phase must stay Running; before the fix it thrashed to Pending on every reconcile")
}

// getErrorForTypeClient returns a fixed error from Get for one object type and
// delegates every other Get to the wrapped client. This isolates a failure on
// the owned-resource existence checks without breaking the initial LocustTest
// fetch that Reconcile performs first.
type getErrorForTypeClient struct {
	client.Client
	failOn client.Object // matched by concrete Go type
	err    error
}

func (g *getErrorForTypeClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if fmt.Sprintf("%T", obj) == fmt.Sprintf("%T", g.failOn) {
		return g.err
	}
	return g.Client.Get(ctx, key, obj, opts...)
}

// A transient API failure while checking whether owned resources still exist
// must surface as a reconcile error so controller-runtime retries with backoff.
// Only NotFound means "externally deleted"; treating any other error the same
// way would fail a healthy Running test every time the API server hiccups.
func TestReconcile_ResourceCheckTransientError_DoesNotTriggerRecovery(t *testing.T) {
	for _, tt := range []struct {
		name   string
		failOn client.Object
	}{
		{name: "master Service Get fails", failOn: &corev1.Service{}},
		{name: "Job Get fails", failOn: &batchv1.Job{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lt := newTestLocustTestCR("transient-test", "default")
			lt.Finalizers = []string{finalizerName}
			lt.Status.Phase = locustv2.PhaseRunning
			lt.Status.ObservedGeneration = lt.Generation
			lt.Status.ExpectedWorkers = lt.Spec.Worker.Replicas

			// Seed every owned resource so the existence checks run to the point
			// the injected error fires.
			owned := append([]client.Object{lt}, ownedResources(t, lt)...)

			scheme := newTestScheme()
			fakeClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(owned...).
				WithStatusSubresource(&locustv2.LocustTest{}).
				Build()
			recorder := record.NewFakeRecorder(10)

			reconciler := &LocustTestReconciler{
				Client: &getErrorForTypeClient{
					Client: fakeClient,
					failOn: tt.failOn,
					err:    apierrors.NewServiceUnavailable("etcd leader election in progress"),
				},
				Scheme:   scheme,
				Config:   newTestOperatorConfig(),
				Recorder: recorder,
			}

			ctx := context.Background()
			result, err := reconciler.Reconcile(ctx, ctrl.Request{
				NamespacedName: types.NamespacedName{
					Name:      "transient-test",
					Namespace: "default",
				},
			})

			require.Error(t, err, "a non-NotFound Get error must be returned so the request is retried")
			assert.Equal(t, ctrl.Result{}, result, "returning an error is the retry signal; no RequeueAfter")

			assertNoResourceDeletedEvent(t, recorder,
				"a transient API error is not an external deletion")

			// Phase must be untouched
			updated := &locustv2.LocustTest{}
			require.NoError(t, fakeClient.Get(ctx, types.NamespacedName{
				Name:      "transient-test",
				Namespace: "default",
			}, updated))
			assert.Equal(t, locustv2.PhaseRunning, updated.Status.Phase,
				"Phase must stay Running when the existence check could not be completed")
		})
	}
}

// conflictOnUpdateClient wraps a client.Client and returns 409 Conflict errors
// on the first N Status().Update() calls, then delegates to the real client.
type conflictOnUpdateClient struct {
	client.Client
	conflictCount int // number of conflicts to return before succeeding
	updateCalls   int // tracks total Status().Update() calls
}

func (c *conflictOnUpdateClient) Status() client.SubResourceWriter {
	return &conflictStatusWriter{
		SubResourceWriter: c.Client.Status(),
		parent:            c,
	}
}

type conflictStatusWriter struct {
	client.SubResourceWriter
	parent *conflictOnUpdateClient
}

func (w *conflictStatusWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	w.parent.updateCalls++
	if w.parent.updateCalls <= w.parent.conflictCount {
		return apierrors.NewConflict(
			schema.GroupResource{Group: "locust.io", Resource: "locusttests"},
			obj.GetName(),
			fmt.Errorf("the object has been modified"),
		)
	}
	return w.SubResourceWriter.Update(ctx, obj, opts...)
}

func TestUpdateStatus_RetryOnConflict(t *testing.T) {
	lt := newTestLocustTestCR("conflict-test", "default")
	// Pre-set Phase to Pending so the initial status update is skipped
	lt.Status.Phase = locustv2.PhasePending
	lt.Status.ExpectedWorkers = lt.Spec.Worker.Replicas

	reconciler, _ := newTestReconciler(lt)
	cc := &conflictOnUpdateClient{
		Client:        reconciler.Client,
		conflictCount: 1, // fail once, succeed on second attempt
	}
	reconciler.Client = cc

	result, err := reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "conflict-test",
			Namespace: "default",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.Equal(t, 2, cc.updateCalls, "Expected 1 conflict + 1 successful update")

	// Verify status was correctly set despite the conflict
	err = cc.Get(context.Background(), types.NamespacedName{
		Name:      "conflict-test",
		Namespace: "default",
	}, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, lt.Status.Phase)
}

func TestReconcile_FinalizerDeletion(t *testing.T) {
	lt := newTestLocustTestCR("finalizer-del", "default")
	reconciler, recorder := newTestReconciler(lt)
	ctx := context.Background()

	// First reconcile — adds finalizer and creates resources
	_, err := reconciler.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "finalizer-del",
			Namespace: "default",
		},
	})
	require.NoError(t, err)

	// Drain the events of the first reconcile
	collectEvents(recorder)

	// Delete the CR (sets DeletionTimestamp, finalizer keeps it alive)
	updated := &locustv2.LocustTest{}
	err = reconciler.Get(ctx, types.NamespacedName{
		Name:      "finalizer-del",
		Namespace: "default",
	}, updated)
	require.NoError(t, err)
	err = reconciler.Delete(ctx, updated)
	require.NoError(t, err)

	// Second reconcile — should remove finalizer and emit Deleting event
	_, err = reconciler.Reconcile(ctx, ctrl.Request{
		NamespacedName: types.NamespacedName{
			Name:      "finalizer-del",
			Namespace: "default",
		},
	})
	require.NoError(t, err)

	// Verify "Deleting" event was emitted
	deletingEventFound := false
	for {
		select {
		case event := <-recorder.Events:
			if strings.Contains(event, "Deleting") {
				deletingEventFound = true
			}
		default:
			goto done
		}
	}
done:
	assert.True(t, deletingEventFound, "Expected 'Deleting' event after finalizer removal")

	// Verify the CR is gone (finalizer removed allows deletion)
	err = reconciler.Get(ctx, types.NamespacedName{
		Name:      "finalizer-del",
		Namespace: "default",
	}, &locustv2.LocustTest{})
	assert.True(t, apierrors.IsNotFound(err), "CR should be deleted after finalizer removal")
}

// staleReadClient returns the object as it was before another controller added
// its finalizer, as a lagging cache would.
type staleReadClient struct {
	client.Client
	stale *locustv2.LocustTest
}

func (c *staleReadClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if lt, ok := obj.(*locustv2.LocustTest); ok {
		c.stale.DeepCopyInto(lt)
		return nil
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

func TestReconcile_FinalizerPatchKeepsConcurrentFinalizer(t *testing.T) {
	const otherFinalizer = "example.com/other"
	key := types.NamespacedName{Name: "finalizer-race", Namespace: "default"}

	tests := []struct {
		name       string
		finalizers []string
		deleted    bool
	}{
		{name: "adding"},
		{name: "removing", finalizers: []string{finalizerName}, deleted: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := newTestLocustTestCR(key.Name, key.Namespace)
			lt.Finalizers = tt.finalizers
			reconciler, _ := newTestReconciler(lt)
			ctx := context.Background()

			current := &locustv2.LocustTest{}
			require.NoError(t, reconciler.Get(ctx, key, current))
			stale := current.DeepCopy()

			// Another controller adds its finalizer after our read
			current.Finalizers = append(current.Finalizers, otherFinalizer)
			require.NoError(t, reconciler.Update(ctx, current))
			if tt.deleted {
				now := metav1.Now()
				stale.DeletionTimestamp = &now
			}

			realClient := reconciler.Client
			reconciler.Client = &staleReadClient{Client: realClient, stale: stale}
			_, err := reconciler.Reconcile(ctx, ctrl.Request{NamespacedName: key})
			require.Error(t, err)
			assert.True(t, apierrors.IsConflict(err), "a stale read must conflict and be retried, got: %v", err)

			require.NoError(t, realClient.Get(ctx, key, current))
			assert.Contains(t, current.Finalizers, otherFinalizer)
		})
	}
}

func TestMapPodToLocustTest(t *testing.T) {
	ofJob := metav1.OwnerReference{APIVersion: "batch/v1", Kind: "Job", Name: "my-test-master"}
	ofReplicaSet := metav1.OwnerReference{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "my-test-master"}
	ofTest := metav1.OwnerReference{APIVersion: "locust.io/v2", Kind: "LocustTest", Name: "my-test"}

	for _, tt := range []struct {
		name       string
		podOwners  []metav1.OwnerReference
		jobOwners  []metav1.OwnerReference
		jobDeleted bool
		found      bool
	}{
		{name: "pod of a test", podOwners: []metav1.OwnerReference{ofJob}, jobOwners: []metav1.OwnerReference{ofTest}, found: true},
		{name: "pod with two owners", podOwners: []metav1.OwnerReference{ofReplicaSet, ofJob}, jobOwners: []metav1.OwnerReference{ofTest}, found: true},
		{name: "pod without an owner", jobOwners: []metav1.OwnerReference{ofTest}},
		{name: "pod of a ReplicaSet", podOwners: []metav1.OwnerReference{ofReplicaSet}, jobOwners: []metav1.OwnerReference{ofTest}},
		{name: "pod of a Job that belongs to no test", podOwners: []metav1.OwnerReference{ofJob}},
		{name: "pod of a deleted Job", podOwners: []metav1.OwnerReference{ofJob}, jobDeleted: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var objects []client.Object
			if !tt.jobDeleted {
				objects = append(objects, &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
					Name: "my-test-master", Namespace: "load-tests", OwnerReferences: tt.jobOwners}})
			}
			reconciler, _ := newTestReconciler(objects...)

			requests := reconciler.mapPodToLocustTest(t.Context(), &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
				Name: "my-test-master-abc12", Namespace: "load-tests", OwnerReferences: tt.podOwners}})

			var want []ctrl.Request
			if tt.found {
				want = []ctrl.Request{{NamespacedName: types.NamespacedName{Namespace: "load-tests", Name: "my-test"}}}
			}
			assert.Equal(t, want, requests)
		})
	}
}
