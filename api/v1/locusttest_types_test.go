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

package v1

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// v1 is the deprecated spoke version, but the API server still serves and
// decodes it, so its JSON tags are a frozen wire contract: renaming one
// silently drops the field off existing CRs on the way into the conversion
// webhook. The minimal spec shows that unset optional fields are omitted.
func TestLocustTestSpec_WireFormat(t *testing.T) {
	minimal := LocustTestSpec{
		MasterCommandSeed: "--host https://example.com",
		WorkerCommandSeed: "--processes 2",
		WorkerReplicas:    3,
		Image:             "locustio/locust:latest",
	}
	full := minimal
	full.ImagePullPolicy = "IfNotPresent"
	full.ImagePullSecrets = []string{"my-registry-secret"}
	full.ConfigMap = "locust-test-config"
	full.LibConfigMap = "locust-lib-config"
	full.Labels = &PodLabels{
		Master: map[string]string{"label": "of-master"},
		Worker: map[string]string{"label": "of-worker"},
	}
	full.Annotations = &PodAnnotations{
		Master: map[string]string{"annotation": "of-master"},
		Worker: map[string]string{"annotation": "of-worker"},
	}
	full.Affinity = &LocustTestAffinity{NodeAffinity: &LocustTestNodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: map[string]string{"node-type": "compute"},
	}}
	full.Tolerations = []LocustTestToleration{
		{Key: "dedicated", Operator: "Equal", Value: "locust", Effect: "NoSchedule"},
		{Key: "spot", Operator: "Exists", Effect: "NoExecute"},
	}

	for _, tt := range []struct {
		name string
		spec LocustTestSpec
		want string
	}{
		{"minimal", minimal, `{
			"masterCommandSeed": "--host https://example.com",
			"workerCommandSeed": "--processes 2",
			"workerReplicas": 3,
			"image": "locustio/locust:latest"
		}`},
		{"full", full, `{
			"masterCommandSeed": "--host https://example.com",
			"workerCommandSeed": "--processes 2",
			"workerReplicas": 3,
			"image": "locustio/locust:latest",
			"imagePullPolicy": "IfNotPresent",
			"imagePullSecrets": ["my-registry-secret"],
			"configMap": "locust-test-config",
			"libConfigMap": "locust-lib-config",
			"labels": {"master": {"label": "of-master"}, "worker": {"label": "of-worker"}},
			"annotations": {"master": {"annotation": "of-master"}, "worker": {"annotation": "of-worker"}},
			"affinity": {"nodeAffinity": {"requiredDuringSchedulingIgnoredDuringExecution": {"node-type": "compute"}}},
			"tolerations": [
				{"key": "dedicated", "operator": "Equal", "value": "locust", "effect": "NoSchedule"},
				{"key": "spot", "operator": "Exists", "effect": "NoExecute"}
			]
		}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.spec)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(data))
		})
	}
}
