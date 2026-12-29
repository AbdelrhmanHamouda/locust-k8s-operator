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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestTrimForeign(t *testing.T) {
	owners := map[string][]metav1.OwnerReference{
		"none":               nil,
		"another kind":       {{APIVersion: "batch/v1", Kind: "CronJob", Name: "backup", UID: "1", Controller: ptr.To(true)}},
		"kind of a stranger": {{APIVersion: "example.com/v1", Kind: "LocustTest", Name: "demo", UID: "1", Controller: ptr.To(true)}},
		"not the controller": {{APIVersion: "locust.io/v2", Kind: "LocustTest", Name: "demo", UID: "1"}},
	}
	full := func(refs []metav1.OwnerReference) metav1.ObjectMeta {
		return metav1.ObjectMeta{
			Name: "demo-master", Namespace: "load", UID: "2", ResourceVersion: "3", OwnerReferences: refs,
			Labels: map[string]string{"app": "shop"}, Annotations: map[string]string{"a": "b"},
			ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl"}},
		}
	}
	for name, refs := range owners {
		t.Run(name, func(t *testing.T) {
			identity := metav1.ObjectMeta{Name: "demo-master", Namespace: "load", UID: "2", ResourceVersion: "3", OwnerReferences: refs}

			job, err := TrimForeign(&batchv1.Job{ObjectMeta: full(refs), Spec: batchv1.JobSpec{Parallelism: ptr.To[int32](2)}})
			require.NoError(t, err)
			assert.Equal(t, &batchv1.Job{ObjectMeta: identity}, job)

			service, err := TrimForeign(&corev1.Service{ObjectMeta: full(refs), Spec: corev1.ServiceSpec{ClusterIP: "10.0.0.1"}})
			require.NoError(t, err)
			assert.Equal(t, &corev1.Service{ObjectMeta: identity}, service)
		})
	}

	// Tests stored by an older operator can still have owner references to v1
	for _, version := range []string{"locust.io/v1", "locust.io/v2"} {
		meta := full([]metav1.OwnerReference{{APIVersion: version, Kind: "LocustTest", Name: "demo", UID: "1", Controller: ptr.To(true)}})
		for _, own := range []client.Object{&batchv1.Job{ObjectMeta: meta}, &corev1.Service{ObjectMeta: meta}} {
			got, err := TrimForeign(own)
			require.NoError(t, err)
			assert.Same(t, own, got, "%s %T", version, own)
		}
	}

	// The informer can pass this instead of an object
	unknown := cache.DeletedFinalStateUnknown{Key: "load/demo-master", Obj: &batchv1.Job{}}
	got, err := TrimForeign(unknown)
	require.NoError(t, err)
	assert.Equal(t, unknown, got)
}
