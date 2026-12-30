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
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"k8s.io/client-go/tools/record"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

// These tests cover what the operator does when a Job is not where it expects
// it. The API server is a fake client; the cache in front of it can lag behind.

// laggingCache is a client whose reads can be out of date. Writes go through.
type laggingCache struct {
	client.Client
	unseenJobs bool                       // Jobs were created, but not seen yet
	oldTest    *locustv2.LocustTest       // returned instead of the current one
	oldJobs    map[types.UID]*batchv1.Job // returned instead of nothing, by UID
}

func (c *laggingCache) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	switch o := obj.(type) {
	case *locustv2.LocustTest:
		if c.oldTest != nil {
			c.oldTest.DeepCopyInto(o)
			return nil
		}
	case *batchv1.Job:
		if c.unseenJobs {
			return apierrors.NewNotFound(schema.GroupResource{Group: "batch", Resource: "jobs"}, key.Name)
		}
		for _, job := range c.oldJobs {
			if client.ObjectKeyFromObject(job) == key {
				job.DeepCopyInto(o)
				return nil
			}
		}
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

func keyOf(obj client.Object) types.NamespacedName { return client.ObjectKeyFromObject(obj) }

// ownedResources returns the master Service, master Job and worker Job of a
// test, as the operator creates them. The Jobs get UIDs, as the API server
// would set them.
func ownedResources(t *testing.T, lt *locustv2.LocustTest) []client.Object {
	t.Helper()
	cfg := newTestOperatorConfig()
	master, err := resources.BuildMasterJob(lt, cfg, logr.Discard())
	require.NoError(t, err)
	service := resources.BuildMasterService(lt, cfg)
	worker := resources.BuildWorkerJob(lt, cfg, "", logr.Discard())
	master.UID, worker.UID = lt.UID+"-master", lt.UID+"-worker"
	objs := []client.Object{service, master, worker}
	for _, obj := range objs {
		require.NoError(t, controllerutil.SetControllerReference(lt, obj, newTestScheme()))
	}
	return objs
}

// testInPhase returns a LocustTest as an operator left it.
func testInPhase(phase locustv2.Phase) *locustv2.LocustTest {
	lt := newTestLocustTestCR("my-test", "default")
	lt.Status.Phase = phase
	lt.Status.ExpectedWorkers = lt.Spec.Worker.Replicas
	if phase == locustv2.PhaseRunning {
		now := metav1.Now()
		lt.Status.StartTime = &now
	}
	return lt
}

func reconcileOnce(t *testing.T, r *LocustTestReconciler, lt *locustv2.LocustTest) (*locustv2.LocustTest, ctrl.Result, error) {
	t.Helper()
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: keyOf(lt)})
	current := &locustv2.LocustTest{}
	require.NoError(t, r.APIReader.Get(context.Background(), keyOf(lt), current))
	return current, result, err
}

// jobUIDsByName returns the Jobs that exist on the API server.
func jobUIDsByName(t *testing.T, r *LocustTestReconciler) map[string]types.UID {
	t.Helper()
	jobs := &batchv1.JobList{}
	require.NoError(t, r.List(context.Background(), jobs))
	uids := map[string]types.UID{}
	for _, job := range jobs.Items {
		uids[job.Name] = job.UID
	}
	return uids
}

// Building a Job logs what the user overrides. A running test must not repeat that
// on every reconcile.
func TestReconcile_BuildsTheJobsOnce(t *testing.T) {
	lt := testInPhase("")
	lt.Spec.Master.ExtraArgs = []string{"--master-port=9999"}
	r, _ := newTestReconciler(lt)
	var warnings int
	ctx := logf.IntoContext(context.Background(), funcr.New(func(_, args string) {
		if strings.Contains(args, "extraArgs override operator-managed flags") {
			warnings++
		}
	}, funcr.Options{}))

	for range 3 {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: keyOf(lt)})
		require.NoError(t, err)
	}
	assert.Len(t, jobUIDsByName(t, r), 2)
	assert.Equal(t, 1, warnings)
}

func TestReconcile_JobNotInCacheYetIsNotDeleted(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	r, recorder := newTestReconciler(append(ownedResources(t, lt), lt)...)
	r.Client = &laggingCache{Client: r.Client, unseenJobs: true}
	before := jobUIDsByName(t, r)

	for range 3 {
		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	}
	assert.Equal(t, before, jobUIDsByName(t, r))
	assert.Empty(t, collectEvents(recorder))
}

// The cache still shows the test before its Jobs were created. By now they were
// created and deleted again. Creating them a second time would run the load twice.
func TestReconcile_OldTestInCacheDoesNotCreateJobsAgain(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	r, _ := newTestReconciler(lt)
	r.Client = &laggingCache{Client: r.Client, oldTest: testInPhase(locustv2.PhasePending)}

	_, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Empty(t, jobUIDsByName(t, r))
}

