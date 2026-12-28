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

// Outside of the package, because the builder of the Job imports it.
package thresholds_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/resources"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/thresholds"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/validation"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

// Set LOCUST_BIN to the path of a locust command to run the script in a real
// master with a real worker. Set LOCUST_RECORD to a directory to keep the
// results. The files in testdata were made that way.
const (
	envLocust = "LOCUST_BIN"
	envRecord = "LOCUST_RECORD"
)

const userScript = `
from locust import HttpUser, constant, events, task

class Shop(HttpUser):
    wait_time = constant(0.01)

    @task
    def index(self):
        self.client.get("/")
`

// hook adds a listener like the one that the documentation shows.
const hook = `
@events.quitting.add_listener
def check(environment, **kwargs):
    %s
`

func limit(d time.Duration) *metav1.Duration { return &metav1.Duration{Duration: d} }

// docsBlock returns the code block of a page in the docs that contains a text.
func docsBlock(t *testing.T, page, contains string) string {
	t.Helper()
	text, err := utils.FindCodeBlock(filepath.Join("..", "..", "docs", page), contains)
	require.NoError(t, err)
	return text
}

func TestScript_WithLocust(t *testing.T) {
	locust := os.Getenv(envLocust)
	if locust == "" {
		t.Skip(envLocust + " is not set")
	}
	output, err := exec.Command(locust, "--version").Output() //nolint:gosec // G204: chosen by whoever runs the test
	require.NoError(t, err)
	version := strings.Fields(string(output))[1]
	minor, err := strconv.Atoi(strings.Split(version, ".")[1])
	require.NoError(t, err)

	// The rules that the docs show for one endpoint, with a limit that is exceeded
	paymentRule := strings.ReplaceAll(docsBlock(t, "how-to-guides/configuration/set-thresholds.md", "def check_payment("), "1500", "1")
	productsRule := strings.ReplaceAll(docsBlock(t, "tutorials/ci-cd-integration.md", "def check_products("), "MS = 400", "MS = 1")
	_, shop, _ := strings.Cut(docsBlock(t, "tutorials/first-load-test.md", "class ShopperUser("), "<< 'EOF'\n")

	generous := locustv2.ThresholdsConfig{P50: limit(time.Minute), P95: limit(time.Minute), P99: limit(time.Minute), FailureRatio: "50%"}
	tests := []struct {
		name       string
		thresholds locustv2.ThresholdsConfig
		script     string
		command    string // instead of "-f <script>"
		worker     string
		config     string // instead of what the operator writes
		result     string // instead of a file that can be written
		sinceMinor int
		signal     syscall.Signal // instead of an end after 4 seconds
		manual     bool           // start the test through the web page, as with autostart: false
		otel       bool

		exitCode   int
		noReport   bool
		terminated bool
		exceeded   []string
		unknown    []string
		problems   []string
		message    string
		errText    string
	}{
		{name: "pass", thresholds: generous, script: userScript + `
@events.init.add_listener
def show(environment, **kwargs):
    print("Files:", environment.locustfile, environment.parsed_options.locustfile.count(","))
`},
		{name: "failed requests alone", thresholds: locustv2.ThresholdsConfig{P95: limit(time.Minute)}, script: userScript},
		{name: "p50", thresholds: locustv2.ThresholdsConfig{P50: limit(time.Millisecond)}, script: userScript,
			exitCode: 1, exceeded: []string{"p50 "}},
		{name: "p95", thresholds: locustv2.ThresholdsConfig{P50: limit(time.Minute), P95: limit(time.Millisecond)}, script: userScript,
			exitCode: 1, exceeded: []string{"p95 "}},
		{name: "p99", thresholds: locustv2.ThresholdsConfig{P99: limit(1500 * time.Microsecond)}, script: userScript,
			exitCode: 1, exceeded: []string{"p99 "}},
		{name: "failure ratio", thresholds: locustv2.ThresholdsConfig{FailureRatio: "1.5%"}, script: userScript,
			exitCode: 1, exceeded: []string{"of requests failed, the limit is 1.5%"}},
		{name: "two limits", thresholds: locustv2.ThresholdsConfig{P95: limit(time.Millisecond), FailureRatio: "0%"}, script: userScript,
			exitCode: 1, exceeded: []string{"p95 ", "of requests failed, the limit is 0%"}},
		{name: "no requests", thresholds: generous,
			script:   strings.Replace(userScript, `self.client.get("/")`, "pass", 1),
			exitCode: 1, problems: []string{"no requests were made"}},
		{name: "exception in a task", thresholds: generous, script: userScript + "        raise ValueError(self)\n",
			exitCode: 1, problems: []string{"Python exceptions occurred"}},
		{name: "exception in a listener", thresholds: generous, script: userScript + fmt.Sprintf(hook, "raise ValueError(1)"),
			exitCode: 1, problems: []string{"Python exceptions occurred"}},
		{name: "exit code of the user", thresholds: generous,
			script: userScript + fmt.Sprintf(hook, "environment.process_exit_code = 3\n"+
				"    if environment.runner.__class__.__name__ == 'MasterRunner':\n"+
				"        open('RESULT', 'w').write('checkout is \"too slow\"\\n')"),
			exitCode: 3, problems: []string{"the test script set exit code 3"}, message: `checkout is "too slow"`},
		{name: "rule in set-thresholds.md", thresholds: generous,
			script:   strings.Replace(userScript, `get("/")`, `post("/payment")`, 1) + paymentRule,
			exitCode: 1, problems: []string{"the test script set exit code 1"}, message: "payment: p95 "},
		{name: "rule in ci-cd-integration.md", thresholds: generous, script: strings.TrimSuffix(shop, "EOF\n") + productsRule,
			exitCode: 1, problems: []string{"the test script set exit code 1"}, message: "GET /products: p95 "},
		{name: "the user says 0", thresholds: locustv2.ThresholdsConfig{P95: limit(time.Millisecond)},
			script:   userScript + fmt.Sprintf(hook, "environment.process_exit_code = 0"),
			exitCode: 1, exceeded: []string{"p95 "}},
		{name: "long text of the user", thresholds: generous,
			script: userScript + fmt.Sprintf(hook, "if environment.runner.__class__.__name__ == 'MasterRunner':\n"+
				"        open('RESULT', 'w', encoding='utf-8').write('\\x01ü\"' * 20000)"),
			message: "\x01ü\"\x01ü\""},
		{name: "result cannot be written", thresholds: generous, script: userScript, result: "/no/such/directory/log",
			exitCode: thresholds.ExitNotEvaluated, noReport: true},
		{name: "exit code of the user and no result", thresholds: generous, result: "/no/such/directory/log",
			script:   userScript + fmt.Sprintf(hook, "environment.process_exit_code = 3"),
			exitCode: 3, noReport: true},
		{name: "bad limits", thresholds: generous, script: userScript, config: `{"version":1,"limits":{"p95":"fast"}}`,
			exitCode: thresholds.ExitNotEvaluated, errText: "ValueError: could not convert string to float: 'fast'"},
		{name: "unknown limit", thresholds: generous, script: userScript, config: `{"version":1,"limits":{"p75":1}}`,
			exitCode: thresholds.ExitNotEvaluated, errText: "ValueError: unknown threshold 'p75'"},
		{name: "no response times", thresholds: locustv2.ThresholdsConfig{P95: limit(time.Minute), FailureRatio: "50%"},
			script: strings.Replace(userScript, `self.client.get("/")`,
				`self.environment.events.request.fire(request_type="X", name="n", response_time=None, response_length=0, exception=None, context={})`, 1),
			exitCode: 1, unknown: []string{"p95 is unknown"}},
		{name: "some response times", thresholds: locustv2.ThresholdsConfig{P95: limit(500 * time.Millisecond)},
			// 3 of 4 requests have no time, and 1 of 10 with a time is slow
			script: strings.Replace(userScript, `self.client.get("/")`, `Shop.n = getattr(Shop, "n", 0) + 1
        time = None if Shop.n % 4 else 100 if Shop.n % 40 else 2000
        self.environment.events.request.fire(request_type="X", name="n", response_time=time, response_length=0,
                                             exception=ValueError("slow") if time == 2000 else None, context={})`, 1),
			exitCode: 1, exceeded: []string{"p95 2s is above 500ms"}},
		{name: "SIGTERM", thresholds: generous, script: userScript, signal: syscall.SIGTERM, exitCode: 1, terminated: true},
		{name: "SIGTERM and exit code of the user", thresholds: generous, signal: syscall.SIGTERM,
			script:   userScript + fmt.Sprintf(hook, "environment.process_exit_code = 3"),
			exitCode: 3, terminated: true, problems: []string{"the test script set exit code 3"}},
		{name: "SIGINT", thresholds: generous, script: userScript, signal: syscall.SIGINT},
		// What the FAQ says about autostart: false
		{name: "started by hand", thresholds: generous, script: userScript, signal: syscall.SIGINT, manual: true},
		{name: "OpenTelemetry", thresholds: generous, script: userScript, otel: true, sinceMinor: 43},
		{name: "directory", thresholds: generous, script: userScript, command: "--locustfile=DIR", sinceMinor: 27},
		{name: "worker gets the files from the master", thresholds: generous, script: userScript, worker: "-f -", sinceMinor: 31},
		{name: "pytest", thresholds: generous, sinceMinor: 44,
			script: "def test_index(session):\n    session.get('SERVER')\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if minor < tt.sinceMinor {
				t.Skip("this version of Locust cannot do that")
			}
			t.Parallel()
			// Answers after 30 ms, and every 10th request fails
			var requests atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(30 * time.Millisecond)
				if requests.Add(1)%10 == 0 {
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			defer server.Close()

			mounted, src, tmp := t.TempDir(), t.TempDir(), t.TempDir()
			write := func(dir, name, text string) string {
				file := filepath.Join(dir, name)
				require.NoError(t, os.WriteFile(file, []byte(text), 0o600)) //nolint:gosec // G703: a temporary directory
				return file
			}
			result := tt.result
			if result == "" {
				// The kubelet creates an empty file
				result = write(tmp, "termination-log", "")
			}
			file := write(src, "shop.py", strings.NewReplacer("RESULT", result, "/dev/termination-log", result, "SERVER", server.URL).Replace(tt.script))

			port, webPort := freePort(t), freePort(t)
			command, worker := tt.command, tt.worker
			if command == "" {
				command = "-f " + file
			}
			if worker == "" {
				worker = "-f " + file
			}
			runTime := "--run-time=4s"
			if tt.signal != 0 {
				runTime = "--run-time=1h"
			}
			lt := &locustv2.LocustTest{ObjectMeta: metav1.ObjectMeta{Name: "shop"}, Spec: locustv2.LocustTestSpec{
				Master: locustv2.MasterSpec{
					Command:  strings.ReplaceAll(command, "DIR", src) + " --users=5 --spawn-rate=100 --host=" + server.URL,
					Autoquit: &locustv2.AutoquitConfig{Enabled: true},
					ExtraArgs: []string{runTime, fmt.Sprintf("--master-bind-port=%d", port),
						fmt.Sprintf("--web-port=%d", webPort), "--web-host=127.0.0.1"},
				},
				Worker: locustv2.WorkerSpec{Command: worker, Replicas: 1,
					ExtraArgs: []string{"--master-host=127.0.0.1", fmt.Sprintf("--master-port=%d", port)}},
				Thresholds: ptr.To(tt.thresholds),
			}}
			if tt.manual {
				lt.Spec.Master.Autostart = ptr.To(false)
				lt.Spec.Master.Autoquit.Enabled = false
			}
			if tt.otel {
				lt.Spec.Observability = &locustv2.ObservabilityConfig{
					OpenTelemetry: &locustv2.OpenTelemetryConfig{Enabled: true, Endpoint: "127.0.0.1:4317"}}
			}
			require.NoError(t, validation.ValidateThresholds(lt))
			master, err := resources.BuildMasterJob(lt, &config.OperatorConfig{}, logr.Discard())
			require.NoError(t, err)

			// What the kubelet does with the volume, but with another result file
			const resultFile = `RESULT_FILE = "/dev/termination-log"`
			text := master.Spec.Template.Annotations[thresholds.AnnotationScript]
			require.Contains(t, text, resultFile)
			write(mounted, "locust_operator_thresholds.py", strings.Replace(text, resultFile, "RESULT_FILE = "+strconv.Quote(result), 1))
			limits := master.Spec.Template.Annotations[thresholds.AnnotationLimits]
			if tt.config != "" {
				limits = tt.config
			}
			write(mounted, "thresholds.json", limits)

			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			start := func(job *batchv1.Job) (*exec.Cmd, *strings.Builder) {
				args := job.Spec.Template.Spec.Containers[0].Args
				for i := range args {
					args[i] = strings.ReplaceAll(args[i], thresholds.MountPath+"/", mounted+"/")
				}
				cmd := exec.CommandContext(ctx, locust, args...) //nolint:gosec // G204: chosen by whoever runs the test
				log := &strings.Builder{}
				cmd.Stdout, cmd.Stderr, cmd.Dir = log, log, tmp
				require.NoError(t, cmd.Start())
				return cmd, log
			}
			masterCmd, masterLog := start(master)
			workerCmd, workerLog := start(resources.BuildWorkerJob(lt, &config.OperatorConfig{}, "", logr.Discard()))
			if tt.signal != 0 {
				// Locust can take long to start on a busy machine
				const patience = time.Minute
				if tt.manual {
					require.Eventually(t, func() bool {
						response, err := http.PostForm(fmt.Sprintf("http://127.0.0.1:%d/swarm", webPort),
							url.Values{"user_count": {"5"}, "spawn_rate": {"100"}, "host": {server.URL}})
						if err != nil {
							return false
						}
						return response.Body.Close() == nil
					}, patience, time.Second)
				}
				require.Eventually(t, func() bool { return requests.Load() >= 50 }, patience, 100*time.Millisecond)
				time.Sleep(4 * time.Second) // The workers report every 3 seconds
				require.NoError(t, masterCmd.Process.Signal(tt.signal))
				if tt.signal == syscall.SIGTERM {
					// Makes Locust fire the event again
					_ = masterCmd.Process.Signal(tt.signal)
				}
			}
			var exit *exec.ExitError
			if err := masterCmd.Wait(); err != nil {
				require.True(t, errors.As(err, &exit), "%v", err)
			}
			cancel()
			_ = workerCmd.Wait()
			defer func() {
				if t.Failed() {
					t.Logf("master:\n%s\nworker:\n%s", masterLog, workerLog)
				}
			}()

			assert.Equal(t, tt.exitCode, masterCmd.ProcessState.ExitCode())
			message, err := os.ReadFile(result) //nolint:gosec // G304: a file of this test
			if tt.noReport {
				require.Error(t, err)
				assert.Contains(t, masterLog.String(), "The result of the thresholds could not be written")
				return
			}
			require.NoError(t, err)
			t.Logf("%s", message)
			if dir := os.Getenv(envRecord); dir != "" {
				write(dir, fmt.Sprintf("locust-%s-%s.json", version, strings.ReplaceAll(tt.name, " ", "-")), string(message))
			}

			assert.LessOrEqual(t, len(message), 1365)
			report, err := thresholds.ParseReport(string(message))
			require.NoError(t, err)
			assert.EqualValues(t, tt.exitCode, report.ExitCode)
			assertPrefixes(t, tt.exceeded, report.Exceeded(thresholds.LimitsOf(master)))
			assertPrefixes(t, tt.unknown, report.Unknown(thresholds.LimitsOf(master)))
			assertPrefixes(t, tt.problems, report.Problems())
			assert.Equal(t, tt.terminated, report.Terminated)
			assert.Equal(t, tt.errText, report.Error)
			if tt.message == "" {
				assert.Empty(t, report.UserMessage)
			} else {
				assert.True(t, strings.HasPrefix(report.UserMessage, tt.message), report.UserMessage)
			}
			if tt.name == "pass" {
				assert.Contains(t, masterLog.String(), "Files: shop.py 0")
			}
			if len(tt.problems) == 0 && len(tt.unknown) == 0 && tt.errText == "" {
				results := report.Results()
				assert.Positive(t, results.Requests)
				assert.Positive(t, results.Failures)
				require.NotNil(t, results.P50Milliseconds)
				assert.GreaterOrEqual(t, *results.P50Milliseconds, int64(30))
			}
			assert.NotContains(t, workerLog.String(), "Result of the thresholds")
		})
	}
}

