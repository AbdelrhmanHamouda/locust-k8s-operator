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
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

// The scenarios of the workflow "Weekly tests". Each has a label of its own, needs a
// new cluster and installs the chart itself. Run one with
// "make test-e2e-weekly SCENARIO=<label>".

const (
	testdataWeekly = "test/e2e/testdata/weekly/"
	migrationPage  = "migration.md"
	metricsPage    = "metrics_and_dashboards.md"
	otelPage       = "how-to-guides/observability/configure-opentelemetry.md"
	kafkaPage      = "how-to-guides/configuration/configure-kafka.md"
)

var _ = Describe("Upgrade from the last 1.x chart", Label(labelWeekly, "migration"), Ordered, func() {
	AfterEach(printTestsAndOperator)

	It("should follow the upgrade notes", func() {
		dir := GinkgoT().TempDir()
		docs := func(heading string) string {
			return strings.ReplaceAll(docCommands(migrationPage, heading), "<namespace>", operatorNamespace)
		}

		By("installing the last 1.x chart")
		_, err := utils.Run(exec.Command("make", "cert-manager"))
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(filepath.Join(dir, "values.yaml"),
			[]byte("config: {loadGenerationPods: {resource: {memLimit: 512Mi}}}\n"), 0o600)).To(Succeed())
		runScript(dir, strings.TrimSpace(docCommands(quickstart, "## 1. Install the operator"))+
			" --version '^1' -f values.yaml --wait --timeout 5m")
		Expect(kubectl("get", "crd", "locusttests.locust.io", "-o", "jsonpath={.spec.versions[*].name}")).
			To(Equal("v1"))

		By("running a test there")
		apply("-f", testdataLoad, "-f", testdataWeekly+"locusttest-v1.yaml")
		Eventually(func() string { return jobFields("e2e-v1", "{.items[*].status.active}") },
			time.Minute, time.Second).Should(Equal("1 1"), "the operator 1.x has not started the test")

		By("saving and deleting the test before the upgrade")
		runScript(dir, docs("#### Backup Recommendations"))
		_, err = kubectl("delete", "locusttests", "--all", "-n", testNamespace, "--timeout=2m")
		Expect(err).NotTo(HaveOccurred())
		Eventually(func() (string, error) {
			return kubectl("get", "jobs,services", "-n", testNamespace, "-o", "name")
		}, time.Minute, time.Second).Should(Equal("service/kubernetes\n"), "the operator 1.x has not cleaned up")

		By("upgrading to this checkout")
		values, err := os.ReadFile(filepath.Join(dir, "values-backup.yaml")) //nolint:gosec // A file of this test
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(filepath.Join(dir, "values.yaml"),
			append(values, docBlock(migrationPage, "webhook:")...), 0o600)).To(Succeed())
		const command = "helm upgrade locust-operator "
		upgrade := docs("#### Upgrade Command")
		Expect(upgrade).To(ContainSubstring(command + "locust-k8s-operator/locust-k8s-operator "))
		runScript(dir, strings.Replace(upgrade, command+"locust-k8s-operator/locust-k8s-operator ",
			command+strings.Join(chartArgs(), " ")+" ", 1))
		Eventually(func() (string, error) {
			return kubectl("get", "pods", "-n", operatorNamespace, "-l", "app.kubernetes.io/instance="+helmRelease,
				"-o", "jsonpath={.items[*].spec.containers[0].image}")
		}, time.Minute, time.Second).Should(Equal(projectImage+" "+projectImage), "the operator 1.x still runs")

		By("creating the test again from the backup")
		Eventually(func() error { // cert-manager needs a moment to add its CA to the CRD
			_, err := kubectl("create", "-f", filepath.Join(dir, "locusttests-backup.json"))
			return err
		}, time.Minute, time.Second).Should(Succeed())
		Expect(runScript(dir, strings.NewReplacer("<name>", "e2e.v1", "<namespace>", testNamespace).
			Replace(docCommands(migrationPage, "#### Verify Conversion")))).
			To(Equal("-f /lotest/src/locustfile.py --users 1 --run-time 5s"))
		expectEnd("e2e.v1", "Succeeded", "TestSucceeded")
		Expect(jobFields("e2e-v1", "{.items[*].spec.template.spec.containers[0].resources.limits.memory}")).
			To(Equal("512Mi 512Mi"), "the values of the 1.x chart have no effect")
	})
})

