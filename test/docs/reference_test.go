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

package docs

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
)

const (
	specPage   = "docs/api_reference.md"
	statusPage = "docs/reference/status.md"
	valuesPage = "docs/reference/helm-values.md"
)

// Every field of a LocustTest has an entry on its page, a heading with the path of
// the field, which names the default, the values of an enum, and the minimum and
// maximum of the CRD. No entry is for a field that does not exist.
func TestReferenceHasEveryField(t *testing.T) {
	for page, object := range map[string]any{
		specPage:   locustv2.LocustTestSpec{},
		statusPage: locustv2.LocustTestStatus{},
	} {
		t.Run(page, func(t *testing.T) {
			root := map[string]string{specPage: "spec", statusPage: "status"}[page]
			entries := referenceEntries(t, page)
			fields := map[string]bool{}
			addFields(fields, root, reflect.TypeOf(object))
			schema := crdSchema(t)
			for path, own := range fields {
				entry, found := entries[path]
				if !found {
					assert.False(t, own, "%s has no entry for %s", page, path)
					continue
				}
				for _, fact := range crdFacts(t, schema, path) {
					assert.Contains(t, entry, fact, "%s: the entry for %s", page, path)
				}
			}
			for path := range entries {
				if strings.HasPrefix(path, root+".") {
					assert.Contains(t, fields, path, "%s has an entry for a field that does not exist", page)
				}
			}
		})
	}
}

// Every reason of a condition has an entry too.
func TestReferenceHasEveryReason(t *testing.T) {
	code, err := os.ReadFile(filepath.Join(repo, "api/v2/conditions.go"))
	require.NoError(t, err)
	reasons := regexp.MustCompile(`(?m)^\s*Reason\w+\s*=\s*"(\w+)"`).FindAllStringSubmatch(string(code), -1)
	require.NotEmpty(t, reasons)
	entries := referenceEntries(t, statusPage)
	for _, reason := range reasons {
		assert.Contains(t, entries, reason[1], "%s has no entry for the reason", statusPage)
	}
}

// Every Helm value is on its page, by its path or by that of an object it is in, and a
// single value with its default. No entry is for a value that does not exist.
func TestReferenceHasEveryHelmValue(t *testing.T) {
	content, err := os.ReadFile(filepath.Join(repo, "charts/locust-k8s-operator/values.yaml"))
	require.NoError(t, err)
	values := map[string]any{}
	require.NoError(t, yaml.Unmarshal(content, &values))
	entries := helmEntries(t)

	var check func(path string, value any)
	check = func(path string, value any) {
		if _, found := entries[path]; found {
			return
		}
		if object, isObject := value.(map[string]any); isObject && len(object) > 0 {
			for name, field := range object {
				check(strings.TrimPrefix(path+"."+name, "."), field)
			}
			return
		}
		assert.Fail(t, valuesPage+" has no entry for "+path)
	}
	check("", values)

	for path, entry := range entries {
		value, found, _ := unstructured.NestedFieldNoCopy(values, strings.Split(path, ".")...)
		if !assert.True(t, found, "%s has an entry for %s, which does not exist", valuesPage, path) {
			continue
		}
		switch value := value.(type) {
		case map[string]any, []any:
			continue // The page describes most of them in words
		case string:
			if value == "" {
				value = `""`
			}
			if !strings.Contains(value, "\n") {
				assert.Contains(t, entry, "efault `"+value+"`", "%s: the entry for %s", valuesPage, path)
			}
		default:
			assert.Contains(t, entry, fmt.Sprintf("efault `%v`", value), "%s: the entry for %s", valuesPage, path)
		}
	}
}

