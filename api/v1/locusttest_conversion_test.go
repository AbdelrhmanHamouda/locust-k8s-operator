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
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	v2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func TestConversion_AllFields(t *testing.T) {
	old := LocustTestSpec{
		MasterCommandSeed: "-f /src/master.py",
		WorkerCommandSeed: "-f /src/worker.py",
		WorkerReplicas:    10,
		Image:             "locust:v1",
		ImagePullPolicy:   "Always",
		ImagePullSecrets:  []string{"registry", "mirror"},
		ConfigMap:         "tests",
		LibConfigMap:      "lib",
		Labels:            &PodLabels{Master: map[string]string{"l": "master"}, Worker: map[string]string{"l": "worker"}},
		Annotations:       &PodAnnotations{Master: map[string]string{"a": "master"}, Worker: map[string]string{"a": "worker"}},
		Affinity: &LocustTestAffinity{NodeAffinity: &LocustTestNodeAffinity{
			RequiredDuringSchedulingIgnoredDuringExecution: map[string]string{"disk": "ssd"}}},
		Tolerations: []LocustTestToleration{
			{Key: "dedicated", Operator: "Equal", Value: "locust", Effect: "NoSchedule"},
			{Key: "gpu", Operator: "Exists", Effect: "NoExecute"},
		},
	}
	fields := reflect.ValueOf(old)
	for i := range fields.NumField() {
		require.False(t, fields.Field(i).IsZero(), "set %s in this test", fields.Type().Field(i).Name)
	}

	checkConversion(t, old, v2.LocustTestSpec{
		Image:            "locust:v1",
		ImagePullPolicy:  corev1.PullAlways,
		ImagePullSecrets: []corev1.LocalObjectReference{{Name: "registry"}, {Name: "mirror"}},
		Master: v2.MasterSpec{
			Command:     "-f /src/master.py",
			Labels:      map[string]string{"l": "master"},
			Annotations: map[string]string{"a": "master"},
			Autostart:   ptr.To(true),
			Autoquit:    &v2.AutoquitConfig{Enabled: true, Timeout: 60},
		},
		Worker: v2.WorkerSpec{
			Command:     "-f /src/worker.py",
			Replicas:    10,
			Labels:      map[string]string{"l": "worker"},
			Annotations: map[string]string{"a": "worker"},
		},
		TestFiles: &v2.TestFilesConfig{ConfigMapRef: "tests", LibConfigMapRef: "lib"},
		Scheduling: &v2.SchedulingConfig{
			Affinity: nodeAffinity(corev1.NodeSelectorRequirement{Key: "disk", Operator: corev1.NodeSelectorOpIn, Values: []string{"ssd"}}),
			Tolerations: []corev1.Toleration{
				{Key: "dedicated", Operator: corev1.TolerationOpEqual, Value: "locust", Effect: corev1.TaintEffectNoSchedule},
				{Key: "gpu", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoExecute},
			},
		},
	})
}

// A section of v2 is only there if v1 has one of its fields, and the other way round.
func TestConversion_SingleFields(t *testing.T) {
	values := map[string]string{"k": "v"}
	// v1 has no fields for these two, so they get their defaults
	master := v2.MasterSpec{Autostart: ptr.To(true), Autoquit: &v2.AutoquitConfig{Enabled: true, Timeout: 60}}
	withLabels, withAnnotations := master, master
	withLabels.Labels, withAnnotations.Annotations = values, values

	for _, tt := range []struct {
		name string
		old  LocustTestSpec
		hub  v2.LocustTestSpec
	}{
		{"none", LocustTestSpec{}, v2.LocustTestSpec{Master: master}},
		{"labels of the master", LocustTestSpec{Labels: &PodLabels{Master: values}}, v2.LocustTestSpec{Master: withLabels}},
		{"labels of the workers", LocustTestSpec{Labels: &PodLabels{Worker: values}},
			v2.LocustTestSpec{Master: master, Worker: v2.WorkerSpec{Labels: values}}},
		{"annotations of the master", LocustTestSpec{Annotations: &PodAnnotations{Master: values}}, v2.LocustTestSpec{Master: withAnnotations}},
		{"annotations of the workers", LocustTestSpec{Annotations: &PodAnnotations{Worker: values}},
			v2.LocustTestSpec{Master: master, Worker: v2.WorkerSpec{Annotations: values}}},
		{"test files", LocustTestSpec{ConfigMap: "tests"},
			v2.LocustTestSpec{Master: master, TestFiles: &v2.TestFilesConfig{ConfigMapRef: "tests"}}},
		{"library", LocustTestSpec{LibConfigMap: "lib"},
			v2.LocustTestSpec{Master: master, TestFiles: &v2.TestFilesConfig{LibConfigMapRef: "lib"}}},
		{"affinity",
			LocustTestSpec{Affinity: &LocustTestAffinity{NodeAffinity: &LocustTestNodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: values}}},
			v2.LocustTestSpec{Master: master, Scheduling: &v2.SchedulingConfig{
				Affinity: nodeAffinity(corev1.NodeSelectorRequirement{Key: "k", Operator: corev1.NodeSelectorOpIn, Values: []string{"v"}})}}},
		{"toleration", LocustTestSpec{Tolerations: []LocustTestToleration{{Key: "k", Operator: "Exists"}}},
			v2.LocustTestSpec{Master: master, Scheduling: &v2.SchedulingConfig{
				Tolerations: []corev1.Toleration{{Key: "k", Operator: corev1.TolerationOpExists}}}}},
	} {
		t.Run(tt.name, func(t *testing.T) { checkConversion(t, tt.old, tt.hub) })
	}
}

