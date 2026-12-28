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

package resources

import (
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func TestNodeName(t *testing.T) {
	assert.Equal(t, "my-test-master", NodeName("my-test", Master))
	assert.Equal(t, "my-test-worker", NodeName("my-test", Worker))
	assert.Equal(t, "team-a-load-test-master", NodeName("team-a.load.test", Master))
	assert.Equal(t, "a-b-c-test-worker", NodeName("a.b.c.test", Worker))
}

// The master Service selects its pod by two of these labels, and the pod health check
// its pods by another.
func TestBuildLabels_ProtectsOperatorLabels(t *testing.T) {
	userLabels := map[string]string{
		LabelTestName:  "mine",
		LabelPodName:   "mine",
		LabelTestUID:   "mine",
		labelManagedBy: "mine",
	}
	lt := &locustv2.LocustTest{
		ObjectMeta: metav1.ObjectMeta{Name: "my-test", UID: "uid-1"},
		Spec: locustv2.LocustTestSpec{
			Master: locustv2.MasterSpec{Labels: userLabels},
			Worker: locustv2.WorkerSpec{Labels: userLabels},
		},
	}

	for _, mode := range []OperationalMode{Master, Worker} {
		want := map[string]string{
			labelApp:       "my-test",
			LabelTestName:  "my-test",
			LabelPodName:   NodeName("my-test", mode),
			labelManagedBy: managedByValue,
		}
		if mode == Master {
			want[LabelTestUID] = "uid-1"
		}
		assert.Equal(t, want, buildLabels(lt, mode))
	}
}
