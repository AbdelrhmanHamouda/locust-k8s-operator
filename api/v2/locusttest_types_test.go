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

package v2

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnabledOTel(t *testing.T) {
	otel := &OpenTelemetryConfig{Endpoint: "otel-collector:4317", Protocol: "grpc"}
	lt := &LocustTest{Spec: LocustTestSpec{Observability: &ObservabilityConfig{OpenTelemetry: otel}}}
	assert.Nil(t, lt.EnabledOTel(), "not enabled")

	otel.Enabled = true
	assert.Same(t, otel, lt.EnabledOTel())
}

func TestParsePercentage(t *testing.T) {
	for text, want := range map[string]float64{
		"0%": 0, "1%": 0.01, "0.3%": 0.003, "0.0001%": 0.000001, "99.9999%": 0.999999, "100%": 1, "100.0%": 1,
	} {
		ratio, err := ParsePercentage(text)
		require.NoError(t, err, text)
		assert.Equal(t, want, ratio, text)
	}
	// The limit has to be the same number as the division in Locust
	ratio, err := ParsePercentage("0.3%")
	require.NoError(t, err)
	failures, requests := 3.0, 1000.0
	assert.Equal(t, failures/requests, ratio)

	for _, text := range []string{"", "%", "1", "0.01", "-1%", "100.1%", "NaN%", "Inf%", "1e1%", "1%%", " 1%"} {
		_, err := ParsePercentage(text)
		assert.Error(t, err, text)
	}
}