// The cache still shows a test that has not started, but that test is over.
func TestReconcile_OldTestInCacheIsOver(t *testing.T) {
	for name, change := range map[string]func(*locustv2.LocustTest){
		"finished":                       func(lt *locustv2.LocustTest) { lt.Status.Phase = locustv2.PhaseSucceeded },
		"replaced":                       func(lt *locustv2.LocustTest) { lt.UID = "later-uid" },
		"being deleted":                  deletedWith(metav1.FinalizerDeleteDependents),
		"being deleted, other finalizer": deletedWith("example.com/other"),
		"gone":                           nil,
	} {
		for _, phase := range []locustv2.Phase{"", locustv2.PhasePending} {
			t.Run(fmt.Sprintf("%s, cached phase %q", name, phase), func(t *testing.T) {
				r, recorder := newTestReconciler(storedTest(phase, change)...)
				old := testInPhase(phase)
				old.ResourceVersion = "1"
				r.Client = &laggingCache{Client: r.Client, oldTest: old}
				before, after := &locustv2.LocustTestList{}, &locustv2.LocustTestList{}
				require.NoError(t, r.List(t.Context(), before))

				result, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(old)})
				require.NoError(t, err)
				assert.Equal(t, ctrl.Result{}, result)
				require.NoError(t, r.List(t.Context(), after))
				assert.Equal(t, before.Items, after.Items)
				assert.Empty(t, jobUIDsByName(t, r))
				assertNoServiceOrEvent(t, r, recorder)
			})
		}
	}
}

// storedTest returns what the API server has: a changed test, or nothing without a change.
func storedTest(phase locustv2.Phase, change func(*locustv2.LocustTest)) []client.Object {
	if change == nil {
		return nil
	}
	lt := testInPhase(phase)
	change(lt)
	return []client.Object{lt}
}

func deletedWith(finalizer string) func(*locustv2.LocustTest) {
	return func(lt *locustv2.LocustTest) {
		lt.DeletionTimestamp, lt.Finalizers = &metav1.Time{Time: time.Now()}, []string{finalizer}
	}
}

func assertNoServiceOrEvent(t *testing.T, r *LocustTestReconciler, recorder *record.FakeRecorder) {
	t.Helper()
	services := &corev1.ServiceList{}
	require.NoError(t, r.List(t.Context(), services))
	assert.Empty(t, services.Items)
	assert.Empty(t, collectEvents(recorder))
}

func TestReconcile_TestCannotBeRead(t *testing.T) {
	for _, phase := range []locustv2.Phase{"", locustv2.PhasePending} {
		t.Run(fmt.Sprintf("phase %q", phase), func(t *testing.T) {
			lt := testInPhase(phase)
			r, recorder := newTestReconciler(lt)
			lost := errors.New("connection lost")
			r.APIReader = &getErrorForTypeClient{Client: r.Client, failOn: &locustv2.LocustTest{}, err: lost}

			_, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
			require.ErrorIs(t, err, lost, "without an error, nothing tries again")
			assert.Empty(t, jobUIDsByName(t, r))
			assertNoServiceOrEvent(t, r, recorder)
		})
	}
}

// The test is deleted right after the operator has read it from the API server.
func TestReconcile_DeletedBeforeFirstStatus(t *testing.T) {
	for name, finalizers := range map[string][]string{
		"gone":          nil,
		"being deleted": {metav1.FinalizerDeleteDependents},
	} {
		t.Run(name, func(t *testing.T) {
			lt := testInPhase("")
			lt.Finalizers = finalizers
			r, recorder := newTestReconciler(lt)
			r.Client = interceptor.NewClient(r.Client.(client.WithWatch), interceptor.Funcs{
				SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
					require.NoError(t, client.IgnoreNotFound(c.Delete(ctx, lt.DeepCopy())))
					return c.SubResource(sub).Update(ctx, obj, opts...)
				},
			})

			result, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
			require.NoError(t, err)
			assert.Equal(t, ctrl.Result{}, result)
			assert.Empty(t, jobUIDsByName(t, r))
			assertNoServiceOrEvent(t, r, recorder)
		})
	}
}

// The cache still shows a new test, but it already runs. Its status must not go back.
func TestReconcile_RunningTestIsNewInCache(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	r, recorder := newTestReconciler(append(ownedResources(t, lt), lt)...)
	before, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	require.True(t, meta.IsStatusConditionTrue(before.Status.Conditions, locustv2.ConditionTypeReady))
	jobs := jobUIDsByName(t, r)

	old := testInPhase("")
	old.ResourceVersion = "1"
	r.Client = &laggingCache{Client: r.Client, oldTest: old, unseenJobs: true}
	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, before, current, "with another resource version, Ready was False for a moment")
	assert.Equal(t, jobs, jobUIDsByName(t, r))
	assert.Empty(t, collectEvents(recorder))
}

func TestReconcile_DeletedJobOfEarlierTestStillInCache(t *testing.T) {
	earlier := testInPhase(locustv2.PhaseSucceeded)
	earlier.UID = "earlier-uid"
	oldJobs := map[types.UID]*batchv1.Job{}
	for _, obj := range ownedResources(t, earlier) {
		if job, ok := obj.(*batchv1.Job); ok {
			oldJobs[job.UID] = job
		}
	}
	lt := testInPhase(locustv2.PhasePending)
	r, _ := newTestReconciler(lt)
	r.Client = &laggingCache{Client: r.Client, oldJobs: oldJobs}

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Len(t, jobUIDsByName(t, r), 2)
}

func TestReconcile_AfterCrashDuringCreation(t *testing.T) {
	tests := []struct {
		name   string
		exists int // how many of the ownedResources, in creation order
	}{
		{"only the Service was created", 1},
		{"only the master Job was created", 2},
		{"both Jobs were created but not recorded", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhasePending)
			r, _ := newTestReconciler(append(ownedResources(t, lt)[:tt.exists], lt)...)
			before := jobUIDsByName(t, r)

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)

			after := jobUIDsByName(t, r)
			assert.Len(t, after, 2)
			for name, uid := range before {
				assert.Equal(t, uid, after[name], "an existing Job must be kept")
			}
		})
	}
}

