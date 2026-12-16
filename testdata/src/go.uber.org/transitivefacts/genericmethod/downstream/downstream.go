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

//go:build go1.27

// Package downstream imports middle, whose exported API mentions an instantiation of a generic
// type with a generic method. Analyzing middle used to recurse until the stack overflowed while
// collecting the upstream facts to forward, crashing the whole analysis (see
// primitivizer.upstreamAPISurface). This test checks that the analysis now terminates.
//
// NilAway does not support generics yet (see the generics test package), so the dereference below
// is not reported.
package downstream

import "go.uber.org/transitivefacts/genericmethod/middle"

func useGet() string {
	return *middle.ID("x").Get()
}
