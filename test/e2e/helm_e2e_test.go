//go:build e2e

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

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

const (
	// The names that the quickstart uses. It runs the test in the default namespace.
	helmRelease       = "locust-operator"
	operatorNamespace = "locust-system"
	testNamespace     = "default"
	quickstart        = "getting_started/index.md"

	// Enough for a slow image pull. The tests that end by themselves need far less.
	endTimeout = 4 * time.Minute
)

// installChart installs the operator like the quickstart, but from this checkout.
func installChart() {
	GinkgoHelper()
	By("installing the operator with Helm and default values")
	colon := strings.LastIndex(projectImage, ":")
	//nolint:gosec // Test code with fixed arguments
	_, err := utils.Run(exec.Command("helm", "install", helmRelease, "charts/locust-k8s-operator",
		"--namespace", operatorNamespace, "--create-namespace",
		"--set", "image.repository="+projectImage[:colon], "--set", "image.tag="+projectImage[colon+1:],
		"--wait", "--timeout", "3m"))
	Expect(err).NotTo(HaveOccurred(), "The chart needs a new cluster, see \"make cleanup-test-e2e\"")
}

// The tests run at the same time. Each spec looks at one of them, so a spec that
// fails doesn't stop the others.
var _ = Describe("Helm chart with default values", Label(labelHelm), Ordered, ContinueOnFailure, func() {
	const testdata = "test/e2e/testdata/helm/"

	BeforeAll(func() {
		By("starting the tests")
		_, err := kubectl("apply", "-n", testNamespace,
			"-f", testdata+"configmap.yaml", "-f", testdata+"locusttests.yaml")
		Expect(err).NotTo(HaveOccurred())
		setTTLToZero("e2e-ttl") // before it ends

		By("following the quickstart")
		dir := GinkgoT().TempDir()
		runScript(dir, docCommands(quickstart, "## 2. Create a test script"))
		runScript(dir, docCommands(quickstart, "## 3. Deploy the test as ConfigMap"))
		start := docCommands(quickstart, "## 4. Run the load test")
		Expect(start).To(ContainSubstring("--run-time 1m"))
		runScript(dir, strings.Replace(start, "--run-time 1m", "--run-time 10s", 1)) // to save time
	})

	AfterEach(func() {
		printOnFailureIn(testNamespace,
			"describe pods",
			"get events --sort-by=.lastTimestamp",
			"logs -l managed-by=locust-k8s-operator --all-containers --prefix --tail=50 --max-log-requests=50",
		)
		printOnFailureIn(operatorNamespace,
			"describe pods",
			"get leases -o yaml",
			"logs -l app.kubernetes.io/instance="+helmRelease+" --prefix --tail=-1",
		)
	})

	It("should keep the phase of a test with a TTL of 0", func() {
		const name = "e2e-ttl"
		expectEnd(name, "Succeeded", "TestSucceeded")
		expectJobsGone(name+"-master", name+"-worker")
		expectEnd(name, "Succeeded", "TestSucceeded")
	})

	It("should fail a test whose master Job is deleted, and not start it again", func() {
		const name = "e2e-job-deleted"
		waitForLoad(name)
		_, err := kubectl("delete", "job", name+"-master", "-n", testNamespace)
		Expect(err).NotTo(HaveOccurred())

		expectEnd(name, "Failed", "TestFailed")
		Expect(condition(name, "Ready", "reason")).To(Equal("JobDeleted"))
		expectJobsGone(name + "-master")
	})

	It("should fail a test whose master pod is evicted", func() {
		const name = "e2e-evicted"
		waitForLoad(name)
		pod, err := kubectl("get", "pods", "-n", testNamespace, "-l", "performance-test-pod-name="+name+"-master",
			"-o", "jsonpath={.items[0].metadata.name}")
		Expect(err).NotTo(HaveOccurred())
		//nolint:gosec // Test code with fixed arguments
		evict := exec.Command("kubectl", "create", "-f", "-",
			"--raw", fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/eviction", testNamespace, pod))
		evict.Stdin = strings.NewReader(fmt.Sprintf(
			`{"apiVersion":"policy/v1","kind":"Eviction","metadata":{"namespace":%q,"name":%q}}`, testNamespace, pod))
		_, err = utils.Run(evict)
		Expect(err).NotTo(HaveOccurred())

		expectEnd(name, "Failed", "MasterDisrupted")
		Expect(condition(name, "TestCompleted", "message")).To(ContainSubstring("EvictionByEvictionAPI"))
	})

	It("should check the thresholds of a test that is told to quit", func() {
		const name = "e2e-quit"
		waitForLoad(name)
		runScript(GinkgoT().TempDir(), strings.ReplaceAll(
			docCommands("faq.md", "### How do I control a test from the web UI?"), "<test-name>", name))

		expectEnd(name, "Succeeded", "TestSucceeded")
		results := testField(name, ".status.results")
		Expect(results).To(ContainSubstring(`"failureRatio":"0%"`))
		Expect(testField(name, ".status.results.requests")).To(MatchRegexp(`^[1-9]\d*$`))
		Expect(condition(name, "TestCompleted", "message")).To(ContainSubstring("p95"))

		By("deleting its Jobs through a TTL")
		setTTLToZero(name)
		expectJobsGone(name+"-master", name+"-worker")
		expectEnd(name, "Succeeded", "TestSucceeded")
		Expect(testField(name, ".status.results")).To(Equal(results))
	})

	It("should fail a test at once if a worker exits with an error", func() {
		const name = "e2e-worker-crash"
		expectEnd(name, "Failed", "TestFailed")

		crashed, err := kubectl("get", "pods", "-n", testNamespace, "-l", "performance-test-pod-name="+name+"-worker",
			"-o", "jsonpath={range .items[?(@.status.containerStatuses[0].state.terminated.exitCode==3)]}"+
				"{.metadata.name} {.status.containerStatuses[0].state.terminated.finishedAt}{end}")
		Expect(err).NotTo(HaveOccurred())
		pod, finishedAt, _ := strings.Cut(crashed, " ")
		Expect(pod).NotTo(BeEmpty(), "no worker has exited with code 3")
		Expect(condition(name, "TestCompleted", "message")).To(ContainSubstring(pod))

		// The Job first stops the other worker, which can take 30 seconds. Without a
		// failed Job, the operator would wait for 2 minutes.
		Expect(parseTime(testField(name, ".status.completionTime"))).To(
			BeTemporally("<", parseTime(finishedAt).Add(45*time.Second)))
	})

	It("should fail a test without thresholds if requests fail", func() {
		const name = "e2e-requests-fail"
		expectEnd(name, "Failed", "TestFailed")
		Expect(condition(name, "TestCompleted", "message")).To(ContainSubstring("Locust exited with code 1"))
	})

	It("should run the test of the quickstart and clean up after it", func() {
		expectEnd("demo", "Succeeded", "TestSucceeded")
		// NAME, PHASE, WORKERS, CONNECTED and AGE
		row, err := kubectl("get", "locusttest", "demo", "-n", testNamespace, "--no-headers")
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Fields(row)).To(HaveExactElements("demo", "Succeeded", "2", "2", Not(BeEmpty())))

		runScript(GinkgoT().TempDir(), docCommands(quickstart, "## Cleanup"))
		Eventually(func(g Gomega) {
			for _, args := range [][]string{
				{"job/demo-master", "job/demo-worker", "service/demo-master"},
				{"pods", "-l", "performance-test-name=demo"},
			} {
				g.Expect(kubectl(append([]string{"get", "-n", testNamespace, "--ignore-not-found", "-o", "name"},
					args...)...)).To(BeEmpty())
			}
		}, time.Minute, time.Second).Should(Succeed(), "the resources of the deleted test are still there")
	})

	// The last one, because the other tests need the operator
	It("should finish a test after the operator was gone", func() {
		const name = "e2e-operator-gone"
		_, err := kubectl("apply", "-n", testNamespace, "-f", testdata+"locusttest-operator-gone.yaml")
		Expect(err).NotTo(HaveOccurred())
		waitForLoad(name)
		jobs := jobFields(name, "{.items[*].metadata.uid}")
		Expect(strings.Fields(jobs)).To(HaveLen(2))

		By("deleting the leader")
		old := leader()
		Expect(old).NotTo(BeEmpty())
		_, err = kubectl("delete", "pod", old, "-n", operatorNamespace, "--wait=false")
		Expect(err).NotTo(HaveOccurred())
		Eventually(leader, time.Minute, time.Second).ShouldNot(Or(BeEmpty(), Equal(old)), "no new leader")

		By("stopping the operator until the Jobs have finished")
		scaleOperator("0")
		Eventually(func() (string, error) {
			return kubectl("get", "pods", "-n", operatorNamespace, "-o", "name")
		}, time.Minute, time.Second).Should(BeEmpty(), "the operator still runs")
		Eventually(func() string {
			return jobFields(name, `{.items[*].status.conditions[?(@.type=="Complete")].status}`)
		}, endTimeout, time.Second).Should(Equal("True True"), "the Jobs are not complete")
		Expect(testField(name, ".status.phase")).To(Equal("Running"), "the operator was still there at the end")

		By("starting the operator again")
		scaleOperator("2")
		expectEnd(name, "Succeeded", "TestSucceeded")
		Expect(jobFields(name, "{.items[*].metadata.uid}")).To(Equal(jobs))
	})
})

