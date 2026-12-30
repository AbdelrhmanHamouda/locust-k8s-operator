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
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	utiljson "k8s.io/apimachinery/pkg/util/json"
	"k8s.io/apimachinery/pkg/util/yaml"
)

// testJSON returns a stored test with these fields besides the required ones.
func testJSON(masterFields, specFields, status string) string {
	return fmt.Sprintf(`{"apiVersion":"locust.io/v2","kind":"LocustTest",
		"metadata":{"name":"test","namespace":"team","uid":"1234","generation":3,"finalizers":["locust.io/cleanup"]},
		"spec":{"image":"locust","master":{"command":"-f a.py"%s},"worker":{"command":"-f a.py","replicas":2}%s},
		"status":%s}`, masterFields, specFields, status)
}

// unmarshal fails the test if the JSON is not decoded soon. Without the checks, some
// of it takes minutes.
func unmarshal(t *testing.T, data string, into any) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- utiljson.Unmarshal([]byte(data), into) }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("still decoding after 5 seconds")
	}
}

func TestUnmarshal_CannotBeDecoded(t *testing.T) {
	limits := func(resources string) string {
		return testJSON(`,"resources":{"limits":{`+resources+`}}`, "", `{"phase":"Succeeded"}`)
	}
	cpu := func(quantity string) string { return limits(`"cpu":"` + quantity + `"`) }
	tolerations := func(count int) string {
		return testJSON("", `,"scheduling":{"tolerations":[{}`+strings.Repeat(",{}", count-1)+`]}`, `{"phase":"Succeeded"}`)
	}
	manyEntries := `"a":"1"`
	for i := range 2000 {
		manyEntries += fmt.Sprintf(`,"a%d":"1"`, i)
	}
	const tooLarge = ": the quantity is longer than 64 characters or has an exponent above 100"
	// The ones that are too large would take minutes, or all the memory
	tests := []struct {
		name, data, want string
		lostStatus       bool
	}{
		{name: "fraction in the exponent", data: cpu("1e1.5"), want: `spec.master.resources.limits.cpu: "1e1.5" is not a quantity`},
		{name: "exponent is no int64", data: cpu("1e99999999999999999999"),
			want: `spec.master.resources.limits.cpu: "1e99999999999999999999" is not a quantity`},
		{name: "exponent above the limit", data: cpu("1e101"), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "exponent below the limit", data: cpu("-.5E-101"), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "tiny", data: cpu("1e-2000000000"), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "huge", data: cpu("1234567890123456789012e2000000000"), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "long", data: cpu("10000000000000000000000000000000000000000000000000000000000000000"),
			want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "long with a suffix", data: cpu(strings.Repeat("1", 200_000) + "k"), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "long with a binary suffix", data: cpu("." + strings.Repeat("1", 64) + "Ki"), want: "spec.master.resources.limits.cpu" + tooLarge},
		// The API server never sends these, but anybody else can call the webhook
		{name: "tiny number", data: limits(`"cpu":1e-2000000000`), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "after a space", data: cpu(" 1e-2000000000"), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "before a space", data: cpu("1e-2000000000 "), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "escaped digit", data: cpu(`\u0031e-2000000000`), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "escaped exponent", data: cpu(`1\u0065-2000000000`), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "key in upper case too", data: limits(`"cpu":1e-2000000000,"CPU":"1"`), want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "spec in upper case too", data: strings.Replace(cpu("1e-2000000000"), `"status"`, `"SPEC":{"image":"a"},"status"`, 1),
			want: "spec.master.resources.limits.cpu" + tooLarge},
		{name: "huge list", data: tolerations(40_000), want: "the spec is too large: its size is 80"},
		{name: "huge map", data: limits(manyEntries), want: "the spec is too large"},
		{name: "a lot of text", data: testJSON("", `,"env":{"variables":[{"name":"A","value":"`+strings.Repeat("a", 260_000)+`"}]}`, `{"phase":"Succeeded"}`),
			want: "the spec is too large"},
		{name: "in an embedded volume source",
			data: testJSON("", `,"volumes":[{"name":"a"},{"name":"b","emptyDir":{"sizeLimit":"1e1.5"}}]`, `{"phase":"Succeeded"}`),
			want: `spec.volumes[1].emptyDir.sizeLimit: "1e1.5" is not a quantity`},
		{name: "in a variable",
			data: testJSON("", `,"env":{"variables":[{"name":"A","valueFrom":{"resourceFieldRef":{"resource":"limits.cpu","divisor":"1e1.5"}}}]}`, `{"phase":"Succeeded"}`),
			want: `spec.env.variables[0].valueFrom.resourceFieldRef.divisor: "1e1.5" is not a quantity`},
		// The API server stores this for a v1 test if the conversion webhook is off
		{name: "field of v1", data: testJSON("", `,"imagePullSecrets":["registry"]`, `{"phase":"Succeeded"}`),
			want: "cannot unmarshal string into Go struct field LocustTestSpec.spec.imagePullSecrets"},
		{name: "status", data: testJSON("", "", `{"phase":"Succeeded","startTime":"2026-01-01t00:00:00z"}`),
			want: `parsing time "2026-01-01t00:00:00z"`, lostStatus: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lt := &LocustTest{}
			unmarshal(t, tt.data, lt)

			assert.Contains(t, lt.DecodeError, tt.want)
			assert.Equal(t, metav1.TypeMeta{APIVersion: "locust.io/v2", Kind: "LocustTest"}, lt.TypeMeta)
			assert.Equal(t, metav1.ObjectMeta{Name: "test", Namespace: "team", UID: "1234", Generation: 3,
				Finalizers: []string{"locust.io/cleanup"}}, lt.ObjectMeta)
			assert.Equal(t, LocustTestSpec{}, lt.Spec)
			if tt.lostStatus {
				// Not that of a new test, which the operator would start
				assert.Equal(t, LocustTestStatus{Phase: PhaseRunning}, lt.Status)
			} else {
				assert.Equal(t, LocustTestStatus{Phase: PhaseSucceeded}, lt.Status)
			}
			assert.Equal(t, lt, lt.DeepCopy())

			written, err := json.Marshal(lt)
			require.NoError(t, err)
			assert.NotContains(t, string(written), "ecodeError")

			// A list still has the others
			list := &LocustTestList{}
			good := testJSON("", "", "{}")
			unmarshal(t, `{"items":[`+good+","+tt.data+","+good+`]}`, list)
			require.Len(t, list.Items, 3)
			assert.Equal(t, "locust", list.Items[0].Spec.Image)
			assert.Equal(t, *lt, list.Items[1])
			assert.Equal(t, list.Items[0], list.Items[2])

			// An object that is used again keeps nothing of the last test
			unmarshal(t, good, lt)
			assert.Equal(t, "locust", lt.Spec.Image)
			assert.Empty(t, lt.DecodeError)
			unmarshal(t, tt.data, lt)
			assert.Equal(t, list.Items[1], *lt)
		})
	}
}

