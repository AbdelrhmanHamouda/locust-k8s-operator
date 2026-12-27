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

func TestReconcile_CreatesOwnedResources(t *testing.T) {
	lt := newTestLocustTestCR("my-test", "default")
	reconciler, recorder := newTestReconciler(lt)
	result, err := reconciler.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.Equal(t, []string{
		"Normal Created Created Service my-test-master",
		"Normal Created Created Job my-test-master",
		"Normal Created Created Job my-test-worker",
		"Normal TestStarted Load test execution started",
	}, collectEvents(recorder))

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

// The dots in the name of a test become dashes in the names of its resources. The
// operator has to look for them under the names it created them with.
func TestReconcile_DottedNameFindsItsResources(t *testing.T) {
	lt := newTestLocustTestCR("my-test.v2", "default")
	reconciler, recorder := newTestReconciler(lt)
	_, _, err := reconcileOnce(t, reconciler, lt)
	require.NoError(t, err)
	assert.Contains(t, collectEvents(recorder), "Normal Created Created Service my-test-v2-master")
	jobs := jobUIDsByName(t, reconciler)
	assert.Len(t, jobs, 2)
	assert.Contains(t, jobs, "my-test-v2-master")
	assert.Contains(t, jobs, "my-test-v2-worker")

	current, result, err := reconcileOnce(t, reconciler, lt)
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Empty(t, collectEvents(recorder), "nothing is missing")
}

// Only NotFound says that a resource is gone. Any other error is returned, so that
// the request is retried, and must not fail a running test.
func TestReconcile_ErrorWhileReadingResources(t *testing.T) {
	for _, failOn := range []client.Object{&corev1.Service{}, &batchv1.Job{}} {
		t.Run(fmt.Sprintf("%T", failOn), func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			reconciler, recorder := newTestReconciler(append(ownedResources(t, lt), lt)...)
			unavailable := apierrors.NewServiceUnavailable("etcd leader election in progress")
			reconciler.Client = &getErrorForTypeClient{Client: reconciler.Client, failOn: failOn, err: unavailable}

			current, result, err := reconcileOnce(t, reconciler, lt)
			require.ErrorIs(t, err, unavailable)
			assert.Equal(t, ctrl.Result{}, result)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			for _, event := range collectEvents(recorder) {
				assert.NotContains(t, event, "ResourceDeleted")
			}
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

	assert.Equal(t, []string{"Normal Deleting LocustTest and owned resources being cleaned up"}, collectEvents(recorder))

	// Verify the CR is gone (finalizer removed allows deletion)
	err = reconciler.Get(ctx, types.NamespacedName{
		Name:      "finalizer-del",
		Namespace: "default",
	}, &locustv2.LocustTest{})
	assert.True(t, apierrors.IsNotFound(err), "CR should be deleted after finalizer removal")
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
			reconciler.Client = &laggingCache{Client: realClient, oldTest: stale}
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