// If the workers never join, the option in the docs ends the test.
func TestScript_WithLocust_ExpectWorkersMaxWait(t *testing.T) {
	locust := os.Getenv(envLocust)
	if locust == "" {
		t.Skip(envLocust + " is not set")
	}
	script := filepath.Join(t.TempDir(), "test.py")
	require.NoError(t, os.WriteFile(script, []byte(userScript+fmt.Sprintf(hook, `print("quitting")`)), 0o600))
	example := docsBlock(t, "how-to-guides/scaling/scale-workers.md", "--expect-workers-max-wait=300")
	example = strings.NewReplacer("max-wait=300", "max-wait=3", "/lotest/src/test.py", script).Replace(example)
	lt := &locustv2.LocustTest{}
	require.NoError(t, yaml.UnmarshalStrict([]byte(example), lt))
	lt.Spec.Worker.Replicas = 2
	lt.Spec.Master.ExtraArgs = append(lt.Spec.Master.ExtraArgs,
		fmt.Sprintf("--master-bind-port=%d", freePort(t)), fmt.Sprintf("--web-port=%d", freePort(t)))
	master, err := resources.BuildMasterJob(lt, &config.OperatorConfig{}, logr.Discard())
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, locust, master.Spec.Template.Spec.Containers[0].Args...) //nolint:gosec // G204: chosen by whoever runs the test
	log, err := cmd.CombinedOutput()
	require.Error(t, err)
	assert.Equal(t, 1, cmd.ProcessState.ExitCode(), "Locust must give up after 3 seconds. Its output:\n%s", log)
	assert.Contains(t, string(log), "Gave up waiting for workers to connect")
	assert.NotContains(t, string(log), "quitting")
}

func assertPrefixes(t *testing.T, want, got []string) {
	t.Helper()
	require.Len(t, got, len(want), "%v", got)
	for i := range want {
		assert.Contains(t, got[i], want[i])
	}
}

var lastPort atomic.Int32

// freePort returns a port that no other test gets. It is below the range that the
// system takes for outgoing connections, because one of those could have it by the
// time Locust starts.
func freePort(t *testing.T) int {
	t.Helper()
	for {
		port := 21000 + int(lastPort.Add(1))
		require.Less(t, port, 32000)
		if listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			require.NoError(t, listener.Close())
			return port
		}
	}
}
