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
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

var _ = Describe("v1 API Compatibility", Label(labelAnyInstall), Ordered, func() {
	const (
		name      = "e2e-v1-finishes"
		configMap = "test/e2e/testdata/configmaps/thresholds.yaml"
		manifest  = "test/e2e/testdata/v1/locusttest-finishes.yaml"
		// The test runs for 5 seconds. The rest is for the image, which may not be
		// on the node yet.
		timeout = 5 * time.Minute
	)

	BeforeAll(func() {
		By("applying a v1 LocustTest")
		_, err := kubectl("apply", "-n", namespace, "-f", configMap, "-f", manifest)
		Expect(err).NotTo(HaveOccurred())
	})

	AfterAll(func() {
		By("cleaning up the v1 LocustTest")
		_, _ = kubectl("delete", "-n", namespace, "--ignore-not-found", "-f", configMap, "-f", manifest)
	})

	AfterEach(func() {
		printOnFailure(
			"describe pods -l performance-test-name="+name,
			"logs -l performance-test-pod-name="+name+"-master --all-containers --tail=100",
			"logs -l performance-test-pod-name="+name+"-worker --all-containers --tail=100",
		)
	})

	It("should convert it to v2 and back", func() {
		Expect(kubectl("get", "locusttests.v2.locust.io", name, "-n", namespace, "-o",
			"jsonpath={.apiVersion} {.spec.worker.replicas} {.spec.testFiles.configMapRef} {.spec.master.command}")).
			To(Equal("locust.io/v2 2 e2e-thresholds-configmap " +
				"-f /lotest/src/locustfile.py --users 2 --spawn-rate 2 --run-time 5s"))
		// kubectl first prints a warning that v1 is deprecated
		Expect(kubectl("get", "locusttests.v1.locust.io", name, "-n", namespace, "-o",
			"jsonpath={.apiVersion} {.spec.workerReplicas}")).To(HaveSuffix("locust.io/v1 2"))
	})

	It("should run it to completion", func() {
		// A v1 test has an autoquit of 60 seconds. Quit it once it is over, to save time.
		// Not with SIGINT: Locust can miss it, or exit with code 2 while the load stops.
		Eventually(func() (string, error) {
			return kubectl("logs", "job/"+name+"-master", "-n", namespace)
		}, timeout, time.Second).Should(ContainSubstring("--run-time limit reached"))
		_, err := kubectl("exec", "job/"+name+"-master", "-n", namespace, "--", "sh", "-c", "kill 1")
		Expect(err).NotTo(HaveOccurred())

		Eventually(func() (string, error) {
			return utils.GetResourceField("locusttests.v2.locust.io", namespace, name, ".status.phase")
		}, time.Minute, time.Second).Should(Equal("Succeeded"))
	})
})
