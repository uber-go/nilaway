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

package issue122

// https://github.com/uber-go/nilaway/issues/122
// The zero value of the observer interface is nil in the returned selector.
type context interface{ done() <-chan struct{} }

type order struct{}

type observer interface{ observe(context, *order) error }

type selector struct{ observer observer }

func newSelector() *selector { return &selector{} }

func (s *selector) handle(ctx context, req *order) error {
	return s.observer.observe(ctx, req) // xfail:fn
}

func useSelector() { _ = newSelector().handle(nil, nil) }
