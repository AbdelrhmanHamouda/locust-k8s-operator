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

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func TestCacheOptions(t *testing.T) {
	opts, err := cacheOptions("")
	require.NoError(t, err)
	assert.Empty(t, opts.DefaultNamespaces, "without the flag the operator watches all namespaces")
	assertOnlyPodsAreFiltered(t, opts)

	opts, err = cacheOptions("load-tests")
	require.NoError(t, err)
	assert.Len(t, opts.DefaultNamespaces, 1)
	assert.Contains(t, opts.DefaultNamespaces, "load-tests")
	assertOnlyPodsAreFiltered(t, opts)

	for _, invalid := range []string{"a,b", "*", " load-tests"} {
		_, err = cacheOptions(invalid)
		assert.ErrorContains(t, err, "is not a namespace name", "%q", invalid)
	}
}

// Jobs and Services must not be filtered: the operator's own Jobs don't have the
// label, nor do Services from before 2.4.
func assertOnlyPodsAreFiltered(t *testing.T, opts cache.Options) {
	t.Helper()
	assert.Nil(t, opts.DefaultLabelSelector)
	require.Len(t, opts.ByObject, 3)
	for obj, byObject := range opts.ByObject {
		assert.Nil(t, byObject.Field, "%T", obj)
		if _, isPod := obj.(*corev1.Pod); isPod {
			assert.Equal(t, "performance-test-name", byObject.Label.String())
			continue
		}
		assert.Nil(t, byObject.Label, "%T", obj)
		assert.NotNil(t, byObject.Transform, "%T", obj)
	}
}

// The chart sets --watch-namespace when it grants a Role instead of a ClusterRole,
// so the operator has to work with rights in that one namespace. If somebody grants
// it more, it must still leave the other namespaces alone.
func TestWatchNamespace_HandlesOnlyThatNamespace(t *testing.T) {
	testEnv := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}
	// For runs from an IDE. KUBEBUILDER_ASSETS wins if it is set.
	if found, _ := filepath.Glob(filepath.Join("..", "bin", "k8s", "*", "kube-apiserver")); len(found) > 0 {
		testEnv.BinaryAssetsDirectory = filepath.Dir(found[len(found)-1])
	}
	adminConfig, err := testEnv.Start()
	t.Cleanup(func() { assert.NoError(t, testEnv.Stop()) })
	require.NoError(t, err)
	admin, err := client.New(adminConfig, client.Options{Scheme: scheme})
	require.NoError(t, err)

	manifest, err := os.ReadFile(filepath.Join("..", "config", "rbac", "role.yaml"))
	require.NoError(t, err)
	role := &rbacv1.ClusterRole{}
	require.NoError(t, yaml.Unmarshal(manifest, role))
	require.NoError(t, admin.Create(t.Context(), role))

	t.Run("only pods of tests are cached", func(t *testing.T) {
		checkCachesOnlyPodsOfTests(t, adminConfig, admin)
	})

	roleRef := rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role.Name}

	for _, tc := range []struct {
		name, user  string
		clusterWide bool
	}{
		{name: "rights in its own namespace", user: "namespaced"},
		{name: "rights in the whole cluster", user: "cluster-wide", clusterWide: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, other := tc.user+"-own", tc.user+"-other"
			subjects := []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: tc.user}}
			// A RoleBinding to the operator's generated ClusterRole grants its rules in
			// the namespace of the binding only.
			var binding client.Object = &rbacv1.RoleBinding{
				ObjectMeta: metav1.ObjectMeta{Name: tc.user, Namespace: own}, RoleRef: roleRef, Subjects: subjects,
			}
			if tc.clusterWide {
				binding = &rbacv1.ClusterRoleBinding{
					ObjectMeta: metav1.ObjectMeta{Name: tc.user}, RoleRef: roleRef, Subjects: subjects,
				}
			}
			operator, err := testEnv.AddUser(envtest.User{Name: tc.user}, nil)
			require.NoError(t, err)
			checkHandlesOnlyOwnNamespace(t, admin, operator.Config(), binding, own, other)
		})
	}
}

