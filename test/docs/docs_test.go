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

// Package docs tests what the docs say: examples, commands and roles are taken from
// the pages and used on an API server with the operator's webhook. There is no
// operator and no kubelet, so nothing starts.
package docs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	locustv1 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v1"
	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/validation"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

const repo = "../.."

var (
	cluster *envtest.Environment
	admin   client.Client
)

func TestMain(m *testing.M) {
	ctx, cancel := context.WithCancel(context.Background())
	must(locustv1.AddToScheme(scheme.Scheme))
	must(locustv2.AddToScheme(scheme.Scheme))
	cluster = &envtest.Environment{
		Scheme:                scheme.Scheme,
		CRDDirectoryPaths:     []string{repo + "/config/crd/bases"},
		ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{repo + "/config/webhook/manifests.yaml"}},
	}
	// For runs from an IDE. KUBEBUILDER_ASSETS wins if it is set.
	if found, _ := filepath.Glob(repo + "/bin/k8s/*/kube-apiserver"); len(found) > 0 {
		cluster.BinaryAssetsDirectory = filepath.Dir(found[len(found)-1])
	}
	config, err := cluster.Start()
	must(err)
	admin, err = client.New(config, client.Options{Scheme: scheme.Scheme})
	must(err)

	manager, err := ctrl.NewManager(config, ctrl.Options{
		Scheme:  scheme.Scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
		WebhookServer: webhook.NewServer(webhook.Options{
			Host:    cluster.WebhookInstallOptions.LocalServingHost,
			Port:    cluster.WebhookInstallOptions.LocalServingPort,
			CertDir: cluster.WebhookInstallOptions.LocalServingCertDir,
		}),
	})
	must(err)
	must(validation.SetupWebhookWithManager(manager))
	go func() { must(manager.Start(ctx)) }()
	for manager.GetWebhookServer().StartedChecker()(nil) != nil {
		time.Sleep(50 * time.Millisecond)
	}

	code := m.Run()
	cancel()
	must(cluster.Stop())
	os.Exit(code)
}

func must(err error) {
	if err != nil {
		if cluster != nil {
			_ = cluster.Stop()
		}
		panic(err)
	}
}

func codeBlock(t *testing.T, page, contains string) string {
	t.Helper()
	text, err := utils.FindCodeBlock(filepath.Join(repo, page), contains)
	require.NoError(t, err)
	return text
}

// shell runs commands with the kubectl of envtest, and returns what they print.
func shell(t *testing.T, kubeconfig []byte, commands string) (string, error) {
	t.Helper()
	home := t.TempDir()
	file := filepath.Join(home, "kubeconfig")
	require.NoError(t, os.WriteFile(file, kubeconfig, 0o600))
	//nolint:gosec // G204: the commands are from this repository
	cmd := exec.CommandContext(t.Context(), "bash", "-o", "pipefail", "-c", commands)
	cmd.Env = append(os.Environ(), "HOME="+home, "KUBECONFIG="+file,
		"PATH="+filepath.Dir(cluster.ControlPlane.KubectlPath)+":"+os.Getenv("PATH"))
	errors := &strings.Builder{}
	cmd.Stderr = errors
	output, err := cmd.Output()
	t.Logf("%s\n%s%s", commands, output, errors)
	return string(output), err
}
