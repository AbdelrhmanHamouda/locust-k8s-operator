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
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The chart's monitors find the tests by these labels and port names. Neither
// side fails on its own when they no longer match: Prometheus just has no targets.
func TestChartMonitorsMatchConstants(t *testing.T) {
	template, err := os.ReadFile("../../charts/locust-k8s-operator/templates/locust-tests-monitor.yaml")
	require.NoError(t, err)

	lines := map[string]int{}
	for line := range strings.Lines(string(template)) {
		lines[strings.TrimSpace(line)]++
	}
	// The number is how many of the two monitors use the line
	for line, count := range map[string]int{
		LabelAppManagedBy + ": " + ManagedByValue: 1,
		LabelManagedBy + ": " + ManagedByValue:    1,
		LabelRole + ": " + Master.String():        1,
		"jobLabel: " + LabelAppManagedBy:          1,
		"jobLabel: " + LabelManagedBy:             1,
		"- " + LabelTestName:                      2,
		"- port: " + MetricsPortName:              1,
		"- port: " + MetricsContainerPortName:     1,
		"path: " + MetricsEndpointPath:            2,
	} {
		assert.Equal(t, count, lines[line], line)
	}
}