var _ = Describe("Webhook with a certificate of your own", Label(labelWeekly, "webhook"), Ordered, func() {
	BeforeAll(func() {
		dir := GinkgoT().TempDir()
		// Signed by itself, so it is its own CA
		runScript(dir, `
			openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=e2e -keyout tls.key -out tls.crt \
			  -addext subjectAltName=DNS:locust-operator-webhook.locust-system.svc
			cp tls.crt ca.crt
			kubectl create namespace locust-system
			kubectl create secret tls locust-operator-webhook-certs -n locust-system --cert=tls.crt --key=tls.key`)
		helmChart("install", "--set", "webhook.enabled=true", "--set", "webhook.certManager.enabled=false")
		runScript(dir, docBlock("helm_deploy.md", "CA=$(base64"))
	})

	AfterEach(printTestsAndOperator)

	It("should refuse an invalid test", func() {
		Eventually(func() error {
			_, err := kubectl("create", "-n", testNamespace, "--dry-run=server",
				"-f", "test/e2e/testdata/v2/locusttest-invalid-thresholds.yaml")
			return err
		}, time.Minute, time.Second).Should(MatchError(ContainSubstring("denied the request")))
	})

	It("should lose no test when it is turned off", func() {
		By("storing a finished test as v1, as in a cluster that once had the 1.x chart")
		apply("-f", testdataLoad, "-f", testdataWeekly+"locusttest-runs.yaml")
		waitForLoad("e2e-runs")
		storeTestsAs("v1", "e2e-runs")
		apply("-f", testdataWeekly+"locusttest-v1.yaml")
		expectEnd("e2e.v1", "Succeeded", "TestSucceeded")
		storeTestsAs("v2", "e2e-runs")
		Expect(storedVersion("e2e.v1")).To(Equal("locust.io/v1"))

		state := func() string {
			tests, err := kubectl("get", "locusttests.v2.locust.io", "-n", testNamespace, "-o", "jsonpath="+
				`{range .items[*]}{.metadata.name}: {.status.phase} {.spec.master.command} {.spec.worker.command} `+
				`{.spec.worker.replicas} {.spec.testFiles.configMapRef}{"\n"}{end}`)
			Expect(err).NotTo(HaveOccurred())
			return tests + jobFields("e2e-runs", "{.items[*].metadata.uid}")
		}
		before := state()
		Expect(before).To(And(
			ContainSubstring("e2e-runs: Running -f /lotest/src/locustfile.py --users 1 "+
				"-f /lotest/src/locustfile.py 1 e2e-load\n"),
			ContainSubstring("e2e.v1: Succeeded -f /lotest/src/locustfile.py --users 1 --run-time 5s "+
				"-f /lotest/src/locustfile.py 1 e2e-load\n")))

		By("turning the webhook off as in the upgrade notes")
		runScript(GinkgoT().TempDir(), docBlock(migrationPage, "kubectl replace -f -"))
		Expect(kubectl("get", "crd", "locusttests.locust.io", "-o", "jsonpath={.status.storedVersions}")).
			To(Equal(`["v2"]`))
		helmChart("upgrade", "--set", "webhook.enabled=false")
		Expect(kubectl("get", "crd", "locusttests.locust.io", "-o", "jsonpath={.spec.conversion.strategy}")).
			To(Equal("None"))

		Expect(state()).To(Equal(before))
		quit("e2e-runs")
		expectEnd("e2e-runs", "Succeeded", "TestSucceeded")
	})
})

