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

package thresholds

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

func newMaster() *batchv1.Job {
	mounts := []corev1.VolumeMount{{Name: "tests", MountPath: "/lotest/src"}}
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "shop-master", Annotations: map[string]string{"locust.io/generation": "1"}},
		Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"team": "shop"}},
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{
					{Name: "shop-master", Args: []string{"-f", "/lotest/src/shop.py", "--master"}, VolumeMounts: mounts},
					{Name: "other", Args: []string{"-f", "/other"}},
				},
				Volumes: []corev1.Volume{{Name: "tests"}},
			},
		}},
	}
}

func TestAddTo(t *testing.T) {
	job, plain := newMaster(), newMaster()
	require.NoError(t, AddTo(job, &locustv2.ThresholdsConfig{
		P95:          &metav1.Duration{Duration: 500 * time.Millisecond},
		P99:          &metav1.Duration{Duration: 1500 * time.Microsecond},
		FailureRatio: "0.3%",
	}))

	const limits = `{"version":1,"limits":{"failureRatio":0.003,"p95":500,"p99":1.5}}`
	pod := job.Spec.Template
	assert.JSONEq(t, limits, job.Annotations["locust.io/thresholds"])
	assert.JSONEq(t, limits, pod.Annotations["locust.io/thresholds"])
	assert.Equal(t, script, pod.Annotations["locust.io/thresholds-script"])
	assert.Equal(t, "shop", pod.Annotations["team"])
	assert.Equal(t, Limits{"p95": 500, "p99": 1.5, "failureRatio": 0.003}, LimitsOf(job))
	assert.True(t, HasScript(&corev1.Pod{Spec: pod.Spec}))
	assert.False(t, HasScript(&corev1.Pod{Spec: plain.Spec.Template.Spec}))
	// Without thresholds, users may have a volume with this name
	assert.False(t, HasScript(&corev1.Pod{Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "locust-operator"}}}}))

	container := pod.Spec.Containers[0]
	assert.Equal(t, []string{"-f", "/locust-operator/locust_operator_thresholds.py,/lotest/src/shop.py"}, container.Args[:2])
	assert.Equal(t, corev1.VolumeMount{Name: "locust-operator", MountPath: "/locust-operator", ReadOnly: true},
		container.VolumeMounts[len(container.VolumeMounts)-1])
	volume := pod.Spec.Volumes[len(pod.Spec.Volumes)-1]
	assert.Equal(t, "locust-operator", volume.Name)
	require.NotNil(t, volume.DownwardAPI)
	files := map[string]string{}
	for _, item := range volume.DownwardAPI.Items {
		files[item.Path] = item.FieldRef.FieldPath
	}
	assert.Equal(t, map[string]string{
		"locust_operator_thresholds.py": "metadata.annotations['locust.io/thresholds-script']",
		"thresholds.json":               "metadata.annotations['locust.io/thresholds']",
	}, files)

	// Nothing else is different
	delete(job.Annotations, "locust.io/thresholds")
	delete(job.Spec.Template.Annotations, "locust.io/thresholds")
	delete(job.Spec.Template.Annotations, "locust.io/thresholds-script")
	job.Spec.Template.Spec.Volumes = pod.Spec.Volumes[:len(pod.Spec.Volumes)-1]
	changed := &job.Spec.Template.Spec.Containers[0]
	changed.VolumeMounts = changed.VolumeMounts[:len(changed.VolumeMounts)-1]
	changed.Args[1] = "/lotest/src/shop.py"
	assert.Equal(t, plain, job)
}

func TestAddTo_Invalid(t *testing.T) {
	assert.Error(t, AddTo(newMaster(), &locustv2.ThresholdsConfig{FailureRatio: "1"}))

	job := newMaster()
	job.Spec.Template.Spec.Containers[0].Args = []string{"--headless"}
	assert.Error(t, AddTo(job, &locustv2.ThresholdsConfig{FailureRatio: "1%"}))
}

