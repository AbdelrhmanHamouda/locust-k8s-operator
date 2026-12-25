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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"k8s.io/utils/ptr"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

const (
	// maxReportSize is what Kubernetes keeps of a termination message.
	maxReportSize = 4096
	// maxMilliseconds is about 30 years, which a time.Duration can hold.
	maxMilliseconds = 1e12
	maxPerSecond    = 1e12
	maxCount        = 1e15
	maxExitCode     = 255
)

// percentiles are the names of the limits for the response time.
var percentiles = []string{"p50", "p95", "p99"}

// Report is the result that the script leaves in the termination message of the
// Locust container. Code of the user runs in the same process, so nothing in it
// can be trusted.
type Report struct {
	// ExitCode is the exit code that the script gave to Locust.
	ExitCode int32
	// UserExitCode is the exit code that the test script had set, or 0.
	UserExitCode int32
	// Terminated says that the master got a SIGTERM before Locust ended.
	Terminated bool
	// UserMessage is what the test script had written as termination message.
	UserMessage string
	// Error says why the script could not evaluate the thresholds. If it is set,
	// there are no figures.
	Error string

	requests, failures int64
	requestsPerSecond  float64
	values             map[string]float64 // without the percentiles that are unknown
	exceptions         int64
	masterException    bool
}

// rawReport is a Report as JSON. A nil pointer is a missing field.
type rawReport struct {
	Version           *int64   `json:"version"`
	ExitCode          *int64   `json:"exitCode"`
	UserExitCode      *int64   `json:"userExitCode"`
	Terminated        *bool    `json:"terminated"`
	UserMessage       string   `json:"userMessage"`
	Error             string   `json:"error"`
	Requests          *int64   `json:"requests"`
	Failures          *int64   `json:"failures"`
	FailureRatio      *float64 `json:"failureRatio"`
	RequestsPerSecond *float64 `json:"requestsPerSecond"`
	P50               *float64 `json:"p50"`
	P95               *float64 `json:"p95"`
	P99               *float64 `json:"p99"`
	Exceptions        *int64   `json:"exceptions"`
	MasterException   *bool    `json:"masterException"`
}