// Operators before 2.4 alternated between Pending and Running and did not write
// the JobsCreated condition. Their start time shows that the Jobs were created.
func TestReconcile_UpgradeWithTestInFlight(t *testing.T) {
	for _, phase := range []locustv2.Phase{locustv2.PhasePending, locustv2.PhaseRunning} {
		t.Run(string(phase)+" with Jobs", func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			lt.Status.Phase = phase
			r, _ := newTestReconciler(append(ownedResources(t, lt), lt)...)
			before := jobUIDsByName(t, r)

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			assert.Equal(t, before, jobUIDsByName(t, r))
		})
		t.Run(string(phase)+" without Jobs", func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			lt.Status.Phase = phase
			r, _ := newTestReconciler(lt)

			_, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Empty(t, jobUIDsByName(t, r), "the load must not run again")
		})
	}
}

func TestReconcile_ServiceIsCreatedAgain(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	r, recorder := newTestReconciler(append(ownedResources(t, lt)[1:], lt)...)
	before := jobUIDsByName(t, r)

	// Whether the test still exists must be known first
	working, lost := r.APIReader, errors.New("connection lost")
	broken := &getErrorForTypeClient{Client: r.Client, failOn: &locustv2.LocustTest{}, err: lost}
	r.APIReader = broken
	_, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
	require.ErrorIs(t, err, lost)
	service := &corev1.Service{}
	require.True(t, apierrors.IsNotFound(r.Get(t.Context(), types.NamespacedName{Namespace: "default", Name: "my-test-master"}, service)))

	r.APIReader = working
	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Equal(t, before, jobUIDsByName(t, r))
	require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-test-master"}, service))
	assert.True(t, metav1.IsControlledBy(service, lt))
	assert.Contains(t, collectEvents(recorder),
		"Warning ResourceDeleted Service my-test-master was deleted and has been created again")

	r.APIReader = broken // with the Service, nothing has to be asked
	_, err = r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
	require.NoError(t, err)
}

// The cache still has a deleted test, but no longer its Service.
func TestReconcile_ServiceOfDeletedTestIsNotCreatedAgain(t *testing.T) {
	for name, change := range map[string]func(*locustv2.LocustTest){
		"gone":          nil,
		"replaced":      func(lt *locustv2.LocustTest) { lt.UID = "later-uid" },
		"being deleted": deletedWith(metav1.FinalizerDeleteDependents),
	} {
		t.Run(name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			r, recorder := newTestReconciler(append(storedTest(locustv2.PhaseRunning, change), ownedResources(t, lt)[1:]...)...)
			lt.ResourceVersion = "1"
			r.Client = &laggingCache{Client: r.Client, oldTest: lt}

			_, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
			if name == "replaced" {
				require.ErrorContains(t, err, "was replaced by a new one")
			} else {
				require.NoError(t, err)
			}
			assertNoServiceOrEvent(t, r, recorder)
		})
	}
}

// Operators before 2.4 neither labelled the master pod with the UID of the test nor
// told the workers the IP of the Service.
func TestReconcile_ServiceOfOlderOperatorIsCreatedAgain(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	for name, setLabel := range map[string]func(map[string]string){
		"no label":        func(labels map[string]string) { delete(labels, resources.LabelTestUID) },
		"label of a user": func(labels map[string]string) { labels[resources.LabelTestUID] = "mine" },
	} {
		t.Run(name, func(t *testing.T) {
			master := owned[1].DeepCopyObject().(*batchv1.Job)
			setLabel(master.Spec.Template.Labels)
			r, _ := newTestReconciler(master, owned[2], lt)

			_, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			service := &corev1.Service{}
			require.NoError(t, r.Get(context.Background(), keyOf(owned[0]), service))
			assert.Equal(t, map[string]string{resources.LabelPodName: "my-test-master"}, service.Spec.Selector)
			assert.Empty(t, service.Spec.ClusterIP)
		})
	}
}

// The workers know the IP of the deleted Service, but nobody may choose an IP here.
func TestReconcile_ServiceIsCreatedAgainWithoutItsIP(t *testing.T) {
	services := schema.GroupResource{Resource: "services"}
	for name, refusal := range map[string]error{
		"forbidden":             apierrors.NewForbidden(services, "my-test-master", errors.New("no fixed IPs")),
		"webhook with code 400": apierrors.NewBadRequest("no fixed IPs"),
	} {
		t.Run(name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			owned := ownedResources(t, lt)
			worker := owned[2].(*batchv1.Job)
			worker.Spec.Template.Spec.HostAliases = []corev1.HostAlias{{IP: "10.0.0.7", Hostnames: []string{"my-test-master"}}}
			r, _ := newTestReconciler(owned[1], worker, lt)
			refused := 0
			r.Client = interceptor.NewClient(r.Client.(client.WithWatch), interceptor.Funcs{
				Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
					if service, ok := obj.(*corev1.Service); ok && service.Spec.ClusterIP != "" {
						refused++
						return refusal
					}
					return c.Create(ctx, obj, opts...)
				},
			})

			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, 1, refused)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			require.NoError(t, r.Get(context.Background(), keyOf(owned[0]), &corev1.Service{}))
		})
	}
}

