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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/test/utils"
)

// The site doesn't have Mermaid. overrides/partials/diagrams.html replaces the source of
// each diagram with its drawing, if the file of the drawing has exactly the same source.
func TestDiagramsAreDrawn(t *testing.T) {
	const partials = repo + "/overrides/partials/"
	macro, err := os.ReadFile(partials + "diagrams.html")
	require.NoError(t, err)
	list := regexp.MustCompile(`for name in \[(.*)\]`).FindStringSubmatch(string(macro))
	require.NotNil(t, list)
	drawn := map[string]string{}
	for _, name := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(list[1], -1) {
		file, err := os.ReadFile(partials + "diagrams/" + name[1] + ".html") //nolint:gosec // G703: a file of this repository
		require.NoError(t, err)
		source, drawing, _ := strings.Cut(string(file), "</pre>")
		assert.Contains(t, drawing, "<svg", name[1])
		drawn[source] = name[1]
	}

	// As the highlighter writes them
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	require.NoError(t, filepath.WalkDir(repo+"/docs", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".md" {
			return err
		}
		blocks, err := utils.CodeBlocks(path)
		for _, block := range blocks {
			if block.Language != "mermaid" {
				continue
			}
			source := `<pre class="mermaid"><code>` + escape.Replace(strings.TrimSuffix(block.Text, "\n")) + "</code>"
			assert.Contains(t, drawn, source, "%s:%d: the diagram has no drawing in %sdiagrams", path, block.Line, partials)
		}
		return err
	}))
}
