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
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/yaml"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

const (
	// The names that the quickstart uses. It runs the test in the default namespace.
	helmRelease       = "locust-operator"
	operatorNamespace = "locust-system"
	testNamespace     = "default"
	quickstart        = "getting_started/index.md"
	ciPage            = "tutorials/ci-cd-integration.md"

	// A namespace that enforces the Pod Security profile "restricted"
	restrictedNamespace = "e2e-restricted"

	testdata     = "test/e2e/testdata/helm/"
	testdataLoad = testdata + "configmap.yaml"

	// Enough for a slow image pull. The tests that end by themselves need far less.
	endTimeout = 4 * time.Minute
)

// chartArgs are the arguments for Helm that select the chart and the image of this checkout.
func chartArgs() []string {
	GinkgoHelper()
	root, err := utils.GetProjectDir()
	Expect(err).NotTo(HaveOccurred())
	colon := strings.LastIndex(projectImage, ":")
	return []string{root + "/charts/locust-k8s-operator", "--namespace", operatorNamespace,
		"--set", "image.repository=" + projectImage[:colon], "--set", "image.tag=" + projectImage[colon+1:],
		"--wait", "--timeout", "3m"}
}

// helmChart runs "helm install" or "helm upgrade" like the docs, but with this checkout.
func helmChart(command string, args ...string) {
	GinkgoHelper()
	By("helm " + command + " " + strings.Join(args, " "))
	args = slices.Concat([]string{command, helmRelease, "--create-namespace"}, chartArgs(), args)
	_, err := utils.Run(exec.Command("helm", args...)) //nolint:gosec // Test code with fixed arguments
	Expect(err).NotTo(HaveOccurred(), "\"helm install\" needs a new cluster, see \"make cleanup-test-e2e\"")
}

// printTestsAndOperator prints what happened if the current spec failed.
func printTestsAndOperator() {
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
}