// In a foreground deletion, Kubernetes deletes the Jobs before the test. That is not a
// failure of the test.
func TestReconcile_ForegroundDeletionDoesNotFailTheTest(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	lt.Finalizers = []string{metav1.FinalizerDeleteDependents}
	r, recorder := newTestReconciler(lt)
	require.NoError(t, r.Delete(t.Context(), lt.DeepCopy()))
	for _, obj := range ownedResources(t, lt)[1:] {
		r.deletedJobs.record(event.DeleteEvent{Object: obj})
	}

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	assert.Empty(t, collectEvents(recorder))
}

// The cache still has the LocustTest from before its deletion, and garbage
// collection has already removed the Jobs.
func TestReconcile_DeletedTestDoesNotReportJobDeleted(t *testing.T) {
	for name, finalizers := range map[string][]string{
		"gone":          nil,
		"being deleted": {metav1.FinalizerDeleteDependents},
	} {
		t.Run(name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			lt.Finalizers = finalizers
			r, recorder := newTestReconciler(lt)
			old := &locustv2.LocustTest{}
			require.NoError(t, r.Get(t.Context(), keyOf(lt), old))
			require.NoError(t, r.Delete(t.Context(), lt.DeepCopy()))
			for _, obj := range ownedResources(t, lt)[1:] {
				r.deletedJobs.record(event.DeleteEvent{Object: obj})
			}
			r.Client = &laggingCache{Client: r.Client, oldTest: old}

			_, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: keyOf(lt)})
			require.NoError(t, err)
			assert.Empty(t, recorder.Events)
			current := &locustv2.LocustTest{}
			err = r.APIReader.Get(t.Context(), keyOf(lt), current)
			if finalizers == nil {
				assert.True(t, apierrors.IsNotFound(err))
				return
			}
			require.NoError(t, err)
			assert.False(t, current.DeletionTimestamp.IsZero())
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
		})
	}
}

func TestReplacedPredicate(t *testing.T) {
	a, b := testInPhase(locustv2.PhaseSucceeded), testInPhase("")
	a.UID, b.UID = "a", "b"
	assert.True(t, replacedPredicate.Update(event.UpdateEvent{ObjectOld: a, ObjectNew: b}))
	assert.False(t, replacedPredicate.Update(event.UpdateEvent{ObjectOld: a, ObjectNew: a.DeepCopy()}))
}

