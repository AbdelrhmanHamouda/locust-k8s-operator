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
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func buildWith(t *testing.T, startup *locustv2.WorkerStartupConfig) (master, worker *batchv1.Job) {
	t.Helper()
	lt, cfg := newTestLocustTest(), newTestConfig()
	lt.Spec.Worker.Startup = startup
	return buildMaster(t, lt, cfg), BuildWorkerJob(lt, cfg, logr.Discard())
}

func TestWorkerStartup_MasterReady(t *testing.T) {
	master, worker := buildWith(t, &locustv2.WorkerStartupConfig{
		Policy: locustv2.StartupPolicyMasterReady, Timeout: &metav1.Duration{Duration: 90 * time.Second}})

	require.True(t, hasMasterProbe(master))
	probe := master.Spec.Template.Spec.Containers[0].ReadinessProbe
	assert.Equal(t, &corev1.TCPSocketAction{Port: intstr.FromInt32(5557)}, probe.TCPSocket)
	assert.True(t, WorkersHeldBack(worker))
	assert.False(t, WorkersHeldBack(master))
	assert.Equal(t, 90*time.Second, WorkerStartupTimeout(worker))

	// Nothing else is different, and the other policy changes nothing
	master.Spec.Template.Spec.Containers[0].ReadinessProbe = nil
	worker.Spec.Suspend, worker.Annotations = nil, nil
	for _, startup := range []*locustv2.WorkerStartupConfig{nil, {}, {Policy: locustv2.StartupPolicyParallel}} {
		plainMaster, plainWorker := buildWith(t, startup)
		assert.Equal(t, master, plainMaster)
		assert.Equal(t, worker, plainWorker)
		assert.False(t, hasMasterProbe(plainMaster))

		// Something else can add a sidecar with a probe of its own
		containers := &plainMaster.Spec.Template.Spec.Containers
		*containers = append(*containers, corev1.Container{Name: "proxy", ReadinessProbe: probe})
		assert.False(t, hasMasterProbe(plainMaster))
	}
}

func TestStartWorkers(t *testing.T) {
	for _, timedOut := range []bool{false, true} {
		_, worker := buildWith(t, &locustv2.WorkerStartupConfig{Policy: locustv2.StartupPolicyMasterReady})
		assert.Equal(t, 5*time.Minute, WorkerStartupTimeout(worker))
		StartWorkers(worker, timedOut)
		assert.Equal(t, ptr.To(false), worker.Spec.Suspend)
		assert.False(t, WorkersHeldBack(worker))
		assert.Equal(t, timedOut, WorkerStartupTimedOut(worker))
		assert.Equal(t, map[bool]string{false: "MasterReady", true: "Timeout"}[timedOut], worker.Annotations["locust.io/workers-started"])

		// Suspended by somebody else after the start
		worker.Spec.Suspend = ptr.To(true)
		assert.False(t, WorkersHeldBack(worker))
	}
}