// ParseReport reads a termination message. It accepts exactly what the script
// writes. The errors are fit to be shown to users.
func ParseReport(message string) (*Report, error) {
	if strings.TrimSpace(message) == "" {
		return nil, errors.New("there is no result")
	}
	if len(message) > maxReportSize {
		return nil, errors.New("the result is too long")
	}

	// The version comes first, since another one can have other fields
	var head struct {
		Version *int64 `json:"version"`
	}
	if err := json.Unmarshal([]byte(message), &head); err != nil || head.Version == nil {
		return nil, errors.New("the result is not valid")
	}
	if *head.Version != version {
		return nil, fmt.Errorf("the result has the unknown version %d", *head.Version)
	}

	var raw rawReport
	decoder := json.NewDecoder(bytes.NewReader([]byte(message)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return nil, errors.New("the result is not valid")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("the result is not valid")
	}
	return raw.check()
}

func (raw rawReport) check() (*Report, error) {
	var broken string
	count := func(name string, value *int64, highest int64) int64 {
		if value == nil || *value < 0 || *value > highest {
			broken = name
			return 0
		}
		return *value
	}
	number := func(name string, value *float64, highest float64) float64 {
		// NaN fails both comparisons
		if value == nil || !(*value >= 0 && *value <= highest) {
			broken = name
			return 0
		}
		return *value
	}

	flag := func(name string, value *bool) bool {
		if value == nil {
			broken = name
			return false
		}
		return *value
	}

	report := &Report{
		ExitCode:     int32(count("exitCode", raw.ExitCode, maxExitCode)),         //nolint:gosec // G115: limited
		UserExitCode: int32(count("userExitCode", raw.UserExitCode, maxExitCode)), //nolint:gosec // G115: limited
		Terminated:   flag("terminated", raw.Terminated),
		UserMessage:  raw.UserMessage,
		Error:        raw.Error,
	}
	if raw.Error == "" {
		report.requests = count("requests", raw.Requests, maxCount)
		report.failures = count("failures", raw.Failures, maxCount)
		report.requestsPerSecond = number("requestsPerSecond", raw.RequestsPerSecond, maxPerSecond)
		report.exceptions = count("exceptions", raw.Exceptions, maxCount)
		report.values = map[string]float64{failureRatio: number(failureRatio, raw.FailureRatio, 1)}
		for name, value := range map[string]*float64{"p50": raw.P50, "p95": raw.P95, "p99": raw.P99} {
			if value != nil {
				report.values[name] = number(name, value, maxMilliseconds)
			}
		}
		report.masterException = flag("masterException", raw.MasterException)
	}
	if broken != "" {
		return nil, fmt.Errorf("the result has no valid value for %s", broken)
	}
	return report, nil
}

// Results returns the figures for the status, or nil if there are none.
func (r *Report) Results() *locustv2.TestResults {
	if r.Error != "" {
		return nil
	}
	return &locustv2.TestResults{
		Requests:          r.requests,
		Failures:          r.failures,
		FailureRatio:      percentageAbove(r.values[failureRatio], 0),
		RequestsPerSecond: decimal(r.requestsPerSecond, 2),
		P50Milliseconds:   r.wholeMilliseconds("p50"),
		P95Milliseconds:   r.wholeMilliseconds("p95"),
		P99Milliseconds:   r.wholeMilliseconds("p99"),
	}
}

func (r *Report) wholeMilliseconds(name string) *int64 {
	ms, known := r.values[name]
	if !known {
		return nil
	}
	return ptr.To(int64(math.Round(ms)))
}

// Summary has the figures in one line. Unlike the status, it shows fractions of a
// millisecond.
func (r *Report) Summary() string {
	results := r.Results()
	summary := fmt.Sprintf("%d requests, %s failed", results.Requests, results.FailureRatio)
	for _, name := range percentiles {
		if ms, known := r.values[name]; known {
			summary += fmt.Sprintf(", %s %s", name, milliseconds(ms))
		}
	}
	return summary
}

// Exceeded says which limits the test did not stay within. The operator compares
// the figures itself instead of taking the word of the script.
func (r *Report) Exceeded(limits Limits) []string {
	if r.Error != "" {
		return nil
	}
	var exceeded []string
	for _, name := range percentiles {
		if limit, ok := limits[name]; ok && r.values[name] > limit {
			exceeded = append(exceeded, name+" "+timeAbove(r.values[name], limit))
		}
	}
	if limit, ok := limits[failureRatio]; ok && r.values[failureRatio] > limit {
		exceeded = append(exceeded, fmt.Sprintf("%s of requests failed, the limit is %s",
			percentageAbove(r.values[failureRatio], limit), decimal(limit*100, 4)+"%"))
	}
	return exceeded
}

// Unknown says which limits cannot be compared, because Locust has no value. Without
// any requests that is no surprise, and one of the Problems.
func (r *Report) Unknown(limits Limits) []string {
	if r.Error != "" || r.requests == 0 {
		return nil
	}
	var unknown []string
	for _, name := range percentiles {
		if _, known := r.values[name]; limits[name] > 0 && !known {
			unknown = append(unknown, name+" is unknown, because too few requests reported a response time")
		}
	}
	return unknown
}

// Problems says what else made the test fail, whatever the limits are.
func (r *Report) Problems() []string {
	var problems []string
	if r.UserExitCode != 0 {
		problems = append(problems, fmt.Sprintf("the test script set exit code %d", r.UserExitCode))
	}
	if r.Error == "" && r.requests == 0 {
		problems = append(problems, "no requests were made")
	}
	if r.exceptions > 0 || r.masterException {
		problems = append(problems, "Python exceptions occurred, see the logs of the pods")
	}
	return problems
}

// timeAbove says that a time in milliseconds is above its limit. It shows more than
// microseconds if the time would otherwise not look as if it were.
func timeAbove(ms, limit float64) string {
	shown, shownLimit := milliseconds(ms), duration(limit, time.Nanosecond)
	if shown <= shownLimit {
		shown = duration(ms, time.Nanosecond)
	}
	return fmt.Sprintf("%s is above %s", shown, shownLimit)
}

// percentageAbove formats a ratio with 2 decimals, or with more if it would look
// as if it were not above the limit, which is shown with 4.
func percentageAbove(ratio, limit float64) string {
	shownLimit, _ := strconv.ParseFloat(decimal(limit*100, 4), 64)
	for decimals := 2; ; decimals++ {
		text := decimal(ratio*100, decimals)
		shown, err := strconv.ParseFloat(text, 64)
		if err != nil || ratio <= limit || shown > shownLimit || decimals == 12 {
			return text + "%"
		}
	}
}

// decimal formats a number without zeros at the end.
func decimal(value float64, decimals int) string {
	text := strconv.FormatFloat(value, 'f', decimals, 64)
	return strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
}