// helmEntries returns the text about each Helm value by its path. The monitors share one
// list, which has only the last part of the path.
func helmEntries(t *testing.T) map[string]string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repo, valuesPage))
	require.NoError(t, err)
	page := string(content)
	name := regexp.MustCompile("`([^`]+)`")
	entries := map[string]string{}
	for _, section := range regexp.MustCompile(`(?m)^#{2,3} `).Split(page, -1)[1:] {
		heading, _, _ := strings.Cut(section, "\n")
		for _, path := range name.FindAllStringSubmatch(heading, -1) {
			entries[path[1]] = section
		}
	}

	_, monitors, found := strings.Cut(page, "{ #monitor-settings }\n\n")
	require.True(t, found)
	names, _, _ := strings.Cut(monitors, "\n")
	monitors, _, _ = strings.Cut(monitors, "\n## ")
	settings := regexp.MustCompile("(?m)^- `([^`]+)`: (.*)").FindAllStringSubmatch(monitors, -1)
	require.NotEmpty(t, settings)
	for _, monitor := range name.FindAllStringSubmatch(names, -1) {
		for _, setting := range settings {
			text := setting[2]
			// "default `30s` for the operator and `15s` for tests"
			_, ofTests, differ := strings.Cut(text, " for the operator and ")
			if differ && !strings.HasPrefix(monitor[1], "metrics.") {
				text = "default " + ofTests
			}
			entries[monitor[1]+"."+setting[1]] = text
		}
	}
	return entries
}

// referenceEntries returns the text below each heading that is a name in backticks.
func referenceEntries(t *testing.T, page string) map[string]string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repo, page)) //nolint:gosec // G304: a page of this repository
	require.NoError(t, err)
	entries := map[string]string{}
	for _, section := range regexp.MustCompile(`(?m)^#{2,3} `).Split(string(content), -1)[1:] {
		if name := regexp.MustCompile("^`([^`]+)`").FindStringSubmatch(section); name != nil {
			entries[name[1]] = section
		}
	}
	return entries
}

// addFields adds the paths of all fields below a type. It does not go into the types
// of Kubernetes. The value says if the field is one of the operator: those that a
// Kubernetes type brings along may have an entry, but don't need one.
func addFields(fields map[string]bool, path string, object reflect.Type) {
	for object.Kind() == reflect.Pointer || object.Kind() == reflect.Slice {
		object = object.Elem()
	}
	if object.Kind() != reflect.Struct || object.PkgPath() != reflect.TypeFor[locustv2.LocustTest]().PkgPath() {
		return
	}
	for field := range object.Fields() {
		name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if options == "inline" {
			for inherited := range field.Type.Fields() {
				inheritedName, _, _ := strings.Cut(inherited.Tag.Get("json"), ",")
				fields[path+"."+inheritedName] = false
			}
			continue
		}
		fields[path+"."+name] = true
		addFields(fields, path+"."+name, field.Type)
	}
}

// crdSchema returns the schema of v2 from the CRD.
func crdSchema(t *testing.T) map[string]any {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(repo, "config/crd/bases/locust.io_locusttests.yaml"))
	require.NoError(t, err)
	crd := map[string]any{}
	require.NoError(t, yaml.Unmarshal(content, &crd))
	versions, _, err := unstructured.NestedSlice(crd, "spec", "versions")
	require.NoError(t, err)
	for _, version := range versions {
		if version := version.(map[string]any); version["name"] == "v2" {
			schema, _, err := unstructured.NestedMap(version, "schema", "openAPIV3Schema")
			require.NoError(t, err)
			return schema
		}
	}
	require.Fail(t, "the CRD has no version v2")
	return nil
}

// crdFacts returns what the entry of a field has to say.
func crdFacts(t *testing.T, schema map[string]any, path string) []string {
	t.Helper()
	required := false
	for name := range strings.SplitSeq(path, ".") {
		if items, isList := schema["items"].(map[string]any); isList {
			schema = items
		}
		names, _ := schema["required"].([]any)
		required = slices.Contains(names, any(name))
		properties, _ := schema["properties"].(map[string]any)
		field, found := properties[name].(map[string]any)
		require.True(t, found, "the CRD has no %s of %s", name, path)
		schema = field
	}
	var facts []string
	if value, found := schema["default"]; found {
		facts = append(facts, fmt.Sprintf("default `%v`", value))
	} else if required && strings.HasPrefix(path, "spec.") {
		facts = append(facts, "Required.")
	}
	minimum, hasMinimum := schema["minimum"]
	maximum, hasMaximum := schema["maximum"]
	switch {
	case hasMinimum && hasMaximum:
		facts = append(facts, fmt.Sprintf("%v to %v.", minimum, maximum))
	case hasMinimum:
		facts = append(facts, fmt.Sprintf("At least %v.", minimum))
	case hasMaximum:
		facts = append(facts, fmt.Sprintf("At most %v.", maximum))
	}
	values, _ := schema["enum"].([]any)
	for _, value := range values {
		facts = append(facts, fmt.Sprintf("`%v`", value))
	}
	return facts
}
