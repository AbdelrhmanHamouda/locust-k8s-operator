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
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admission/v1"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	locustv1 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v1"
	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
)

// createJobs matches the requests that create a Job.
var createJobs = admissionregistrationv1.RuleWithOperations{
	Operations: []admissionregistrationv1.OperationType{admissionregistrationv1.Create},
	Rule: admissionregistrationv1.Rule{
		APIGroups: []string{"batch"}, APIVersions: []string{"v1"}, Resources: []string{"jobs"},
	},
}

// envtest runs neither the Job controller nor garbage collection. These specs
// play both parts: they write Job statuses and delete what belongs to a deleted
// LocustTest.
var _ = Describe("LocustTest Lifecycle", func() {
	const settle = "1s" // long enough for the operator to act on an event

	var (
		namespace string
		counter   int
	)

	BeforeEach(func() {
		counter++
		namespace = fmt.Sprintf("lifecycle-%d", counter)
		Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}})).To(Succeed())
	})

	key := func(name string) types.NamespacedName {
		return types.NamespacedName{Namespace: namespace, Name: name}
	}
	newTest := func(name string) *locustv2.LocustTest {
		return &locustv2.LocustTest{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: locustv2.LocustTestSpec{
				Image:  "locustio/locust:old",
				Master: locustv2.MasterSpec{Command: "locust -f /lotest/src/test.py"},
				Worker: locustv2.WorkerSpec{Command: "locust -f /lotest/src/test.py", Replicas: 2},
			},
		}
	}
	getTest := func(g Gomega, name string) *locustv2.LocustTest {
		lt := &locustv2.LocustTest{}
		g.Expect(k8sClient.Get(ctx, key(name), lt)).To(Succeed())
		return lt
	}
	getJob := func(g Gomega, name string) *batchv1.Job {
		job := &batchv1.Job{}
		g.Expect(k8sClient.Get(ctx, key(name), job)).To(Succeed())
		return job
	}
	jobExists := func(name string) bool {
		err := k8sClient.Get(ctx, key(name), &batchv1.Job{})
		Expect(client.IgnoreNotFound(err)).To(Succeed())
		return err == nil
	}
	expectPhase := func(name string, phase locustv2.Phase) *locustv2.LocustTest {
		GinkgoHelper()
		var lt *locustv2.LocustTest
		Eventually(func(g Gomega) {
			lt = getTest(g, name)
			g.Expect(lt.Status.Phase).To(Equal(phase))
		}, timeout, interval).Should(Succeed())
		return lt
	}
	expectReady := func(lt *locustv2.LocustTest, status metav1.ConditionStatus, reason string, messageParts ...string) {
		GinkgoHelper()
		ready := findCondition(lt.Status.Conditions, locustv2.ConditionTypeReady)
		Expect(ready).NotTo(BeNil())
		Expect(ready.Status).To(Equal(status))
		Expect(ready.Reason).To(Equal(reason))
		for _, part := range messageParts {
			Expect(ready.Message).To(ContainSubstring(part))
		}
	}
	updateJob := func(name string, change func(job *batchv1.Job, now metav1.Time)) {
		GinkgoHelper()
		Eventually(func(g Gomega) {
			job := getJob(g, name)
			now := metav1.Now()
			if job.Status.StartTime == nil { // immutable once set
				job.Status.StartTime = &now
			}
			change(job, now)
			g.Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
		}, timeout, interval).Should(Succeed())
	}
	setActive := func(name string, active int32) {
		GinkgoHelper()
		updateJob(name, func(job *batchv1.Job, _ metav1.Time) { job.Status.Active = active })
	}
	complete := func(name string) {
		GinkgoHelper()
		updateJob(name, func(job *batchv1.Job, now metav1.Time) {
			job.Status.CompletionTime = &now
			job.Status.Active, job.Status.Succeeded = 0, 1
			job.Status.Conditions = []batchv1.JobCondition{
				{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: now},
				{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: now},
			}
		})
	}
	fail := func(name string) {
		GinkgoHelper()
		updateJob(name, func(job *batchv1.Job, now metav1.Time) {
			job.Status.Active, job.Status.Failed = 0, 1
			job.Status.Conditions = []batchv1.JobCondition{
				{Type: batchv1.JobFailureTarget, Status: corev1.ConditionTrue, LastTransitionTime: now},
				{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, LastTransitionTime: now},
			}
		})
	}
	// exitPod creates the pod of a Job and lets its Locust container end.
	exitPod := func(jobName string, code int32, message string) {
		GinkgoHelper()
		var job *batchv1.Job
		Eventually(func(g Gomega) { job = getJob(g, jobName) }, timeout, interval).Should(Succeed())
		pod := podOf(job, exited(code, "Error", message))
		final := pod.Status
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		original := pod.DeepCopy()
		pod.Status = final
		pod.Status.Phase = corev1.PodFailed
		Expect(k8sClient.Status().Patch(ctx, pod, client.MergeFrom(original))).To(Succeed())
	}
	expectCompleted := func(lt *locustv2.LocustTest, reason, message string) {
		GinkgoHelper()
		completed := findCondition(lt.Status.Conditions, locustv2.ConditionTypeTestCompleted)
		Expect(completed).NotTo(BeNil())
		Expect(completed.Status).To(Equal(metav1.ConditionTrue))
		Expect(completed.Reason).To(Equal(reason))
		Expect(completed.Message).To(Equal(message))
	}
	deleteNow := func(obj client.Object, name string) {
		GinkgoHelper()
		obj.SetName(name)
		obj.SetNamespace(namespace)
		Expect(k8sClient.Delete(ctx, obj, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	}
	// eventCount returns how often the operator emitted an event for a test.
	eventCount := func(name, reason string) func() int32 {
		return func() int32 {
			events := &corev1.EventList{}
			Expect(k8sClient.List(ctx, events, client.InNamespace(namespace))).To(Succeed())
			var count int32
			for _, e := range events.Items {
				if e.InvolvedObject.Name == name && e.Reason == reason {
					count += e.Count
				}
			}
			return count
		}
	}

	// setQuota limits the number of Jobs in the namespace. The quota controller
	// does not run, so this also writes the status.
	const jobCount = corev1.ResourceName("count/jobs.batch")
	setQuota := func(hard, used string) {
		GinkgoHelper()
		quota := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: "jobs", Namespace: namespace}}
		_, err := controllerutil.CreateOrUpdate(ctx, k8sClient, quota, func() error {
			quota.Spec.Hard = corev1.ResourceList{jobCount: resource.MustParse(hard)}
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		quota.Status.Hard = quota.Spec.Hard
		quota.Status.Used = corev1.ResourceList{jobCount: resource.MustParse(used)}
		Expect(k8sClient.Status().Update(ctx, quota)).To(Succeed())
	}
	// hangCreates holds the operator's requests to create an object whose name ends with
	// the suffix, until the returned function is called or the spec ends.
	hangCreates := func(namespace, suffix string) (release func()) {
		GinkgoHelper()
		setLabel := func(value string) {
			GinkgoHelper()
			patch := fmt.Appendf(nil, `{"metadata":{"labels":{%q:%s}}}`, createsHangLabel, value)
			Expect(k8sClient.Patch(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}},
				client.RawPatch(types.MergePatchType, patch))).To(Succeed())
		}
		release = func() { setLabel("null") }
		DeferCleanup(release)
		setLabel(strconv.Quote(suffix))
		return release
	}
	// waitUntilTaken waits until the operator works on all tests of a namespace. It then
	// creates their resources, or waits for another test.
	waitUntilTaken := func(namespace string) {
		GinkgoHelper()
		Eventually(func(g Gomega) {
			tests := &locustv2.LocustTestList{}
			g.Expect(k8sClient.List(ctx, tests, client.InNamespace(namespace))).To(Succeed())
			g.Expect(tests.Items).NotTo(BeEmpty())
			for i := range tests.Items {
				_, read := readTests.Load(client.ObjectKeyFromObject(&tests.Items[i]))
				g.Expect(read).To(BeTrue(), tests.Items[i].Name)
			}
		}, timeout, interval).Should(Succeed())
	}
	// createProbe asks the API server whether it would accept a Job.
	createProbe := func() error {
		return k8sClient.Create(ctx, &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: namespace},
			Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: "probe", Image: "probe"}},
			}}},
		}, client.DryRunAll)
	}
	// waitForReason waits until the Ready condition is False with this reason.
	waitForReason := func(name, reason string, messageParts ...string) *locustv2.LocustTest {
		GinkgoHelper()
		var lt *locustv2.LocustTest
		Eventually(func(g Gomega) {
			lt = getTest(g, name)
			ready := findCondition(lt.Status.Conditions, locustv2.ConditionTypeReady)
			g.Expect(ready).NotTo(BeNil())
			g.Expect(ready.Reason).To(Equal(reason))
		}, timeout, interval).Should(Succeed())
		expectReady(lt, metav1.ConditionFalse, reason, messageParts...)
		return lt
	}

	It("moves through the phases once, whatever the Jobs report", func() {
		watcher, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		w, err := watcher.Watch(ctx, &locustv2.LocustTestList{}, client.InNamespace(namespace))
		Expect(err).NotTo(HaveOccurred())
		defer w.Stop()

		Expect(k8sClient.Create(ctx, newTest("phases"))).To(Succeed())

		// No active pod yet, then some, then none again
		setActive("phases-worker", 1)
		setActive("phases-master", 1)
		setActive("phases-worker", 0)
		setActive("phases-master", 0)
		complete("phases-master")

		var phases []locustv2.Phase
		Eventually(func(g Gomega) {
			for {
				select {
				case e := <-w.ResultChan():
					lt, ok := e.Object.(*locustv2.LocustTest)
					g.Expect(ok).To(BeTrue())
					if len(phases) == 0 || phases[len(phases)-1] != lt.Status.Phase {
						phases = append(phases, lt.Status.Phase)
					}
				default:
					g.Expect(phases).To(ContainElement(locustv2.PhaseSucceeded))
					return
				}
			}
		}, timeout, interval).Should(Succeed())
		Expect(phases).To(Equal([]locustv2.Phase{"", locustv2.PhasePending, locustv2.PhaseRunning, locustv2.PhaseSucceeded}))
	})

	It("emits TestStarted once", func() {
		Expect(k8sClient.Create(ctx, newTest("started"))).To(Succeed())
		setActive("started-master", 1)
		expectPhase("started", locustv2.PhaseRunning)
		Eventually(eventCount("started", "TestStarted"), timeout, interval).Should(BeEquivalentTo(1))
		setActive("started-master", 0)
		Consistently(eventCount("started", "TestStarted"), settle, interval).Should(BeEquivalentTo(1))
	})

	DescribeTable("fails a running test whose Job is deleted, and does not run it again",
		func(mode, otherMode string) {
			name := "deleted-" + mode
			Expect(k8sClient.Create(ctx, newTest(name))).To(Succeed())
			setActive(name+"-master", 1)
			setActive(name+"-worker", 2)
			lt := expectPhase(name, locustv2.PhaseRunning)

			// An edited spec must not find its way into a new Job or the other Job either
			otherKey := client.ObjectKey{Namespace: lt.Namespace, Name: name + "-" + otherMode}
			before, after := &batchv1.Job{}, &batchv1.Job{}
			Expect(k8sClient.Get(ctx, otherKey, before)).To(Succeed())
			original := lt.DeepCopy()
			lt.Spec.Image = "locustio/locust:new"
			lt.Spec.Worker.Replicas++
			Expect(k8sClient.Patch(ctx, lt, client.MergeFrom(original))).To(Succeed())
			deleteNow(&batchv1.Job{}, name+"-"+mode)

			lt = expectPhase(name, locustv2.PhaseFailed)
			expectReady(lt, metav1.ConditionFalse, locustv2.ReasonJobDeleted, fmt.Sprintf("Job %q was deleted", name+"-"+mode))
			Expect(findCondition(lt.Status.Conditions, locustv2.ConditionTypeTestCompleted).Reason).To(Equal(locustv2.ReasonTestFailed))
			Eventually(eventCount(name, locustv2.ReasonJobDeleted), timeout, interval).Should(BeEquivalentTo(1))
			Consistently(func() bool { return jobExists(name + "-" + mode) }, settle, interval).Should(BeFalse())
			Expect(getTest(Default, name).Status.Phase).To(Equal(locustv2.PhaseFailed))
			Expect(k8sClient.Get(ctx, otherKey, after)).To(Succeed())
			Expect(after).To(Equal(before))
		},
		Entry("master Job", "master", "worker"),
		Entry("worker Job", "worker", "master"),
	)

	It("starts a test while the resources of 9 others can't be created", func() {
		slow := namespace + "-slow"
		Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: slow}})).To(Succeed())
		release := hangCreates(slow, "")
		// Not derived from maxConcurrentReconciles, because the docs promise 10 at once
		for i := range 9 {
			stuck := newTest(fmt.Sprintf("stuck-%d", i))
			stuck.Namespace = slow
			Expect(k8sClient.Create(ctx, stuck)).To(Succeed())
		}
		waitUntilTaken(slow)

		Expect(k8sClient.Create(ctx, newTest("free"))).To(Succeed())
		expectPhase("free", locustv2.PhaseRunning)
		getJob(Default, "free-master")
		getJob(Default, "free-worker")
		services := &corev1.ServiceList{}
		Expect(k8sClient.List(ctx, services, client.InNamespace(slow))).To(Succeed())
		Expect(services.Items).To(BeEmpty())

		release()
		Eventually(func(g Gomega) {
			tests := &locustv2.LocustTestList{}
			g.Expect(k8sClient.List(ctx, tests, client.InNamespace(slow))).To(Succeed())
			g.Expect(tests.Items).To(HaveEach(HaveField("Status.Phase", locustv2.PhaseRunning)))
		}, timeout, interval).Should(Succeed())
	})

	It("does not run a finished test again when its Jobs are cleaned up", func() {
		Expect(k8sClient.Create(ctx, newTest("cleanup"))).To(Succeed())
		complete("cleanup-master")
		expectPhase("cleanup", locustv2.PhaseSucceeded)

		deleteNow(&batchv1.Job{}, "cleanup-master")
		deleteNow(&batchv1.Job{}, "cleanup-worker")
		Consistently(func(g Gomega) {
			g.Expect(jobExists("cleanup-master")).To(BeFalse())
			g.Expect(jobExists("cleanup-worker")).To(BeFalse())
			g.Expect(getTest(g, "cleanup").Status.Phase).To(Equal(locustv2.PhaseSucceeded))
		}, settle, interval).Should(Succeed())
	})

	It("records the result of Jobs that are deleted as soon as they finish", func() {
		// As with ttlSecondsAfterFinished: 0
		Expect(k8sClient.Create(ctx, newTest("ttl-zero"))).To(Succeed())
		setActive("ttl-zero-master", 1)
		expectPhase("ttl-zero", locustv2.PhaseRunning)

		complete("ttl-zero-worker")
		deleteNow(&batchv1.Job{}, "ttl-zero-worker")
		complete("ttl-zero-master")
		deleteNow(&batchv1.Job{}, "ttl-zero-master")

		expectPhase("ttl-zero", locustv2.PhaseSucceeded)
		Consistently(func() bool { return jobExists("ttl-zero-master") || jobExists("ttl-zero-worker") }, settle, interval).Should(BeFalse())
	})

	It("reports why Locust failed", func() {
		Expect(k8sClient.Create(ctx, newTest("reason"))).To(Succeed())
		exitPod("reason-master", 1, "p95 910 ms\nis above 800 ms\n")
		fail("reason-master")

		const message = "Locust exited with code 1: p95 910 ms is above 800 ms"
		lt := expectPhase("reason", locustv2.PhaseFailed)
		expectCompleted(lt, locustv2.ReasonTestFailed, message)
		expectReady(lt, metav1.ConditionFalse, locustv2.ReasonResourcesFailed, message)
		Eventually(func(g Gomega) {
			events := &corev1.EventList{}
			g.Expect(k8sClient.List(ctx, events, client.InNamespace(namespace))).To(Succeed())
			g.Expect(events.Items).To(ContainElement(HaveField("Message", "Load test execution failed: "+message)))
		}, timeout, interval).Should(Succeed())
	})

	It("reports the message of a test that passed", func() {
		Expect(k8sClient.Create(ctx, newTest("passed"))).To(Succeed())
		exitPod("passed-master", 0, "p95 310 ms")
		complete("passed-master")
		expectCompleted(expectPhase("passed", locustv2.PhaseSucceeded), locustv2.ReasonTestSucceeded,
			"Test completed successfully: p95 310 ms")
	})

	It("reports why Locust failed when the cache does not have the final state of the pod", func() {
		original := &corev1.Namespace{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: namespace}, original)).To(Succeed())
		lagging := original.DeepCopy()
		lagging.Labels[podsLagLabel] = ""
		Expect(k8sClient.Patch(ctx, lagging, client.MergeFrom(original))).To(Succeed())

		Expect(k8sClient.Create(ctx, newTest("race"))).To(Succeed())
		exitPod("race-master", 1, "too slow")
		fail("race-master")
		expectCompleted(expectPhase("race", locustv2.PhaseFailed), locustv2.ReasonTestFailed,
			"Locust exited with code 1: too slow")
	})

	// newTestWith returns a test as a user would write it, with values in one field
	// of the spec.
	newTestWith := func(name string, values map[string]any, field ...string) *unstructured.Unstructured {
		content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(newTest(name))
		Expect(err).NotTo(HaveOccurred())
		obj := &unstructured.Unstructured{Object: content}
		obj.SetGroupVersionKind(locustv2.GroupVersion.WithKind(kindLocustTest))
		unstructured.RemoveNestedField(obj.Object, "status")
		Expect(unstructured.SetNestedMap(obj.Object, values, append([]string{"spec"}, field...)...)).To(Succeed())
		return obj
	}

	Context("with thresholds", func() {
		newThresholds := func(name string, values map[string]any) *unstructured.Unstructured {
			return newTestWith(name, values, "thresholds")
		}

		It("records the results of a test that passed", func() {
			Expect(k8sClient.Create(ctx, newThresholds("within", map[string]any{"p95": "0.5s", "failureRatio": "1%"}))).To(Succeed())
			exitPod("within-master", 0, resultOf("0"))
			complete("within-master")

			lt := expectPhase("within", locustv2.PhaseSucceeded)
			expectCompleted(lt, locustv2.ReasonTestSucceeded,
				"Test completed successfully: 48210 requests, 0.12% failed, p50 85ms, p95 312ms, p99 480ms")
			Expect(lt.Status.Results).To(HaveField("FailureRatio", "0.12%"))
			Expect(lt.Status.Results.P99Milliseconds).To(HaveValue(BeEquivalentTo(480)))
		})

		It("says which limits were exceeded", func() {
			Expect(k8sClient.Create(ctx, newThresholds("above", map[string]any{"p95": "300ms", "failureRatio": "0.1%"}))).To(Succeed())
			exitPod("above-master", 1, resultOf("1"))
			fail("above-master")

			const message = "p95 312ms is above 300ms; 0.12% of requests failed, the limit is 0.1%"
			lt := expectPhase("above", locustv2.PhaseFailed)
			expectCompleted(lt, locustv2.ReasonThresholdsFailed, message)
			expectReady(lt, metav1.ConditionFalse, locustv2.ReasonThresholdsFailed, message)
			Expect(lt.Status.Results).To(HaveField("Requests", BeEquivalentTo(48210)))
		})

		It("does not pass a test whose pod is gone", func() {
			Expect(k8sClient.Create(ctx, newThresholds("unread", map[string]any{"p95": "300ms"}))).To(Succeed())
			complete("unread-master")

			lt := expectPhase("unread", locustv2.PhaseFailed)
			expectReady(lt, metav1.ConditionFalse, locustv2.ReasonThresholdsNotEvaluated, msgPodGone+". "+msgRunAgain)
			Expect(lt.Status.Results).To(BeNil())
		})

		// The API server has to accept results without response times
		It("says why a limit could not be checked", func() {
			Expect(k8sClient.Create(ctx, newThresholds("untimed", map[string]any{"p95": "300ms"}))).To(Succeed())
			exitPod("untimed-master", 1, resultOf("1", `"p50":85,"p95":312,"p99":480`, `"p50":null,"p95":null,"p99":null`))
			fail("untimed-master")

			lt := expectPhase("untimed", locustv2.PhaseFailed)
			expectCompleted(lt, locustv2.ReasonThresholdsNotEvaluated,
				"The thresholds could not be evaluated: p95 is unknown, because too few requests reported a response time")
			Expect(lt.Status.Results).To(HaveField("Requests", BeEquivalentTo(48210)))
			Expect(lt.Status.Results.P95Milliseconds).To(BeNil())
		})

		// The CRD has to do this, since the webhook is optional
		DescribeTable("only accepts valid limits",
			func(values map[string]any, message string) {
				err := k8sClient.Create(ctx, newThresholds("limits", values), client.DryRunAll)
				if message == "" {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(MatchError(apierrors.IsInvalid, "IsInvalid"))
					Expect(err.Error()).To(ContainSubstring(message))
				}
			},
			Entry("all", map[string]any{"p50": "200ms", "p95": "1m30s", "p99": "1.5s", "failureRatio": "0.25%"}, ""),
			Entry("the lowest", map[string]any{"p50": "1ms", "p95": "0.001s", "p99": "1.5ms"}, ""),
			Entry("no errors", map[string]any{"failureRatio": "0%"}, ""),
			Entry("everything may fail", map[string]any{"failureRatio": "100%"}, ""),
			Entry("none", map[string]any{}, "should have at least 1 properties"),
			Entry("only an unknown one", map[string]any{"p75": "1s"}, "should have at least 1 properties"),
			Entry("no unit", map[string]any{"p95": "500"}, "spec.thresholds.p95"),
			Entry("a number", map[string]any{"p95": int64(500)}, "spec.thresholds.p95"),
			Entry("a space", map[string]any{"p95": "500 ms"}, "spec.thresholds.p95"),
			Entry("days", map[string]any{"p95": "1d"}, "spec.thresholds.p95"),
			Entry("empty", map[string]any{"p95": ""}, "spec.thresholds.p95"),
			Entry("zero", map[string]any{"p99": "0s"}, "must be at least 1ms"),
			Entry("below a millisecond", map[string]any{"p50": "0.9ms"}, "must be at least 1ms"),
			Entry("microseconds", map[string]any{"p50": "5000us"}, "spec.thresholds.p50"),
			Entry("microseconds as Go writes them", map[string]any{"p95": "5000µs"}, "spec.thresholds.p95"),
			Entry("nanoseconds", map[string]any{"p99": "5000000ns"}, "spec.thresholds.p99"),
			Entry("negative", map[string]any{"p95": "-1s"}, "spec.thresholds.p95"),
			// Go cannot read this one, so it would stop the operator from listing any test
			Entry("too long for a duration", map[string]any{"p95": "9999999999999h"}, "spec.thresholds.p95"),
			Entry("no percent sign", map[string]any{"failureRatio": "0.01"}, "spec.thresholds.failureRatio"),
			Entry("above 100%", map[string]any{"failureRatio": "100.1%"}, "spec.thresholds.failureRatio"),
			Entry("three digits", map[string]any{"failureRatio": "101%"}, "spec.thresholds.failureRatio"),
			Entry("below 0%", map[string]any{"failureRatio": "-1%"}, "spec.thresholds.failureRatio"),
			Entry("too many decimals", map[string]any{"failureRatio": "0.00001%"}, "spec.thresholds.failureRatio"),
			Entry("empty ratio", map[string]any{"failureRatio": ""}, "spec.thresholds.failureRatio"),
		)
	})

	Context("with workers that wait for the master", func() {
		newWaiting := func(name string, wait time.Duration) *locustv2.LocustTest {
			lt := newTest(name)
			lt.Spec.Worker.Startup = &locustv2.WorkerStartupConfig{
				Policy: locustv2.StartupPolicyMasterReady, Timeout: &metav1.Duration{Duration: wait}}
			return lt
		}
		held := func(name string) func(Gomega) {
			return func(g Gomega) {
				g.Expect(getJob(g, name+"-worker").Spec.Suspend).To(HaveValue(BeTrue()))
			}
		}
		// expectWaiting waits for both Jobs and checks what the status says
		expectWaiting := func(name string) {
			GinkgoHelper()
			lt := waitForReason(name, locustv2.ReasonWaitingForMaster)
			Expect(lt.Status.Phase).To(Equal(locustv2.PhasePending))
			Expect(lt.Status.StartTime).To(BeNil())
			Expect(findCondition(lt.Status.Conditions, locustv2.ConditionTypeWorkersConnected).Reason).To(Equal(locustv2.ReasonWaitingForMaster))
			held(name)(Default)
		}
		expectStarted := func(name string, reason string) *locustv2.LocustTest {
			GinkgoHelper()
			lt := expectPhase(name, locustv2.PhaseRunning)
			expectReady(lt, metav1.ConditionTrue, reason)
			Expect(lt.Status.StartTime).NotTo(BeNil())
			Expect(getJob(Default, name+"-worker").Spec.Suspend).To(HaveValue(BeFalse()))
			return lt
		}
		// setMaster writes the status that the kubelet gives a running master pod
		setMaster := func(name string, ready bool) {
			GinkgoHelper()
			pod := livePodOf(getJob(Default, name+"-master"), runningSince(0), ready)
			Expect(client.IgnoreAlreadyExists(k8sClient.Create(ctx, pod.DeepCopy()))).To(Succeed())
			Expect(k8sClient.Status().Update(ctx, pod)).To(Succeed())
		}

		It("starts the workers when the master pod becomes ready", func() {
			Expect(k8sClient.Create(ctx, newWaiting("ready", time.Hour))).To(Succeed())
			expectWaiting("ready")
			service := &corev1.Service{}
			Expect(k8sClient.Get(ctx, key("ready-master"), service)).To(Succeed())
			Expect(service.Spec.PublishNotReadyAddresses).To(BeTrue())

			setMaster("ready", false)
			Consistently(held("ready"), settle, interval).Should(Succeed())
			before := getJob(Default, "ready-worker")

			ip := service.Spec.ClusterIP
			deleteNow(&corev1.Service{}, "ready-master")
			Eventually(func(g Gomega) {
				service = &corev1.Service{}
				g.Expect(k8sClient.Get(ctx, key("ready-master"), service)).To(Succeed())
				g.Expect(service.Spec.ClusterIP).To(Equal(ip))
			}, timeout, interval).Should(Succeed())
			Expect(before.Spec.Template.Spec.HostAliases).To(ConsistOf(HaveField("IP", ip)))

			setMaster("ready", true)
			expectStarted("ready", locustv2.ReasonResourcesCreated)
			after := getJob(Default, "ready-worker")
			Expect(after.UID).To(Equal(before.UID))
			Expect(after.Spec.Template).To(Equal(before.Spec.Template))

			// Losing readiness under load has no consequences
			setMaster("ready", false)
			Consistently(func(g Gomega) {
				g.Expect(getTest(g, "ready").Status.Phase).To(Equal(locustv2.PhaseRunning))
				g.Expect(getJob(g, "ready-worker").Spec.Suspend).To(HaveValue(BeFalse()))
			}, settle, interval).Should(Succeed())
			Expect(eventCount("ready", "TestStarted")()).To(BeEquivalentTo(1))
			Expect(eventCount("ready", locustv2.ReasonWorkerStartupTimeout)()).To(BeZero())
		})

		It("starts the workers with a warning when the timeout has passed", func() {
			Expect(k8sClient.Create(ctx, newWaiting("late", 3*time.Second))).To(Succeed())
			expectWaiting("late")
			setMaster("late", false)
			Consistently(held("late"), settle, interval).Should(Succeed())
			lt := expectStarted("late", locustv2.ReasonWorkerStartupTimeout)
			expectReady(lt, metav1.ConditionTrue, locustv2.ReasonWorkerStartupTimeout, "not ready within 3s", "started anyway")
			Eventually(eventCount("late", locustv2.ReasonWorkerStartupTimeout), timeout, interval).Should(BeEquivalentTo(1))
		})

		It("fails a test whose master completes before the workers are started", func() {
			Expect(k8sClient.Create(ctx, newWaiting("early", time.Hour))).To(Succeed())
			expectWaiting("early")
			complete("early-master")
			lt := expectPhase("early", locustv2.PhaseFailed)
			expectCompleted(lt, locustv2.ReasonTestFailed, "Locust ended before the workers were started")
			Expect(lt.Status.StartTime).To(BeNil())
			held("early")(Default)
		})

		It("carries on after a restart of the operator", func() {
			Expect(k8sClient.Create(ctx, newWaiting("restart", time.Hour))).To(Succeed())
			expectWaiting("restart")
			setMaster("restart", false)

			stopOperator()
			func() {
				defer startOperator() // the other specs need it, even if this one fails
				setMaster("restart", true)
			}()
			expectStarted("restart", locustv2.ReasonResourcesCreated)
		})

		It("starts everything together by default", func() {
			lt := newTest("parallel")
			lt.Spec.Worker.Startup = &locustv2.WorkerStartupConfig{} // the CRD fills in the default
			for _, test := range []*locustv2.LocustTest{newTest("default"), lt} {
				Expect(k8sClient.Create(ctx, test)).To(Succeed())
				expectReady(expectPhase(test.Name, locustv2.PhaseRunning), metav1.ConditionTrue, locustv2.ReasonResourcesCreated)
				service := &corev1.Service{}
				Expect(k8sClient.Get(ctx, key(test.Name+"-master"), service)).To(Succeed())
				Expect(service.Spec.PublishNotReadyAddresses).To(BeTrue())
				Expect(getJob(Default, test.Name+"-master").Spec.Template.Spec.Containers[0].ReadinessProbe).To(BeNil())
				worker := getJob(Default, test.Name+"-worker")
				Expect(worker.Spec.Suspend).To(HaveValue(BeFalse()))
				Expect(worker.Annotations).To(BeEmpty())
			}
			Expect(getTest(Default, "parallel").Spec.Worker.Startup).To(Equal(
				&locustv2.WorkerStartupConfig{Policy: locustv2.StartupPolicyParallel}))
		})

		// The CRD has to do this, since the webhook is optional
		DescribeTable("only accepts a valid startup",
			func(startup map[string]any, message string) {
				err := k8sClient.Create(ctx, newTestWith("startup", startup, "worker", "startup"), client.DryRunAll)
				if message == "" {
					Expect(err).NotTo(HaveOccurred())
				} else {
					Expect(err).To(MatchError(apierrors.IsInvalid, "IsInvalid"))
					Expect(err.Error()).To(ContainSubstring(message))
				}
			},
			Entry("empty", map[string]any{}, ""),
			Entry("only the policy", map[string]any{"policy": "MasterReady"}, ""),
			Entry("both", map[string]any{"policy": "MasterReady", "timeout": "1m30s"}, ""),
			Entry("only a timeout", map[string]any{"timeout": "1m"}, "timeout needs the policy MasterReady"),
			Entry("unknown policy", map[string]any{"policy": "masterReady"}, "spec.worker.startup.policy"),
			Entry("zero", map[string]any{"timeout": "0s"}, "must be greater than 0"),
			Entry("negative", map[string]any{"timeout": "-1m"}, "spec.worker.startup.timeout"),
			Entry("too long for a duration", map[string]any{"timeout": "9999999999999h"}, "spec.worker.startup.timeout"),
		)
	})

	// The order of events in a cluster with Kubernetes 1.31 or later. The Job is
	// marked as failed only when the pod is gone.
	DescribeTable("says that the master was disrupted",
		func(name string, limits map[string]any, evict, restart bool, code int32, message, want string) {
			lt := newTestWith(name, map[string]any{}, "scheduling")
			if limits != nil {
				lt = newTestWith(name, limits, "thresholds")
			}
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())
			expectPhase(name, locustv2.PhaseRunning)
			master := name + "-master"
			patch := func(obj client.Object, change func(), write func(client.Object, client.Patch) error) {
				GinkgoHelper()
				original := obj.DeepCopyObject().(client.Object)
				change()
				Expect(write(obj, client.MergeFrom(original))).To(Succeed())
			}
			spec := func(obj client.Object, p client.Patch) error { return k8sClient.Patch(ctx, obj, p) }
			status := func(obj client.Object, p client.Patch) error { return k8sClient.Status().Patch(ctx, obj, p) }

			pod := livePodOf(getJob(Default, master), runningSince(0), true)
			running := pod.Status
			pod.Spec.NodeName = "node" // without a node there is no grace period
			pod.Finalizers = []string{batchv1.JobTrackingFinalizer}
			Expect(k8sClient.Create(ctx, pod)).To(Succeed())
			patch(pod, func() { pod.Status = running; pod.Status.Phase = corev1.PodRunning }, status)

			By("stopping the pod")
			if evict {
				Expect(k8sClient.SubResource("eviction").Create(ctx, pod, &policyv1.Eviction{})).To(Succeed())
			} else {
				Expect(k8sClient.Delete(ctx, pod)).To(Succeed())
			}
			Expect(k8sClient.Get(ctx, key(pod.Name), pod)).To(Succeed())
			Expect(pod.DeletionTimestamp).NotTo(BeNil())
			start := func() {}
			if restart {
				Eventually(func(g Gomega) {
					healthy := findCondition(getTest(g, name).Status.Conditions, locustv2.ConditionTypePodsHealthy)
					g.Expect(healthy.Reason).To(Equal(locustv2.ReasonMasterDisrupted))
				}, timeout, interval).Should(Succeed())
				stopOperator()
				start = sync.OnceFunc(startOperator)
				defer start() // the other specs need it, even if this one fails
			}

			By("playing the Job controller, which lets go of the pod")
			updateJob(master, func(job *batchv1.Job, now metav1.Time) {
				job.Status.Active = 0
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailureTarget, Status: corev1.ConditionTrue, LastTransitionTime: now}}
			})
			patch(pod, func() { pod.Finalizers = nil }, spec)

			By("playing the kubelet, which writes the final state and deletes the pod")
			patch(pod, func() {
				end := exited(code, "Error", message)
				end.Terminated.FinishedAt = metav1.Now()
				pod.Status.ContainerStatuses[0].State = end
				pod.Status.Phase = corev1.PodFailed
			}, status)
			Expect(k8sClient.Delete(ctx, pod, client.GracePeriodSeconds(0))).To(Succeed())
			Expect(apierrors.IsNotFound(k8sClient.Get(ctx, key(pod.Name), pod))).To(BeTrue())

			By("playing the Job controller, which marks the Job as failed")
			fail(master)
			start()

			ended := expectPhase(name, locustv2.PhaseFailed)
			expectCompleted(ended, locustv2.ReasonMasterDisrupted, want)
			expectReady(ended, metav1.ConditionFalse, locustv2.ReasonMasterDisrupted, want)
			if limits != nil {
				Expect(ended.Status.Results).To(HaveField("Requests", BeEquivalentTo(48210)))
			}
		},
		Entry("when its pod is evicted", "evicted", nil, true, false, int32(0), "",
			"Test failed, but Locust exited with code 0. The pod failed with reason EvictionByEvictionAPI: Eviction API: evicting"),
		Entry("when its pod is evicted, with the results", "evicted-limits", map[string]any{"p95": "500ms"}, true, false,
			int32(1), resultOf("1", `"terminated":false`, `"terminated":true`),
			"Locust was told to stop (SIGTERM) before it ended by itself. "+
				"The pod failed with reason EvictionByEvictionAPI: Eviction API: evicting. "+msgRunAgain),
		Entry("when its pod is deleted", "deleted-pod", nil, false, false, int32(1), "",
			"Locust exited with code 1. The pod was deleted before Locust ended"),
		Entry("when the operator is restarted while the pod stops", "evicted-restart", nil, true, true, int32(0), "",
			"Test failed. The pod failed with reason EvictionByEvictionAPI: Eviction API: evicting"),
	)

	It("does not wait for the pod of a finished Job that is gone", func() {
		Expect(k8sClient.Create(ctx, newTest("no-pod"))).To(Succeed())
		fail("no-pod-master")
		expectCompleted(expectPhase("no-pod", locustv2.PhaseFailed), locustv2.ReasonTestFailed, "Test failed")
	})

	It("counts ready workers, and keeps the number when they end", func() {
		workers := func(active, ready, succeeded int32) {
			GinkgoHelper()
			updateJob("ready-worker", func(job *batchv1.Job, _ metav1.Time) {
				job.Status.Active, job.Status.Ready, job.Status.Succeeded = active, &ready, succeeded
			})
		}
		expectWorkers := func(count int32, status metav1.ConditionStatus, message string) {
			GinkgoHelper()
			Eventually(func(g Gomega) {
				lt := getTest(g, "ready")
				g.Expect(lt.Status.ConnectedWorkers).To(Equal(count))
				cond := findCondition(lt.Status.Conditions, locustv2.ConditionTypeWorkersConnected)
				g.Expect(cond).NotTo(BeNil())
				g.Expect(cond.Status).To(Equal(status))
				g.Expect(cond.Message).To(Equal(message))
			}, timeout, interval).Should(Succeed())
		}

		Expect(k8sClient.Create(ctx, newTest("ready"))).To(Succeed())
		workers(2, 0, 0)
		expectWorkers(0, metav1.ConditionFalse, "0/2 workers became ready")
		// Pods that are only active do not count
		Consistently(func(g Gomega) {
			g.Expect(getTest(g, "ready").Status.ConnectedWorkers).To(BeZero())
		}, settle, interval).Should(Succeed())
		workers(2, 1, 0)
		expectWorkers(1, metav1.ConditionFalse, "1/2 workers became ready")
		workers(2, 2, 0)
		expectWorkers(2, metav1.ConditionTrue, "2/2 workers became ready")
		workers(0, 0, 2)
		complete("ready-master")
		expectPhase("ready", locustv2.PhaseSucceeded)
		expectWorkers(2, metav1.ConditionTrue, "2/2 workers became ready")
	})

	getService := func(g Gomega, name string) *corev1.Service {
		service := &corev1.Service{}
		g.Expect(k8sClient.Get(ctx, key(name), service)).To(Succeed())
		return service
	}
	// expectMasterIP checks that the workers know the IP of the master Service.
	expectMasterIP := func(name string) string {
		GinkgoHelper()
		ip := getService(Default, name+"-master").Spec.ClusterIP
		Expect(ip).NotTo(BeEmpty())
		Expect(getJob(Default, name+"-worker").Spec.Template.Spec.HostAliases).To(Equal(
			[]corev1.HostAlias{{IP: ip, Hostnames: []string{name + "-master"}}}))
		return ip
	}

	It("creates a deleted Service again and leaves the Jobs alone", func() {
		Expect(k8sClient.Create(ctx, newTest("service"))).To(Succeed())
		setActive("service-master", 1)
		expectPhase("service", locustv2.PhaseRunning)
		master, worker := getJob(Default, "service-master"), getJob(Default, "service-worker")
		ip := expectMasterIP("service")

		deleteNow(&corev1.Service{}, "service-master")

		Eventually(func() error {
			return k8sClient.Get(ctx, key("service-master"), &corev1.Service{})
		}, timeout, interval).Should(Succeed())
		Eventually(eventCount("service", "ResourceDeleted"), timeout, interval).Should(BeEquivalentTo(1))
		Expect(expectMasterIP("service")).To(Equal(ip))
		Expect(getJob(Default, "service-master").UID).To(Equal(master.UID))
		Expect(getJob(Default, "service-worker").UID).To(Equal(worker.UID))
		Expect(getTest(Default, "service").Status.Phase).To(Equal(locustv2.PhaseRunning))
	})

	It("creates a deleted Service with another IP if its own is taken", func() {
		Expect(k8sClient.Create(ctx, newTest("ip"))).To(Succeed())
		expectPhase("ip", locustv2.PhaseRunning)
		ip := expectMasterIP("ip")

		stopOperator()
		func() {
			defer startOperator() // the other specs need it, even if this one fails
			deleteNow(&corev1.Service{}, "ip-master")
			Eventually(func() error { // the IP is released a little later
				return k8sClient.Create(ctx, &corev1.Service{
					ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: namespace},
					Spec:       corev1.ServiceSpec{ClusterIP: ip, Ports: []corev1.ServicePort{{Port: 80}}},
				})
			}, timeout, interval).Should(Succeed())
		}()

		Eventually(func(g Gomega) {
			g.Expect(getService(g, "ip-master").Spec.ClusterIP).NotTo(Or(BeEmpty(), Equal(ip)))
		}, timeout, interval).Should(Succeed())
		expectReady(expectPhase("ip", locustv2.PhaseRunning), metav1.ConditionTrue, locustv2.ReasonResourcesCreated)
	})

	It("does not use the Jobs of another test whose name maps to the same names", func() {
		Expect(k8sClient.Create(ctx, newTest("a.b"))).To(Succeed())
		first := expectPhase("a.b", locustv2.PhaseRunning)
		master := getJob(Default, "a-b-master")
		Expect(metav1.IsControlledBy(master, first)).To(BeTrue())

		Expect(k8sClient.Create(ctx, newTest("a-b"))).To(Succeed())

		second := expectPhase("a-b", locustv2.PhaseFailed)
		expectReady(second, metav1.ConditionFalse, locustv2.ReasonNameConflict, `"a-b-master"`, `LocustTest "a.b"`)
		Eventually(eventCount("a-b", locustv2.ReasonNameConflict), timeout, interval).Should(BeEquivalentTo(1))

		// The first test is not affected, also when the second one goes
		Expect(k8sClient.Delete(ctx, second)).To(Succeed())
		Consistently(func(g Gomega) {
			g.Expect(getJob(g, "a-b-master").ResourceVersion).To(Equal(master.ResourceVersion))
			g.Expect(getTest(g, "a.b").Status.Phase).To(Equal(locustv2.PhaseRunning))
		}, settle, interval).Should(Succeed())
	})

	It("waits for the resources of an earlier test with the same name", func() {
		Expect(k8sClient.Create(ctx, newTest("again"))).To(Succeed())
		first := expectPhase("again", locustv2.PhaseRunning)
		Expect(k8sClient.Delete(ctx, first)).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, key("again"), &locustv2.LocustTest{}))
		}, timeout, interval).Should(BeTrue())

		Expect(k8sClient.Create(ctx, newTest("again"))).To(Succeed())
		waitForReason("again", locustv2.ReasonWaitingForDeletion)
		Expect(getTest(Default, "again").Status.Phase).To(Equal(locustv2.PhasePending))

		// What garbage collection does
		deleteNow(&batchv1.Job{}, "again-worker")
		deleteNow(&batchv1.Job{}, "again-master")
		deleteNow(&corev1.Service{}, "again-master")

		second := expectPhase("again", locustv2.PhaseRunning)
		expectReady(second, metav1.ConditionTrue, locustv2.ReasonResourcesCreated)
		Expect(metav1.IsControlledBy(getJob(Default, "again-master"), second)).To(BeTrue())
		Expect(metav1.IsControlledBy(getJob(Default, "again-worker"), second)).To(BeTrue())
	})

	It("fails a test whose Job the API server rejects as invalid", func() {
		lt := newTest("invalid")
		lt.Spec.Master.Labels = map[string]string{"team": "not a label value"}
		Expect(k8sClient.Create(ctx, lt)).To(Succeed())

		lt = expectPhase("invalid", locustv2.PhaseFailed)
		expectReady(lt, metav1.ConditionFalse, locustv2.ReasonResourceInvalid, `Job "invalid-master"`, "not a label value")
		Eventually(eventCount("invalid", locustv2.ReasonResourceInvalid), timeout, interval).Should(BeEquivalentTo(1))
	})

	It("reports a quota that blocks the Jobs, and starts the test once it allows them", func() {
		setQuota("0", "0")
		Eventually(createProbe, timeout, interval).Should(MatchError(apierrors.IsForbidden, "IsForbidden"))

		Expect(k8sClient.Create(ctx, newTest("quota"))).To(Succeed())
		waitForReason("quota", locustv2.ReasonResourceForbidden, "exceeded quota")
		Expect(getTest(Default, "quota").Status.Phase).To(Equal(locustv2.PhasePending))

		setQuota("2", "0")
		lt := expectPhase("quota", locustv2.PhaseRunning)
		expectReady(lt, metav1.ConditionTrue, locustv2.ReasonResourcesCreated)
		Eventually(eventCount("quota", locustv2.ReasonResourceForbidden), timeout, interval).Should(BeEquivalentTo(1))
	})

	It("does not split a quota between two tests", func() {
		setQuota("0", "0")
		Eventually(createProbe, timeout, interval).Should(MatchError(apierrors.IsForbidden, "IsForbidden"))
		setQuota("2", "0")
		Eventually(createProbe, timeout, interval).Should(Succeed())

		release := hangCreates(namespace, "worker")
		Expect(k8sClient.Create(ctx, newTest("a"))).To(Succeed())
		Expect(k8sClient.Create(ctx, newTest("b"))).To(Succeed())
		waitUntilTaken(namespace)
		Eventually(func() bool { return jobExists("a-master") || jobExists("b-master") }, timeout, interval).Should(BeTrue())
		Consistently(func() bool { return jobExists("a-master") && jobExists("b-master") }, settle, interval).Should(BeFalse())
		first, second := "a", "b"
		if jobExists("b-master") {
			first, second = second, first
		}

		release()
		expectPhase(first, locustv2.PhaseRunning)
		getJob(Default, first+"-master")
		getJob(Default, first+"-worker")
		lt := waitForReason(second, locustv2.ReasonResourceForbidden, "exceeded quota")
		Expect(lt.Status.Phase).To(Equal(locustv2.PhasePending))
	})

	It("creates nothing for a test that is deleted while it waits for another one", func() {
		release := hangCreates(namespace, "worker")
		Expect(k8sClient.Create(ctx, newTest("slow"))).To(Succeed())
		Eventually(func() bool { return jobExists("slow-master") }, timeout, interval).Should(BeTrue())

		Expect(k8sClient.Create(ctx, newTest("waiting"))).To(Succeed())
		waitUntilTaken(namespace)
		getWaitingService := func() error { return k8sClient.Get(ctx, key("waiting-master"), &corev1.Service{}) }
		Consistently(getWaitingService, settle, interval).Should(MatchError(apierrors.IsNotFound, "IsNotFound"))
		deleteNow(&locustv2.LocustTest{}, "waiting")
		release()

		expectPhase("slow", locustv2.PhaseRunning)
		Eventually(func() error {
			return k8sClient.Get(ctx, key("waiting"), &locustv2.LocustTest{})
		}, timeout, interval).Should(MatchError(apierrors.IsNotFound, "IsNotFound"))
		Expect(getWaitingService()).To(MatchError(apierrors.IsNotFound, "IsNotFound"))
		Expect(jobExists("waiting-master")).To(BeFalse())
		Expect(jobExists("waiting-worker")).To(BeFalse())
	})

	It("keeps the result of a finished test when it is written through v1", func() {
		v1Test := func() *locustv1.LocustTest {
			GinkgoHelper()
			lt := &locustv1.LocustTest{}
			Expect(k8sClient.Get(ctx, key("v1"), lt)).To(Succeed())
			return lt
		}
		patchV1 := func(change func(*locustv1.LocustTest)) {
			GinkgoHelper()
			lt := v1Test()
			original := lt.DeepCopy()
			change(lt)
			Expect(k8sClient.Patch(ctx, lt, client.MergeFrom(original))).To(Succeed())
		}

		// The conversion webhook may still be starting
		Eventually(func() error {
			return k8sClient.Create(ctx, &locustv1.LocustTest{
				ObjectMeta: metav1.ObjectMeta{Name: "v1", Namespace: namespace},
				Spec: locustv1.LocustTestSpec{
					Image: "locustio/locust:old", MasterCommandSeed: "locust", WorkerCommandSeed: "locust", WorkerReplicas: 2,
				},
			})
		}, timeout, interval).Should(Succeed())
		expectPhase("v1", locustv2.PhaseRunning)
		complete("v1-master")
		finished := expectPhase("v1", locustv2.PhaseSucceeded)
		Expect(v1Test().Status).To(Equal(finished.Status), "v1 must show the whole status")

		// As after ttlSecondsAfterFinished
		deleteNow(&batchv1.Job{}, "v1-master")
		deleteNow(&batchv1.Job{}, "v1-worker")

		patchV1(func(lt *locustv1.LocustTest) { lt.Labels = map[string]string{"team": "a"} })
		Expect(getTest(Default, "v1").Status).To(Equal(finished.Status))
		patchV1(func(lt *locustv1.LocustTest) { lt.Spec.Image = "locustio/locust:new" })
		Expect(getTest(Default, "v1").Spec.Image).To(Equal("locustio/locust:new"))

		Consistently(func(g Gomega) {
			g.Expect(getTest(g, "v1").Status).To(Equal(finished.Status))
			g.Expect(jobExists("v1-master")).To(BeFalse())
			g.Expect(jobExists("v1-worker")).To(BeFalse())
		}, "2s", interval).Should(Succeed())
	})

	It("waits while an admission policy refuses the Jobs, and starts the test once it allows them", func() {
		inNamespace := &metav1.LabelSelector{MatchLabels: map[string]string{corev1.LabelMetadataName: namespace}}
		policy := &admissionregistrationv1.ValidatingAdmissionPolicy{
			ObjectMeta: metav1.ObjectMeta{Name: namespace},
			Spec: admissionregistrationv1.ValidatingAdmissionPolicySpec{
				MatchConstraints: &admissionregistrationv1.MatchResources{ResourceRules: []admissionregistrationv1.NamedRuleWithOperations{
					{RuleWithOperations: createJobs}}},
				// Without a reason, the API server answers "Invalid"
				Validations: []admissionregistrationv1.Validation{{Expression: "false", Message: "not in this namespace"}},
			},
		}
		binding := &admissionregistrationv1.ValidatingAdmissionPolicyBinding{
			ObjectMeta: metav1.ObjectMeta{Name: namespace},
			Spec: admissionregistrationv1.ValidatingAdmissionPolicyBindingSpec{
				PolicyName:        namespace,
				ValidationActions: []admissionregistrationv1.ValidationAction{admissionregistrationv1.Deny},
				MatchResources:    &admissionregistrationv1.MatchResources{NamespaceSelector: inNamespace},
			},
		}
		Expect(k8sClient.Create(ctx, policy)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, policy))).To(Succeed()) })
		Expect(k8sClient.Create(ctx, binding)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, binding))).To(Succeed()) })
		// A policy that is not compiled yet is refused as Forbidden
		Eventually(createProbe, "20s", interval).Should(MatchError(apierrors.IsInvalid, "IsInvalid"))

		Expect(k8sClient.Create(ctx, newTest("policy"))).To(Succeed())
		waitForReason("policy", locustv2.ReasonResourceForbidden, `Job "policy-master"`, "not in this namespace")
		Expect(getTest(Default, "policy").Status.Phase).To(Equal(locustv2.PhasePending))

		Expect(k8sClient.Delete(ctx, binding)).To(Succeed())
		Eventually(createProbe, "20s", interval).Should(Succeed())
		var lt *locustv2.LocustTest
		Eventually(func(g Gomega) { // the retry backoff has grown by now
			lt = getTest(g, "policy")
			g.Expect(lt.Status.Phase).To(Equal(locustv2.PhaseRunning))
		}, "40s", interval).Should(Succeed())
		expectReady(lt, metav1.ConditionTrue, locustv2.ReasonResourcesCreated)
		Eventually(eventCount("policy", locustv2.ReasonResourceForbidden), timeout, interval).Should(BeEquivalentTo(1))
	})

	DescribeTable("does not fail a test because of an admission webhook",
		func(name, reason string, result *metav1.Status) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				review := admissionv1.AdmissionReview{}
				if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				review.Response = &admissionv1.AdmissionResponse{UID: review.Request.UID, Result: result}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(review)
			}))
			DeferCleanup(server.Close)
			webhook := &admissionregistrationv1.ValidatingWebhookConfiguration{
				ObjectMeta: metav1.ObjectMeta{Name: namespace},
				Webhooks: []admissionregistrationv1.ValidatingWebhook{{
					Name:  "deny.example.com",
					Rules: []admissionregistrationv1.RuleWithOperations{createJobs},
					ClientConfig: admissionregistrationv1.WebhookClientConfig{
						URL:      &server.URL,
						CABundle: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}),
					},
					NamespaceSelector:       &metav1.LabelSelector{MatchLabels: map[string]string{corev1.LabelMetadataName: namespace}},
					SideEffects:             ptr.To(admissionregistrationv1.SideEffectClassNone),
					AdmissionReviewVersions: []string{"v1"},
				}},
			}
			Expect(k8sClient.Create(ctx, webhook)).To(Succeed())
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, webhook)).To(Succeed()) })
			Eventually(createProbe, timeout, interval).Should(MatchError(ContainSubstring("not today")))

			Expect(k8sClient.Create(ctx, newTest(name))).To(Succeed())
			waitForReason(name, reason, "not today")
			Consistently(func(g Gomega) {
				g.Expect(getTest(g, name).Status.Phase).To(Equal(locustv2.PhasePending))
			}, settle, interval).Should(Succeed())
			Eventually(eventCount(name, reason), timeout, interval).Should(BeEquivalentTo(1))
		},
		Entry("that answers 422", "hook-422", locustv2.ReasonResourceForbidden,
			&metav1.Status{Code: http.StatusUnprocessableEntity, Message: "not today"}),
		Entry("that names an invalid field", "hook-field", locustv2.ReasonResourceForbidden,
			&metav1.Status{Code: http.StatusUnprocessableEntity, Reason: metav1.StatusReasonInvalid, Message: "not today",
				Details: &metav1.StatusDetails{Causes: []metav1.StatusCause{{Field: "spec.template.spec.containers[0].image"}}}}),
		Entry("that gives no code", "hook-400", locustv2.ReasonResourceCreateFailed,
			&metav1.Status{Message: "not today"}),
	)

	It("deletes the master Job of a test whose worker Job is rejected", func() {
		lt := newTest("no-worker")
		lt.Spec.Worker.Labels = map[string]string{"team": "not a label value"}
		Expect(k8sClient.Create(ctx, lt)).To(Succeed())

		lt = expectPhase("no-worker", locustv2.PhaseFailed)
		expectReady(lt, metav1.ConditionFalse, locustv2.ReasonResourceInvalid, `Job "no-worker-worker"`, "not a label value")
		Expect(jobExists("no-worker-master")).To(BeFalse())
		Eventually(eventCount("no-worker", "Deleted"), timeout, interval).Should(BeEquivalentTo(1))

		// The deletion event must not change the reason, or bring the Job back
		Consistently(func(g Gomega) {
			g.Expect(getTest(g, "no-worker").Status).To(Equal(lt.Status))
			g.Expect(jobExists("no-worker-master")).To(BeFalse())
		}, settle, interval).Should(Succeed())
	})

	It("fails a test whose spec is edited between the creation of its Jobs", func() {
		setQuota("1", "0")
		Expect(k8sClient.Create(ctx, newTest("edited"))).To(Succeed())
		lt := waitForReason("edited", locustv2.ReasonResourceForbidden, `Job "edited-worker"`)
		Expect(getJob(Default, "edited-master").Annotations).To(HaveKeyWithValue("locust.io/generation", "1"))

		original := lt.DeepCopy()
		lt.Spec.Worker.Replicas = 1
		Expect(k8sClient.Patch(ctx, lt, client.MergeFrom(original))).To(Succeed())

		lt = expectPhase("edited", locustv2.PhaseFailed)
		expectReady(lt, metav1.ConditionFalse, locustv2.ReasonSpecChanged, `"edited-master"`, `"edited-worker"`, "delete the LocustTest and create it again")
		Expect(jobExists("edited-master")).To(BeFalse())
		Eventually(eventCount("edited", locustv2.ReasonSpecChanged), timeout, interval).Should(BeEquivalentTo(1))
		Consistently(func() bool { return jobExists("edited-master") || jobExists("edited-worker") }, settle, interval).Should(BeFalse())
	})

	Describe("with tests that cannot be decoded", func() {
		const (
			notAQuantity = "1e1.5"         // the schema accepts it, but nothing can read it
			tooSmall     = "1e-2000000000" // it can be read, but that does not end
		)
		tooLong := strings.Repeat("1", 200_000) + "k" // it can be read, but that takes long each time
		// setCPU returns a merge patch for the CPU limit of the workers.
		setCPU := func(cpu string) client.Patch {
			return client.RawPatch(types.MergePatchType,
				fmt.Appendf(nil, `{"spec":{"worker":{"resources":{"limits":{"cpu":%q}}}}}`, cpu))
		}
		// stored returns a test as it is stored, without decoding it.
		stored := func(name string) *unstructured.Unstructured {
			GinkgoHelper()
			lt := &unstructured.Unstructured{}
			lt.SetGroupVersionKind(locustv2.GroupVersion.WithKind(kindLocustTest))
			Expect(k8sClient.Get(ctx, key(name), lt)).To(Succeed())
			return lt
		}
		// createUnreadable creates a test with this CPU limit and returns its spec.
		createUnreadable := func(name, cpu string) any {
			GinkgoHelper()
			content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(newTest(name))
			Expect(err).NotTo(HaveOccurred())
			lt := &unstructured.Unstructured{Object: content}
			lt.SetGroupVersionKind(locustv2.GroupVersion.WithKind(kindLocustTest))
			Expect(unstructured.SetNestedField(content, cpu, "spec", "worker", "resources", "limits", "cpu")).To(Succeed())
			Expect(k8sClient.Create(ctx, lt)).To(Succeed())
			return stored(name).Object["spec"]
		}
		expectRefused := func(name string, spec any) {
			GinkgoHelper()
			lt := expectPhase(name, locustv2.PhaseFailed)
			expectReady(lt, metav1.ConditionFalse, locustv2.ReasonResourceInvalid,
				"The test was not started: spec.worker.resources.limits.cpu: ", msgRunAgain)
			Eventually(eventCount(name, locustv2.ReasonResourceInvalid), timeout, interval).Should(BeEquivalentTo(1))
			Expect(jobExists(name + "-master")).To(BeFalse())
			Expect(jobExists(name + "-worker")).To(BeFalse())
			// The operator writes nothing but the status
			Expect(stored(name).Object["spec"]).To(Equal(spec))
			Expect(lt.Generation).To(BeEquivalentTo(1))
			Expect(lt.Finalizers).To(BeEmpty())
		}
		deleteTest := func(name string) {
			GinkgoHelper()
			Expect(k8sClient.Delete(ctx, stored(name))).To(Succeed())
			Eventually(func() bool {
				return apierrors.IsNotFound(k8sClient.Get(ctx, key(name), &locustv2.LocustTest{}))
			}, timeout, interval).Should(BeTrue())
		}

		It("fails them, and carries on with the others", func() {
			Expect(k8sClient.Create(ctx, newTest("before"))).To(Succeed())
			expectPhase("before", locustv2.PhaseRunning)

			notAQuantitySpec := createUnreadable("not-a-quantity", notAQuantity)
			tooSmallSpec := createUnreadable("too-small", tooSmall)
			tooLongSpec := createUnreadable("too-long", tooLong)
			Expect(k8sClient.Create(ctx, newTest("after"))).To(Succeed())
			expectPhase("after", locustv2.PhaseRunning)
			expectRefused("not-a-quantity", notAQuantitySpec)
			expectRefused("too-small", tooSmallSpec)
			expectRefused("too-long", tooLongSpec)
			Expect(k8sClient.Get(ctx, key("not-a-quantity"), &locustv1.LocustTest{})).
				To(MatchError(ContainSubstring("is not a quantity")))

			stopOperator()
			var whileStoppedSpec any
			func() {
				defer startOperator()
				whileStoppedSpec = createUnreadable("while-stopped", notAQuantity)
			}()
			expectRefused("while-stopped", whileStoppedSpec)
			expectRefused("not-a-quantity", notAQuantitySpec)
			Expect(k8sClient.Create(ctx, newTest("after-restart"))).To(Succeed())
			expectPhase("after-restart", locustv2.PhaseRunning)
			complete("before-master")
			expectPhase("before", locustv2.PhaseSucceeded)

			for _, name := range []string{"not-a-quantity", "too-small", "too-long", "while-stopped", "after"} {
				deleteTest(name)
			}
		})

		// The API server needs many seconds to refuse the Job of such a test
		It("does not let huge tests hold up the others", func() {
			lt := newTest("")
			lt.Spec.Scheduling = &locustv2.SchedulingConfig{Tolerations: make([]corev1.Toleration, 25_000)}
			names := make([]string, maxConcurrentReconciles) // enough to keep the whole operator busy
			for i := range names {
				names[i] = fmt.Sprintf("huge-%d", i)
				huge := lt.DeepCopy()
				huge.Name = names[i]
				Expect(k8sClient.Create(ctx, huge)).To(Succeed())
			}
			DeferCleanup(func() {
				if !CurrentSpecReport().Failed() {
					return
				}
				// The other specs need an operator that isn't busy with these tests
				stopOperator()
				defer startOperator()
				for _, name := range names {
					Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, newTest(name)))).To(Succeed())
					Expect(client.IgnoreNotFound(k8sClient.Patch(ctx, newTest(name),
						client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"finalizers":null}}`))))).To(Succeed())
				}
			})
			Expect(k8sClient.Create(ctx, newTest("normal"))).To(Succeed())
			// It waits until all of them are refused, which is slow with the race detector.
			// If they got to the API server, each would take the 34 seconds that it gives a request.
			Eventually(func(g Gomega) {
				g.Expect(getTest(g, "normal").Status.Phase).To(Equal(locustv2.PhaseRunning))
			}, 2*time.Minute, interval).Should(Succeed())
			for _, name := range names {
				lt := expectPhase(name, locustv2.PhaseFailed)
				expectReady(lt, metav1.ConditionFalse, locustv2.ReasonResourceInvalid, "the spec is too large", msgRunAgain)
				deleteTest(name)
			}
		})

		Describe("because of their status", func() {
			// damageStatus writes a time that the schema accepts, but Go does not.
			damageStatus := func(name string) {
				GinkgoHelper()
				lt := stored(name)
				Expect(unstructured.SetNestedField(lt.Object, "2026-01-01t00:00:00z", "status", "startTime")).To(Succeed())
				Expect(k8sClient.Status().Update(ctx, lt)).To(Succeed())
				Expect(getTest(Default, name).DecodeError).To(ContainSubstring("parsing time"))
			}

			It("does not run a finished test again", func() {
				Expect(k8sClient.Create(ctx, newTest("ended"))).To(Succeed())
				complete("ended-master")
				expectPhase("ended", locustv2.PhaseSucceeded)
				stopOperator()
				func() {
					defer startOperator()
					deleteNow(&batchv1.Job{}, "ended-master")
					deleteNow(&batchv1.Job{}, "ended-worker")
					damageStatus("ended")
				}()

				Expect(k8sClient.Create(ctx, newTest("next"))).To(Succeed())
				expectPhase("next", locustv2.PhaseRunning)
				Consistently(func() bool { return jobExists("ended-master") || jobExists("ended-worker") }, settle, interval).Should(BeFalse())
			})

			It("keeps a running test running", func() {
				Expect(k8sClient.Create(ctx, newTest("running"))).To(Succeed())
				expectPhase("running", locustv2.PhaseRunning)
				master, worker := getJob(Default, "running-master"), getJob(Default, "running-worker")
				stopOperator()
				func() {
					defer startOperator()
					damageStatus("running")
				}()

				Eventually(func(g Gomega) {
					lt := getTest(g, "running")
					g.Expect(lt.DecodeError).To(BeEmpty()) // the operator wrote a new status
					g.Expect(lt.Status.Phase).To(Equal(locustv2.PhaseRunning))
				}, timeout, interval).Should(Succeed())
				Expect(getJob(Default, "running-master").UID).To(Equal(master.UID))
				Expect(getJob(Default, "running-worker").UID).To(Equal(worker.UID))
				complete("running-master")
				expectPhase("running", locustv2.PhaseSucceeded)
			})
		})

		It("keeps a running test running", func() {
			Expect(k8sClient.Create(ctx, newTest("edited"))).To(Succeed())
			lt := expectPhase("edited", locustv2.PhaseRunning)
			master, worker := getJob(Default, "edited-master"), getJob(Default, "edited-worker")

			Expect(k8sClient.Patch(ctx, lt, setCPU(notAQuantity))).To(Succeed())
			spec := stored("edited").Object["spec"]
			expectUntouched := func() {
				GinkgoHelper()
				Eventually(func(g Gomega) {
					lt = getTest(g, "edited")
					g.Expect(lt.Status.ObservedGeneration).To(BeEquivalentTo(2))
					g.Expect(findCondition(lt.Status.Conditions, locustv2.ConditionTypeSpecDrifted)).NotTo(BeNil())
				}, timeout, interval).Should(Succeed())
				Consistently(func(g Gomega) {
					lt = getTest(g, "edited")
					g.Expect(lt.Status.Phase).To(Equal(locustv2.PhaseRunning))
					g.Expect(getJob(g, "edited-master").UID).To(Equal(master.UID))
					g.Expect(getJob(g, "edited-worker").UID).To(Equal(worker.UID))
				}, settle, interval).Should(Succeed())
				expectReady(lt, metav1.ConditionTrue, locustv2.ReasonResourcesCreated)
				Expect(lt.Status.ExpectedWorkers).To(BeEquivalentTo(2))
			}
			expectUntouched()
			stopOperator()
			startOperator()
			expectUntouched()

			complete("edited-master")
			expectPhase("edited", locustv2.PhaseSucceeded)
			Expect(stored("edited").Object["spec"]).To(Equal(spec))
			deleteTest("edited")
		})

		It("does not create a worker Job without a spec", func() {
			setQuota("1", "0")
			Expect(k8sClient.Create(ctx, newTest("half"))).To(Succeed())
			lt := waitForReason("half", locustv2.ReasonResourceForbidden, `Job "half-worker"`)
			stopOperator()
			func() {
				defer startOperator()
				// Operators before 2.4 did not record the generation
				job := getJob(Default, "half-master")
				delete(job.Annotations, resources.AnnotationGeneration)
				Expect(k8sClient.Update(ctx, job)).To(Succeed())
				Expect(k8sClient.Patch(ctx, lt, setCPU(notAQuantity))).To(Succeed())
				setQuota("2", "1")
			}()

			lt = expectPhase("half", locustv2.PhaseFailed)
			expectReady(lt, metav1.ConditionFalse, locustv2.ReasonResourceInvalid, "is not a quantity")
			Expect(jobExists("half-master")).To(BeFalse())
			Expect(jobExists("half-worker")).To(BeFalse())
		})
	})

	It("keeps a test running while its Service cannot be created again", func() {
		Expect(k8sClient.Create(ctx, newTest("taken"))).To(Succeed())
		expectPhase("taken", locustv2.PhaseRunning)

		// Without its owner, the Service is one that somebody else created under the
		// same name. Creating one here would be a race against the operator.
		service := &corev1.Service{}
		Expect(k8sClient.Get(ctx, key("taken-master"), service)).To(Succeed())
		original := service.DeepCopy()
		service.OwnerReferences = nil
		Expect(k8sClient.Patch(ctx, service, client.MergeFrom(original))).To(Succeed())
		lt := waitForReason("taken", locustv2.ReasonNameConflict, `Service "taken-master" already exists and has no owner`)
		Expect(lt.Status.Phase).To(Equal(locustv2.PhaseRunning))

		deleteNow(&corev1.Service{}, "taken-master")
		Eventually(func(g Gomega) {
			lt = getTest(g, "taken")
			g.Expect(findCondition(lt.Status.Conditions, locustv2.ConditionTypeReady).Status).To(Equal(metav1.ConditionTrue))
		}, timeout, interval).Should(Succeed())
		Expect(lt.Status.Phase).To(Equal(locustv2.PhaseRunning))
		service = &corev1.Service{}
		Expect(k8sClient.Get(ctx, key("taken-master"), service)).To(Succeed())
		Expect(metav1.IsControlledBy(service, lt)).To(BeTrue())
	})
})