func TestLimitsOf(t *testing.T) {
	with := func(value string) *batchv1.Job {
		return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"locust.io/thresholds": value}}}
	}
	assert.Nil(t, LimitsOf(&batchv1.Job{}))
	assert.Equal(t, Limits{"p50": 1}, LimitsOf(with(`{"version":1,"limits":{"p50":1}}`)))
	// Somebody edited the annotation. The test still has thresholds.
	assert.Equal(t, Limits{}, LimitsOf(with(`{`)))
	assert.Equal(t, Limits{}, LimitsOf(with(`{}`)))
	assert.Equal(t, Limits{}, LimitsOf(with(`{"version":2,"limits":{"p50":1}}`)))
}

// The size of all annotations of an object is limited to 256 KiB.
func TestScriptSize(t *testing.T) {
	assert.Less(t, len(script), 16<<10)
}

// The files are the termination messages of real runs, see TestScript_WithLocust.
func TestParseReport_FromLocust(t *testing.T) {
	limits := Limits{"p95": 1, "failureRatio": 0.015}
	for _, version := range []string{"2.20.0", "2.48.0"} {
		read := func(name string) *Report {
			t.Helper()
			file := filepath.Join("testdata", "locust-"+version+"-"+name+".json")
			message, err := os.ReadFile(file) //nolint:gosec // G304: a file of this package
			require.NoError(t, err)
			report, err := ParseReport(string(message))
			require.NoError(t, err)
			return report
		}
		t.Run(version, func(t *testing.T) {
			passed := read("pass")
			assert.Zero(t, passed.ExitCode)
			assert.Empty(t, passed.Problems())
			assert.Regexp(t, `^\d+ requests, [\d.]+% failed, p50 \d+ms, p95 \d+ms, p99 \d+ms$`, passed.Summary())
			results := passed.Results()
			assert.Greater(t, results.Requests, results.Failures)
			assert.Greater(t, *results.P95Milliseconds, int64(30))
			assert.False(t, passed.Terminated)

			assert.True(t, read("SIGTERM").Terminated)
			assert.EqualValues(t, 1, read("SIGTERM").ExitCode)
			assert.False(t, read("SIGINT").Terminated)
			assert.Zero(t, read("SIGINT").ExitCode)

			untimed := read("no-response-times")
			assert.EqualValues(t, 1, untimed.ExitCode)
			assert.Empty(t, untimed.Exceeded(limits))
			assert.Equal(t, []string{"p95 is unknown, because too few requests reported a response time"}, untimed.Unknown(limits))
			assert.Regexp(t, `^\d+ requests, 0% failed$`, untimed.Summary())

			assert.EqualValues(t, 1, read("p95").ExitCode)
			assert.Regexp(t, `^p95 \d+ms is above 1ms$`, read("p95").Exceeded(limits)[0])
			assert.Regexp(t, `^[\d.]+% of requests failed, the limit is 1.5%$`, read("failure-ratio").Exceeded(limits)[1])
			assert.Equal(t, []string{"no requests were made"}, read("no-requests").Problems())
			assert.Empty(t, read("no-requests").Exceeded(limits))
			assert.Empty(t, read("no-requests").Unknown(limits))
			assert.Nil(t, read("no-requests").Results().P95Milliseconds)
			assert.Equal(t, []string{"Python exceptions occurred, see the logs of the pods"}, read("exception-in-a-task").Problems())

			user := read("exit-code-of-the-user")
			assert.EqualValues(t, 3, user.ExitCode)
			assert.Equal(t, []string{"the test script set exit code 3"}, user.Problems())
			assert.Equal(t, `checkout is "too slow"`, user.UserMessage)

			broken := read("bad-limits")
			assert.EqualValues(t, ExitNotEvaluated, broken.ExitCode)
			assert.Equal(t, "ValueError: could not convert string to float: 'fast'", broken.Error)
			assert.Nil(t, broken.Results())
			assert.Empty(t, broken.Exceeded(limits))
			assert.Empty(t, broken.Problems())

			assert.Greater(t, len(read("long-text-of-the-user").UserMessage), 300)
		})
	}
}

