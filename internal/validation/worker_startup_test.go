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

package validation

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func TestValidateWorkerStartup(t *testing.T) {
	timeout := func(d time.Duration) *metav1.Duration { return &metav1.Duration{Duration: d} }
	tests := []struct {
		name    string
		startup *locustv2.WorkerStartupConfig
		waits   bool
		want    string // part of the error, "" if valid
	}{
		{name: "not set"},
		{name: "empty", startup: &locustv2.WorkerStartupConfig{}},
		{name: "only a timeout", startup: &locustv2.WorkerStartupConfig{Timeout: timeout(time.Minute)},
			want: "worker.startup.timeout needs worker.startup.policy MasterReady"},
		{name: "master ready with a timeout", waits: true,
			startup: &locustv2.WorkerStartupConfig{Policy: locustv2.StartupPolicyMasterReady, Timeout: timeout(time.Minute)}},
		{name: "unknown policy", startup: &locustv2.WorkerStartupConfig{Policy: "Later"},
			want: `worker.startup.policy must be Parallel or MasterReady, not "Later"`},
		{name: "zero", waits: true, startup: &locustv2.WorkerStartupConfig{Policy: locustv2.StartupPolicyMasterReady, Timeout: timeout(0)},
			want: "worker.startup.timeout must be greater than 0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := &locustv2.LocustTest{ObjectMeta: metav1.ObjectMeta{Name: "test"}, Spec: locustv2.LocustTestSpec{Worker: locustv2.WorkerSpec{Startup: tt.startup}}}
			assert.Equal(t, tt.waits, lt.Spec.Worker.WaitsForMaster())

			webhook := &locustTestCustomValidator{}
			_, createErr := webhook.ValidateCreate(t.Context(), lt)
			_, updateErr := webhook.ValidateUpdate(t.Context(), lt, lt)
			err := ValidateWorkerStartup(lt)
			assert.Equal(t, err, createErr)
			assert.Equal(t, err, updateErr)
			if tt.want == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.want)
			}
		})
	}
}

// The readiness probe only looks at port 5557.
func TestValidateWorkerStartup_MasterBindPort(t *testing.T) {
	const (
		prefix  = "worker.startup.policy MasterReady needs a master that listens on port 5557, but "
		flag    = prefix + "--master-bind-port is 6000: remove it from master.command and master.extraArgs"
		env     = prefix + "LOCUST_MASTER_BIND_PORT is 6000: remove it from env.variables"
		otelEnv = prefix + "LOCUST_MASTER_BIND_PORT is 6000: remove it from observability.openTelemetry.extraEnvVars"
	)
	variable := func(value string) corev1.EnvVar { return corev1.EnvVar{Name: "LOCUST_MASTER_BIND_PORT", Value: value} }
	tests := []struct {
		name      string
		command   string
		extraArgs []string
		variables []corev1.EnvVar
		otel      *locustv2.OpenTelemetryConfig
		want      string
	}{
		{name: "command", command: "--master-bind-port=6000", want: flag},
		{name: "extraArgs", extraArgs: []string{"--master-bind-port=6000"}, want: flag},
		{name: "the last one is right", command: "--master-bind-port=6000", extraArgs: []string{"--master-bind-port=5557"}},
		{name: "variable in an argument", command: "--master-bind-port=$(PORT)"},

		{name: "environment", variables: []corev1.EnvVar{variable("6000")}, want: env},
		{name: "environment, the last one is right", variables: []corev1.EnvVar{variable("6000"), variable("5557")}},
		{name: "the command line wins", command: "--master-bind-port=5557", variables: []corev1.EnvVar{variable("6000")}},

		{name: "OpenTelemetry", want: otelEnv,
			otel: &locustv2.OpenTelemetryConfig{Enabled: true, Endpoint: "x", ExtraEnvVars: map[string]string{"LOCUST_MASTER_BIND_PORT": "6000"}}},
		{name: "OpenTelemetry, variables come later", variables: []corev1.EnvVar{variable("5557")},
			otel: &locustv2.OpenTelemetryConfig{Enabled: true, Endpoint: "x", ExtraEnvVars: map[string]string{"LOCUST_MASTER_BIND_PORT": "6000"}}},
		{name: "OpenTelemetry disabled",
			otel: &locustv2.OpenTelemetryConfig{ExtraEnvVars: map[string]string{"LOCUST_MASTER_BIND_PORT": "6000"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := &locustv2.LocustTest{ObjectMeta: metav1.ObjectMeta{Name: "test"}, Spec: locustv2.LocustTestSpec{
				Master:        locustv2.MasterSpec{Command: tt.command, ExtraArgs: tt.extraArgs},
				Worker:        locustv2.WorkerSpec{Startup: &locustv2.WorkerStartupConfig{Policy: locustv2.StartupPolicyMasterReady}},
				Env:           &locustv2.EnvConfig{Variables: tt.variables},
				Observability: &locustv2.ObservabilityConfig{OpenTelemetry: tt.otel},
			}}
			_, err := (&locustTestCustomValidator{}).ValidateCreate(t.Context(), lt)
			assert.Equal(t, ValidateWorkerStartup(lt), err)
			if tt.want == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tt.want)
			}

			lt.Spec.Worker.Startup.Policy = locustv2.StartupPolicyParallel
			assert.NoError(t, ValidateWorkerStartup(lt), "any port is fine without MasterReady")
		})
	}
}
