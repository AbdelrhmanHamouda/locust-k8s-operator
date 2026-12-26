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
	"fmt"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

var _ = Describe("LocustTest Controller Integration", func() {
	var (
		testNamespace string
		testCounter   int
	)

	BeforeEach(func() {
		testCounter++
		testNamespace = fmt.Sprintf("test-ns-%d", testCounter)

		// Create namespace for test isolation
		ns := &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: testNamespace,
			},
		}
		Expect(k8sClient.Create(ctx, ns)).To(Succeed())
	})

	AfterEach(func() {
		// Cleanup namespace (cascades to all resources)
		ns := &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: testNamespace,
			},
		}
		Expect(k8sClient.Delete(ctx, ns)).To(Succeed())
	})

	// Helper to create a standard test LocustTest
	createLocustTest := func(name string) *locustv2.LocustTest {
		return &locustv2.LocustTest{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: testNamespace,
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

	// ==================== CREATE FLOW TESTS ====================
	Describe("Create Flow", func() {
		It("should handle LocustTest with maximum workers", func() {
			lt := createLocustTest("max-workers-test")
			lt.Spec.Worker.Replicas = 500 // Maximum allowed
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			workerJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "max-workers-test-worker", Namespace: testNamespace,
				}, workerJob)
			}, timeout, interval).Should(Succeed())

			Expect(*workerJob.Spec.Parallelism).To(Equal(int32(500)))
		})

		It("should create Jobs for Secret names that are not valid volume names", func() {
			lt := createLocustTest("secret-names-test")
			lt.Spec.Env = &locustv2.EnvConfig{
				SecretMounts: []locustv2.SecretMount{
					{Name: "my.secret", MountPath: "/etc/a"},
					{Name: strings.Repeat("a", 57), MountPath: "/etc/b"},
					{Name: "my.secret", MountPath: "/etc/c"},
				},
			}
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			for _, name := range []string{"secret-names-test-master", "secret-names-test-worker"} {
				Eventually(func() error {
					return k8sClient.Get(ctx, types.NamespacedName{
						Name: name, Namespace: testNamespace,
					}, &batchv1.Job{})
				}, timeout, interval).Should(Succeed())
			}
		})
	})

	// ==================== FINALIZER TESTS ====================
	Describe("Finalizer", func() {
		It("should not change the spec of a CR applied from YAML", func() {
			// Unstructured, as kubectl sends it. A typed client writes empty
			// structs such as "resources: {}" itself and would hide the problem.
			created := &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "locust.io/v2",
				"kind":       "LocustTest",
				"metadata":   map[string]any{"name": "finalizer-yaml-test", "namespace": testNamespace},
				"spec": map[string]any{
					"image":  "locustio/locust:latest",
					"master": map[string]any{"command": "locust -f /lotest/src/test.py"},
					"worker": map[string]any{"command": "locust -f /lotest/src/test.py", "replicas": int64(1)},
				},
			}}
			Expect(k8sClient.Create(ctx, created)).To(Succeed())
			Expect(created.GetGeneration()).To(Equal(int64(1)))

			// Mark both Jobs active so that the status update that sets SpecDrifted runs
			for _, name := range []string{"finalizer-yaml-test-master", "finalizer-yaml-test-worker"} {
				Eventually(func() error {
					job := &batchv1.Job{}
					if err := k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: testNamespace}, job); err != nil {
						return err
					}
					now := metav1.Now()
					job.Status.StartTime = &now
					job.Status.Active, job.Status.Ready = 1, ptr.To(int32(1))
					return k8sClient.Status().Update(ctx, job)
				}, timeout, interval).Should(Succeed())
			}

			key := types.NamespacedName{Name: "finalizer-yaml-test", Namespace: testNamespace}
			lt := &locustv2.LocustTest{}
			Eventually(func(g Gomega) {
				g.Expect(k8sClient.Get(ctx, key, lt)).To(Succeed())
				g.Expect(lt.Status.Phase).To(Equal(locustv2.PhaseRunning))
				g.Expect(lt.Status.ConnectedWorkers).To(Equal(int32(1)))
			}, timeout, interval).Should(Succeed())

			Expect(lt.Finalizers).To(ContainElement(finalizerName))
			Expect(lt.Generation).To(Equal(int64(1)))
			Expect(findCondition(lt.Status.Conditions, locustv2.ConditionTypeSpecDrifted)).To(BeNil())

			stored := created.DeepCopy()
			Expect(k8sClient.Get(ctx, key, stored)).To(Succeed())
			Expect(stored.Object["spec"]).To(Equal(created.Object["spec"]))

			// Removal must work through the same patch
			Expect(k8sClient.Delete(ctx, lt)).To(Succeed())
			Eventually(func() bool {
				return apierrors.IsNotFound(k8sClient.Get(ctx, key, &locustv2.LocustTest{}))
			}, timeout, interval).Should(BeTrue())
		})
	})

	// ==================== UPDATE NO-OP TESTS ====================
	Describe("Update NO-OP Flow", func() {
		It("should NOT create new resources when CR spec is updated", func() {
			lt := createLocustTest("update-noop-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for initial resources to be created
			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "update-noop-test-master", Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			originalUID := masterJob.UID
			originalResourceVersion := masterJob.ResourceVersion

			// Update the CR spec - retry on conflict
			Eventually(func() error {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "update-noop-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return err
				}
				updatedLT.Spec.Worker.Replicas = 10 // Change worker count
				return k8sClient.Update(ctx, updatedLT)
			}, timeout, interval).Should(Succeed())

			// Wait a bit for potential reconciliation
			Consistently(func() string {
				job := &batchv1.Job{}
				err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "update-noop-test-master", Namespace: testNamespace,
				}, job)
				if err != nil {
					return ""
				}
				return string(job.UID)
			}, "1s", interval).Should(Equal(string(originalUID)))

			// Verify resource version unchanged (no modifications)
			finalJob := &batchv1.Job{}
			Expect(k8sClient.Get(ctx, types.NamespacedName{
				Name: "update-noop-test-master", Namespace: testNamespace,
			}, finalJob)).To(Succeed())

			Expect(finalJob.ResourceVersion).To(Equal(originalResourceVersion))
		})

		It("should NOT modify worker Job when workerReplicas is changed", func() {
			lt := createLocustTest("worker-update-noop-test")
			lt.Spec.Worker.Replicas = 5
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for worker Job
			workerJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "worker-update-noop-test-worker", Namespace: testNamespace,
				}, workerJob)
			}, timeout, interval).Should(Succeed())

			Expect(*workerJob.Spec.Parallelism).To(Equal(int32(5)))
			originalUID := workerJob.UID

			// Wait for status to be initialized
			Eventually(func() string {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "worker-update-noop-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return ""
				}
				return string(updatedLT.Status.Phase)
			}, timeout, interval).Should(Equal(string(locustv2.PhaseRunning)))

			// Update workerReplicas using Eventually to handle concurrent status updates
			Eventually(func() error {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "worker-update-noop-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return err
				}
				updatedLT.Spec.Worker.Replicas = 20
				return k8sClient.Update(ctx, updatedLT)
			}, timeout, interval).Should(Succeed())

			// Worker Job should remain unchanged
			Consistently(func() int32 {
				job := &batchv1.Job{}
				err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "worker-update-noop-test-worker", Namespace: testNamespace,
				}, job)
				if err != nil {
					return -1
				}
				return *job.Spec.Parallelism
			}, "1s", interval).Should(Equal(int32(5))) // Still 5, not 20

			// UID should be the same (same Job, not recreated)
			finalJob := &batchv1.Job{}
			Expect(k8sClient.Get(ctx, types.NamespacedName{
				Name: "worker-update-noop-test-worker", Namespace: testNamespace,
			}, finalJob)).To(Succeed())

			Expect(finalJob.UID).To(Equal(originalUID))
		})

		It("should NOT modify master Job when masterCommandSeed is changed", func() {
			lt := createLocustTest("master-cmd-update-noop-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for master Job
			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "master-cmd-update-noop-test-master", Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			originalUID := masterJob.UID

			// Wait for status to be initialized
			Eventually(func() string {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "master-cmd-update-noop-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return ""
				}
				return string(updatedLT.Status.Phase)
			}, timeout, interval).Should(Equal(string(locustv2.PhaseRunning)))

			// Update masterCommand using Eventually to handle concurrent status updates
			Eventually(func() error {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "master-cmd-update-noop-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return err
				}
				updatedLT.Spec.Master.Command = "locust -f /lotest/src/new_test.py"
				return k8sClient.Update(ctx, updatedLT)
			}, timeout, interval).Should(Succeed())

			// Master Job UID should remain unchanged
			Consistently(func() types.UID {
				job := &batchv1.Job{}
				err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "master-cmd-update-noop-test-master", Namespace: testNamespace,
				}, job)
				if err != nil {
					return ""
				}
				return job.UID
			}, "1s", interval).Should(Equal(originalUID))
		})
	})
})