func kubectl(args ...string) (string, error) {
	return utils.Run(exec.Command("kubectl", args...)) //nolint:gosec // Test code with fixed arguments
}

// docCommands returns the bash commands of one section of a page in docs/, so that
// the tests run what the page says.
func docCommands(page, heading string) string {
	GinkgoHelper()
	//nolint:gosec // Test code with fixed arguments
	content, err := os.ReadFile(filepath.Join("..", "..", "docs", page))
	Expect(err).NotTo(HaveOccurred())
	_, section, _ := strings.Cut(string(content), "\n"+heading+"\n")
	section = regexp.MustCompile(`(?m)^##+ `).Split(section, 2)[0]

	var commands strings.Builder
	for _, block := range regexp.MustCompile("(?ms)^( *)```bash\n(.*?)^ *```$").FindAllStringSubmatch(section, -1) {
		commands.WriteString(regexp.MustCompile("(?m)^"+block[1]).ReplaceAllString(block[2], ""))
	}
	Expect(commands.String()).NotTo(BeEmpty(), "docs/%s has no commands under %q", page, heading)
	return commands.String()
}

// runScript runs shell commands in a directory.
func runScript(dir, commands string) {
	GinkgoHelper()
	//nolint:gosec // The commands come from the docs of this repository
	_, err := utils.Run(exec.Command("bash", "-euo", "pipefail", "-c", "cd '"+dir+"'\n"+commands))
	Expect(err).NotTo(HaveOccurred())
}