// checkConversion converts the v1 spec to v2 and the v2 spec to v1, and expects the
// other one each time.
func checkConversion(t *testing.T, oldSpec LocustTestSpec, hubSpec v2.LocustTestSpec) {
	t.Helper()
	meta := metav1.ObjectMeta{Name: "shop", Namespace: "load"}
	old := &LocustTest{ObjectMeta: meta, Spec: oldSpec}
	hub := &v2.LocustTest{ObjectMeta: meta, Spec: hubSpec}

	gotHub := &v2.LocustTest{}
	require.NoError(t, old.ConvertTo(gotHub))
	assert.Equal(t, hub, gotHub, "v1 to v2")

	gotOld := &LocustTest{}
	require.NoError(t, gotOld.ConvertFrom(hub))
	assert.Equal(t, old, gotOld, "v2 to v1")
}

func nodeAffinity(expressions ...corev1.NodeSelectorRequirement) *corev1.Affinity {
	return &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
			NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: expressions}},
		},
	}}
}

// Fields that are set, but empty, are left out.
func TestConversion_EmptyFields(t *testing.T) {
	assert.Nil(t, convertAffinityToV2(&LocustTestAffinity{}))
	assert.Nil(t, convertAffinityToV2(&LocustTestAffinity{NodeAffinity: &LocustTestNodeAffinity{}}))
	assert.Nil(t, convertTolerationsToV2([]LocustTestToleration{}))
	assert.Nil(t, convertTolerationsToV1([]corev1.Toleration{}))
	assert.Nil(t, convertImagePullSecretsToV2([]string{}))
	assert.Nil(t, convertImagePullSecretsToV1([]corev1.LocalObjectReference{}))
}

// A write through v1 converts the stored v2 object to v1 and back. Whatever does
// not survive that is erased.
func TestRoundTrip_Status(t *testing.T) {
	now := metav1.Now()
	status := v2.LocustTestStatus{
		Phase:              v2.PhaseSucceeded,
		ObservedGeneration: 2,
		ExpectedWorkers:    3,
		ConnectedWorkers:   1,
		StartTime:          &now,
		CompletionTime:     &now,
		Conditions: []metav1.Condition{{
			Type: v2.ConditionTypeReady, Status: metav1.ConditionTrue, ObservedGeneration: 2,
			LastTransitionTime: now, Reason: v2.ReasonResourcesCreated, Message: "All resources created",
		}},
		Results: &v2.TestResults{Requests: 10, Failures: 1, FailureRatio: "10%", RequestsPerSecond: "1.5"},
	}
	fields := reflect.ValueOf(status)
	for i := range fields.NumField() {
		require.False(t, fields.Field(i).IsZero(), "set %s in this test", fields.Type().Field(i).Name)
	}

	stored := &v2.LocustTest{Status: *status.DeepCopy()}
	v1 := &LocustTest{}
	require.NoError(t, v1.ConvertFrom(stored))
	assert.Equal(t, status, v1.Status)
	result := &v2.LocustTest{}
	require.NoError(t, v1.ConvertTo(result))
	assert.Equal(t, status, result.Status)

	// The versions must not share memory
	stored.Status.Conditions[0].Reason = "Changed"
	assert.Equal(t, status, v1.Status)
	v1.Status.Conditions[0].Reason = "Changed"
	assert.Equal(t, status, result.Status)
}

