//  Copyright (c) 2026 Uber Technologies, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package expectedfailures

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommentWorkflowParsesReportFormat(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", "expected-failures-comment.yml"))
	require.NoError(t, err)
	workflow := strings.ReplaceAll(string(raw), "\r\n", "\n")

	extract := func(pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern).FindStringSubmatch(workflow)
		require.Len(t, m, 2, "pattern %q not found in comment workflow", pattern)
		return m[1]
	}

	jsToRE2 := func(expr string) string {
		return strings.ReplaceAll(expr, `\/`, `/`)
	}

	snapshotRE := regexp.MustCompile("(?m)" + jsToRE2(extract(`report\.match\(/([^\n]+)/m\)`)))
	header := extract(`const header = '([^']+)';`)
	separator := extract(`lines\[start \+ 1\] === '([^']+)'`)
	verdictRE := regexp.MustCompile(jsToRE2(extract(`const verdict = /([^\n]+)/;`)))
	rowExpr := jsToRE2(extract(`const row = /([^\n]+)/;`))
	// Go's RE2 lacks backreferences; expand \1 and assert equality on the matched groups below.
	require.Contains(t, rowExpr, `\1`)
	rowRE := regexp.MustCompile(strings.Replace(rowExpr, `\1`, `([1-9]\d{0,8})`, 1))

	sha := strings.Repeat("a", 40)
	var prOut bytes.Buffer
	_, _ = Run(t.Context(), t.TempDir(), sha, sha, sha, true, &prOut)
	require.Regexp(t, snapshotRE, prOut.String())
	require.Contains(t, workflow, "No tracked reproducers; no comparison.")

	f, err := parseFixture("issue7", []byte(validFixture))
	require.NoError(t, err)
	bad, fixed := map[int]bool{3: true}, map[int]bool{2: true}
	first, second := map[int]bool{2: true, 3: true}, map[int]bool{}

	cases := map[string]selected{
		"issue1":  {fixture: f},
		"issue2":  {fixture: f, change: "New"},
		"issue3":  {fixture: f, change: "New"},
		"issue4":  {fixture: f, change: "New"},
		"issue5":  {fixture: f, change: "Removed"},
		"issue6":  {fixture: f},
		"issue7":  {fixture: f},
		"issue8":  {fixture: f},
		"issue9":  {fixture: f},
		"issue10": {fixture: f},
		"issue11": {fixture: f, change: "Edited"},
		"issue12": {fixture: f},
		"issue13": {fixture: f},
		"issue14": {fixture: f},
	}
	base := map[string]caseResult{
		"issue1":  {lines: bad},
		"issue2":  {lines: bad},
		"issue3":  {lines: bad},
		"issue4":  {lines: bad},
		"issue5":  {lines: bad},
		"issue6":  {lines: bad},
		"issue7":  {lines: first},
		"issue8":  {lines: fixed},
		"issue9":  {lines: fixed},
		"issue10": {lines: first},
		"issue11": {lines: bad},
		"issue12": {invalid: "unexpected or duplicate finding on line 1"},
		"issue13": {lines: bad},
		"issue14": {invalid: "unexpected or duplicate finding on line 1"},
	}
	candidate := map[string]caseResult{
		"issue1":  {lines: bad},
		"issue2":  {lines: bad},
		"issue3":  {lines: first},
		"issue4":  {lines: fixed},
		"issue5":  {lines: fixed},
		"issue6":  {lines: first},
		"issue7":  {lines: first},
		"issue8":  {lines: fixed},
		"issue9":  {lines: bad},
		"issue10": {lines: second},
		"issue11": {lines: bad},
		"issue12": {lines: bad},
		"issue13": {invalid: "unexpected or duplicate finding on line 2"},
		"issue14": {invalid: "unexpected or duplicate finding on line 2"},
	}

	summary, failed := report(cases, base, candidate)
	require.True(t, failed)

	lines := strings.Split(strings.TrimRight(summary, "\n"), "\n")
	require.GreaterOrEqual(t, len(lines), 3)
	require.Equal(t, header, lines[0])
	require.Equal(t, separator, lines[1])

	tableBody := strings.SplitN(strings.Join(lines[2:], "\n"), "\n\n", 2)[0]
	rows := strings.Split(tableBody, "\n")
	require.Len(t, rows, len(cases))

	for _, line := range rows {
		m := rowRE.FindStringSubmatch(line)
		require.NotNil(t, m, "row did not match workflow regex: %q", line)
		require.Equal(t, m[1], m[2], "issue IDs in link must match: %q", line)
		require.Regexp(t, verdictRE, m[5], "verdict did not match workflow regex: %q", line)
	}
}
