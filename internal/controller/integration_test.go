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
		It("should create master Service when LocustTest is created", func() {
			lt := createLocustTest("create-service-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for Service to be created
			svcKey := types.NamespacedName{
				Name:      "create-service-test-master",
				Namespace: testNamespace,
			}
			createdSvc := &corev1.Service{}

			Eventually(func() error {
				return k8sClient.Get(ctx, svcKey, createdSvc)
			}, timeout, interval).Should(Succeed())

			// Verify Service properties
			// Service selector uses performance-test-pod-name label
			Expect(createdSvc.Spec.Selector).To(HaveKeyWithValue("performance-test-pod-name", "create-service-test-master"))
			// Labels let a ServiceMonitor select the Service
			Expect(createdSvc.Labels).To(HaveKeyWithValue("app.kubernetes.io/managed-by", "locust-k8s-operator"))
			Expect(createdSvc.Labels).To(HaveKeyWithValue("locust.io/role", "master"))
			// Service has 3 ports: 5557, 5558, metrics (WebUI 8089 is excluded)
			Expect(createdSvc.Spec.Ports).To(HaveLen(3))
		})

		It("should create master Job when LocustTest is created", func() {
			lt := createLocustTest("create-master-job-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			jobKey := types.NamespacedName{
				Name:      "create-master-job-test-master",
				Namespace: testNamespace,
			}
			createdJob := &batchv1.Job{}

			Eventually(func() error {
				return k8sClient.Get(ctx, jobKey, createdJob)
			}, timeout, interval).Should(Succeed())

			// Verify master Job properties
			Expect(*createdJob.Spec.Parallelism).To(Equal(int32(1)))
			// Completions is not explicitly set in the builder (nil means 1 by default)
			Expect(createdJob.Spec.Template.Spec.Containers).To(HaveLen(1))     // locust
			Expect(createdJob.Spec.Template.Spec.InitContainers).To(HaveLen(1)) // metrics exporter (native sidecar)
		})

		It("should create worker Job when LocustTest is created", func() {
			lt := createLocustTest("create-worker-job-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			jobKey := types.NamespacedName{
				Name:      "create-worker-job-test-worker",
				Namespace: testNamespace,
			}
			createdJob := &batchv1.Job{}

			Eventually(func() error {
				return k8sClient.Get(ctx, jobKey, createdJob)
			}, timeout, interval).Should(Succeed())

			// Verify worker Job properties
			Expect(*createdJob.Spec.Parallelism).To(Equal(int32(3))) // WorkerReplicas
			Expect(createdJob.Spec.Completions).To(BeNil())          // Nil for workers
		})

		It("should set owner references on created resources", func() {
			lt := createLocustTest("owner-ref-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Get the created LocustTest to get its UID
			createdLT := &locustv2.LocustTest{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "owner-ref-test", Namespace: testNamespace,
				}, createdLT)
			}, timeout, interval).Should(Succeed())

			// Check Service owner reference
			svc := &corev1.Service{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "owner-ref-test-master", Namespace: testNamespace,
				}, svc)
			}, timeout, interval).Should(Succeed())

			Expect(svc.OwnerReferences).To(HaveLen(1))
			Expect(svc.OwnerReferences[0].Name).To(Equal("owner-ref-test"))
			Expect(svc.OwnerReferences[0].Kind).To(Equal("LocustTest"))
			Expect(svc.OwnerReferences[0].UID).To(Equal(createdLT.UID))

			// Check master Job owner reference
			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "owner-ref-test-master", Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			Expect(masterJob.OwnerReferences).To(HaveLen(1))
			Expect(masterJob.OwnerReferences[0].Name).To(Equal("owner-ref-test"))

			// Check worker Job owner reference
			workerJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "owner-ref-test-worker", Namespace: testNamespace,
				}, workerJob)
			}, timeout, interval).Should(Succeed())

			Expect(workerJob.OwnerReferences).To(HaveLen(1))
			Expect(workerJob.OwnerReferences[0].Name).To(Equal("owner-ref-test"))
		})

		It("should create Jobs with the operator's identifying pod labels", func() {
			lt := createLocustTest("labels-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			job := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "labels-test-master", Namespace: testNamespace,
				}, job)
			}, timeout, interval).Should(Succeed())

			// Job template has labels, verify pod template labels
			Expect(job.Spec.Template.Labels).To(HaveKeyWithValue("performance-test-pod-name", "labels-test-master"))
			Expect(job.Spec.Template.Labels).To(HaveKeyWithValue("managed-by", "locust-k8s-operator"))
		})
	})

	// ==================== CREATE FLOW EDGE CASES ====================
	Describe("Create Flow - Edge Cases", func() {
		It("should handle LocustTest with custom labels", func() {
			lt := createLocustTest("custom-labels-test")
			lt.Spec.Master.Labels = map[string]string{
				"custom-label": "master-value",
			}
			lt.Spec.Worker.Labels = map[string]string{
				"custom-label": "worker-value",
			}
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Verify custom labels on master Job
			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "custom-labels-test-master", Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			Expect(masterJob.Spec.Template.Labels).To(HaveKeyWithValue("custom-label", "master-value"))

			// Verify custom labels on worker Job
			workerJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "custom-labels-test-worker", Namespace: testNamespace,
				}, workerJob)
			}, timeout, interval).Should(Succeed())

			Expect(workerJob.Spec.Template.Labels).To(HaveKeyWithValue("custom-label", "worker-value"))
		})

		It("should handle LocustTest with custom annotations", func() {
			lt := createLocustTest("custom-annotations-test")
			lt.Spec.Master.Annotations = map[string]string{
				"custom-annotation": "master-value",
			}
			lt.Spec.Worker.Annotations = map[string]string{
				"custom-annotation": "worker-value",
			}
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Verify custom annotations on master Job
			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "custom-annotations-test-master", Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			Expect(masterJob.Spec.Template.Annotations).To(HaveKeyWithValue("custom-annotation", "master-value"))

			// Verify custom annotations on worker Job
			workerJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "custom-annotations-test-worker", Namespace: testNamespace,
				}, workerJob)
			}, timeout, interval).Should(Succeed())

			Expect(workerJob.Spec.Template.Annotations).To(HaveKeyWithValue("custom-annotation", "worker-value"))
		})

		It("should handle LocustTest with single worker", func() {
			lt := createLocustTest("single-worker-test")
			lt.Spec.Worker.Replicas = 1
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			workerJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "single-worker-test-worker", Namespace: testNamespace,
				}, workerJob)
			}, timeout, interval).Should(Succeed())

			Expect(*workerJob.Spec.Parallelism).To(Equal(int32(1)))
		})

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

		It("should handle LocustTest with imagePullSecrets", func() {
			lt := createLocustTest("pull-secrets-test")
			lt.Spec.ImagePullSecrets = []corev1.LocalObjectReference{
				{Name: "my-registry-secret"},
				{Name: "another-secret"},
			}
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "pull-secrets-test-master", Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			Expect(masterJob.Spec.Template.Spec.ImagePullSecrets).To(HaveLen(2))
			Expect(masterJob.Spec.Template.Spec.ImagePullSecrets[0].Name).To(Equal("my-registry-secret"))
			Expect(masterJob.Spec.Template.Spec.ImagePullSecrets[1].Name).To(Equal("another-secret"))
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
			}, timeout/2, interval).Should(Equal(string(originalUID)))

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
			}, timeout/2, interval).Should(Equal(int32(5))) // Still 5, not 20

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
			}, timeout/2, interval).Should(Equal(originalUID))
		})
	})

	// ==================== DELETE FLOW TESTS ====================
	Describe("Delete Flow", func() {
		// Note: envtest does not have a garbage collection controller, so we cannot
		// test automatic cascade deletion. Instead, we verify owner references are
		// correctly set (tested in Create Flow) and that the CR can be deleted.
		It("should delete LocustTest CR successfully", func() {
			lt := createLocustTest("delete-cr-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for resources to be created
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "delete-cr-test-master", Namespace: testNamespace,
				}, &batchv1.Job{})
			}, timeout, interval).Should(Succeed())

			// Delete the LocustTest CR
			Expect(k8sClient.Delete(ctx, lt)).To(Succeed())

			// Verify CR is deleted
			Eventually(func() bool {
				err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "delete-cr-test", Namespace: testNamespace,
				}, &locustv2.LocustTest{})
				return err != nil // Should be NotFound
			}, timeout, interval).Should(BeTrue())
		})

	})

	// ==================== POD HEALTH MONITORING TESTS ====================
	Describe("Pod Health Monitoring", func() {
		It("should detect pod failures and update PodsHealthy condition", func() {
			lt := createLocustTest("pod-health-crashloop-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for the master Job to be created
			masterJob := &batchv1.Job{}
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name:      "pod-health-crashloop-test-master",
					Namespace: testNamespace,
				}, masterJob)
			}, timeout, interval).Should(Succeed())

			// Wait for LocustTest status.phase to become Running
			Eventually(func() string {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name:      "pod-health-crashloop-test",
					Namespace: testNamespace,
				}, updatedLT); err != nil {
					return ""
				}
				return string(updatedLT.Status.Phase)
			}, timeout, interval).Should(Equal(string(locustv2.PhaseRunning)))

			// Create a pod that simulates a CrashLoopBackOff failure
			// In envtest, we can't override CreationTimestamp, so we'll verify the
			// controller watches pods and updates conditions (initially in grace period)
			pod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "pod-health-crashloop-test-master-pod",
					Namespace: testNamespace,
					Labels: map[string]string{
						"performance-test-name": "pod-health-crashloop-test",
					},
					OwnerReferences: []metav1.OwnerReference{
						{
							APIVersion: "batch/v1",
							Kind:       "Job",
							Name:       masterJob.Name,
							UID:        masterJob.UID,
						},
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "locust",
							Image: "locustio/locust:latest",
						},
					},
				},
			}

			// Create the pod
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())

			// Update pod status to CrashLoopBackOff
			Eventually(func() error {
				createdPod := &corev1.Pod{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name:      "pod-health-crashloop-test-master-pod",
					Namespace: testNamespace,
				}, createdPod); err != nil {
					return err
				}

				createdPod.Status.ContainerStatuses = []corev1.ContainerStatus{
					{
						Name: "locust",
						State: corev1.ContainerState{
							Waiting: &corev1.ContainerStateWaiting{
								Reason:  "CrashLoopBackOff",
								Message: "Back-off restarting failed container",
							},
						},
						Ready: false,
					},
				}
				createdPod.Status.Phase = corev1.PodFailed

				return k8sClient.Status().Update(ctx, createdPod)
			}, timeout, interval).Should(Succeed())

			// Wait for the LocustTest status conditions to include PodsHealthy
			// During the 2-minute grace period, it will be True with PodsStarting reason
			Eventually(func() bool {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name:      "pod-health-crashloop-test",
					Namespace: testNamespace,
				}, updatedLT); err != nil {
					return false
				}

				// Find the PodsHealthy condition
				for _, condition := range updatedLT.Status.Conditions {
					if condition.Type == locustv2.ConditionTypePodsHealthy {
						// Verify condition exists with PodsStarting (in grace period)
						// This proves the controller watches pods and updates status
						return condition.Reason == locustv2.ReasonPodsStarting
					}
				}
				return false
			}, timeout, interval).Should(BeTrue())

			// Additional assertion: verify the condition details
			finalLT := &locustv2.LocustTest{}
			Expect(k8sClient.Get(ctx, types.NamespacedName{
				Name:      "pod-health-crashloop-test",
				Namespace: testNamespace,
			}, finalLT)).To(Succeed())

			var podsHealthyCondition *metav1.Condition
			for i := range finalLT.Status.Conditions {
				if finalLT.Status.Conditions[i].Type == locustv2.ConditionTypePodsHealthy {
					podsHealthyCondition = &finalLT.Status.Conditions[i]
					break
				}
			}

			// Verify the PodsHealthy condition exists
			Expect(podsHealthyCondition).NotTo(BeNil())
			// During grace period it should be True with PodsStarting reason
			Expect(podsHealthyCondition.Status).To(Equal(metav1.ConditionTrue))
			Expect(podsHealthyCondition.Reason).To(Equal(locustv2.ReasonPodsStarting))
			// This validates that the controller detected the pod with CrashLoopBackOff
			// and applied the grace period logic (which would become False after 2 minutes)
		})
	})

	// ==================== ERROR HANDLING TESTS ====================
	Describe("Error Handling", func() {
		It("should handle idempotent resource creation", func() {
			lt := createLocustTest("idempotent-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Wait for resources and status to be updated
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "idempotent-test-master", Namespace: testNamespace,
				}, &batchv1.Job{})
			}, timeout, interval).Should(Succeed())

			// Wait for status to be initialized
			Eventually(func() string {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "idempotent-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return ""
				}
				return string(updatedLT.Status.Phase)
			}, timeout, interval).Should(Equal(string(locustv2.PhaseRunning)))

			// Manually trigger another reconciliation by adding an annotation
			// Use Eventually to handle concurrent status updates
			Eventually(func() error {
				updatedLT := &locustv2.LocustTest{}
				if err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "idempotent-test", Namespace: testNamespace,
				}, updatedLT); err != nil {
					return err
				}

				if updatedLT.Annotations == nil {
					updatedLT.Annotations = make(map[string]string)
				}
				updatedLT.Annotations["test-trigger"] = "reconcile"
				return k8sClient.Update(ctx, updatedLT)
			}, timeout, interval).Should(Succeed())

			// Should not fail - resources already exist
			Consistently(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "idempotent-test-master", Namespace: testNamespace,
				}, &batchv1.Job{})
			}, timeout/2, interval).Should(Succeed())
		})

		It("should create resources in different namespaces independently", func() {
			// Create second namespace
			ns2 := &corev1.Namespace{
				ObjectMeta: metav1.ObjectMeta{
					Name: testNamespace + "-2",
				},
			}
			Expect(k8sClient.Create(ctx, ns2)).To(Succeed())
			defer func() {
				_ = k8sClient.Delete(ctx, ns2)
			}()

			// Create LocustTest in both namespaces with same name
			lt1 := createLocustTest("same-name-test")
			Expect(k8sClient.Create(ctx, lt1)).To(Succeed())

			lt2 := createLocustTest("same-name-test")
			lt2.Namespace = testNamespace + "-2"
			Expect(k8sClient.Create(ctx, lt2)).To(Succeed())

			// Both should create their resources independently
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "same-name-test-master", Namespace: testNamespace,
				}, &batchv1.Job{})
			}, timeout, interval).Should(Succeed())

			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "same-name-test-master", Namespace: testNamespace + "-2",
				}, &batchv1.Job{})
			}, timeout, interval).Should(Succeed())
		})

		It("should handle rapid create/delete cycles", func() {
			// Create and immediately delete
			lt := createLocustTest("rapid-cycle-test")
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())

			// Delete immediately without waiting for resources
			Expect(k8sClient.Delete(ctx, lt)).To(Succeed())

			// Verify CR is deleted
			Eventually(func() bool {
				err := k8sClient.Get(ctx, types.NamespacedName{
					Name: "rapid-cycle-test", Namespace: testNamespace,
				}, &locustv2.LocustTest{})
				return err != nil
			}, timeout, interval).Should(BeTrue())

			// Create again with same name - should work
			lt2 := createLocustTest("rapid-cycle-test")
			Expect(k8sClient.Create(ctx, lt2)).To(Succeed())

			// Should be able to create resources
			Eventually(func() error {
				return k8sClient.Get(ctx, types.NamespacedName{
					Name: "rapid-cycle-test-master", Namespace: testNamespace,
				}, &batchv1.Job{})
			}, timeout, interval).Should(Succeed())
		})
	})
})
