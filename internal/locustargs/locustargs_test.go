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

package locustargs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplit(t *testing.T) {
	tests := []struct {
		name     string
		command  string
		expected []string
	}{
		{"empty", "", []string{}},
		{"only whitespace", " \t\n ", []string{}},
		{"plain", "locust -f /lotest/src/test.py", []string{"locust", "-f", "/lotest/src/test.py"}},
		{"newlines and tabs", "\n-f\tx.py \n  --users 5\n", []string{"-f", "x.py", "--users", "5"}},
		{"double quotes", `--tags "a b" c`, []string{"--tags", "a b", "c"}},
		{"single quotes", `--tags 'a b' c`, []string{"--tags", "a b", "c"}},
		{"quotes without spaces", `--tags "a"`, []string{"--tags", "a"}},
		{"double quotes after =", `--tags="smoke test"`, []string{"--tags=smoke test"}},
		{"single quotes after =", `--tags='smoke test' c`, []string{"--tags=smoke test", "c"}},
		{"text after a closing quote", `--host="a b"/c "d e"f g`, []string{"--host=a b/c", "d ef", "g"}},
		{"quoted JSON", `--payload '{"user":"a"}'`, []string{"--payload", `{"user":"a"}`}},
		{"unquoted JSON", `--payload {"user":"a","n":1}`, []string{"--payload", `{"user":"a","n":1}`}},
		{"unquoted JSON after =", `--payload={"user":"a b"}`, []string{`--payload={"user":"a`, `b"}`}},
		{"apostrophes inside words", "--a don't --b won't", []string{"--a", "don't", "--b", "won't"}},
		{"apostrophe next to a quoted argument", `--a don't --b "c d"`, []string{"--a", "don't", "--b", "c d"}},
		{"quote after a closing quote", `"a "'b c'`, []string{"a 'b", "c'"}},
		{"quoted text ending in =", `"a=""b c"`, []string{`a="b`, `c"`}},
		{"other quote inside quotes", `"it's" 'say "hi"'`, []string{"it's", `say "hi"`}},
		{"newline inside quotes", "\"a\nb\" c", []string{"a\nb", "c"}},
		{"empty quoted strings", `--a "" --b ''`, []string{"--a", "", "--b", ""}},
		{"empty quotes after =", `--a="" b`, []string{"--a=", "b"}},
		{"empty quotes next to text", `a"" ""b`, []string{`a""`, "b"}},
		{"hash in a URL", "--host https://example.com/#/home # x", []string{"--host", "https://example.com/#/home", "#", "x"}},
		{"backslashes", `--re \d+\.x C:\tmp\ a\ b`, []string{"--re", `\d+\.x`, `C:\tmp\`, `a\`, "b"}},
		{"backslashes inside quotes", `"a\" "\n"`, []string{`a\`, `\n`}},
		{"shell characters", "$HOME ${X} `id` a|b *", []string{"$HOME", "${X}", "`id`", "a|b", "*"}},
		{"unterminated double quote", `--tags "a b`, []string{"--tags", `"a`, "b"}},
		{"unterminated single quote", `--name 'a "b c"`, []string{"--name", "'a", `"b`, `c"`}},
		{"unterminated quote after =", `--name="a 'b c'`, []string{`--name="a`, "'b", "c'"}},
		{"non-ASCII text", "--tags \"é ü\"\u00a0日本", []string{"--tags", "é ü", "日本"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, Split(tt.command))
		})
	}
}

func TestPrependLocustfile(t *testing.T) {
	const script = "/op/check.py"
	tests := []struct {
		name string
		args string
		want string
		err  error
	}{
		{name: "short", args: "-f a.py -u 5", want: "-f /op/check.py,a.py -u 5"},
		{name: "short, joined", args: "-u 5 -fa.py", want: "-u 5 -f /op/check.py,a.py"},
		{name: "short with an equals sign", args: "-f=a.py", want: "-f /op/check.py,a.py"},
		{name: "long", args: "locust --locustfile a.py --master", want: "locust -f /op/check.py,a.py --master"},
		{name: "long with an equals sign", args: "--locustfile=a.py --master", want: "-f /op/check.py,a.py --master"},
		{name: "abbreviated", args: "--loc a.py --locustf=b.py", want: "--loc a.py -f /op/check.py,b.py"},
		{name: "list", args: "-f a.py,b.py", want: "-f /op/check.py,a.py,b.py"},
		{name: "directory", args: "-f /lotest/src", want: "-f /op/check.py,/lotest/src"},
		{name: "URL", args: "-f https://example.com/a.py?x=1", want: "-f /op/check.py,https://example.com/a.py?x=1"},
		{name: "the last one wins", args: "-f a.py --master --locustfile=b.py -u 5",
			want: "-f a.py --master -f /op/check.py,b.py -u 5"},
		{name: "options that start alike", args: "--logfile x --loglevel=INFO -f a.py",
			want: "--logfile x --loglevel=INFO -f /op/check.py,a.py"},
		{name: "after the end of the options", args: "-f a.py -- -f b.py", want: "-f /op/check.py,a.py -- -f b.py"},

		{name: "none", args: "--headless -u 5 a.py", err: ErrNoLocustfile},
		{name: "only after the end of the options", args: "-u 5 -- -f a.py", err: ErrNoLocustfile},
		{name: "from the master", args: "-f -", err: ErrFetchFromMaster},
		{name: "from the master, joined", args: "--locustfile=-", err: ErrFetchFromMaster},
		{name: "from the master, in a list", args: "-f a.py,-", err: ErrFetchFromMaster},
		{name: "an unusable argument that does not count", args: "-f - -f a.py", want: "-f - -f /op/check.py,a.py"},
		{name: "no value at the end", args: "-u 5 -f", err: ErrNoValue},
		{name: "no value before an option", args: "-f --master", err: ErrNoValue},
		{name: "empty value", args: "--locustfile= -u 5", err: ErrNoValue},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := Split(tt.args)
			assert.Equal(t, tt.err, CheckLocustfile(args))

			got, err := PrependLocustfile(args, script)
			assert.Equal(t, tt.err, err)
			if tt.err == nil {
				require.NoError(t, err)
				assert.Equal(t, Split(tt.want), got)
			}
			assert.Equal(t, Split(tt.args), args, "the input must not change")
		})
	}
}

func TestMasterBindPort(t *testing.T) {
	for args, want := range map[string]string{
		"":                          "",
		"-f x.py --master-port=1":   "",
		"--master-bind-host=1":      "",
		"--master-bind- 1":          "", // not unique
		"--master-bind-port=1":      "1",
		"--master-bind-port 1 -u 5": "1",
		"--master-bind-p=1":         "1",
		"--master-bind-port=1 -f x.py --master-bind-port 2": "2",
		"--master-bind-port":                           "",
		"--master-bind-port -u 5":                      "",
		"--master-bind-port=1 -- --master-bind-port=2": "1",
		`"" "=2"`: "",
	} {
		assert.Equal(t, want, MasterBindPort(Split(args)), args)
	}
}
