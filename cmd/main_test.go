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

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestWaitForWebhookCerts_TimesOutWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	certFile := filepath.Join(dir, "tls.crt")
	keyFile := filepath.Join(dir, "tls.key")

	start := time.Now()
	err := waitForWebhookCerts(certFile, keyFile, 100*time.Millisecond)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !strings.Contains(err.Error(), "not present") {
		t.Errorf("error should mention missing files, got: %v", err)
	}
	// Lower bound: timeout must actually wait (allow scheduler slop).
	if elapsed < 80*time.Millisecond {
		t.Errorf("returned too quickly: %v", elapsed)
	}
	// Upper bound: must give up; allow generous headroom for CI.
	if elapsed > 3*time.Second {
		t.Errorf("hung past timeout: %v", elapsed)
	}
}

func TestApplyEnableWebhooksEnv(t *testing.T) {
	const deprecated = "ENABLE_WEBHOOKS env var is deprecated and will be removed in a future release, " +
		"use --enable-webhooks=true|false"
	const ignored = "ignoring ENABLE_WEBHOOKS: not a valid boolean"

	for _, tt := range []struct {
		name       string
		env        string
		flagWasSet bool
		before     bool // the value of the flag or its default
		want       bool
		wantLogs   []string
	}{
		{name: "true", env: "true", before: false, want: true, wantLogs: []string{deprecated}},
		{name: "false", env: "false", before: true, want: false, wantLogs: []string{deprecated}},
		{name: "not a boolean", env: "yes", before: false, want: false, wantLogs: []string{deprecated, ignored}},
		{name: "the flag wins", env: "true", flagWasSet: true, before: false, want: false, wantLogs: []string{deprecated}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			flags := &flagConfig{enableWebhooks: tt.before}
			var logs []string

			applyEnableWebhooksEnv(flags, tt.env, tt.flagWasSet, func(message string, _ ...any) {
				logs = append(logs, message)
			})

			assert.Equal(t, tt.want, flags.enableWebhooks)
			assert.Equal(t, tt.wantLogs, logs)
		})
	}
}