const validReport = `{"version":1,"userExitCode":0,"terminated":false,"requests":3000,"failures":9,"failureRatio":0.003,"requestsPerSecond":160.7,` +
	`"p50":12,"p95":912.0,"p99":1500,"exceptions":0,"masterException":false,"exitCode":0}`

// The message comes from a process that runs code of the user.
func TestParseReport_Untrusted(t *testing.T) {
	const notValid = "the result is not valid"
	replace := func(old, replacement string) string {
		require.Contains(t, validReport, old)
		return strings.Replace(validReport, old, replacement, 1)
	}
	tests := []struct{ name, message, want string }{
		{"empty", "", "there is no result"},
		{"white space", " \n", "there is no result"},
		{"text", "p95 is fine", notValid},
		{"cut off", validReport[:100], notValid},
		{"text after it", validReport + "bye", notValid},
		{"two objects", validReport + validReport, notValid},
		{"array", "[" + validReport + "]", notValid},
		{"null", "null", notValid},
		{"empty object", "{}", notValid},
		{"too long", replace(`"version":1`, `"version":1,"userMessage":"`+strings.Repeat("x", 4096)+`"`), "the result is too long"},
		{"no version", replace(`"version":1,`, ``), notValid},
		{"another version", `{"version":2,"other":{}}`, "the result has the unknown version 2"},
		{"version is text", replace(`"version":1`, `"version":"1"`), notValid},
		{"unknown field", replace(`"version":1`, `"version":1,"passed":true`), notValid},
		{"NaN", replace(`912.0`, `NaN`), notValid},
		{"infinity", replace(`912.0`, `Infinity`), notValid},
		{"out of the range of a float", replace(`912.0`, `1e999`), notValid},
		{"out of the range of an integer", replace(`3000`, `1e30`), notValid},
		{"fraction of a request", replace(`3000`, `0.5`), notValid},
		{"negative time", replace(`912.0`, `-1`), "the result has no valid value for p95"},
		{"time too long", replace(`912.0`, `1e13`), "the result has no valid value for p95"},
		{"ratio above 1", replace(`0.003`, `1.5`), "the result has no valid value for failureRatio"},
		{"negative count", replace(`3000`, `-3000`), "the result has no valid value for requests"},
		{"count too high", replace(`"failures":9`, `"failures":9000000000000000000`), "the result has no valid value for failures"},
		{"exit code too high", replace(`"exitCode":0`, `"exitCode":256`), "the result has no valid value for exitCode"},
		{"no exit code of the user", replace(`"userExitCode":0,`, ``), "the result has no valid value for userExitCode"},
		{"no word about SIGTERM", replace(`"terminated":false,`, ``), "the result has no valid value for terminated"},
		{"error without a word about SIGTERM", `{"version":1,"userExitCode":0,"error":"no","exitCode":70}`, "the result has no valid value for terminated"},
		{"no word about exceptions", replace(`"masterException":false,`, ``), "the result has no valid value for masterException"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, err := ParseReport(tt.message)
			assert.Nil(t, report)
			assert.EqualError(t, err, tt.want)
		})
	}

	report, err := ParseReport(validReport + "\n")
	require.NoError(t, err)
	assert.Equal(t, &locustv2.TestResults{Requests: 3000, Failures: 9, FailureRatio: "0.3%", RequestsPerSecond: "160.7",
		P50Milliseconds: ptr.To[int64](12), P95Milliseconds: ptr.To[int64](912), P99Milliseconds: ptr.To[int64](1500)}, report.Results())
	assert.Equal(t, "3000 requests, 0.3% failed, p50 12ms, p95 912ms, p99 1.5s", report.Summary())
	encoded, err := json.Marshal(report.Results())
	require.NoError(t, err)
	assert.JSONEq(t, `{"requests":3000,"failures":9,"failureRatio":"0.3%","requestsPerSecond":"160.7","p50Milliseconds":12,"p95Milliseconds":912,"p99Milliseconds":1500}`,
		string(encoded))

	report, err = ParseReport(replace(`"p50":12`, `"p50":4.0352758`))
	require.NoError(t, err)
	assert.EqualValues(t, 4, *report.Results().P50Milliseconds)
	assert.Contains(t, report.Summary(), "p50 4.035ms")

	report, err = ParseReport(replace(`"p50":12,"p95":912.0,"p99":1500`, `"p50":null,"p95":null,"p99":null`))
	require.NoError(t, err)
	assert.Equal(t, "3000 requests, 0.3% failed", report.Summary())
	encoded, err = json.Marshal(report.Results())
	require.NoError(t, err)
	assert.JSONEq(t, `{"requests":3000,"failures":9,"failureRatio":"0.3%","requestsPerSecond":"160.7"}`, string(encoded))
	assert.Empty(t, report.Unknown(Limits{"failureRatio": 0.01}), "only matters with a limit")
	assert.Len(t, report.Unknown(Limits{"p50": 1, "p99": 1}), 2)
}

