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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/kube-openapi/pkg/validation/spec"
	"k8s.io/kube-openapi/pkg/validation/strfmt"
	"k8s.io/kube-openapi/pkg/validation/validate"
	"sigs.k8s.io/yaml"
)

const schemaFile = repo + "/docs/schemas/locusttest-v2.json"

// checkSchema validates a manifest with the JSON schema that the site offers to editors
// and pipelines. TestExamples does it for every example in the docs.
func checkSchema(t *testing.T, manifest map[string]any) error {
	t.Helper()
	text, err := os.ReadFile(schemaFile)
	require.NoError(t, err)
	schema := &spec.Schema{}
	require.NoError(t, json.Unmarshal(text, schema))
	return validate.AgainstSchema(schema, manifest, strfmt.Default)
}

func TestSchemaAcceptsSamples(t *testing.T) {
	samples, err := filepath.Glob(repo + "/config/samples/*.yaml")
	require.NoError(t, err)
	checked := 0
	for _, sample := range samples {
		text, err := os.ReadFile(sample) //nolint:gosec // G304: a sample of this repository
		require.NoError(t, err)
		if !strings.Contains(string(text), "kind: LocustTest") {
			continue
		}
		manifest := map[string]any{}
		require.NoError(t, yaml.UnmarshalStrict(text, &manifest))
		assert.NoError(t, checkSchema(t, manifest), sample)
		checked++
	}
	assert.NotZero(t, checked)
}

func TestSchemaRefusesMistakes(t *testing.T) {
	const valid = `
apiVersion: locust.io/v2
kind: LocustTest
metadata: {name: checkout}
spec:
  image: locustio/locust
  master:
    command: -f /lotest/src/test.py
    autoquit: {timeout: 5}
    resources: {limits: {cpu: 1, memory: 1Gi}}
  worker: {command: -f /lotest/src/test.py, replicas: 2}
  thresholds: {p95: 800ms, failureRatio: 1%}
`
	parse := func(text string) map[string]any {
		manifest := map[string]any{}
		require.NoError(t, yaml.UnmarshalStrict([]byte(text), &manifest))
		return manifest
	}
	require.NoError(t, checkSchema(t, parse(valid)))
	generated := strings.Replace(valid, "name: checkout", "generateName: checkout-", 1)
	require.NoError(t, checkSchema(t, parse(generated)))

	for name, change := range map[string]struct{ from, to, message string }{
		"old version":           {"locust.io/v2", "locust.io/v1", "apiVersion"},
		"other kind":            {"LocustTest", "LoadTest", "kind"},
		"no name":               {"{name: checkout}", "{}", "metadata.name"},
		"name too long":         {"checkout", strings.Repeat("a", 57), "metadata.name"},
		"generateName too long": {"name: checkout", "generateName: " + strings.Repeat("a", 52), "metadata.generateName"},
		"typo in metadata":      {"{name: checkout}", "{name: checkout, lables: {}}", "metadata.lables"},
		"no image":              {"image: locustio/locust", "imagePullPolicy: Always", "spec.image"},
		"unknown field":         {"thresholds:", "treshold:", "spec.treshold"},
		"unknown nested field":  {"p95:", "p90:", "spec.thresholds.p90"},
		"text for a number":     {"replicas: 2", `replicas: "2"`, "spec.worker.replicas"},
		"no worker":             {"replicas: 2", "replicas: 0", "spec.worker.replicas"},
		"ratio without percent": {"1%", `"1"`, "spec.thresholds.failureRatio"},
		"wrong quantity":        {"1Gi", "1GB", "memory"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, valid, change.from)
			broken := parse(strings.Replace(valid, change.from, change.to, 1))
			assert.ErrorContains(t, checkSchema(t, broken), change.message)
		})
	}
}

// What kubectl get prints has fields that nobody writes, such as uid and status.
func TestSchemaAcceptsStoredTest(t *testing.T) {
	stored := &unstructured.Unstructured{Object: map[string]any{}}
	require.NoError(t, yaml.Unmarshal([]byte(codeBlock(t, specPage, "kind: LocustTest")), &stored.Object))
	stored.SetNamespace("default")
	stored.SetName("stored")
	require.NoError(t, admin.Create(t.Context(), stored))
	assert.NoError(t, checkSchema(t, stored.Object))
}

// The API server and the webhook accept the longest generateName that the schema allows.
func TestSchemaAllowsLongestGenerateName(t *testing.T) {
	generated := &unstructured.Unstructured{Object: map[string]any{}}
	require.NoError(t, yaml.Unmarshal([]byte(codeBlock(t, specPage, "kind: LocustTest")), &generated.Object))
	generated.SetNamespace("default")
	generated.SetName("")
	generated.SetGenerateName(strings.Repeat("a", 50) + "-")
	assert.NoError(t, checkSchema(t, generated.Object))
	require.NoError(t, admin.Create(t.Context(), generated))
	assert.Len(t, generated.GetName(), 56)
}
