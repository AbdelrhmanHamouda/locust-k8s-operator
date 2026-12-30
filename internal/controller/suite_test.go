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
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrlconfig "sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	locustv1 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v1"
	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/validation"
	// +kubebuilder:scaffold:imports
)

// These tests use Ginkgo (BDD-style Go testing framework). Refer to
// http://onsi.github.io/ginkgo/ to learn more about Ginkgo.

var (
	ctx       context.Context
	cancel    context.CancelFunc
	testEnv   *envtest.Environment
	cfg       *rest.Config
	k8sClient client.Client

	// stopOperator stops the operator that startOperator started, and waits for it.
	stopOperator func()
)

const (
	timeout  = time.Second * 10
	interval = time.Millisecond * 250
)

const (
	// podsLagLabel marks namespaces whose pods the operator sees without a status, as
	// if the cache had not received it yet.
	podsLagLabel = "test.locust.io/pods-lag"
	// createsHangLabel marks namespaces in which the operator can't create objects whose
	// names end with its value until the label is gone, as if an admission webhook did
	// not answer.
	createsHangLabel = "test.locust.io/creates-hang"
)

// laggingClient is the manager's client with these delays. It also records which tests
// the operator has read.
type laggingClient struct{ client.Client }

var readTests sync.Map // with a client.ObjectKey for each

func (c *laggingClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	err := c.Client.Get(ctx, key, obj, opts...)
	if _, ok := obj.(*locustv2.LocustTest); ok && err == nil {
		readTests.Store(key, true)
	}
	return err
}

func (c *laggingClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	err := wait.PollUntilContextCancel(ctx, interval, true, func(ctx context.Context) (bool, error) {
		suffix, hangs, err := getLabel(ctx, obj.GetNamespace(), createsHangLabel)
		return !hangs || !strings.HasSuffix(obj.GetName(), suffix), err
	})
	if err != nil {
		return err
	}
	return c.Client.Create(ctx, obj, opts...)
}

func (c *laggingClient) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := c.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	pods, ok := list.(*corev1.PodList)
	if !ok || len(pods.Items) == 0 {
		return nil
	}
	_, lags, err := getLabel(ctx, pods.Items[0].Namespace, podsLagLabel)
	if err != nil {
		return err
	}
	if lags {
		for i := range pods.Items {
			pods.Items[i].Status = corev1.PodStatus{}
		}
	}
	return nil
}

func getLabel(ctx context.Context, name, label string) (value string, found bool, err error) {
	namespace := &corev1.Namespace{}
	err = k8sClient.Get(ctx, client.ObjectKey{Name: name}, namespace)
	value, found = namespace.Labels[label]
	return value, found, err
}

func TestControllers(t *testing.T) {
	RegisterFailHandler(Fail)

	RunSpecs(t, "Controller Integration Suite")
}

var _ = BeforeSuite(func() {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))

	ctx, cancel = context.WithCancel(context.TODO())

	By("bootstrapping test environment")
	// Use the main CRD with v2 as storage version. The controller uses the v2 API
	// directly. For the specs that use v1, envtest points the CRD at the conversion
	// webhook of the manager below, because the scheme can convert LocustTests.
	testEnv = &envtest.Environment{
		Scheme:                scheme.Scheme,
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}

	// For runs from an IDE. KUBEBUILDER_ASSETS wins if it is set.
	if found, _ := filepath.Glob(filepath.Join("..", "..", "bin", "k8s", "*", "kube-apiserver")); len(found) > 0 {
		testEnv.BinaryAssetsDirectory = filepath.Dir(found[len(found)-1])
	}

	// Register schemes
	err := locustv1.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())
	err = locustv2.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())
	err = batchv1.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())
	err = corev1.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())

	// +kubebuilder:scaffold:scheme

	cfg, err = testEnv.Start()
	Expect(err).NotTo(HaveOccurred())
	Expect(cfg).NotTo(BeNil())

	startOperator()

	// Create direct client for test assertions
	k8sClient, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient).NotTo(BeNil())
})

// startOperator runs a new operator, which knows nothing about an earlier one.
func startOperator() {
	GinkgoHelper()

	// Create manager
	webhookOptions := testEnv.WebhookInstallOptions
	k8sManager, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme.Scheme,
		Metrics: metricsserver.Options{
			BindAddress: "0", // Disable metrics for tests
		},
		// A restarted operator has the same name in the same process
		Controller: ctrlconfig.Controller{SkipNameValidation: ptr.To(true)},
		WebhookServer: webhook.NewServer(webhook.Options{
			Host:    webhookOptions.LocalServingHost,
			Port:    webhookOptions.LocalServingPort,
			CertDir: webhookOptions.LocalServingCertDir,
		}),
	})
	Expect(err).NotTo(HaveOccurred())

	// Setup reconciler with manager
	operatorConfig, err := config.LoadConfig()
	Expect(err).NotTo(HaveOccurred())
	err = (&LocustTestReconciler{
		Client:    &laggingClient{Client: k8sManager.GetClient()},
		APIReader: k8sManager.GetAPIReader(),
		Scheme:    k8sManager.GetScheme(),
		Config:    operatorConfig,
		// See cmd/main.go: GetEventRecorder is not a drop-in replacement.
		//nolint:staticcheck // SA1019: deliberate, see cmd/main.go
		Recorder: k8sManager.GetEventRecorderFor("locust-controller"),
	}).SetupWithManager(k8sManager)
	Expect(err).NotTo(HaveOccurred())
	Expect(validation.SetupWebhookWithManager(k8sManager)).To(Succeed())

	// Start manager in background goroutine
	managerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer GinkgoRecover()
		defer close(done)
		Expect(k8sManager.Start(managerCtx)).To(Succeed(), "failed to run manager")
	}()
	stopOperator = func() {
		stop()
		<-done
	}
}

var _ = AfterSuite(func() {
	By("tearing down the test environment")
	cancel()
	err := testEnv.Stop()
	Expect(err).NotTo(HaveOccurred())
})
