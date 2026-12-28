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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// The roles for users must be sufficient for what the docs tell those users to do.
func TestUserRoles(t *testing.T) {
	for _, manifest := range []string{
		"{apiVersion: v1, kind: Namespace, metadata: {name: performance-testing}}\n",
		codeBlock(t, "docs/security.md", "name: locusttest-creator\n"),
		codeBlock(t, "docs/security.md", "name: locusttest-viewer\n"),
	} {
		_, err := shell(t, cluster.KubeConfig, "kubectl apply -f - <<EOF\n"+manifest+"EOF")
		require.NoError(t, err)
	}
	_, err := shell(t, cluster.KubeConfig,
		"kubectl create rolebinding viewer -n performance-testing --role=locusttest-viewer --user=viewer")
	require.NoError(t, err)

	as := func(user, commands string) {
		t.Helper()
		login, err := cluster.AddUser(envtest.User{Name: user}, nil)
		require.NoError(t, err)
		kubeconfig, err := login.KubeConfig()
		require.NoError(t, err)
		output, err := shell(t, kubeconfig,
			"set -e; exec 2>&1; kubectl config set-context --current --namespace=performance-testing\n"+commands)
		require.NoError(t, err, "The role of %s in docs/security.md is not sufficient:\n%s", user, output)
	}
	as("jane.doe", `
for script in first changed; do
  kubectl create configmap demo-test --from-literal=demo_test.py=$script --dry-run=client -o yaml | kubectl apply -f -
done
kubectl apply -f - <<EOF
`+codeBlock(t, "docs/locust-on-kubernetes.md", "kind: LocustTest")+`EOF
# Lists and watches the test, as with a condition
kubectl wait locusttest/demo --for=jsonpath='{.metadata.name}'=demo --timeout=10s
kubectl describe locusttest demo
kubectl get pods,jobs,services,events
kubectl auth can-i get pods --subresource=log
kubectl auth can-i create pods --subresource=portforward
kubectl auth can-i create pods --subresource=exec`)
	as("system:serviceaccount:performance-testing:load-test-ci", "kubectl get locusttests")
	as("viewer", `
kubectl describe locusttest demo
kubectl get pods,jobs,events
kubectl auth can-i get pods --subresource=log`)
	as("jane.doe", "kubectl delete locusttest demo --timeout=10s")

	const page = "docs/how-to-guides/security/configure-pod-security.md"
	// The error is ignored, because kubectl fails when the answer is "no"
	output, _ := shell(t, cluster.KubeConfig, codeBlock(t, page, "auth can-i create locusttests"))
	assert.Equal(t, "yes\nno\n", output, "The commands in %s must confirm the role", page)
}
