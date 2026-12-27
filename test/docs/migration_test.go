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
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	locustv1 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v1"
)

// Without the webhook, a test that is stored as v1 loses its spec. The commands in
// docs/migration.md must prevent that.
func TestMigration_WebhookTurnedOff(t *testing.T) {
	crd := &unstructured.Unstructured{}
	crd.SetAPIVersion("apiextensions.k8s.io/v1")
	crd.SetKind("CustomResourceDefinition")
	require.NoError(t, admin.Get(t.Context(), client.ObjectKey{Name: "locusttests.locust.io"}, crd))
	on, _, err := unstructured.NestedMap(crd.Object, "spec", "conversion")
	require.NoError(t, err)
	off := map[string]any{"strategy": "None"}

	probe := &locustv1.LocustTest{
		ObjectMeta: metav1.ObjectMeta{Name: "probe", Namespace: "default"},
		Spec: locustv1.LocustTestSpec{
			Image: "locust", MasterCommandSeed: "m", WorkerCommandSeed: "w", WorkerReplicas: 3,
		},
	}
	old := probe.DeepCopy()
	old.Name, old.Namespace, old.Spec.ConfigMap = "old", "kube-public", "scripts"
	require.NoError(t, admin.Create(t.Context(), probe))

	// change sets the version in which tests are stored, and turns the webhook on or
	// off. The API server needs a moment. It has noticed when the probe has a command
	// in v1, or none without the webhook.
	change := func(storage string, conversion map[string]any) {
		t.Helper()
		require.NoError(t, admin.Get(t.Context(), client.ObjectKeyFromObject(crd), crd))
		spec := crd.Object["spec"].(map[string]any)
		spec["conversion"] = conversion
		for _, item := range spec["versions"].([]any) {
			version := item.(map[string]any)
			version["storage"] = version["name"] == storage
		}
		require.NoError(t, admin.Update(t.Context(), crd))
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			seen := &locustv1.LocustTest{}
			require.NoError(c, admin.Get(t.Context(), client.ObjectKeyFromObject(probe), seen))
			assert.Equal(c, conversion["strategy"] == "Webhook", seen.Spec.MasterCommandSeed != "")
		}, 20*time.Second, 50*time.Millisecond)
	}
	// What the page says is lost: commands, workers and ConfigMap
	fields := func() string {
		output, err := shell(t, cluster.KubeConfig, "kubectl get locusttests.v2.locust.io old -n kube-public -o "+
			"jsonpath='{.spec.master.command} {.spec.worker.command} {.spec.worker.replicas} {.spec.testFiles.configMapRef}'")
		require.NoError(t, err)
		return strings.TrimSpace(output)
	}

	// A test from the time when v1 was the only version
	change("v1", off)
	change("v1", on)
	require.NoError(t, admin.Create(t.Context(), old))
	change("v2", off)
	require.Empty(t, fields(), "The test must be stored as v1")
	change("v2", on)
	require.Equal(t, "m w 3 scripts", fields())

	_, err = shell(t, cluster.KubeConfig, "set -e\n"+codeBlock(t, "docs/migration.md", "kubectl replace -f -"))
	require.NoError(t, err, "The commands in docs/migration.md failed, their output is above")
	require.NoError(t, admin.Get(t.Context(), client.ObjectKeyFromObject(crd), crd))
	stored, _, err := unstructured.NestedStringSlice(crd.Object, "status", "storedVersions")
	require.NoError(t, err)
	assert.Equal(t, []string{"v2"}, stored)

	change("v2", off)
	assert.Equal(t, "m w 3 scripts", fields(), "The commands in docs/migration.md did not store the test as v2")
	change("v2", on)
}
