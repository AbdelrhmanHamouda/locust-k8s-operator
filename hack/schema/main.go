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

// Command schema writes the JSON schema of a LocustTest that editors and tools such as
// kubeconform use. It is made from the CRD, so run it after controller-gen, as
// "make manifests" does.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

const (
	crdFile    = "config/crd/bases/locust.io_locusttests.yaml"
	version    = "v2"
	schemaFile = "docs/schemas/locusttest-" + version + ".json"
	// Part of the public interface: people have it in their manifests and pipelines
	address = "https://abdelrhmanhamouda.github.io/locust-k8s-operator/schemas/locusttest-" + version + ".json"
)

// The CRD can't describe the metadata, and the API server doesn't need it to
const metadataSchema = `
type: object
anyOf:
- required: [name]
- required: [generateName]
additionalProperties: false
properties:
  name:
    type: string
    description: Name of the test. Its Jobs, pods and Service start with it, which leaves 56 characters.
    minLength: 1
    maxLength: 56
    pattern: ^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$
  generateName:
    type: string
    description: Start of the name, to which the API server adds five characters. Only for kubectl create.
    minLength: 1
    maxLength: 51
    pattern: ^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*-*$
  namespace: {type: string}
  labels: {type: object, additionalProperties: {type: string}}
  annotations: {type: object, additionalProperties: {type: string}}
`

type object = map[string]any

// A line break of the Go comment inside a paragraph. Editors would show each line as a
// paragraph of its own. Empty lines and lists with - or * stay.
var lineBreak = regexp.MustCompile(`([^\n])\n([^\n\s*-]|[*-]\S)`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	text, err := os.ReadFile(crdFile)
	if err != nil {
		return err
	}
	var crd struct {
		Spec struct {
			Group string
			Names struct{ Kind string }

			Versions []struct {
				Name   string
				Schema struct{ OpenAPIV3Schema object }
			}
		}
	}
	if err := yaml.Unmarshal(text, &crd); err != nil {
		return err
	}
	for _, v := range crd.Spec.Versions {
		if v.Name != version {
			continue
		}
		schema := v.Schema.OpenAPIV3Schema
		convert(schema)
		if err := complete(schema, crd.Spec.Group+"/"+version, crd.Spec.Names.Kind); err != nil {
			return err
		}

		out := &bytes.Buffer{}
		encoder := json.NewEncoder(out)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(schema); err != nil {
			return err
		}
		return os.WriteFile(schemaFile, out.Bytes(), 0o644) //nolint:gosec // G306: a page of the site
	}
	return fmt.Errorf("%s has no version %s", crdFile, version)
}

// convert turns a schema of the CRD into one that means the same outside Kubernetes.
func convert(schema object) {
	if description, found := schema["description"].(string); found {
		schema["description"] = lineBreak.ReplaceAllString(description, "$1 $2")
	}
	// anyOf next to x-kubernetes-int-or-string already allows both types
	for key := range schema {
		if strings.HasPrefix(key, "x-kubernetes-") {
			delete(schema, key)
		}
	}
	if format, _ := schema["format"].(string); strings.HasPrefix(format, "int") {
		delete(schema, "format") // int32 and int64 only exist in OpenAPI
	}

	properties, _ := schema["properties"].(object)
	for _, property := range properties {
		convert(property.(object))
	}
	// The API server fills in defaults before it checks what is missing
	if required, found := schema["required"].([]any); found {
		required = slices.DeleteFunc(required, func(name any) bool {
			_, hasDefault := properties[name.(string)].(object)["default"]
			return hasDefault
		})
		schema["required"] = required
		if len(required) == 0 {
			delete(schema, "required") // Draft 4 doesn't allow an empty list
		}
	}

	if items, found := schema["items"].(object); found {
		convert(items)
	}
	if values, found := schema["additionalProperties"].(object); found {
		convert(values)
	} else if schema["type"] == "object" {
		// The API server drops unknown fields, or refuses them if it is asked to
		schema["additionalProperties"] = false
	}
}

// complete adds what the API server knows without the CRD.
func complete(schema object, apiVersion, kind string) error {
	schema["$schema"] = "http://json-schema.org/draft-07/schema#"
	schema["$id"] = address
	schema["title"] = kind + " " + apiVersion
	schema["required"] = []string{"apiVersion", "kind", "metadata", "spec"}

	properties := schema["properties"].(object)
	properties["apiVersion"].(object)["enum"] = []string{apiVersion}
	properties["kind"].(object)["enum"] = []string{kind}

	metadata := object{}
	if err := yaml.Unmarshal([]byte(metadataSchema), &metadata); err != nil {
		return err
	}
	known := metadata["properties"].(object)
	for field := range reflect.TypeFor[metav1.ObjectMeta]().Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if known[name] == nil {
			known[name] = object{}
		}
	}
	properties["metadata"] = metadata
	return nil
}
