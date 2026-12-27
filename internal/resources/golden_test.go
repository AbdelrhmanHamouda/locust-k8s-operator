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
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
)

var update = flag.Bool("update", false, "write the expected objects of TestBuild_Golden")

// All values are different, so that a value in the wrong field is seen.
var goldenConfig = config.OperatorConfig{
	TTLSecondsAfterFinished: ptr.To[int32](600),

	MasterResources: testResources("101m", "101Mi", "101M", "201m", "201Mi", "201M"),
	WorkerResources: testResources("102m", "102Mi", "102M", "202m", "202Mi", "202M"),

	MetricsExporterImage:      "exporter:v1",
	MetricsExporterPort:       9999,
	MetricsExporterPullPolicy: "Never",
	MetricsExporterResources:  testResources("103m", "103Mi", "103M", "203m", "203Mi", "203M"),

	KafkaBootstrapServers: "kafka:9092",
	KafkaSecurityEnabled:  true,
	KafkaSecurityProtocol: "SASL_SSL",
	KafkaUsername:         "kafka-user",
	KafkaPassword:         "kafka-password",
	KafkaSaslMechanism:    "PLAIN",
	KafkaSaslJaasConfig:   "kafka-jaas",

	EnableAffinityCRInjection:    true,
	EnableTolerationsCRInjection: true,
	DefaultRuntimeClassName:      "default-runtime",
}

// Each directory in testdata has a LocustTest, test.yaml, and the objects that are
// built for it. After a change that is meant to alter them, write them again and
// read the difference:
//
//	go test ./internal/resources -run TestBuild_Golden -update
func TestBuild_Golden(t *testing.T) {
	inputs, err := filepath.Glob("testdata/*/test.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, inputs)

	for _, input := range inputs {
		dir := filepath.Dir(input)
		text, err := os.ReadFile(input) //nolint:gosec // G304: a file of this package
		require.NoError(t, err)
		lt := &locustv2.LocustTest{}
		// Without UnmarshalJSON, which ignores unknown fields
		type plain locustv2.LocustTest
		require.NoError(t, yaml.UnmarshalStrict(text, (*plain)(lt)), input)

		master := buildMaster(t, lt, &goldenConfig)
		if lt.Spec.Thresholds != nil {
			annotations := master.Spec.Template.Annotations
			require.NotEmpty(t, annotations[thresholds.AnnotationScript])
			annotations[thresholds.AnnotationScript] = "(the script)"
		}

		for name, object := range map[string]any{
			"service.yaml": BuildMasterService(lt, &goldenConfig),
			"master.yaml":  master,
			"worker.yaml":  BuildWorkerJob(lt, &goldenConfig, "10.96.0.7", logr.Discard()),
		} {
			file := filepath.Join(dir, name)
			t.Run(file, func(t *testing.T) {
				got, err := yaml.Marshal(object)
				require.NoError(t, err)
				if *update {
					require.NoError(t, os.WriteFile(file, got, 0o600))
				}
				want, err := os.ReadFile(file) //nolint:gosec // G304: a file of this package
				require.NoError(t, err)
				assert.Equal(t, string(want), string(got))
			})
		}
	}
}