var _ = Describe("Prometheus Operator", Label(labelWeekly, "prometheus"), Ordered, func() {
	BeforeAll(func() {
		By("installing the newest kube-prometheus-stack without the parts that no test needs")
		_, err := utils.Run(exec.Command("helm", "install", "kube-prometheus-stack", "kube-prometheus-stack",
			"--repo", "https://prometheus-community.github.io/helm-charts",
			"--namespace", "monitoring", "--create-namespace", "--wait", "--timeout", "5m",
			"--set", "grafana.enabled=false,alertmanager.enabled=false",
			"--set", "kubeStateMetrics.enabled=false,nodeExporter.enabled=false"))
		Expect(err).NotTo(HaveOccurred())
	})

	AfterEach(func() {
		printTestsAndOperator()
		printOnFailureIn("monitoring",
			"get pods,servicemonitors,podmonitors",
			"logs prometheus-kube-prometheus-stack-prometheus-0 --tail=100",
			"get --raw /api/v1/namespaces/monitoring/services/prometheus-operated:9090/proxy/api/v1/targets?state=active",
		)
	})

	// expectSeries waits until Prometheus has a value for a query.
	expectSeries := func(query string) {
		GinkgoHelper()
		Eventually(func() (string, error) {
			return kubectl("get", "--raw", "/api/v1/namespaces/monitoring/services/prometheus-operated:9090/proxy"+
				"/api/v1/query?query="+url.QueryEscape(query))
		}, 7*time.Minute, 2*time.Second).Should(ContainSubstring(`"value":[`), "Prometheus has nothing for %s", query)
	}

	// The labels that the page promises. Only a ServiceMonitor adds the label "service".
	const users = `locust_users{namespace="default", performance_test_name="e2e-runs", ` +
		`job="locust-k8s-operator", service=%q} == 1`

	It("should collect metrics of the operator and of a test with ServiceMonitors", func() {
		helmChart("install", "-f", docFile("reference/helm-values.md", "namespace: monitoring"))
		apply("-f", testdataLoad, "-f", testdataWeekly+"locusttest-runs.yaml")
		waitForLoad("e2e-runs")
		expectSeries(fmt.Sprintf(users, "e2e-runs-master"))
		expectSeries(`controller_runtime_reconcile_total{namespace="locust-system"} > 0`)
	})

	It("should collect metrics of a test with a PodMonitor", func() {
		helmChart("upgrade", "-f", docFile(metricsPage, "podMonitor:"))
		expectSeries(fmt.Sprintf(users, ""))
	})
})

var _ = Describe("Settings of the chart and of tests", Label(labelWeekly, "settings"),
	Ordered, ContinueOnFailure, func() {
		// Creates the Secret that the Kafka page shows
		createKafkaSecret := func(namespace string) {
			GinkgoHelper()
			runScript(GinkgoT().TempDir(), strings.ReplaceAll(
				docBlock(kafkaPage, "create secret generic kafka-credentials"), "<test-namespace>", namespace))
		}

		// Checks the variables of both pods with the command that the Kafka page shows
		expectKafkaSettings := func(protocol string) {
			GinkgoHelper()
			waitForLoad("e2e-runs")
			for _, pod := range []string{"e2e-runs-master", "e2e-runs-worker"} {
				env := runScript(GinkgoT().TempDir(), strings.ReplaceAll(
					docBlock(kafkaPage, "env | grep KAFKA_"), "kafka-test-worker", pod))
				Expect(strings.Fields(env)).To(ContainElements(
					"KAFKA_BOOTSTRAP_SERVERS=kafka-broker1:9092,kafka-broker2:9092",
					"KAFKA_SECURITY_ENABLED=true",
					"KAFKA_SECURITY_PROTOCOL_CONFIG="+protocol,
					"KAFKA_SASL_MECHANISM=SCRAM-SHA-512",
					"KAFKA_USERNAME=my-kafka-user",
					"KAFKA_PASSWORD=my-kafka-password",
				), pod)
			}
		}

		BeforeAll(func() {
			_, err := kubectl("create", "namespace", operatorNamespace)
			Expect(err).NotTo(HaveOccurred())
			createKafkaSecret(operatorNamespace)
			helmChart("install", "-f", docFile(kafkaPage, `protocol: "SASL_SSL"`), "--set", "otelCollector.enabled=true")
			apply("-f", testdataLoad, "-f", testdataWeekly+"locusttests-waiting.yaml",
				"-f", testdataWeekly+"locusttest-runs.yaml")
			applyWithExamples(testNamespace, testdataWeekly+"locusttest-otel.yaml", docBlock(otelPage, "openTelemetry:"))
		})

		AfterEach(printTestsAndOperator)

		It("should send metrics of a test to the collector of the chart", func() {
			Eventually(func() (string, error) {
				return kubectl("logs", "-n", operatorNamespace, "deployment/locust-operator-otel-collector", "--tail=-1")
			}, endTimeout, time.Second).Should(And(
				ContainSubstring("service.name: Str(e2e-otel)"),
				ContainSubstring("service.namespace: Str("+testNamespace+")"),
				ContainSubstring("environment: Str(staging)"),
				ContainSubstring("Name: locust.client.duration"),
			))
		})

		It("should pass Kafka settings from a Secret of the operator to the pods", func() {
			expectKafkaSettings("SASL_SSL")
		})

		DescribeTable("should say why a test can't work",
			func(name, reason, message string) {
				expectEnd(name, "Failed", "TestFailed")
				Expect(condition(name, "PodsHealthy", "reason")).To(Equal(reason))
				Expect(condition(name, "PodsHealthy", "message")).To(ContainSubstring(message))
				Expect(condition(name, "TestCompleted", "message")).To(ContainSubstring(message))
			},
			Entry("if a Secret is missing", "e2e-no-secret", "ConfigurationError", `secret "e2e-missing" not found`),
			Entry("if the image is missing", "e2e-no-image", "ImagePullError", "locustio/locust:does-not-exist"),
			Entry("if the image name is malformed", "e2e-bad-image-name", "ImagePullError", "invalid reference format"),
			Entry("if a worker needs too much memory", "e2e-out-of-memory", "CrashLoopBackOff",
				"Container e2e-out-of-memory-worker exited with code 137 (OOMKilled, out of memory)"),
		)

		// After the others, which take more than 2 minutes
		It("should not send requests with autostart: false until somebody starts the test", func() {
			const name = "e2e-no-autostart"
			Expect(condition(name, "WorkersConnected", "status")).To(Equal("True"))
			Expect(testField(name, ".status.phase")).To(Equal("Running"))
			Expect(kubectl("logs", "-n", testNamespace, "job/"+name+"-worker")).NotTo(ContainSubstring("request sent"))

			By("starting the test like the web UI does")
			_, err := kubectl("exec", "-n", testNamespace, "job/"+name+"-master", "--", "python", "-c",
				"import urllib.request; urllib.request.urlopen('http://localhost:8089/swarm', b'user_count=1&spawn_rate=1')")
			Expect(err).NotTo(HaveOccurred())
			waitForLoad(name)
			quit(name)
			expectEnd(name, "Succeeded", "TestSucceeded")
		})

		// The last one, because then every test needs the Secret
		It("should let the pods read the Kafka Secret in their own namespace", func() {
			_, err := kubectl("delete", "locusttest", "e2e-runs", "-n", testNamespace, "--timeout=1m")
			Expect(err).NotTo(HaveOccurred())
			_, err = kubectl("wait", "pods", "-l", "performance-test-name=e2e-runs", "-n", testNamespace,
				"--for=delete", "--timeout=1m")
			Expect(err).NotTo(HaveOccurred())
			createKafkaSecret(testNamespace)
			helmChart("upgrade", "-f", docFile(kafkaPage, "useTestNamespaceSecret: true"))

			apply("-f", testdataWeekly+"locusttest-runs.yaml")
			expectKafkaSettings("SASL_PLAINTEXT")
			Expect(kubectl("get", "pods", "-n", testNamespace, "-l", "performance-test-name=e2e-runs", "-o", "yaml")).
				To(And(ContainSubstring("name: kafka-credentials"), Not(ContainSubstring("my-kafka-password"))))
		})
	})

