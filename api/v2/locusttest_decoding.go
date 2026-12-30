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
	"bytes"
	stdjson "encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/json"
)

// Limits for a quantity that is written as text. Beyond them it means nothing,
// but reading or writing it can take more time and memory than there is.
const (
	maxQuantityLength   = 64
	maxQuantityExponent = 100
)

// maxSpecSize limits the length of all text in a spec plus entrySize for each field
// and list entry. The API server needs quadratic time to refuse a Job with many
// errors, and the operator waits for it. At the limit that is about a second.
const (
	maxSpecSize = 256_000
	entrySize   = 200
)

// decodingLarge is held while a large test is decoded. That takes about 40 times the
// memory of its JSON, so several at once could need more than the operator has.
var decodingLarge sync.Mutex

// UnmarshalJSON also accepts a test whose spec is too large, or whose spec or status
// cannot be decoded, and keeps the reason in DecodeError. The schema of the CRD lets
// such tests through, for example with the CPU limit "1e1.5". An error here would fail
// the list of all tests, so that the operator could not work on any of them.
func (lt *LocustTest) UnmarshalJSON(data []byte) error {
	type plain LocustTest // without this method

	var err error
	if hasCostlyNumber(data) || mayBeTooLarge(data) {
		decodingLarge.Lock()
		defer decodingLarge.Unlock()
		// Decode only what was checked: a key can be there twice
		data, err = checkedJSON(data)
	}
	if err == nil {
		if err = json.Unmarshal(data, (*plain)(lt)); err == nil {
			lt.DecodeError = ""
			return nil
		}
		// The error of a quantity does not say which one it is
		if _, named := checkedJSON(data); named != nil {
			err = named
		}
	}

	*lt = LocustTest{DecodeError: err.Error()}
	identity := struct {
		*metav1.TypeMeta
		*metav1.ObjectMeta `json:"metadata"`
	}{&lt.TypeMeta, &lt.ObjectMeta}
	if err := json.Unmarshal(data, &identity); err != nil {
		return err
	}
	status := struct {
		Status LocustTestStatus `json:"status"`
	}{}
	if json.Unmarshal(data, &status) == nil {
		lt.Status = status.Status
	} else {
		// It may have run already, and as a new test it would run again. As a running
		// one it only gets the result of its Jobs.
		lt.Status.Phase = PhaseRunning
	}
	return nil
}

// hasCostlyNumber reports whether the JSON contains text that would be a costly
// quantity. It is a quick check, because every test goes through it. The text can
// also be something else, such as a commit hash in a label.
func hasCostlyNumber(data []byte) bool {
	for {
		start := bytes.IndexAny(data, "+-.0123456789")
		if start < 0 {
			return false
		}
		rest := data[start:]
		data = bytes.TrimLeft(rest, "+-.0123456789eE")
		// A long number is costly with a suffix too, such as "k"
		if isCostly(string(rest[:len(rest)-len(data)])) {
			return true
		}
	}
}

func isCostly(quantity string) bool {
	if len(quantity) > maxQuantityLength {
		return true
	}
	e := strings.IndexAny(quantity, "eE")
	if e < 0 {
		return false
	}
	// An exponent that is no integer is an error, but not a costly one
	exponent, err := strconv.ParseInt(quantity[e+1:], 10, 64)
	return err == nil && (exponent > maxQuantityExponent || exponent < -maxQuantityExponent)
}

// mayBeTooLarge is a quick check too. No JSON has more entries than commas and
// opening brackets.
func mayBeTooLarge(data []byte) bool {
	entries := 0
	for _, separator := range []string{",", "{", "["} {
		entries += bytes.Count(data, []byte(separator))
	}
	return len(data)+entries*entrySize > maxSpecSize
}

func specSize(value any) int {
	size := 0
	switch value := value.(type) {
	case string:
		size = len(value)
	case []any:
		for _, item := range value {
			size += entrySize + specSize(item)
		}
	case map[string]any:
		for key, item := range value {
			size += entrySize + len(key) + specSize(item)
		}
	}
	return size
}

// checkedJSON returns the same object without duplicate keys. It returns an error if
// the spec is too large, or one that names the first quantity that cannot be used.
func checkedJSON(data []byte) ([]byte, error) {
	object := map[string]any{}
	decoder := stdjson.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil {
		return data, err
	}
	if size := specSize(object["spec"]); size > maxSpecSize {
		return data, fmt.Errorf("the spec is too large: its size is %d and the limit is %d, "+
			"where each field and each list entry adds %d to the length of the text", size, maxSpecSize, entrySize)
	}
	if err := checkQuantitiesOf("spec", reflect.TypeFor[LocustTestSpec](), object["spec"]); err != nil {
		return data, err
	}
	return stdjson.Marshal(object)
}

// checkQuantitiesOf walks through the value of a field and its type together,
// because only the type tells which text is a quantity.
func checkQuantitiesOf(path string, t reflect.Type, value any) error {
	switch kind := t.Kind(); {
	case t == reflect.TypeFor[resource.Quantity]():
		switch value := value.(type) {
		case string:
			return checkQuantity(path, strings.TrimSpace(value))
		case stdjson.Number:
			return checkQuantity(path, value.String())
		}
	case kind == reflect.Pointer:
		return checkQuantitiesOf(path, t.Elem(), value)
	case kind == reflect.Slice:
		items, _ := value.([]any)
		for i, item := range items {
			if err := checkQuantitiesOf(fmt.Sprintf("%s[%d]", path, i), t.Elem(), item); err != nil {
				return err
			}
		}
	case kind == reflect.Map:
		entries, _ := value.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(entries)) {
			if err := checkQuantitiesOf(path+"."+key, t.Elem(), entries[key]); err != nil {
				return err
			}
		}
	case kind == reflect.Struct:
		fields, _ := value.(map[string]any)
		for field := range t.Fields() {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			var err error
			if field.Anonymous && name == "" {
				err = checkQuantitiesOf(path, field.Type, value)
			} else if fieldValue, isSet := fields[name]; isSet {
				err = checkQuantitiesOf(path+"."+name, field.Type, fieldValue)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func checkQuantity(path, text string) error {
	if isCostly(text) {
		return fmt.Errorf("%s: the quantity is longer than %d characters or has an exponent above %d",
			path, maxQuantityLength, maxQuantityExponent)
	}
	if _, err := resource.ParseQuantity(text); err != nil {
		return fmt.Errorf("%s: %q is not a quantity", path, text)
	}
	return nil
}
