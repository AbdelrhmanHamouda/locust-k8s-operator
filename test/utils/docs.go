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

package utils

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var fence = regexp.MustCompile("(?ms)^ *```(\\w+)[^\n]*\n(.*?)^ *```$")

// CodeBlock is a fenced block of a page in the docs.
type CodeBlock struct {
	Line           int
	Language, Text string
}

// CodeBlocks returns the fenced blocks of a page.
func CodeBlocks(path string) ([]CodeBlock, error) {
	page, err := os.ReadFile(path) //nolint:gosec // G304: a page of this repository
	if err != nil {
		return nil, err
	}
	var blocks []CodeBlock
	for _, m := range fence.FindAllSubmatchIndex(page, -1) {
		blocks = append(blocks, CodeBlock{
			Line:     1 + strings.Count(string(page[:m[4]]), "\n"),
			Language: string(page[m[2]:m[3]]),
			Text:     string(page[m[4]:m[5]]),
		})
	}
	return blocks, nil
}

// FindCodeBlock returns the first block of a page that contains a text.
func FindCodeBlock(path, contains string) (string, error) {
	blocks, err := CodeBlocks(path)
	if err != nil {
		return "", err
	}
	for _, block := range blocks {
		if strings.Contains(block.Text, contains) {
			return block.Text, nil
		}
	}
	return "", fmt.Errorf("%s has no code block with %q any more, adapt the test that uses it", path, contains)
}