// apply applies files in the namespace of the tests.
func apply(args ...string) {
	GinkgoHelper()
	_, err := kubectl(append([]string{"apply", "-n", testNamespace}, args...)...)
	Expect(err).NotTo(HaveOccurred())
}

// docFile writes a code block of a page in docs/ to a file and returns its path.
func docFile(page, contains string) string {
	GinkgoHelper()
	path := filepath.Join(GinkgoT().TempDir(), "values.yaml")
	Expect(os.WriteFile(path, []byte(docBlock(page, contains)), 0o600)).To(Succeed())
	return path
}

// storeTestsAs makes the API server store tests in this version from now on. It writes
// the probe, which is a test, until that works.
func storeTestsAs(version, probe string) {
	GinkgoHelper()
	_, err := kubectl("patch", "crd", "locusttests.locust.io", "--type=json", "-p", fmt.Sprintf(
		`[{"op":"replace","path":"/spec/versions/0/storage","value":%t},`+
			`{"op":"replace","path":"/spec/versions/1/storage","value":%t}]`, version == "v1", version == "v2"))
	Expect(err).NotTo(HaveOccurred())
	Eventually(func() (string, error) {
		_, err := kubectl("annotate", "locusttest", probe, "-n", testNamespace, "--overwrite",
			"probe="+time.Now().Format(time.RFC3339Nano))
		return storedVersion(probe), err
	}, time.Minute, time.Second).Should(Equal("locust.io/" + version))
}

// storedVersion returns the API version of a test in etcd.
func storedVersion(name string) string {
	GinkgoHelper()
	return strings.TrimSpace(runScript(GinkgoT().TempDir(), `
		pki=/etc/kubernetes/pki/etcd
		kubectl exec -n kube-system "$(kubectl get pods -n kube-system -l component=etcd -o name)" -- \
		  etcdctl --cacert=$pki/ca.crt --cert=$pki/server.crt --key=$pki/server.key get --print-value-only \
		  /registry/locust.io/locusttests/`+testNamespace+`/`+name+` | jq -r .apiVersion`))
}
