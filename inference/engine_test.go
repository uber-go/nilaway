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

package inference

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNilSourceIDGrowsLinearlyWithChainDepth guards against quadratic memory
// use when deduplicating nil sources. nilSourceID already visits every link.
// Calling TrueBecauseDeepConstraint.String() at each link would recursively
// render the rest of the chain, encoding B twice and C three times in A -> B -> C.
// End-to-end tests would miss this because the diagnostics would stay the same.
func TestNilSourceIDGrowsLinearlyWithChainDepth(t *testing.T) {
	t.Parallel()

	// Each identical link should add exactly as many bytes as the first.
	const depth = 500
	var exp ExplainedBool = TrueBecauseAnnotation{}
	base := len(nilSourceID(exp))
	exp = TrueBecauseDeepConstraint{DeeperExplanation: exp}
	step := len(nilSourceID(exp)) - base
	require.Positive(t, step)

	for range depth - 1 {
		exp = TrueBecauseDeepConstraint{DeeperExplanation: exp}
	}
	require.Equal(t, base+depth*step, len(nilSourceID(exp)))
}