// The tests run at the same time. Each spec looks at one of them, so a spec that
// fails doesn't stop the others.
var _ = Describe("Helm chart with default values", Label(labelHelm), Ordered, ContinueOnFailure, func() {
	var passing, failing pipeline

	BeforeAll(func() {
		By("starting the tests")
		_, err := kubectl("apply", "-n", testNamespace, "-f", testdataLoad, "-f", testdata+"locusttests.yaml")
		Expect(err).NotTo(HaveOccurred())
		setTTLToZero("e2e-ttl") // before it ends

		startTestWithSecrets()
		startRestrictedTest()

		By("running the pipeline of the CI tutorial")
		const tutorial = "tutorials/first-load-test.md"
		target := docBlock(tutorial, "create deployment shop-api")
		runScript(GinkgoT().TempDir(), target)
		script := docBlock(tutorial, "class ShopperUser(")
		passing = startPipeline(script, "http://shop-api", "ecommerce-pass-")
		failing = startPipeline(script, "http://shop-api/missing", "ecommerce-fail-")

		By("following the quickstart")
		dir := GinkgoT().TempDir()
		runScript(dir, docCommands(quickstart, "## 2. Create a test script"))
		runScript(dir, docCommands(quickstart, "## 3. Deploy the test as ConfigMap"))
		start := docCommands(quickstart, "## 4. Run the load test")
		Expect(start).To(ContainSubstring("--run-time 1m"))
		runScript(dir, strings.Replace(start, "--run-time 1m", "--run-time 10s", 1)) // to save time
	})

	AfterEach(func() {
		printTestsAndOperator()
		printOnFailureIn(restrictedNamespace, "describe pods", "get events --sort-by=.lastTimestamp")
	})

	It("should keep the phase of a test with a TTL of 0", func() {
		const name = "e2e-ttl"
		expectEnd(name, "Succeeded", "TestSucceeded")
		expectJobsGone(name+"-master", name+"-worker")
		expectEnd(name, "Succeeded", "TestSucceeded")
	})

	// The FAQ says to run a test again like this. The master pod of the first test is then
	// still there, and the DNS still has the address of the first Service.
	It("should connect all workers at once if a test is created again", func() {
		const name = "e2e-job-deleted"
		waitForLoad(name)
		_, err := kubectl("exec", "-n", testNamespace, "job/"+name+"-master", "--", "python", "-c",
			// Fills the DNS cache. Each of the DNS pods has its own
			"import socket; [socket.getaddrinfo('"+name+"-master', 5557) for _ in range(30)]")
		Expect(err).NotTo(HaveOccurred())
		old := jobFields(name, "{.items[*].metadata.uid}")
		_, err = kubectl("delete", "locusttest", name, "-n", testNamespace)
		Expect(err).NotTo(HaveOccurred())
		_, err = kubectl("apply", "-n", testNamespace, "-f", testdata+"locusttests.yaml")
		Expect(err).NotTo(HaveOccurred())

		var jobs []string
		Eventually(func() []string {
			jobs = strings.Fields(jobFields(name, "{.items[*].metadata.uid}"))
			return jobs
		}, time.Minute, time.Second).Should(And(HaveLen(2), HaveEach(Not(BeElementOf(strings.Fields(old))))))
		// Locust does this when all workers have connected
		connected := regexp.MustCompile(`(?m)^(\S+) .*Sending spawn jobs`)
		var log string
		Eventually(func() string {
			log, _ = kubectl("logs", "-n", testNamespace, "job/"+name+"-master", "--timestamps")
			return log
		}, endTimeout, time.Second).Should(MatchRegexp(connected.String()))

		started, err := kubectl("get", "pods", "-n", testNamespace,
			"-l", "batch.kubernetes.io/controller-uid in ("+strings.Join(jobs, ",")+")",
			"-o", "jsonpath={.items[*].status.containerStatuses[*].state.running.startedAt}")
		Expect(err).NotTo(HaveOccurred())
		times := strings.Fields(started)
		Expect(times).To(HaveLen(4))
		Expect(parseTime(connected.FindStringSubmatch(log)[1])).To(
			BeTemporally("<", parseTime(slices.Max(times)).Add(20*time.Second)))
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

	It("should export the metrics of a running test through its Service", func() {
		const name = "e2e-quit" // still runs
		waitForLoad(name)
		Eventually(func() (string, error) {
			return kubectl("exec", "-n", testNamespace, "job/"+name+"-worker", "--", "python", "-c",
				"import urllib.request; print(urllib.request.urlopen('http://"+name+"-master:9646/metrics').read().decode())")
		}, time.Minute, time.Second).Should(And(
			ContainSubstring("\nlocust_up 1\n"),
			ContainSubstring("\nlocust_users 1\n"),
			MatchRegexp(`\nlocust_requests_num_requests{method="GET",name="/readyz"} [1-9]`),
		))
	})

	It("should check the thresholds of a test that is told to quit", func() {
		const name = "e2e-quit"
		waitForLoad(name)
		// Locust can miss a SIGINT, so the FAQ says to repeat it
		Eventually(func() string {
			_, _ = kubectl("exec", "-n", testNamespace, "job/"+name+"-master", "--", "sh", "-c", "kill -INT 1")
			return testField(name, ".status.phase")
		}, time.Minute, 5*time.Second).ShouldNot(Equal("Running"))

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

	It("should pass Secrets and ConfigMaps to the master and the workers", func() {
		// The script checks the values. The test fails if one of the pods does.
		expectEnd("e2e-env", "Succeeded", "TestSucceeded")
	})

	It("should run a test in a namespace with the restricted profile", func() {
		_, err := kubectl("run", "refused", "-n", restrictedNamespace, "--image=nginx", "--dry-run=server")
		Expect(err).To(MatchError(ContainSubstring("violates PodSecurity")))

		_, err = kubectl("wait", "locusttest/e2e-restricted", "-n", restrictedNamespace,
			"--for=condition=TestCompleted", "--timeout=3m")
		Expect(err).NotTo(HaveOccurred())
		Expect(utils.GetResourceField("locusttest", restrictedNamespace, "e2e-restricted", ".status.phase")).
			To(Equal("Succeeded"))
	})

	It("should run the test of the quickstart and clean up after it", func() {
		expectEnd("demo", "Succeeded", "TestSucceeded")
		// NAME, PHASE, WORKERS, CONNECTED and AGE
		row, err := kubectl("get", "locusttest", "demo", "-n", testNamespace, "--no-headers")
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Fields(row)).To(HaveExactElements("demo", "Succeeded", "2", "2", Not(BeEmpty())))

		runScript(GinkgoT().TempDir(), docCommands(quickstart, "## Cleanup"))
		expectResourcesGone("demo")
	})

	It("should end the pipeline of the CI tutorial with the result of the test", func() {
		for _, result := range []struct {
			pipeline pipeline
			exitCode int
			message  string
		}{
			{passing, 0, "Test completed successfully: "},
			{failing, 1, "100% of requests failed, the limit is 1%"},
		} {
			output, exitCode := result.pipeline.run("Wait for the result")
			Expect(exitCode).To(Equal(result.exitCode), output)
			Expect(output).To(ContainSubstring(result.message))
			for _, step := range []string{"Collect test results", "Cleanup test resources"} {
				output, exitCode = result.pipeline.run(step)
				Expect(exitCode).To(BeZero(), output)
			}
		}
	})

	// The last one, because the other tests need the operator
	It("should finish one test and delete another while the operator is gone", func() {
		const name, deleted = "e2e-operator-gone", "e2e-deleted"
		_, err := kubectl("apply", "-n", testNamespace, "-f", testdata+"locusttest-operator-gone.yaml")
		Expect(err).NotTo(HaveOccurred())
		waitForLoad(name)
		jobs := jobFields(name, "{.items[*].metadata.uid}")
		Expect(strings.Fields(jobs)).To(HaveLen(2))
		// Then both Jobs exist and no workers wait, so the load starts without the operator
		Eventually(func() string { return testField(deleted, ".status.phase") }, time.Minute, time.Second).
			Should(Equal("Running"))

		By("deleting the leader")
		old := leader()
		Expect(old).NotTo(BeEmpty())
		_, err = kubectl("delete", "pod", old, "-n", operatorNamespace, "--wait=false")
		Expect(err).NotTo(HaveOccurred())
		Eventually(leader, time.Minute, time.Second).ShouldNot(Or(BeEmpty(), Equal(old)), "no new leader")

		By("stopping the operator")
		scaleOperator("0")
		Eventually(func() (string, error) {
			return kubectl("get", "pods", "-n", operatorNamespace, "-o", "name")
		}, time.Minute, time.Second).Should(BeEmpty(), "the operator still runs")

		By("deleting a running test without the operator")
		waitForLoad(deleted)
		Expect(jobFields(deleted, "{.items[*].status.active}")).To(Equal("1 1"), "the load has already stopped")
		_, err = kubectl("delete", "locusttest", deleted, "-n", testNamespace, "--timeout=1m")
		Expect(err).NotTo(HaveOccurred())
		expectResourcesGone(deleted)

		By("waiting until the Jobs have finished")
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

// startTestWithSecrets starts a test with all ways to pass values that the docs show.
func startTestWithSecrets() {
	GinkgoHelper()
	By("starting a test with values from Secrets and ConfigMaps")
	const page = "how-to-guides/security/inject-secrets.md"
	dir := GinkgoT().TempDir()
	runScript(dir, "mkdir -p path/to; cd path/to; echo ca > ca.crt; echo cert > client.crt; echo key > client.key")
	for _, method := range []string{
		"## Method 1: ConfigMap environment variables",
		"## Method 2: Secret environment variables",
		"## Method 3: Individual variables",
		"## Method 4: Secret file mounts",
	} {
		runScript(dir, docCommands(page, method))
	}
	applyWithExamples(testNamespace, testdata+"locusttest-env.yaml",
		docBlock(page, "configMapRefs:"),
		docBlock(page, "secretRefs:"),
		docBlock(page, "secretKeyRef:"),
		docBlock(page, "secretMounts:"),
		// Mounts the ConfigMap of method 1
		docBlock("how-to-guides/configuration/mount-volumes.md", "name: config-files"))
}

// startRestrictedTest starts a test with the security settings from the docs.
func startRestrictedTest() {
	GinkgoHelper()
	By("starting a test in a namespace with the restricted profile")
	runScript(GinkgoT().TempDir(), "kubectl create namespace "+restrictedNamespace+"\n"+
		"kubectl label namespace "+restrictedNamespace+" pod-security.kubernetes.io/enforce=restricted")
	_, err := kubectl("apply", "-n", restrictedNamespace, "-f", testdataLoad)
	Expect(err).NotTo(HaveOccurred())
	applyWithExamples(restrictedNamespace, testdata+"locusttest-restricted.yaml",
		docBlock("how-to-guides/security/configure-pod-security.md", "runAsUser: 1000"))
}

// pipeline is one run of the workflow in the CI tutorial.
type pipeline struct {
	dir     string
	scripts map[string]string // by the name of the step
}

// startPipeline runs the steps that start the test, with less load. The prefix keeps the
// names of two tests apart that start in the same second.
func startPipeline(testScript, host, prefix string) pipeline {
	GinkgoHelper()
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct{ Name, Run string }
		}
	}
	Expect(yaml.Unmarshal([]byte(docBlock(ciPage, "name: Weekly Load Test")), &workflow)).To(Succeed())
	p := pipeline{dir: GinkgoT().TempDir(), scripts: map[string]string{}}
	for _, step := range workflow.Jobs["load-test"].Steps {
		p.scripts[step.Name] = step.Run
	}

	deploy := "Deploy LocustTest with unique name"
	for old, replacement := range map[string]string{
		"https://api.staging.example.com": host,
		"ecommerce-ci-":                   prefix,
		"--users 100":                     "--users 2",
		"--run-time 5m":                   "--run-time 5s",
		"replicas: 5":                     "replicas: 1",
	} {
		Expect(p.scripts[deploy]).To(ContainSubstring(old), "docs/%s has changed", ciPage)
		p.scripts[deploy] = strings.ReplaceAll(p.scripts[deploy], old, replacement)
	}
	runScript(p.dir, "mkdir -p tests/locust; cd tests/locust\n"+testScript)
	output, exitCode := p.run(deploy)
	Expect(exitCode).To(BeZero(), output)
	return p
}

// run runs a step like GitHub does, and returns its output and its exit code.
func (p pipeline) run(step string) (string, int) {
	GinkgoHelper()
	Expect(p.scripts).To(HaveKey(step), "docs/%s has changed", ciPage)
	//nolint:gosec // The commands come from the docs of this repository
	cmd := exec.Command("bash", "-e", "-c", "cd '"+p.dir+"'; export GITHUB_ENV=$PWD/github.env\n"+
		"touch $GITHUB_ENV; set -a; . $GITHUB_ENV; set +a\n"+p.scripts[step])
	output, err := utils.Run(cmd)
	if exit := (&exec.ExitError{}); errors.As(err, &exit) {
		return output, exit.ExitCode()
	}
	Expect(err).NotTo(HaveOccurred())
	return output, 0
}

// applyWithExamples applies a LocustTest from the test data. Fields of the spec that it
// doesn't have come from examples in the docs.
func applyWithExamples(namespace, path string, examples ...string) {
	GinkgoHelper()
	content, err := os.ReadFile(filepath.Join("..", "..", path)) //nolint:gosec // Test code with fixed arguments
	Expect(err).NotTo(HaveOccurred())
	test := map[string]any{}
	Expect(yaml.Unmarshal(content, &test)).To(Succeed())
	for _, text := range examples {
		example := map[string]any{}
		Expect(yaml.Unmarshal([]byte(text), &example)).To(Succeed())
		fillIn(test["spec"].(map[string]any), example["spec"].(map[string]any))
	}
	manifest, err := yaml.Marshal(test)
	Expect(err).NotTo(HaveOccurred())
	apply := exec.Command("kubectl", "apply", "-n", namespace, "-f", "-") //nolint:gosec // Test code with fixed arguments
	apply.Stdin = bytes.NewReader(manifest)
	_, err = utils.Run(apply)
	Expect(err).NotTo(HaveOccurred())
}

// fillIn adds the fields of from that into doesn't have.
func fillIn(into, from map[string]any) {
	for key, value := range from {
		has, isMap := into[key].(map[string]any)
		more, isMapToo := value.(map[string]any)
		if isMap && isMapToo {
			fillIn(has, more)
		} else if into[key] == nil {
			into[key] = value
		}
	}
}

func kubectl(args ...string) (string, error) {
	return utils.Run(exec.Command("kubectl", args...)) //nolint:gosec // Test code with fixed arguments
}

// docBlock returns the first code block of a page in docs/ that contains a text.
func docBlock(page, contains string) string {
	GinkgoHelper()
	block, err := utils.FindCodeBlock(filepath.Join("..", "..", "docs", page), contains)
	Expect(err).NotTo(HaveOccurred())
	return block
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

// runScript runs shell commands in a directory and returns their output.
func runScript(dir, commands string) string {
	GinkgoHelper()
	//nolint:gosec // The commands come from the docs of this repository
	output, err := utils.Run(exec.Command("bash", "-euo", "pipefail", "-c", "cd '"+dir+"'\n"+commands))
	Expect(err).NotTo(HaveOccurred())
	return output
}

// quit ends a test without thresholds as the troubleshooting page says.
func quit(name string) {
	GinkgoHelper()
	runScript(GinkgoT().TempDir(), strings.ReplaceAll(
		docCommands("troubleshooting.md",
			"## The load has stopped, but the test stays Running { #how-do-i-control-a-test-from-the-web-ui }"),
		"<test-name>", name))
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

// expectResourcesGone waits until the Jobs, the Service and the pods of a deleted test are
// gone. Pods that still run can need their grace period of 30 seconds.
func expectResourcesGone(name string) {
	GinkgoHelper()
	Eventually(func(g Gomega) {
		for _, args := range [][]string{
			{"job/" + name + "-master", "job/" + name + "-worker", "service/" + name + "-master"},
			{"pods", "-l", "performance-test-name=" + name},
		} {
			g.Expect(kubectl(append([]string{"get", "-n", testNamespace, "--ignore-not-found", "-o", "name"},
				args...)...)).To(BeEmpty())
		}
	}, 2*time.Minute, time.Second).Should(Succeed(), "the resources of the deleted test are still there")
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
