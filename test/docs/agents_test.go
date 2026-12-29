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

package docs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

// An agent runs the commands of docs/agents.md as they are, so they have to work in
// this order. This test plays the operator and lets the load test fail.
func TestAgentsPage(t *testing.T) {
	const page = "docs/agents.md"
	dir := t.TempDir()
	for file, contains := range map[string]string{
		"checkout_test.py": "class Customer",
		"checkout.yaml":    "kind: LocustTest",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(codeBlock(t, page, contains)), 0o600))
	}
	assert.Equal(t, codeBlock(t, page, "Ask me for"), codeBlock(t, "docs/index.md", "Ask me for"),
		"the button on the home page copies the prompt of docs/index.md")

	run := func(commands string) (string, error) {
		return shell(t, cluster.KubeConfig, "set -e; cd "+dir+"; kubectl create namespace agents "+
			"--dry-run=client -o yaml | kubectl apply -f - >&2\n"+
			"kubectl config set-context --current --namespace=agents >&2\n"+commands)
	}

	// The API server needs a moment until it can explain a new resource
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		_, err := run("kubectl explain locusttest.spec.thresholds")
		require.NoError(c, err)
	}, 20*time.Second, 500*time.Millisecond)

	done := make(chan error, 1)
	go func() { done <- failTest(t, client.ObjectKey{Namespace: "agents", Name: "checkout-load"}) }()
	_, err := run(codeBlock(t, page, "kubectl wait"))
	require.NoError(t, err)
	require.NoError(t, <-done)

	_, err = run("kubectl create -f checkout.yaml")
	require.Error(t, err, "%s says that this fails if the test exists", page)

	output, err := run(codeBlock(t, page, ".status.results"))
	require.NoError(t, err)
	assert.Equal(t, "Failed\np95 910ms is above 800ms\n"+
		`{"failureRatio":"0%","failures":0,"requests":300,"requestsPerSecond":"5"}`+"\n", output)
	_, err = run(codeBlock(t, page, "kubectl delete"))
	require.NoError(t, err)
}

func failTest(t *testing.T, key client.ObjectKey) error {
	test := &locustv2.LocustTest{}
	for admin.Get(t.Context(), key, test) != nil {
		if t.Context().Err() != nil {
			return t.Context().Err()
		}
		time.Sleep(50 * time.Millisecond)
	}
	test.Status.Phase = locustv2.PhaseFailed
	test.Status.Results = &locustv2.TestResults{Requests: 300, FailureRatio: "0%", RequestsPerSecond: "5"}
	apimeta.SetStatusCondition(&test.Status.Conditions, metav1.Condition{
		Type: locustv2.ConditionTypeTestCompleted, Status: metav1.ConditionTrue,
		Reason: locustv2.ReasonThresholdsFailed, Message: "p95 910ms is above 800ms",
	})
	return admin.Status().Update(t.Context(), test)
}

// Nobody notices when a file for agents names a page that has moved.
func TestFilesForAgentsNameExistingPages(t *testing.T) {
	const site = "https://abdelrhmanhamouda.github.io/locust-k8s-operator/"
	for _, file := range []string{
		"skills/locust-operator/SKILL.md", "AGENTS.md", "docs/agents.md", "README.md",
		"charts/locust-k8s-operator/templates/NOTES.txt",
	} {
		text, err := os.ReadFile(filepath.Join(repo, file)) //nolint:gosec // G304: a file of this repository
		require.NoError(t, err)
		links := regexp.MustCompile(regexp.QuoteMeta(site)+`[\w./-]*[\w/]`).FindAllString(string(text), -1)
		assert.NotEmpty(t, links, file)
		for _, link := range links {
			path := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(link, site), "index.md"), "/")
			if path == "" || path == "llms.txt" {
				continue // The home page, and what the build writes
			}
			found := false
			for _, candidate := range []string{path, path + ".md", path + "/index.md"} {
				info, err := os.Stat(filepath.Join(repo, "docs", candidate)) //nolint:gosec // G703: a file of this repository
				found = found || err == nil && !info.IsDir()
			}
			assert.True(t, found, "%s has a link to %s, which is no page", file, link)
		}
	}

	text, err := os.ReadFile(repo + "/context7.json")
	require.NoError(t, err)
	var context7 struct{ Folders, ExcludeFolders, ExcludeFiles []string }
	require.NoError(t, json.Unmarshal(text, &context7))
	for _, folder := range append(context7.Folders, context7.ExcludeFolders...) {
		assert.DirExists(t, filepath.Join(repo, folder))
	}
	for _, name := range context7.ExcludeFiles {
		here, err := filepath.Glob(repo + "/docs/" + name)
		require.NoError(t, err)
		below, err := filepath.Glob(repo + "/docs/*/" + name)
		require.NoError(t, err)
		assert.Len(t, append(here, below...), 1, "context7.json leaves out %s", name)
	}
}