func checkCachesOnlyPodsOfTests(t *testing.T, cluster *rest.Config, admin client.Client) {
	ctx := t.Context()
	for _, namespace := range []string{"pods-1", "pods-2"} {
		require.NoError(t, admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}))
		for name, labels := range map[string]map[string]string{
			"foreign": {"app": "shop"},
			"of-test": {"performance-test-name": "demo"},
		} {
			require.NoError(t, admin.Create(ctx, &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: "busybox"}}},
			}))
		}
	}

	for watchNamespace, want := range map[string][]string{
		"":       {"pods-1/of-test", "pods-2/of-test"},
		"pods-1": {"pods-1/of-test"},
	} {
		opts, err := cacheOptions(watchNamespace)
		require.NoError(t, err)
		opts.Scheme = scheme
		pods, err := cache.New(cluster, opts)
		require.NoError(t, err)
		go func() { _ = pods.Start(ctx) }()
		require.True(t, pods.WaitForCacheSync(ctx))

		// The first read waits until the cache has all the pods it selects.
		list := &corev1.PodList{}
		require.NoError(t, pods.List(ctx, list))
		got := make([]string, 0, len(list.Items))
		for _, pod := range list.Items {
			got = append(got, pod.Namespace+"/"+pod.Name)
		}
		assert.ElementsMatch(t, want, got, "--watch-namespace=%q", watchNamespace)
	}
}

// checkHandlesOnlyOwnNamespace runs the operator with --watch-namespace=own and a
// test in each of the two namespaces.
func checkHandlesOnlyOwnNamespace(
	t *testing.T, admin client.Client, operator *rest.Config, binding client.Object, own, other string,
) {
	ctx := t.Context()
	for _, name := range []string{own, other} {
		require.NoError(t, admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}))
	}
	require.NoError(t, admin.Create(ctx, binding))

	cacheOpts, err := cacheOptions(own)
	require.NoError(t, err)
	mgr, err := ctrl.NewManager(operator, ctrl.Options{
		Scheme:  scheme,
		Cache:   cacheOpts,
		Metrics: metricsserver.Options{BindAddress: "0"},
		// This process creates the same controllers more than once.
		Controller: config.Controller{SkipNameValidation: ptr.To(true)},
	})
	require.NoError(t, err)
	require.NoError(t, registerControllersAndWebhooks(mgr, false))

	for _, namespace := range []string{other, own} {
		require.NoError(t, admin.Create(ctx, &locustv2.LocustTest{
			ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: namespace},
			Spec: locustv2.LocustTestSpec{
				Image:  "locustio/locust:latest",
				Master: locustv2.MasterSpec{Command: "locust -f /lotest/src/test.py"},
				Worker: locustv2.WorkerSpec{Command: "locust -f /lotest/src/test.py", Replicas: 1},
			},
		}))
	}

	stopped := make(chan error, 1)
	go func() { stopped <- mgr.Start(ctx) }()
	// ctx is cancelled before the cleanups run, so the manager is stopped before the
	// next case starts.
	t.Cleanup(func() { assert.NoError(t, <-stopped) })

	lt := &locustv2.LocustTest{}
	require.Eventually(t, func() bool {
		err := admin.Get(ctx, client.ObjectKey{Namespace: own, Name: "demo"}, lt)
		return err == nil && lt.Status.Phase == locustv2.PhaseRunning
	}, 30*time.Second, 100*time.Millisecond, "the test in the operator's namespace must start")
	jobs := &batchv1.JobList{}
	require.NoError(t, admin.List(ctx, jobs, client.InNamespace(own)))
	assert.Len(t, jobs.Items, 2)

	// An operator that watched both namespaces could handle the other test last, so
	// give it time.
	time.Sleep(time.Second)
	lt = &locustv2.LocustTest{}
	require.NoError(t, admin.Get(ctx, client.ObjectKey{Namespace: other, Name: "demo"}, lt))
	assert.Empty(t, lt.Status.Phase, "a test in another namespace must be left alone")
	assert.Empty(t, lt.Finalizers)
	jobs = &batchv1.JobList{}
	require.NoError(t, admin.List(ctx, jobs, client.InNamespace(other)))
	assert.Empty(t, jobs.Items)
}