// Of a key that is there twice, only the last one counts. The API server does the same.
func TestUnmarshal_DuplicateKeys(t *testing.T) {
	good := testJSON(`,"resources":{"limits":{"cpu":"1"}}`, "", "{}")
	want := &LocustTest{}
	unmarshal(t, good, want)
	for name, data := range map[string]string{
		"spec": strings.Replace(good, `"spec":`, `"spec":{"master":{"resources":{"limits":{"cpu":1e-2000000000}}}},"spec":`, 1),
		"cpu":  strings.Replace(good, `"cpu":`, `"cpu":"1e-2000000000","cpu":`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			got := &LocustTest{}
			unmarshal(t, data, got)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnmarshal_OneLargeTestAtATime(t *testing.T) {
	large := testJSON("", `,"scheduling":{"tolerations":[{}`+strings.Repeat(",{}", 1300)+`]}`, "{}")

	decodingLarge.Lock()
	unlock := sync.OnceFunc(decodingLarge.Unlock)
	defer unlock()
	decoded := make(chan *LocustTest, 1)
	go func() {
		lt := &LocustTest{}
		assert.NoError(t, utiljson.Unmarshal([]byte(large), lt))
		decoded <- lt
	}()

	// Hangs if small tests wait too
	small := &LocustTest{}
	require.NoError(t, utiljson.Unmarshal([]byte(testJSON("", "", "{}")), small))
	assert.Equal(t, "locust", small.Spec.Image)
	select {
	case <-decoded:
		t.Fatal("the large test did not wait for the other one")
	case <-time.After(200 * time.Millisecond): // it takes a few milliseconds if it does not wait
	}

	unlock()
	assert.Contains(t, (<-decoded).DecodeError, "the spec is too large")
}

func TestUnmarshal_WithoutMetadata(t *testing.T) {
	assert.Error(t, utiljson.Unmarshal([]byte(`{"metadata":{"name":1}}`), &LocustTest{}))
	assert.Error(t, utiljson.Unmarshal([]byte(`[]`), &LocustTest{}))
}

// Every other test must be decoded exactly as without UnmarshalJSON.
func TestUnmarshal_Unchanged(t *testing.T) {
	documents := map[string][]byte{
		"quantities at the limit": []byte(testJSON(`,"resources":{"limits":{"cpu":"1e100","memory":"-1E-100","a/b":".5","c/d":"1e3","e/f":"1E","g/h":1.5}}`, "", "{}")),
		"no quantity": []byte(testJSON(`,"labels":{"commit":"12e4567","digest":"`+strings.Repeat("1", 65)+`a","limits":"1e1.5","divisor":"1e-2000000000"}`,
			`,"observability":{"openTelemetry":{"enabled":false,"extraEnvVars":{"cpu":"1e99999999999999999999"}}}`, "{}")),
		"large": []byte(testJSON(`,"extraArgs":["1.50","<&>","\u2028"],"resources":{"limits":{"cpu":1.50}}`,
			`,"scheduling":{"tolerations":[{"tolerationSeconds":9007199254740993}`+strings.Repeat(",{}", 1100)+`]}`, "{}")),
		// The decoder of the API server knows only "spec"
		"key in upper case": []byte(testJSON("", `},"SPEC":{"master":{"resources":{"limits":{"cpu":1e-2000000000}}}`, "{}")),
		"null":              []byte(testJSON(`,"resources":{"limits":{"cpu":null}}`, `,"volumes":null`, "null")),
	}
	for _, pattern := range []string{"../../config/samples/locust*.yaml", "../../test/e2e/testdata/v2/*.yaml"} {
		files, err := filepath.Glob(pattern)
		require.NoError(t, err)
		require.NotEmpty(t, files)
		for _, file := range files {
			content, err := os.ReadFile(file) //nolint:gosec // G304: files of this repository
			require.NoError(t, err)
			parts := strings.Split(string(content), "\n---\n") // the LocustTest comes last
			documents[file], err = yaml.ToJSON([]byte(parts[len(parts)-1]))
			require.NoError(t, err)
		}
	}
	for name, data := range documents {
		t.Run(name, func(t *testing.T) {
			type plain LocustTest
			want := &plain{}
			require.NoError(t, utiljson.Unmarshal(data, want))
			got := &LocustTest{}
			unmarshal(t, string(data), got)
			assert.Equal(t, (*LocustTest)(want), got)
			assert.NotEmpty(t, got.Spec.Image)
		})
	}
}
