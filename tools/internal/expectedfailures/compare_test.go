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
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const validFixture = `package issue7
func f(p *int) { _ = *p } // xfail:fn
func g(p *int) { _ = *p } // xfail:fp
`

func TestParseFixture(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, source, wantError string }{
		{"valid", validFixture, ""},
		{"syntax", validFixture + " func {", "expected"},
		{"wrong package", strings.Replace(validFixture, "issue7", "issue8", 1), "expected package"},
		{"imports", strings.Replace(validFixture, "package issue7", "package issue7\nimport \"fmt\"", 1), "expected package"},
		{"missing targets", "package issue7\n", "target lines"},
		{"unknown marker", strings.Replace(validFixture, "xfail:fp", "xfail:unknown", 1), "invalid xfail marker"},
		{"standalone marker", validFixture + "// xfail:fn\n", "invalid xfail marker"},
		{"line directive", "//line fake.go:6\n" + validFixture, "line directives"},
		{"build tag", "//go:build linux\n\n" + validFixture, "build constraints"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := parseFixture("issue7", []byte(tt.source))
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}

			require.NoError(t, err)
			require.Equal(t, []target{{2, true}, {3, false}}, result.targets)
		})
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	f, err := parseFixture("issue7", []byte(validFixture))
	require.NoError(t, err)
	// Sites 2 and 3 are a false negative and false positive respectively.
	bad, fixed := map[int]bool{3: true}, map[int]bool{2: true}
	first, second := map[int]bool{2: true, 3: true}, map[int]bool{}
	for _, tt := range []struct {
		label           string
		base, candidate map[int]bool
		change          string
		failed          bool
	}{
		{"Unchanged known failure", bad, bad, "", false},
		{"Tracked reproduction now passes", bad, fixed, "Removed", false},
		{"Partial improvement", bad, first, "Edited", false},
		{"Unchanged partial", first, first, "", false},
		{"Stale (already passing on base)", fixed, fixed, "", false},
		{"Mixed (includes regression)", first, second, "", true},
		{"Regression", fixed, bad, "", true},
		{"Valid known failure", bad, bad, "New", false},
		{"Invalid enrollment; use an ordinary regression test", bad, fixed, "New", true},
		{"Invalid enrollment", bad, first, "New", true},
		{"Invalid enrollment", fixed, bad, "New", true},
	} {
		t.Run(tt.label, func(t *testing.T) {
			t.Parallel()
			result := compare(selected{fixture: f, change: tt.change}, tt.base, tt.candidate)
			require.Equal(t, tt.label, result.label)
			require.Equal(t, tt.failed, result.failed)
		})
	}
}

func TestSelectCases(t *testing.T) {
	t.Parallel()
	original, edited := fixture{source: []byte("original")}, fixture{source: []byte("edited")}
	cases := selectCases(map[string]fixture{"issue7": original, "issue8": original}, map[string]fixture{"issue7": edited, "issue9": edited})
	require.Equal(t, map[string]selected{
		"issue7": {fixture: original, change: "Edited"}, "issue8": {fixture: original, change: "Removed"}, "issue9": {fixture: edited, change: "New"},
	}, cases)
}

func TestDecode(t *testing.T) {
	t.Parallel()
	f, err := parseFixture("issue7", []byte(validFixture))
	require.NoError(t, err)
	cases := map[string]selected{"issue7": {fixture: f}}
	for _, tt := range []struct {
		name, id, sha string
		lines         []int
		valid         bool
	}{
		{"empty findings", "issue7", f.digest(), []int{}, true},
		{"target finding", "issue7", f.digest(), []int{2}, true},
		{"missing findings", "issue7", f.digest(), nil, false},
		{"wrong package", "issue8", f.digest(), []int{}, false},
		{"wrong bytes", "issue7", "other", []int{}, false},
		{"off target", "issue7", f.digest(), []int{1}, false},
		{"duplicate findings", "issue7", f.digest(), []int{2, 2}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := json.Marshal(envelope{1, []observed{{tt.id, tt.sha, tt.lines}}})
			require.NoError(t, err)
			result, err := decode(data, cases)
			if !tt.valid {
				require.Error(t, err)
				return
			}

			require.NoError(t, err)
			require.Len(t, result[tt.id], len(tt.lines))
			for _, line := range tt.lines {
				require.True(t, result[tt.id][line])
			}
		})
	}

	for _, data := range []string{"", "{", `{"Version":1,"Cases":[]}`, `{"Version":2,"Cases":[]}`, `{"Version":1,"Cases":[]} {}`} {
		_, err := decode([]byte(data), cases)
		require.Error(t, err)
	}

	r := observed{"issue7", f.digest(), []int{}}
	data, err := json.Marshal(envelope{1, []observed{r, r}})
	require.NoError(t, err)
	_, err = decode(data, map[string]selected{"issue7": {fixture: f}, "issue8": {fixture: f}})
	require.ErrorContains(t, err, "duplicate")
}