func TestReport_Exceeded(t *testing.T) {
	report, err := ParseReport(validReport)
	require.NoError(t, err)

	assert.Empty(t, report.Exceeded(Limits{"p50": 12, "p95": 912, "p99": 1500, "failureRatio": 0.003}), "equal is good enough")
	assert.Equal(t, []string{"p50 12ms is above 500µs", "p95 912ms is above 911ms", "p99 1.5s is above 1s",
		"0.3% of requests failed, the limit is 0.25%"},
		report.Exceeded(Limits{"failureRatio": 0.0025, "p99": 1000, "p95": 911, "p50": 0.5}))
}

func TestReport_Exceeded_Times(t *testing.T) {
	tests := []struct {
		value, limit float64
		want         string
	}{
		{2.01, 2, "p95 2.01ms is above 2ms"},
		{3, 2.01, "p95 3ms is above 2.01ms"},
		{0.0016, 0.0015, "p95 2µs is above 1.5µs"},
		// Rounding must not hide that the limit was exceeded
		{500.0004, 500, "p95 500.0004ms is above 500ms"},
	}
	for _, tt := range tests {
		report := &Report{values: map[string]float64{"p95": tt.value}}
		assert.Equal(t, []string{tt.want}, report.Exceeded(Limits{"p95": tt.limit}))
	}

	// Many decimal fractions are not exact as a float
	for us := 1; us < 20000; us++ {
		assert.Equal(t, time.Duration(us)*time.Microsecond, milliseconds(float64(us)/1000))
	}
}

func TestPercentageAbove(t *testing.T) {
	tests := []struct {
		ratio, limit float64
		want         string
	}{
		{0, 0, "0%"},
		{1, 0, "100%"},
		{0.034, 0.01, "3.4%"},
		{0.0012, 0, "0.12%"},
		{1.0 / 3, 0.01, "33.33%"},
		// Rounding must not hide that there were failures, or that a limit was exceeded
		{0.0000123, 0, "0.001%"},
		{0.010001, 0.01, "1.0001%"},
		{0.01101, 0.011, "1.101%"},
		{0.5 + 1e-15, 0.5, "50%"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, percentageAbove(tt.ratio, tt.limit))
	}
}

// One failure more than allowed always shows, for every limit with 2 decimals.
func TestReport_Exceeded_FailureRatios(t *testing.T) {
	const requests = 100000
	for i := range requests / 10 {
		limit, err := locustv2.ParsePercentage(fmt.Sprintf("%d.%02d%%", i/100, i%100))
		require.NoError(t, err)
		allowed := &Report{values: map[string]float64{failureRatio: float64(i*10) / requests}}
		require.Empty(t, allowed.Exceeded(Limits{failureRatio: limit}))

		report := &Report{values: map[string]float64{failureRatio: float64(i*10+1) / requests}}
		exceeded := report.Exceeded(Limits{failureRatio: limit})
		require.Len(t, exceeded, 1)
		var shown, shownLimit float64
		_, err = fmt.Sscanf(exceeded[0], "%f%% of requests failed, the limit is %f%%", &shown, &shownLimit)
		require.NoError(t, err)
		require.Greater(t, shown, shownLimit, exceeded[0])
	}
}
