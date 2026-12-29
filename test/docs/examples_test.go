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
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

const chart = repo + "/charts/locust-k8s-operator"

// How examples start that this test cannot check. They belong to other projects, or
// show a part of a pod.
var notOurs = regexp.MustCompile(`^(#.*\n)*(apiVersion: (external-secrets\.io|(monitoring|operators)\.coreos\.com)/|` +
	`(name|extensions|scrape_configs|securityContext):| *prometheus\.io/scrape:)`)

var separator = regexp.MustCompile(`(?m)^---[ \t]*(#.*)?\n`)

// What scripts in the docs pass to kubectl.
var heredoc = regexp.MustCompile(`(?ms)kubectl apply -f - <<EOF\n(.*?)^ *EOF$`)

// Every YAML example in the docs must be valid. An example is either a complete
// manifest, a part of a LocustTest that starts with "spec:" or "status:", or values
// of the chart.
func TestExamples(t *testing.T) {
	pages := []string{repo + "/README.md", chart + "/README.md"}
	require.NoError(t, filepath.WalkDir(repo+"/docs", func(path string, _ fs.DirEntry, err error) error {
		if filepath.Ext(path) == ".md" {
			pages = append(pages, path)
		}
		return err
	}))
	// Parts of a LocustTest are checked as a change of this one
	require.NoError(t, admin.Create(t.Context(), &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{Name: "whole", Namespace: "default"},
		Spec: locustv2.LocustTestSpec{
			Image:  "locustio/locust",
			Master: locustv2.MasterSpec{Command: "-f /lotest/src/test.py"},
			Worker: locustv2.WorkerSpec{Command: "-f /lotest/src/test.py", Replicas: 1},
		},
	}))

	for _, page := range pages {
		blocks, err := utils.CodeBlocks(page)
		require.NoError(t, err)
		text, err := os.ReadFile(page) //nolint:gosec // G304: a page of this repository
		require.NoError(t, err)
		const ours = "apiVersion: locust.io/"
		missed := strings.Count(string(text), ours)
		name, err := filepath.Rel(repo, page)
		require.NoError(t, err)
		for _, block := range blocks {
			var examples []string
			if block.Language == "yaml" {
				examples = separator.Split(block.Text, -1)
			}
			for _, m := range heredoc.FindAllStringSubmatch(block.Text, -1) {
				examples = append(examples, os.Expand(m[1], func(string) string { return "variable" }))
			}
			for _, example := range examples {
				if strings.TrimSpace(example) != "" && !notOurs.MatchString(example) {
					missed -= strings.Count(example, ours)
					t.Run(fmt.Sprintf("%s:%d", name, block.Line), func(t *testing.T) { checkExample(t, example) })
				}
			}
		}
		assert.Zero(t, missed, "%s has LocustTests that are not checked. "+
			"Write them as a ```yaml block or as kubectl apply -f - <<EOF", name)
	}
}

// Artifact Hub shows the annotations of the chart, and skips a version with invalid ones.
func TestArtifactHubAnnotations(t *testing.T) {
	text, err := os.ReadFile(chart + "/Chart.yaml")
	require.NoError(t, err)
	var metadata struct{ Annotations map[string]string }
	require.NoError(t, yaml.Unmarshal(text, &metadata))

	var examples []map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(metadata.Annotations["artifacthub.io/crdsExamples"]), &examples))
	require.NotEmpty(t, examples)
	for _, content := range examples {
		example, err := yaml.Marshal(content)
		require.NoError(t, err)
		checkExample(t, string(example))
	}

	var changes []struct{ Kind, Description string }
	require.NoError(t, yaml.UnmarshalStrict([]byte(metadata.Annotations["artifacthub.io/changes"]), &changes))
	require.NotEmpty(t, changes)
	for _, change := range changes {
		assert.Contains(t, []string{"added", "changed", "deprecated", "removed", "fixed", "security"}, change.Kind)
		assert.NotEmpty(t, change.Description)
	}
}

func checkExample(t *testing.T, example string) {
	content := map[string]any{}
	require.NoError(t, yaml.UnmarshalStrict([]byte(example), &content))
	strict := client.NewDryRunClient(client.WithFieldValidation(admin, metav1.FieldValidationStrict))
	obj := &unstructured.Unstructured{Object: content}
	switch {
	case content["kind"] != nil:
		if obj.GroupVersionKind() == locustv2.GroupVersion.WithKind("LocustTest") {
			require.NoError(t, checkSchema(t, content))
		}
		if obj.GetNamespace() == "" {
			obj.SetNamespace("default")
		}
		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: obj.GetNamespace()}}
		require.NoError(t, client.IgnoreAlreadyExists(admin.Create(t.Context(), namespace)))
		requireValid(t, strict.Create(t.Context(), obj))
	case content["spec"] != nil || content["status"] != nil:
		patch, err := json.Marshal(content)
		require.NoError(t, err)
		obj = &unstructured.Unstructured{}
		obj.SetGroupVersionKind(locustv2.GroupVersion.WithKind("LocustTest"))
		obj.SetNamespace("default")
		obj.SetName("whole")
		requireValid(t, strict.Patch(t.Context(), obj, client.RawPatch(types.MergePatchType, patch)))
	default:
		checkValues(t, example, content)
		return
	}

	// The CRD accepts more than a pod does, for example in tolerations
	if obj.GroupVersionKind() == locustv2.GroupVersion.WithKind("LocustTest") {
		lt := &locustv2.LocustTest{}
		require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, lt))
		cfg, err := config.LoadConfig()
		require.NoError(t, err)
		master, err := resources.BuildMasterJob(lt, cfg, logr.Discard())
		require.NoError(t, err)
		require.NoError(t, strict.Create(t.Context(), master))
		require.NoError(t, strict.Create(t.Context(), resources.BuildWorkerJob(lt, cfg, "", logr.Discard())))
	}
}

// requireValid prints only what is wrong. The error of a patch starts with all of it.
func requireValid(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		_, unknown, _ := strings.Cut(err.Error(), "strict decoding error: ")
		t.Fatal(cmp.Or(unknown, err.Error()))
	}
}

func checkValues(t *testing.T, example string, content map[string]any) {
	text, err := os.ReadFile(chart + "/values.yaml")
	require.NoError(t, err)
	defaults := map[string]any{}
	require.NoError(t, yaml.Unmarshal(text, &defaults))
	// The schema of the chart accepts some keys that have no effect
	require.Empty(t, unknownKeys(defaults, content), "The chart's values.yaml does not have these keys. "+
		"If the example is not for the chart, see checkExample and notOurs")

	helm, err := exec.LookPath("helm")
	if err != nil && os.Getenv("CI") == "" {
		t.Skip("helm is not installed, so the values are not rendered")
	}
	require.NoError(t, err)
	//nolint:gosec // G204: helm from the PATH
	cmd := exec.CommandContext(t.Context(), helm, "template", "test", chart, "-f", "-")
	cmd.Stdin = strings.NewReader(example)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
}

// unknownKeys returns the keys that values.yaml does not have. An empty map there
// takes any key: labels, for example.
func unknownKeys(defaults, given map[string]any) (unknown []string) {
	for key, value := range given {
		known, exists := defaults[key]
		if !exists {
			unknown = append(unknown, key)
		}
		knownMap, _ := known.(map[string]any)
		if givenMap, ok := value.(map[string]any); ok && len(knownMap) > 0 {
			for _, name := range unknownKeys(knownMap, givenMap) {
				unknown = append(unknown, key+"."+name)
			}
		}
	}
	return unknown
}