func TestReconcile_NameTaken(t *testing.T) {
	stranger := func(change func(client.Object)) func(*testing.T, *locustv2.LocustTest) []client.Object {
		return func(t *testing.T, lt *locustv2.LocustTest) []client.Object {
			objs := ownedResources(t, lt)
			for _, obj := range objs {
				change(obj)
			}
			return objs
		}
	}
	owner := func(kind, apiVersion, name string) func(client.Object) {
		return func(obj client.Object) {
			ref := metav1.GetControllerOf(obj)
			ref.Kind, ref.APIVersion, ref.Name, ref.UID = kind, apiVersion, name, "other-uid"
			obj.SetOwnerReferences([]metav1.OwnerReference{*ref})
		}
	}

	tests := []struct {
		name       string
		existing   func(*testing.T, *locustv2.LocustTest) []client.Object
		index      int // of the resource that exists
		wantPhase  locustv2.Phase
		wantReason string
		wantText   string
	}{
		{
			name: "master Job of another LocustTest", index: 1,
			existing:  stranger(owner("LocustTest", "locust.io/v2", "my.test")),
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonNameConflict,
			wantText: `Job "my-test-master" already exists and belongs to LocustTest "my.test"`,
		},
		{
			name: "worker Job without an owner", index: 2,
			existing:  stranger(func(obj client.Object) { obj.SetOwnerReferences(nil) }),
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonNameConflict,
			wantText: `Job "my-test-worker" already exists and has no owner`,
		},
		{
			name: "Service of another kind with the same name", index: 0,
			existing:  stranger(owner("LocustTest", "example.com/v1", "my-test")),
			wantPhase: locustv2.PhaseFailed, wantReason: locustv2.ReasonNameConflict,
			wantText: `Service "my-test-master" already exists and belongs to LocustTest "my-test"`,
		},
		{
			name: "master Job of an earlier test, created through v1", index: 1,
			existing:  stranger(owner("LocustTest", "locust.io/v1", "my-test")),
			wantPhase: locustv2.PhasePending, wantReason: locustv2.ReasonWaitingForDeletion,
			wantText: `Job "my-test-master"`,
		},
		{
			name: "Service of an earlier test", index: 0,
			existing:  stranger(owner("LocustTest", "locust.io/v2", "my-test")),
			wantPhase: locustv2.PhasePending, wantReason: locustv2.ReasonWaitingForDeletion,
			wantText: `Service "my-test-master"`,
		},
		{
			name: "Job of another LocustTest that is being deleted", index: 1,
			existing: stranger(func(obj client.Object) {
				owner("LocustTest", "locust.io/v2", "my.test")(obj)
				now := metav1.Now()
				obj.SetDeletionTimestamp(&now)
				obj.SetFinalizers([]string{metav1.FinalizerDeleteDependents})
			}),
			wantPhase: locustv2.PhasePending, wantReason: locustv2.ReasonWaitingForDeletion,
			wantText: `Job "my-test-master", which belongs to LocustTest "my.test"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhasePending)
			taken := tt.existing(t, lt)[tt.index]
			r, _ := newTestReconciler(lt, taken)
			before := taken.DeepCopyObject().(client.Object)
			require.NoError(t, r.Get(context.Background(), keyOf(taken), before))
			jobs := jobUIDsByName(t, r)

			current, result, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, tt.wantPhase, current.Status.Phase)
			ready := readyOf(t, current)
			assert.Equal(t, tt.wantReason, ready.Reason)
			assert.Contains(t, ready.Message, tt.wantText)
			assert.Equal(t, tt.wantPhase == locustv2.PhasePending, result.RequeueAfter > 0)

			after := taken.DeepCopyObject().(client.Object)
			require.NoError(t, r.Get(context.Background(), keyOf(taken), after))
			assert.Equal(t, before, after, "the other object must not be touched")
			assert.Equal(t, jobs, jobUIDsByName(t, r), "no Job may be created")
		})
	}
}

func TestNameProblem_LongOwner(t *testing.T) {
	service := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "a", OwnerReferences: []metav1.OwnerReference{
		{Kind: "Release", Name: strings.Repeat("x", 40000), Controller: ptr.To(true)}}}}
	conflict := nameProblem(testInPhase(locustv2.PhasePending), service, kindService)
	assert.Contains(t, conflict.message, `belongs to Release "xxx`)
	assert.Less(t, len(conflict.message), 2*maxQuotedLength)
}

func invalidField(name string) error {
	return apierrors.NewInvalid(schema.GroupKind{Group: "batch", Kind: "Job"}, name, field.ErrorList{
		field.Invalid(field.NewPath("spec", "template", "labels"), "a b", "not a label value")})
}

func readyOf(t *testing.T, lt *locustv2.LocustTest) *metav1.Condition {
	t.Helper()
	ready := findCondition(lt.Status.Conditions, locustv2.ConditionTypeReady)
	require.NotNil(t, ready)
	return ready
}

func TestReconcile_InvalidJob(t *testing.T) {
	lt := testInPhase(locustv2.PhasePending)
	r, _ := newTestReconciler(lt)
	r.Client = &sequentialErrorClient{Client: r.Client, errorAfterCreate: 1, createError: invalidField("my-test-master")}

	current, result, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, ctrl.Result{}, result)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	ready := readyOf(t, current)
	assert.Equal(t, locustv2.ReasonResourceInvalid, ready.Reason)
	assert.Contains(t, ready.Message, `Job.batch "my-test-master" is invalid`)
}

// Only the API server's own validation is final. Anything else may pass later, so
// the test waits, says why, and starts as soon as it can.
func TestReconcile_CreateRefusedForNow(t *testing.T) {
	jobs := schema.GroupResource{Group: "batch", Resource: "jobs"}
	refusal := func(code int32, reason metav1.StatusReason, message string, causes ...metav1.StatusCause) error {
		return &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: code, Reason: reason,
			Message: message, Details: &metav1.StatusDetails{Causes: causes}}}
	}
	tests := []struct {
		name   string
		err    error
		reason string
	}{
		{"quota", apierrors.NewForbidden(jobs, "x", fmt.Errorf("exceeded quota")), locustv2.ReasonResourceForbidden},
		{"ValidatingAdmissionPolicy", refusal(422, metav1.StatusReasonInvalid, `jobs.batch "x" is forbidden: ValidatingAdmissionPolicy 'p' denied request`,
			metav1.StatusCause{Message: "denied"}), locustv2.ReasonResourceForbidden},
		{"webhook with code 422", refusal(422, "", `admission webhook "w" denied the request: no`), locustv2.ReasonResourceForbidden},
		{"webhook that names a field", refusal(422, metav1.StatusReasonInvalid, `admission webhook "w" denied the request: no`,
			metav1.StatusCause{Field: "spec"}), locustv2.ReasonResourceForbidden},
		{"webhook with code 400", refusal(400, "", `admission webhook "w" denied the request: no`), locustv2.ReasonResourceCreateFailed},
		{"webhook that is down", apierrors.NewInternalError(fmt.Errorf("failed calling webhook")), locustv2.ReasonResourceCreateFailed},
		{"no answer", context.DeadlineExceeded, locustv2.ReasonResourceCreateFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhasePending)
			r, recorder := newTestReconciler(lt)
			api := r.Client
			r.Client = &sequentialErrorClient{Client: api, errorAfterCreate: 2, createError: tt.err}

			for range 3 {
				current, _, err := reconcileOnce(t, r, lt)
				require.ErrorIs(t, err, tt.err, "returning the error is what makes the retries back off")
				assert.Equal(t, locustv2.PhasePending, current.Status.Phase)
				assert.Equal(t, metav1.ConditionFalse, readyOf(t, current).Status)
				assert.Equal(t, tt.reason, readyOf(t, current).Reason)
				assert.Contains(t, readyOf(t, current).Message, `Job "my-test-worker"`)
				assert.Contains(t, readyOf(t, current).Message, tt.err.Error())
				created := findCondition(current.Status.Conditions, locustv2.ConditionTypeJobsCreated)
				require.NotNil(t, created)
				assert.Equal(t, locustv2.ReasonWorkerJobNotCreated, created.Reason)
			}
			assert.Contains(t, jobUIDsByName(t, r), "my-test-master", "the test can still start")
			events := collectEvents(recorder)
			require.Len(t, events, 3, "the retries must not repeat the warning")
			assert.Equal(t, "Normal Created Created Service my-test-master", events[0])
			assert.Equal(t, "Normal Created Created Job my-test-master", events[1])
			assert.Contains(t, events[2], "Warning "+tt.reason)

			r.Client = api
			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			assert.Equal(t, metav1.ConditionTrue, readyOf(t, current).Status)
			assert.Equal(t, locustv2.ReasonResourcesCreated, readyOf(t, current).Reason)
		})
	}
}

