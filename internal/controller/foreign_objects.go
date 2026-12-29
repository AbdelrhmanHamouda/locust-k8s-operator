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
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TrimForeign is a transform for the cache. Of a Job or Service that no LocustTest
// controls, it keeps only the identity and the owners. A cluster can have thousands of
// them, and the cache can't leave them out: the Jobs of the operator have no label.
//
// The reconciler never uses more of such an object. When one has the name that a test
// needs, it reads that object from the API server.
func TrimForeign(obj any) (any, error) {
	switch full := obj.(type) {
	case *batchv1.Job:
		if isForeign(full) {
			return &batchv1.Job{ObjectMeta: identityOf(full)}, nil
		}
	case *corev1.Service:
		if isForeign(full) {
			return &corev1.Service{ObjectMeta: identityOf(full)}, nil
		}
	}
	return obj, nil
}

func isForeign(obj client.Object) bool {
	owner := metav1.GetControllerOfNoCopy(obj)
	return owner == nil || !isLocustTest(owner)
}

func identityOf(obj client.Object) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:            obj.GetName(),
		Namespace:       obj.GetNamespace(),
		UID:             obj.GetUID(),
		ResourceVersion: obj.GetResourceVersion(),
		OwnerReferences: obj.GetOwnerReferences(),
	}
}
