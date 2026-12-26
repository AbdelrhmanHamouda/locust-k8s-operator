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
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

var _ = Describe("Worker startup", Ordered, func() {
	const (
		testNamespace = "locust-k8s-operator-system"
		name          = "e2e-master-ready"
		// The test runs for 5 seconds. The rest is for the image, which may not be
		// on the node yet.
		timeout = 5 * time.Minute
	)
	var files []string

	BeforeAll(func() {
		testdataDir, err := filepath.Abs("testdata")
		Expect(err).NotTo(HaveOccurred())
		files = []string{
			filepath.Join(testdataDir, "configmaps", "master-ready.yaml"),
			filepath.Join(testdataDir, "v2", "locusttest-master-ready.yaml"),
		}

		By("applying a LocustTest whose workers wait for the master")
		for _, file := range files {
			_, err := utils.ApplyFromFile(testNamespace, file)
			Expect(err).NotTo(HaveOccurred())
		}
	})

	AfterAll(func() {
		By("cleaning up the LocustTest whose workers wait for the master")
		for _, file := range files {
			_, _ = utils.DeleteFromFile(testNamespace, file)
		}
	})

	AfterEach(func() {
		if !CurrentSpecReport().Failed() {
			return
		}
		for _, args := range [][]string{
			{"get", "locusttests.v2.locust.io", name, "-o", "yaml"},
			{"get", "jobs", "-o", "yaml", name + "-master", name + "-worker"},
			{"describe", "pods", "-l", "performance-test-name=" + name},
			{"logs", "-l", "performance-test-pod-name=" + name + "-master", "--all-containers", "--tail=100"},
			{"logs", "-l", "performance-test-pod-name=" + name + "-worker", "--all-containers", "--tail=100"},
		} {
			//nolint:gosec // Test code with fixed arguments
			output, _ := utils.Run(exec.Command("kubectl", append(args, "-n", testNamespace)...))
			_, _ = fmt.Fprintf(GinkgoWriter, "kubectl %v:\n%s\n", args, output)
		}
	})

	It("should create the workers after the master pod became ready", func() {
		// The Ready condition of a finished pod is False, and its containers do not
		// run, so both times have to be read while the test runs
		var master []string
		Eventually(func(g Gomega) {
			output, err := podField(testNamespace, name+"-master",
				`{range .items[*]}{.status.conditions[?(@.type=="Ready")].status} `+
					`{.status.conditions[?(@.type=="Ready")].lastTransitionTime} `+
					`{.status.containerStatuses[?(@.name=="`+name+`-master")].state.running.startedAt}{end}`)
			g.Expect(err).NotTo(HaveOccurred())
			master = strings.Fields(output)
			g.Expect(master).To(HaveLen(3))
			g.Expect(master[0]).To(Equal("True"))
		}, timeout, time.Second).Should(Succeed())
		readyAt, err := time.Parse(time.RFC3339, master[1])
		Expect(err).NotTo(HaveOccurred())
		startedAt, err := time.Parse(time.RFC3339, master[2])
		Expect(err).NotTo(HaveOccurred())
		// The master takes 10 seconds to load. Without the readiness probe it would be
		// ready at once. The times have no fractions of a second.
		Expect(readyAt).To(BeTemporally(">=", startedAt.Add(9*time.Second)))

		Eventually(func() string {
			phase, _ := utils.GetResourceField("locusttests.v2.locust.io", testNamespace, name, ".status.phase")
			return phase
		}, timeout, time.Second).Should(Or(Equal("Succeeded"), Equal("Failed")))
		phase, err := utils.GetResourceField("locusttests.v2.locust.io", testNamespace, name, ".status.phase")
		Expect(err).NotTo(HaveOccurred())
		Expect(phase).To(Equal("Succeeded"))

		reason, err := utils.GetResourceField("locusttests.v2.locust.io", testNamespace, name,
			`.status.conditions[?(@.type=="Ready")].reason`)
		Expect(err).NotTo(HaveOccurred())
		Expect(reason).To(Equal("ResourcesCreated"), "the workers must not have been started by the timeout")

		created, err := podField(testNamespace, name+"-worker", `{range .items[*]}{.metadata.creationTimestamp}{"\n"}{end}`)
		Expect(err).NotTo(HaveOccurred())
		workers := utils.GetNonEmptyLines(created)
		Expect(workers).To(HaveLen(2))
		for _, worker := range workers {
			createdAt, err := time.Parse(time.RFC3339, worker)
			Expect(err).NotTo(HaveOccurred())
			Expect(createdAt).NotTo(BeTemporally("<", readyAt))
		}
	})
})

// podField returns a field of the pods of a Job.
func podField(namespace, jobName, jsonpath string) (string, error) {
	//nolint:gosec // Test code with fixed arguments
	return utils.Run(exec.Command("kubectl", "get", "pods", "-n", namespace,
		"-l", "performance-test-pod-name="+jobName, "-o", "jsonpath="+jsonpath))
}