// The Service holds no state. A test whose Jobs exist goes on without it.
func TestReconcile_ServiceProblemDoesNotFailRunningTest(t *testing.T) {
	refuse := func(err error) func(*testing.T, *LocustTestReconciler, *corev1.Service) {
		return func(_ *testing.T, r *LocustTestReconciler, _ *corev1.Service) {
			r.Client = &errorClient{Client: r.Client, createError: err}
		}
	}
	tests := []struct {
		name    string
		block   func(*testing.T, *LocustTestReconciler, *corev1.Service)
		reason  string
		retried bool // through the returned error, instead of after a fixed time
	}{
		{"invalid", refuse(invalidField("my-test-master")), locustv2.ReasonResourceInvalid, false},
		{"forbidden", refuse(apierrors.NewForbidden(schema.GroupResource{Resource: "services"}, "x", nil)), locustv2.ReasonResourceForbidden, true},
		{"any other error", refuse(apierrors.NewInternalError(fmt.Errorf("no"))), locustv2.ReasonResourceCreateFailed, true},
		{"name taken", func(t *testing.T, r *LocustTestReconciler, service *corev1.Service) {
			service.OwnerReferences = nil
			require.NoError(t, r.Create(context.Background(), service))
		}, locustv2.ReasonNameConflict, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := testInPhase(locustv2.PhaseRunning)
			owned := ownedResources(t, lt)
			r, _ := newTestReconciler(owned[1], owned[2], lt)
			api, before := r.Client, jobUIDsByName(t, r)
			tt.block(t, r, owned[0].DeepCopyObject().(*corev1.Service))

			for range 2 {
				current, result, err := reconcileOnce(t, r, lt)
				assert.Equal(t, tt.retried, err != nil)
				assert.Equal(t, !tt.retried, result.RequeueAfter > 0)
				assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
				assert.Equal(t, metav1.ConditionFalse, readyOf(t, current).Status)
				assert.Equal(t, tt.reason, readyOf(t, current).Reason)
				assert.NotContains(t, readyOf(t, current).Message, "Create the LocustTest again", "nothing is lost yet")
				assert.Equal(t, before, jobUIDsByName(t, r))
			}

			r.Client = api
			require.NoError(t, client.IgnoreNotFound(api.Delete(context.Background(), owned[0].DeepCopyObject().(client.Object))))
			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			assert.Equal(t, metav1.ConditionTrue, readyOf(t, current).Status)
			assert.Equal(t, before, jobUIDsByName(t, r))
		})
	}
}

func TestReconcile_WorkerJobFailed(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	failedJob(owned[2].(*batchv1.Job))
	r, _ := newTestReconciler(append(owned, lt)...)

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	assert.Equal(t, locustv2.ReasonResourcesFailed, readyOf(t, current).Reason)
	assert.Equal(t, `Job "my-test-worker" failed: Job has reached the specified backoff limit`, readyOf(t, current).Message)
	assert.Len(t, jobUIDsByName(t, r), 2, "the Jobs stay, so that they can be examined")
}

// A worker that crashes at once must not hide behind the startup grace period.
func TestReconcile_WorkerJobFailedWithNewPod(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	owned[2].(*batchv1.Job).Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-test-worker-x", Namespace: lt.Namespace,
			Labels:            map[string]string{resources.LabelTestName: lt.Name},
			CreationTimestamp: metav1.Now(),
			OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(owned[2], batchv1.SchemeGroupVersion.WithKind(kindJob))},
		},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
			Name:  "my-test-worker",
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1}},
		}}},
	}
	r, _ := newTestReconciler(append(owned, lt, pod)...)

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	healthy := findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy)
	require.NotNil(t, healthy)
	assert.Equal(t, metav1.ConditionFalse, healthy.Status)
	assert.Contains(t, healthy.Message, "my-test-worker-x")
	assert.Equal(t, healthy.Message, readyOf(t, current).Message)
}

func TestReconcile_FailingPod(t *testing.T) {
	lt := testInPhase(locustv2.PhaseRunning)
	owned := ownedResources(t, lt)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "my-test-worker-x", Namespace: lt.Namespace,
			Labels:            map[string]string{resources.LabelTestName: lt.Name},
			CreationTimestamp: metav1.NewTime(time.Now().Add(-2 * podStartupGracePeriod)),
			OwnerReferences:   []metav1.OwnerReference{*metav1.NewControllerRef(owned[2], batchv1.SchemeGroupVersion.WithKind(kindJob))},
		},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
			Name:  "my-test-worker",
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff", Message: "no such image"}},
		}}},
	}
	r, recorder := newTestReconciler(append(owned, lt, pod)...)

	current, _, err := reconcileOnce(t, r, lt)
	require.NoError(t, err)
	assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
	assert.NotNil(t, current.Status.CompletionTime)
	assert.Equal(t, metav1.ConditionFalse, readyOf(t, current).Status)
	assert.Equal(t, locustv2.ReasonResourcesFailed, readyOf(t, current).Reason)
	healthy := findCondition(current.Status.Conditions, locustv2.ConditionTypePodsHealthy)
	require.NotNil(t, healthy)
	assert.Equal(t, metav1.ConditionFalse, healthy.Status)
	assert.Equal(t, locustv2.ReasonPodImagePullError, healthy.Reason)
	assert.Contains(t, healthy.Message, "my-test-worker-x")
	assert.Contains(t, healthy.Message, "no such image")
	completed := findCondition(current.Status.Conditions, locustv2.ConditionTypeTestCompleted)
	require.NotNil(t, completed)
	assert.Equal(t, metav1.ConditionTrue, completed.Status)
	assert.Equal(t, locustv2.ReasonTestFailed, completed.Reason)
	assert.Contains(t, collectEvents(recorder), "Warning PodFailure "+healthy.Message)
	assert.Len(t, jobUIDsByName(t, r), 2)
}

