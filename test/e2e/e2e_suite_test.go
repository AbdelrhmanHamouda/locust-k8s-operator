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
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

var (
	// Optional Environment Variables:
	// - CERT_MANAGER_INSTALL_SKIP=true: Skips CertManager installation during test setup.
	// These variables are useful if CertManager is already installed, avoiding
	// re-installation and conflicts.
	skipCertManagerInstall = os.Getenv("CERT_MANAGER_INSTALL_SKIP") == "true"

	// projectImage is the name of the image with the code source changes to be tested.
	// - E2E_IMAGE: an image that the nodes of the cluster already have. Without it, the
	//   suite builds one and loads it.
	projectImage = cmp.Or(os.Getenv("E2E_IMAGE"), "example.com/locust-k8s-operator:v0.0.1")

	// E2E_INSTALL=helm installs the operator with the Helm chart and its default values,
	// and runs the specs with the label "helm". Otherwise it comes from the Kustomize
	// overlay with the webhook, and all other specs run.
	installWithHelm = os.Getenv("E2E_INSTALL") == "helm"
)

const labelHelm = "helm"

// TestE2E runs the end-to-end (e2e) test suite for the project. These tests execute in an isolated,
// temporary environment to validate project changes with the purposed to be used in CI jobs.
// The default setup requires Kind, builds/loads the Manager Docker image locally, and installs
// CertManager. With E2E_INSTALL=helm, it needs Helm instead of CertManager.
//
// Nothing is removed afterwards: the make target deletes the cluster when the tests
// pass. After a failure it stays, so that you can look at it.
func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)
	_, _ = fmt.Fprintf(GinkgoWriter, "Starting locust-k8s-operator integration test suite\n")
	suiteConfig, reporterConfig := GinkgoConfiguration()
	suiteConfig.LabelFilter = "!" + labelHelm
	if installWithHelm {
		suiteConfig.LabelFilter = labelHelm
	}
	suiteConfig.FailOnEmpty = true
	RunSpecs(t, "e2e suite", suiteConfig, reporterConfig)
}

var _ = BeforeSuite(func() {
	if os.Getenv("E2E_IMAGE") == "" {
		By("building the manager(Operator) image")
		//nolint:gosec,lll // Test code with known safe projectImage
		cmd := exec.Command("make", "docker-build", fmt.Sprintf("IMG=%s", projectImage))
		_, err := utils.Run(cmd)
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to build the manager(Operator) image")

		By("loading the manager(Operator) image on Kind")
		err = utils.LoadImageToKindClusterWithName(projectImage)
		ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to load the manager(Operator) image into Kind")
	}

	if installWithHelm {
		installChart()
		return
	}

	if !skipCertManagerInstall {
		By("checking if cert manager is installed already")
		if !utils.IsCertManagerCRDsInstalled() {
			_, _ = fmt.Fprintf(GinkgoWriter, "Installing CertManager...\n")
			_, err := utils.Run(exec.Command("make", "cert-manager"))
			Expect(err).NotTo(HaveOccurred(), "Failed to install CertManager")
		} else {
			_, _ = fmt.Fprintf(GinkgoWriter, "WARNING: CertManager is already installed. Skipping installation...\n")
		}
	}

	// The image tag never changes, so the pod of an earlier run would stay
	By("removing the operator of an earlier run")
	cmd := exec.Command("kubectl", "delete", "deployment", "locust-k8s-operator-controller-manager",
		"-n", namespace, "--ignore-not-found", "--cascade=foreground")
	_, err := utils.Run(cmd)
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to remove the old operator")

	By("deploying the operator (kustomize, webhook-enabled overlay)")
	//nolint:gosec,lll // Test code with known safe projectImage
	cmd = exec.Command("make", "deploy-with-webhook", fmt.Sprintf("IMG=%s", projectImage))
	_, err = utils.Run(cmd)
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to deploy the operator")

	By("waiting for the controller-manager deployment to be ready")
	err = utils.WaitForControllerReady(namespace, "5m")
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Controller-manager deployment not ready")

	By("waiting for the webhook certificate to be ready")
	err = utils.WaitForCertificateReady(namespace, "locust-k8s-operator-serving-cert", "2m")
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Webhook certificate not ready")

	By("waiting for the webhook service endpoint to be ready")
	err = utils.WaitForWebhookReady(namespace, "locust-k8s-operator-webhook-service", "2m")
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Webhook service endpoint not ready")

	// An endpoint address only means the pod passed its readiness probe on the
	// health port; the webhook's TLS listener starts separately. Probe the
	// admission path itself so specs cannot race the webhook coming up.
	By("waiting for the webhook to serve admission requests")
	probeManifest, err := filepath.Abs(filepath.Join("testdata", "v2", "locusttest-basic.yaml"))
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Failed to resolve webhook probe manifest")
	err = utils.WaitForWebhookServing(namespace, probeManifest, 2*time.Minute)
	ExpectWithOffset(1, err).NotTo(HaveOccurred(), "Webhook not serving admission requests")
})

// printOnFailure prints the state of the cluster if the current spec failed.
// The kubectl commands in more are run in the namespace of the operator.
func printOnFailure(more ...string) {
	printOnFailureIn(namespace, more...)
}

// printOnFailureIn does the same for another namespace.
func printOnFailureIn(namespace string, more ...string) {
	if !CurrentSpecReport().Failed() {
		return
	}
	for _, command := range append([]string{
		"get locusttests -o yaml",
		"get jobs -o yaml",
		"get services",
	}, more...) {
		//nolint:gosec // Test code with fixed arguments
		output, err := utils.Run(exec.Command("kubectl", append(strings.Fields(command), "-n", namespace)...))
		if err != nil {
			output = err.Error()
		}
		_, _ = fmt.Fprintf(GinkgoWriter, "kubectl %s:\n%s\n", command, output)
	}
}
