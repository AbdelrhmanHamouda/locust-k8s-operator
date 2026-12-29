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
	"sync"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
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

	// meeting is part of the client of the running operator.
	meeting *meetingReads
)

const (
	timeout  = time.Second * 10
	interval = time.Millisecond * 250
)

// podsLagLabel marks namespaces whose pods the operator sees without a status, as
// if the cache had not received it yet.
const podsLagLabel = "test.locust.io/pods-lag"

// laggingPods is the manager's client with that delay.
type laggingPods struct{ client.Client }

func (c *laggingPods) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := c.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	pods, ok := list.(*corev1.PodList)
	if !ok || len(pods.Items) == 0 {
		return nil
	}
	namespace := &corev1.Namespace{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: pods.Items[0].Namespace}, namespace); err != nil {
		return err
	}
	if _, lags := namespace.Labels[podsLagLabel]; lags {
		for i := range pods.Items {
			pods.Items[i].Status = corev1.PodStatus{}
		}
	}
	return nil
}

// meetingNamespace is the namespace of the tests that have to meet.
const meetingNamespace = "meeting"

// meetingReads is a client whose reads of a Service in meetingNamespace wait until the
// operator reads another one there at the same time, or give up.
type meetingReads struct {
	client.Client
	mu      sync.Mutex
	present map[string]bool
	met     chan struct{} // closed when two have met
}

func (c *meetingReads) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, ok := obj.(*corev1.Service); ok && key.Namespace == meetingNamespace {
		c.meet(ctx, key.Name)
	}
	return c.Client.Get(ctx, key, obj, opts...)
}

func (c *meetingReads) meet(ctx context.Context, name string) {
	c.mu.Lock()
	c.present[name] = true
	if len(c.present) == 2 && !c.hasMet() {
		close(c.met)
	}
	c.mu.Unlock()

	select {
	case <-c.met:
	case <-ctx.Done():
	case <-time.After(timeout / 4):
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.present, name)
}

func (c *meetingReads) hasMet() bool {
	select {
	case <-c.met:
		return true
	default:
		return false
	}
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
		// As in cmd/main.go
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&batchv1.Job{}:    {Transform: TrimForeign},
			&corev1.Service{}: {Transform: TrimForeign},
		}},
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
	meeting = &meetingReads{Client: k8sManager.GetClient(), present: map[string]bool{}, met: make(chan struct{})}
	err = (&LocustTestReconciler{
		Client:    &laggingPods{Client: meeting},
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