// jobWrites counts the Jobs that were created and keeps the options of deletions.
type jobWrites struct {
	client.Client
	created     []string
	deleted     []string
	deleteOpts  client.DeleteOptions
	createError map[string]error // by name
	deleteError error
}

func (w *jobWrites) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if _, ok := obj.(*batchv1.Job); ok {
		if err := w.createError[obj.GetName()]; err != nil {
			return err
		}
		w.created = append(w.created, obj.GetName())
		obj.SetUID(types.UID("uid-of-" + obj.GetName())) // the fake client sets none
	}
	return w.Client.Create(ctx, obj, opts...)
}

func (w *jobWrites) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	if w.deleteError != nil {
		return w.deleteError
	}
	w.deleted = append(w.deleted, obj.GetName())
	w.deleteOpts.ApplyOptions(opts)
	return w.Client.Delete(ctx, obj, opts...)
}

// The operator stops after it created the master Job. The next one has an empty
// memory, and its cache may not have the master Job yet.
func TestReconcile_RestartBetweenJobs(t *testing.T) {
	for _, cacheLags := range []bool{false, true} {
		t.Run(fmt.Sprintf("cache lags: %v", cacheLags), func(t *testing.T) {
			lt := testInPhase(locustv2.PhasePending)
			first, _ := newTestReconciler(lt)
			writes := &jobWrites{Client: first.Client, createError: map[string]error{
				"my-test-worker": apierrors.NewInternalError(fmt.Errorf("no"))}}
			first.Client = writes
			_, _, err := reconcileOnce(t, first, lt)
			require.Error(t, err)

			writes.createError = nil
			second := &LocustTestReconciler{Client: writes, APIReader: first.APIReader,
				Scheme: first.Scheme, Config: first.Config, Recorder: first.Recorder}
			if cacheLags {
				second.Client = &laggingCache{Client: writes, unseenJobs: true}
			}
			for range 2 {
				current, _, err := reconcileOnce(t, second, lt)
				require.NoError(t, err)
				assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			}
			assert.Equal(t, []string{"my-test-master", "my-test-worker"}, writes.created)
			assert.Empty(t, writes.deleted)
		})
	}
}

// editSpec changes the spec as a user would. The fake client does not count
// generations.
func editSpec(t *testing.T, r *LocustTestReconciler, lt *locustv2.LocustTest) {
	t.Helper()
	current := &locustv2.LocustTest{}
	require.NoError(t, r.APIReader.Get(context.Background(), keyOf(lt), current))
	current.Spec.Master.Command = "locust -f /lotest/src/new_test.py"
	current.Spec.Worker.Replicas = 1
	current.Generation++
	require.NoError(t, r.Update(context.Background(), current))
}

func TestReconcile_SpecChangedBetweenJobs(t *testing.T) {
	refused := apierrors.NewInternalError(fmt.Errorf("no"))
	setup := func(t *testing.T, refusedJob string) (*locustv2.LocustTest, *LocustTestReconciler, *jobWrites) {
		lt := testInPhase(locustv2.PhasePending)
		r, _ := newTestReconciler(lt)
		writes := &jobWrites{Client: r.Client, createError: map[string]error{refusedJob: refused}}
		r.Client = writes
		_, _, err := reconcileOnce(t, r, lt)
		require.Error(t, err)
		return lt, r, writes
	}

	t.Run("fails the test and deletes the master Job", func(t *testing.T) {
		lt, r, writes := setup(t, "my-test-worker")
		editSpec(t, r, lt)
		writes.createError = nil

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonSpecChanged, readyOf(t, current).Reason)
		assert.Equal(t, `The spec was changed after Job "my-test-master" was created, but before Job "my-test-worker" was. `+
			`Both must be created from the same spec. To run the test with the new spec, delete the LocustTest and create it again.`,
			readyOf(t, current).Message)
		assert.Equal(t, []string{"my-test-master"}, writes.created)
		assert.Equal(t, []string{"my-test-master"}, writes.deleted)
		assert.Empty(t, jobUIDsByName(t, r))
	})
	t.Run("does not matter before the master Job", func(t *testing.T) {
		lt, r, writes := setup(t, "my-test-master")
		editSpec(t, r, lt)
		writes.createError = nil

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
		worker := &batchv1.Job{}
		require.NoError(t, r.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-test-worker"}, worker))
		assert.Equal(t, int32(1), *worker.Spec.Parallelism)
	})
	t.Run("does not matter after the worker Job", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		r, _ := newTestReconciler(append(ownedResources(t, lt), lt)...)
		before := &batchv1.JobList{}
		require.NoError(t, r.List(context.Background(), before))
		require.Len(t, before.Items, 2)

		// The second time the test is already running
		for range 2 {
			editSpec(t, r, lt)
			current, _, err := reconcileOnce(t, r, lt)
			require.NoError(t, err)
			assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
			after := &batchv1.JobList{}
			require.NoError(t, r.List(context.Background(), after))
			assert.Equal(t, before.Items, after.Items, "the Jobs must be neither changed nor created again")
		}
	})
	t.Run("cannot be seen on a master Job of an older operator", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		owned := ownedResources(t, lt)
		owned[1].SetAnnotations(nil)
		r, _ := newTestReconciler(owned[0], owned[1], lt)
		editSpec(t, r, lt)

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseRunning, current.Status.Phase)
	})
	t.Run("does not hide that the master Job was deleted", func(t *testing.T) {
		lt, r, _ := setup(t, "my-test-worker")
		editSpec(t, r, lt)
		deleteJob(t, r, "my-test-master", batchv1.JobStatus{Active: 1}, false)

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonJobDeleted, readyOf(t, current).Reason)
	})
	t.Run("does not hide the result of the master Job", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		owned := ownedResources(t, lt)
		owned[1].(*batchv1.Job).Status = jobWith(0, batchv1.JobFailed).Status
		r, _ := newTestReconciler(owned[0], owned[1], lt)
		editSpec(t, r, lt)

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonResourcesFailed, readyOf(t, current).Reason)
		assert.Contains(t, jobUIDsByName(t, r), "my-test-master", "a finished Job is never deleted")
	})
}

