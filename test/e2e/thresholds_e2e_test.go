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
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

var _ = Describe("Thresholds", Ordered, func() {
	const (
		testNamespace = "locust-k8s-operator-system"
		// Both tests run for 5 seconds at the same time. The rest is for the
		// images, which may not be on the node yet.
		timeout = 5 * time.Minute
	)
	var files []string

	BeforeAll(func() {
		testdataDir, err := filepath.Abs("testdata")
		Expect(err).NotTo(HaveOccurred())
		files = []string{
			filepath.Join(testdataDir, "configmaps", "thresholds.yaml"),
			filepath.Join(testdataDir, "v2", "locusttest-thresholds-passed.yaml"),
			filepath.Join(testdataDir, "v2", "locusttest-thresholds-failed.yaml"),
		}

		By("applying two LocustTests with thresholds")
		for _, file := range files {
			_, err := utils.ApplyFromFile(testNamespace, file)
			Expect(err).NotTo(HaveOccurred())
		}
	})

	AfterAll(func() {
		By("cleaning up the LocustTests with thresholds")
		for _, file := range files {
			_, _ = utils.DeleteFromFile(testNamespace, file)
		}
	})

	AfterEach(func() {
		if !CurrentSpecReport().Failed() {
			return
		}
		for _, args := range [][]string{
			{"get", "locusttests.v2.locust.io", "-o", "yaml"},
			{"get", "pods", "-o", "wide"},
			{"logs", "-l", "performance-test-pod-name=e2e-thresholds-passed-master", "--all-containers", "--tail=100"},
			{"logs", "-l", "performance-test-pod-name=e2e-thresholds-failed-master", "--all-containers", "--tail=100"},
		} {
			//nolint:gosec // Test code with fixed arguments
			output, _ := utils.Run(exec.Command("kubectl", append(args, "-n", testNamespace)...))
			_, _ = fmt.Fprintf(GinkgoWriter, "kubectl %v:\n%s\n", args, output)
		}
	})

	DescribeTable("should decide the outcome of a test",
		func(name, phase, reason, message, failures, failureRatio, jobCondition string) {
			field := func(jsonpath string) string {
				value, err := utils.GetResourceField("locusttests.v2.locust.io", testNamespace, name, jsonpath)
				Expect(err).NotTo(HaveOccurred())
				return value
			}
			Eventually(func() string {
				phase, _ := utils.GetResourceField("locusttests.v2.locust.io", testNamespace, name, ".status.phase")
				return phase
			}, timeout, time.Second).Should(Or(Equal("Succeeded"), Equal("Failed")))

			completed := func(key string) string {
				return field(`.status.conditions[?(@.type=="TestCompleted")].` + key)
			}
			Expect(completed("message")).To(ContainSubstring(message))
			Expect(completed("reason")).To(Equal(reason))
			Expect(field(".status.phase")).To(Equal(phase))

			Expect(field(".status.results.requests")).To(MatchRegexp(`^[1-9]\d*$`))
			Expect(field(".status.results.failures")).To(MatchRegexp(failures))
			Expect(field(".status.results.failureRatio")).To(Equal(failureRatio))
			Expect(field(".status.results.p50Milliseconds")).To(Equal("200"))
			Expect(field(".status.results.p95Milliseconds")).To(Equal("200"))
			Expect(field(".status.results.p99Milliseconds")).To(Equal("200"))

			// The operator can see the end of the pod before the Job does
			Eventually(func() string {
				status, _ := utils.GetResourceField("job", testNamespace, name+"-master",
					`.status.conditions[?(@.type=="`+jobCondition+`")].status`)
				return status
			}, time.Minute, time.Second).Should(Equal("True"))
		},
		Entry("within its thresholds", "e2e-thresholds-passed", "Succeeded", "TestSucceeded", "p95 200ms",
			`^0$`, "0%", "Complete"),
		Entry("above its thresholds", "e2e-thresholds-failed", "Failed", "ThresholdsFailed",
			"p95 200ms is above 100ms; 100% of requests failed, the limit is 0%", `^[1-9]\d*$`, "100%", "Failed"),
	)
})
