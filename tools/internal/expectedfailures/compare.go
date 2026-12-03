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
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// The standalone probe duplicates the small wire schema so its source can be built in older trees.
type envelope struct {
	Version int
	Cases   []observed
}

type observed struct {
	ID     string
	SHA256 string
	Lines  []int
}

type selected struct {
	fixture
	change string
}

func selectCases(base, candidate map[string]fixture) map[string]selected {
	cases := make(map[string]selected)
	for id, f := range base {
		record := selected{fixture: f}
		switch other, ok := candidate[id]; {
		case !ok:
			record.change = "Removed"
		case !bytes.Equal(f.source, other.source):
			record.change = "Edited"
		}

		cases[id] = record
	}

	for id, f := range candidate {
		if _, exists := cases[id]; !exists {
			cases[id] = selected{fixture: f, change: "New"}
		}
	}

	return cases
}

type caseResult struct {
	lines   map[int]bool
	invalid string
}

func decode(data []byte, cases map[string]selected) (map[string]caseResult, error) {
	var result envelope
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode probe result: %w", err)
	}

	if d.Decode(new(any)) != io.EOF || result.Version != 1 || len(result.Cases) != len(cases) {
		return nil, fmt.Errorf("invalid probe result envelope")
	}

	findings := make(map[string]caseResult)
	for _, r := range result.Cases {
		f, found := cases[r.ID]
		_, duplicate := findings[r.ID]
		if !found || duplicate || r.Lines == nil || r.SHA256 != f.digest() {
			return nil, fmt.Errorf("invalid or duplicate probe record for %q", r.ID)
		}

		allowed := make(map[int]bool)
		for _, site := range f.targets {
			allowed[site.line] = true
		}

		record := caseResult{lines: make(map[int]bool)}
		for _, line := range r.Lines {
			if !allowed[line] || record.lines[line] {
				record.invalid = fmt.Sprintf("unexpected or duplicate finding on line %d", line)
				break
			}

			record.lines[line] = true
		}

		findings[r.ID] = record
	}

	return findings, nil
}

type outcome struct {
	label                string
	before, after, total int
	gained, lost         []string
	failed               bool
}

func compare(c selected, base, candidate map[int]bool) outcome {
	o := outcome{total: len(c.targets)}
	for _, site := range c.targets {
		before := base[site.line] == site.wantFinding
		after := candidate[site.line] == site.wantFinding
		if before {
			o.before++
		}

		if after {
			o.after++
		}

		switch {
		case after && !before:
			o.gained = append(o.gained, strconv.Itoa(site.line))
		case before && !after:
			o.lost = append(o.lost, strconv.Itoa(site.line))
		}
	}

	switch {
	case c.change == "New" && o.before == 0 && o.after == 0:
		o.label = "Valid known failure"
	case c.change == "New":
		o.label, o.failed = "Invalid enrollment", true
		if o.after == o.total {
			o.label += "; use an ordinary regression test"
		}
	case len(o.lost) > 0 && len(o.gained) > 0:
		o.label, o.failed = "Mixed (includes regression)", true
	case len(o.lost) > 0:
		o.label, o.failed = "Regression", true
	case len(o.gained) > 0 && o.after == o.total:
		o.label = "Tracked reproduction now passes"
	case len(o.gained) > 0:
		o.label = "Partial improvement"
	case o.after == o.total:
		o.label = "Stale (already passing on base)"
	case o.after > 0:
		o.label = "Unchanged partial"
	default:
		o.label = "Unchanged known failure"
	}

	return o
}

func sortedIssueIDs(cases map[string]selected) []string {
	ids := slices.Collect(maps.Keys(cases))
	slices.SortFunc(ids, func(a, b string) int {
		na, ea := strconv.Atoi(strings.TrimPrefix(a, "issue"))
		nb, eb := strconv.Atoi(strings.TrimPrefix(b, "issue"))
		if ea == nil && eb == nil && na != nb {
			return cmp.Compare(na, nb)
		}
		return strings.Compare(a, b)
	})
	return ids
}

func report(cases map[string]selected, base, candidate map[string]caseResult) (string, bool) {
	var b strings.Builder
	b.WriteString("| Issue | Fixture | Expected sites: base → candidate | Verdict | Gained lines | Lost lines |\n| --- | --- | --- | --- | --- | --- |\n")
	failed := false
	for _, id := range sortedIssueIDs(cases) {
		c := cases[id]
		// IDs are validated by readCorpus; no analyzer-controlled text enters the summary.
		issue := strings.TrimPrefix(id, "issue")
		fmt.Fprintf(&b, "| [#%s](https://github.com/uber-go/nilaway/issues/%s) | %s | ", issue, issue, c.change)
		before, after := base[id], candidate[id]
		if before.invalid != "" || after.invalid != "" {
			var problems []string
			if before.invalid != "" {
				problems = append(problems, "base: "+before.invalid)
			}

			if after.invalid != "" {
				problems = append(problems, "candidate: "+after.invalid)
			}

			fmt.Fprintf(&b, "— | No verdict (%s) |  |  |\n", strings.Join(problems, "; "))
			failed = true
			continue
		}

		o := compare(c, before.lines, after.lines)
		fmt.Fprintf(&b, "%d/%d → %d/%d | %s | %s | %s |\n", o.before, o.total, o.after, o.total, o.label, strings.Join(o.gained, ", "), strings.Join(o.lost, ", "))
		// Frozen results say nothing about the replacement. Keep the evidence,
		// but do not report a green check for edits to tracked fixtures.
		failed = failed || o.failed || c.change == "Edited"
	}

	for _, c := range cases {
		if c.change == "Edited" {
			b.WriteString("\nEdits to tracked reproducers are not supported; the rows above use the frozen base fixtures. Revert the edits or ask a maintainer to review the replacement separately.\n")
			break
		}
	}

	return b.String(), failed
}