func TestReconcile_DeletesMasterJobWithoutWorker(t *testing.T) {
	invalid := map[string]error{"my-test-worker": invalidField("my-test-worker")}
	foreignWorker := func(t *testing.T, lt *locustv2.LocustTest) client.Object {
		worker := ownedResources(t, lt)[2]
		worker.SetOwnerReferences(nil)
		return worker
	}

	t.Run("worker Job rejected", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		r, recorder := newTestReconciler(lt)
		writes := &jobWrites{Client: r.Client, createError: invalid}
		r.Client = writes

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonResourceInvalid, readyOf(t, current).Reason)
		assert.Empty(t, jobUIDsByName(t, r))
		require.NotNil(t, writes.deleteOpts.Preconditions)
		assert.Equal(t, types.UID("uid-of-my-test-master"), *writes.deleteOpts.Preconditions.UID)
		assert.Equal(t, metav1.DeletePropagationBackground, *writes.deleteOpts.PropagationPolicy)
		assert.Contains(t, collectEvents(recorder),
			"Normal Deleted Deleted Job my-test-master, because the test failed before Job my-test-worker was created")
	})
	t.Run("name of the worker Job taken", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		owned := ownedResources(t, lt)
		r, _ := newTestReconciler(owned[0], owned[1], foreignWorker(t, lt), lt)

		current, _, err := reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonNameConflict, readyOf(t, current).Reason)
		uids := jobUIDsByName(t, r)
		assert.NotContains(t, uids, "my-test-master")
		assert.Contains(t, uids, "my-test-worker", "the Job of somebody else stays")
	})
	t.Run("retried when the deletion fails", func(t *testing.T) {
		lt := testInPhase(locustv2.PhasePending)
		r, _ := newTestReconciler(lt)
		writes := &jobWrites{Client: r.Client, createError: invalid, deleteError: apierrors.NewInternalError(fmt.Errorf("no"))}
		r.Client = writes

		current, _, err := reconcileOnce(t, r, lt)
		require.ErrorIs(t, err, writes.deleteError)
		assert.Equal(t, locustv2.PhasePending, current.Status.Phase, "a finished test would never be looked at again")

		writes.deleteError = nil
		current, _, err = reconcileOnce(t, r, lt)
		require.NoError(t, err)
		assert.Equal(t, locustv2.PhaseFailed, current.Status.Phase)
		assert.Equal(t, locustv2.ReasonResourceInvalid, readyOf(t, current).Reason)
		assert.Empty(t, jobUIDsByName(t, r))
	})

	t.Run("no other Job", func(t *testing.T) {
		permanent := &problem{reason: locustv2.ReasonNameConflict, permanent: true}
		lt := testInPhase(locustv2.PhasePending)
		master := ownedResources(t, lt)[1].(*batchv1.Job)
		change := func(f func(*batchv1.Job)) *batchv1.Job {
			job := master.DeepCopy()
			f(job)
			return job
		}
		for name, obs := range map[string]observation{
			"no problem":            {master: present("m", master)},
			"temporary problem":     {master: present("m", master), problem: &problem{reason: locustv2.ReasonResourceForbidden}},
			"unhealthy master pod":  {master: present("m", master), pods: unhealthyPods(locustv2.ReasonPodImagePullError)},
			"worker Job exists":     {master: present("m", master), worker: present("w", jobWith(1)), problem: permanent},
			"worker Job existed":    {master: present("m", master), worker: missing("w"), problem: permanent},
			"no master Job":         {master: notCreated("m"), problem: permanent},
			"master Job gone":       {master: gone("m", master), problem: permanent},
			"master Job complete":   {master: present("m", change(func(j *batchv1.Job) { j.Status = jobWith(0, batchv1.JobComplete).Status })), problem: permanent},
			"master Job failed":     {master: present("m", change(func(j *batchv1.Job) { j.Status = jobWith(0, batchv1.JobFailed).Status })), problem: permanent},
			"master Job of another": {master: present("m", change(func(j *batchv1.Job) { j.OwnerReferences[0].UID = "other" })), problem: permanent},
		} {
			r, _ := newTestReconciler(lt)
			writes := &jobWrites{Client: r.Client}
			r.Client = writes
			require.NoError(t, r.deleteMasterWithoutWorker(context.Background(), lt, obs), name)
			assert.Empty(t, writes.deleted, name)
		}
	})
}
