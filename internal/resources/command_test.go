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
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

// Locust exits with an error if it gets --autoquit without --autostart. A test that
// starts by itself never ends without --autoquit.
func TestBuildMasterCommand_AutostartAndAutoquit(t *testing.T) {
	off := ptr.To(false)
	quitAfter120 := &locustv2.AutoquitConfig{Enabled: true, Timeout: 120}

	for _, tt := range []struct {
		name string
		spec locustv2.MasterSpec
		want string
	}{
		{"defaults", locustv2.MasterSpec{},
			"--master --master-port=5557 --expect-workers=3 --autostart --autoquit 60 --enable-rebalancing --only-summary"},
		{"quit at once", locustv2.MasterSpec{Autoquit: &locustv2.AutoquitConfig{Enabled: true, Timeout: 0}},
			"--master --master-port=5557 --expect-workers=3 --autostart --autoquit 0 --enable-rebalancing --only-summary"},
		{"no autoquit", locustv2.MasterSpec{Autoquit: &locustv2.AutoquitConfig{Enabled: false}},
			"--master --master-port=5557 --expect-workers=3 --autostart --enable-rebalancing --only-summary"},
		{"no autostart", locustv2.MasterSpec{Autostart: off},
			"--master --master-port=5557 --expect-workers=3 --enable-rebalancing --only-summary"},
		{"no autostart, but autoquit", locustv2.MasterSpec{Autostart: off, Autoquit: quitAfter120},
			"--master --master-port=5557 --expect-workers=3 --enable-rebalancing --only-summary"},
		{"--autostart in the command", locustv2.MasterSpec{Autostart: off, Autoquit: quitAfter120, Command: "--autostart"},
			"--autostart --master --master-port=5557 --expect-workers=3 --autoquit 120 --enable-rebalancing --only-summary"},
		{"--autostart in extraArgs", locustv2.MasterSpec{Autostart: off, Autoquit: quitAfter120, ExtraArgs: []string{"--autostart"}},
			"--master --master-port=5557 --expect-workers=3 --autoquit 120 --enable-rebalancing --only-summary --autostart"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := buildMasterCommand(&tt.spec, 3, false, logr.Discard())
			assert.Equal(t, tt.want, strings.Join(got, " "))
		})
	}
}

func TestDetectFlagConflicts(t *testing.T) {
	for _, flag := range []string{
		"--master", "--worker", "--master-port", "--master-host", "--expect-workers",
		"--autostart", "--autoquit", "--otel", "--enable-rebalancing", "--only-summary",
	} {
		assert.Equal(t, []string{flag, flag + "=1"}, detectFlagConflicts([]string{flag, "--csv=results", flag + "=1"}))
	}

	// The documentation tells users to set this flag, whose name starts like one that
	// the operator manages.
	assert.Empty(t, detectFlagConflicts([]string{"--expect-workers-max-wait=300", "--expect-workers-max-wait", "300"}))
}

func TestBuildCommands_LogOverriddenFlags(t *testing.T) {
	var lines []string
	logger := funcr.New(func(_, line string) { lines = append(lines, line) }, funcr.Options{})

	buildMasterCommand(&locustv2.MasterSpec{ExtraArgs: []string{"--csv=results"}}, 3, false, logger)
	assert.Empty(t, lines)

	buildMasterCommand(&locustv2.MasterSpec{ExtraArgs: []string{"--master-port=9999"}}, 3, false, logger)
	buildWorkerCommand("", "my-test-master", false, []string{"--worker"}, logger)
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], `"User-provided extraArgs override operator-managed flags" "conflicts"=["--master-port=9999"]`)
	assert.Contains(t, lines[1], `"User-provided extraArgs override operator-managed flags" "mode"="worker" "conflicts"=["--worker"]`)
}
