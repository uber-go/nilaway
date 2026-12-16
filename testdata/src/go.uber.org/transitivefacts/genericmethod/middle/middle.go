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

// Package middle exposes an instantiation of the generic upstream.Optional, and says nothing
// itself about the nilability of its methods.
package middle

import "go.uber.org/transitivefacts/genericmethod/upstream"

// ID exposes upstream.Optional[string] as a function result.
func ID(s string) upstream.Optional[string] {
	return upstream.Of(s)
}