// testField returns a field of a LocustTest, or "" if it cannot be read.
func testField(name, jsonpath string) string {
	value, _ := utils.GetResourceField("locusttest", testNamespace, name, jsonpath)
	return value
}

func condition(name, conditionType, key string) string {
	return testField(name, fmt.Sprintf(".status.conditions[?(@.type==%q)].%s", conditionType, key))
}

// expectEnd waits until the test has ended, and checks the phase and the reason.
func expectEnd(name, phase, reason string) {
	GinkgoHelper()
	Eventually(func() string { return testField(name, ".status.phase") }, endTimeout, time.Second).
		Should(BeElementOf("Succeeded", "Failed"), "the test %s has not ended", name)
	Expect([]string{testField(name, ".status.phase"), condition(name, "TestCompleted", "reason")}).
		To(Equal([]string{phase, reason}), condition(name, "TestCompleted", "message"))
}

// waitForLoad waits until a worker has sent a request.
func waitForLoad(name string) {
	GinkgoHelper()
	Eventually(func() (string, error) {
		return kubectl("logs", "-n", testNamespace, "-l", "performance-test-pod-name="+name+"-worker", "--tail=-1")
	}, endTimeout, time.Second).Should(ContainSubstring("request sent"), "the test %s sends no requests", name)
}

// setTTLToZero changes the Jobs of one test. The Helm value would apply to every test.
func setTTLToZero(name string) {
	GinkgoHelper()
	for _, job := range []string{name + "-master", name + "-worker"} {
		Eventually(func() error {
			_, err := kubectl("patch", "job", job, "-n", testNamespace,
				"--type=merge", "-p", `{"spec":{"ttlSecondsAfterFinished":0}}`)
			return err
		}, time.Minute, time.Second).Should(Succeed())
	}
}

// expectJobsGone waits until the Jobs are gone, and checks that they stay so. If
// the operator misses a Job, it acts after 10 seconds.
func expectJobsGone(names ...string) {
	GinkgoHelper()
	jobs := func() (string, error) {
		return kubectl(append([]string{"get", "job", "-n", testNamespace, "--ignore-not-found", "-o", "name"}, names...)...)
	}
	Eventually(jobs, time.Minute, time.Second).Should(BeEmpty(), "the Jobs are still there")
	Consistently(jobs, 12*time.Second, time.Second).Should(BeEmpty(), "a Job was created again")
}

// jobFields returns a field of both Jobs of a test.
func jobFields(name, jsonpath string) string {
	output, _ := kubectl("get", "job", name+"-master", name+"-worker", "-n", testNamespace, "-o", "jsonpath="+jsonpath)
	return output
}

// leader returns the operator pod that holds the lease.
func leader() string {
	holder, _ := utils.GetResourceField("lease", operatorNamespace,
		"locust-k8s-operator.locust.io", ".spec.holderIdentity")
	pod, _, _ := strings.Cut(holder, "_")
	return pod
}

func scaleOperator(replicas string) {
	GinkgoHelper()
	_, err := kubectl("scale", "deployment", helmRelease, "-n", operatorNamespace, "--replicas="+replicas)
	Expect(err).NotTo(HaveOccurred())
}

func parseTime(value string) time.Time {
	GinkgoHelper()
	t, err := time.Parse(time.RFC3339, value)
	Expect(err).NotTo(HaveOccurred())
	return t
}