// v1 can only express node affinity as a flat key→value map, so
// convertAffinityToV1 keeps just the first value of each `In` expression and
// drops everything else. Downconversion must degrade to nil rather than emit a
// half-populated affinity that reads as an accurate constraint — the v2 rule
// stays authoritative, and nil is the only honest v1 rendering of a rule v1
// cannot represent.
func TestConvertAffinityToV1_DropsUnrepresentableRules(t *testing.T) {
	t.Run("nil NodeAffinity", func(t *testing.T) {
		assert.Nil(t, convertAffinityToV1(&corev1.Affinity{}))
	})

	t.Run("nil required scheduling term", func(t *testing.T) {
		assert.Nil(t, convertAffinityToV1(&corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{}}))
	})

	t.Run("no node selector terms", func(t *testing.T) {
		src := &corev1.Affinity{
			NodeAffinity: &corev1.NodeAffinity{
				RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{},
			},
		}
		assert.Nil(t, convertAffinityToV1(src))
	})

	t.Run("only non-In operators yields nil, not an empty affinity", func(t *testing.T) {
		src := nodeAffinity(
			corev1.NodeSelectorRequirement{
				Key:      "node-type",
				Operator: corev1.NodeSelectorOpNotIn,
				Values:   []string{"spot"},
			},
			corev1.NodeSelectorRequirement{
				Key:      "gpu",
				Operator: corev1.NodeSelectorOpExists,
			},
		)
		assert.Nil(t, convertAffinityToV1(src),
			"NotIn/Exists have no v1 representation; emitting an empty map would invert the constraint")
	})

	t.Run("In operator with no values yields nil", func(t *testing.T) {
		src := nodeAffinity(corev1.NodeSelectorRequirement{
			Key:      "node-type",
			Operator: corev1.NodeSelectorOpIn,
		})
		assert.Nil(t, convertAffinityToV1(src))
	})

	t.Run("mixed operators keep only the In expressions", func(t *testing.T) {
		src := nodeAffinity(
			corev1.NodeSelectorRequirement{
				Key:      "node-type",
				Operator: corev1.NodeSelectorOpIn,
				Values:   []string{"performance", "high-cpu"},
			},
			corev1.NodeSelectorRequirement{
				Key:      "lifecycle",
				Operator: corev1.NodeSelectorOpNotIn,
				Values:   []string{"spot"},
			},
		)

		result := convertAffinityToV1(src)

		require.NotNil(t, result)
		require.NotNil(t, result.NodeAffinity)
		reqs := result.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution
		assert.Equal(t, map[string]string{"node-type": "performance"}, reqs,
			"only the first value of each In expression survives; NotIn is dropped entirely")
	})
}

// A converted object with another order of keys would count as an edit of the spec.
func TestConvertAffinityToV2_StableOrder(t *testing.T) {
	src := &LocustTestAffinity{NodeAffinity: &LocustTestNodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: map[string]string{"d": "4", "b": "2", "a": "1", "e": "5", "c": "3"},
	}}

	for range 20 {
		var keys []string
		for _, term := range convertAffinityToV2(src).NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms {
			for _, expr := range term.MatchExpressions {
				keys = append(keys, expr.Key)
			}
		}
		assert.Equal(t, []string{"a", "b", "c", "d", "e"}, keys)
	}
}

// v1 has no field for these, so they are lost like the other v2-only fields.
func TestConvertFrom_DropsThresholdsAndWorkerStartup(t *testing.T) {
	src := &v2.LocustTest{Spec: v2.LocustTestSpec{
		Image:  "locustio/locust:2.43.3",
		Master: v2.MasterSpec{Command: "-f /lotest/src/test.py"},
		Worker: v2.WorkerSpec{Command: "-f /lotest/src/test.py", Replicas: 1,
			Startup: &v2.WorkerStartupConfig{Policy: v2.StartupPolicyMasterReady}},
		Thresholds: &v2.ThresholdsConfig{FailureRatio: "1%"},
	}}

	old := &LocustTest{}
	require.NoError(t, old.ConvertFrom(src))
	assert.Equal(t, src.Spec.Master.Command, old.Spec.MasterCommandSeed)

	again := &v2.LocustTest{}
	require.NoError(t, old.ConvertTo(again))
	assert.Nil(t, again.Spec.Thresholds)
	assert.Nil(t, again.Spec.Worker.Startup)
}

// A test whose spec cannot be decoded must not become a v1 test with an empty one.
func TestConvertFrom_CannotBeDecoded(t *testing.T) {
	src := &v2.LocustTest{DecodeError: "no spec"}
	assert.EqualError(t, (&LocustTest{}).ConvertFrom(src), "no spec")
}
