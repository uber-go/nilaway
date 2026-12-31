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

package assertiontree

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"go.uber.org/nilaway/util/typeshelper"
)

// mapAliasIndex caches, per function, the variables that are guaranteed to denote the same map.
// It is a pointer so that every copy of the FunctionContext shares the computed result.
type mapAliasIndex struct {
	// groups maps each map variable that has at least one alias to the other variables that
	// denote the same map, including the variable itself.
	groups map[*types.Var][]*types.Var
}

// mapAliases returns the group of variables that denote the same map as the variable v, including
// v itself, or just v when it has no known alias. The result is computed on first use.
//
// Two variables are grouped only when their aliasing holds for the whole function: each of them
// is a map variable that is written only by its declaration (a parameter, the receiver, or a local
// declared outside any loop, never written again, address not taken, and not assigned in a nested
// function literal or range clause), and one of them is declared as the other, e.g. `n := m`. Under
// those conditions neither variable can ever be rebound, so whenever both are in scope they refer
// to the same underlying map. Reassigning either variable, or aliasing through a field, index,
// pointer, or function call, does not form a group: those cases lose a diagnostic rather than risk
// reporting one from a removal that may not have been of the same map.
func (fc *FunctionContext) mapAliases(v *types.Var) []*types.Var {
	idx := fc.mapAliasIndex
	if idx.groups == nil {
		idx.groups = computeMapAliasGroups(fc)
	}
	if group, ok := idx.groups[v]; ok {
		return group
	}
	return []*types.Var{v}
}

// computeMapAliasGroups builds the map variables' alias groups by scanning the function body for
// declarations of a map variable initialised from another map variable (see mapAliases).
func computeMapAliasGroups(fc *FunctionContext) map[*types.Var][]*types.Var {
	groups := make(map[*types.Var][]*types.Var)
	var body *ast.BlockStmt
	if fc.funcLit != nil {
		body = fc.funcLit.Body
	} else if fc.funcDecl != nil {
		body = fc.funcDecl.Body
	}
	if body == nil {
		return groups
	}
	info := fc.pass.TypesInfo
	unchanged := fc.localVars().unchanged

	parent := make(map[*types.Var]*types.Var)
	var find func(*types.Var) *types.Var
	find = func(v *types.Var) *types.Var {
		if root, ok := parent[v]; ok && root != v {
			root = find(root)
			parent[v] = root
			return root
		}
		parent[v] = v
		return v
	}
	union := func(a, b *types.Var) {
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[ra] = rb
		}
	}

	aliasable := func(v types.Object) (*types.Var, bool) {
		variable, ok := v.(*types.Var)
		if !ok {
			return nil, false
		}
		if _, ok := unchanged[variable]; !ok {
			return nil, false
		}
		if !typeshelper.IsDeeplyType[*types.Map](variable.Type()) {
			return nil, false
		}
		return variable, true
	}

	// record adds an alias edge if lhs declares a map variable initialised from the map variable
	// referred to by rhs.
	record := func(lhs, rhs ast.Expr) {
		lhsIdent, ok := ast.Unparen(lhs).(*ast.Ident)
		if !ok {
			return
		}
		lhsVar, ok := aliasable(info.Defs[lhsIdent])
		if !ok {
			return
		}
		rhsIdent, ok := ast.Unparen(rhs).(*ast.Ident)
		if !ok {
			return
		}
		rhsVar, ok := aliasable(info.Uses[rhsIdent])
		if !ok || rhsVar == lhsVar {
			return
		}
		find(lhsVar)
		find(rhsVar)
		union(lhsVar, rhsVar)
	}

	ast.Inspect(body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			if node.Tok != token.DEFINE || len(node.Lhs) != len(node.Rhs) {
				return true
			}
			for i := range node.Lhs {
				record(node.Lhs[i], node.Rhs[i])
			}
		case *ast.ValueSpec:
			if len(node.Names) != len(node.Values) {
				return true
			}
			for i := range node.Names {
				record(node.Names[i], node.Values[i])
			}
		}
		return true
	})

	// Collect the roots and their members first, then build the lookup map, so that the range
	// never observes keys added during the loop.
	membersByRoot := make(map[*types.Var][]*types.Var)
	for v := range parent {
		root := find(v)
		membersByRoot[root] = append(membersByRoot[root], v)
	}
	// Drop self-only groups so that the common case of no aliases allocates nothing extra.
	for _, members := range membersByRoot {
		if len(members) < 2 {
			continue
		}
		group := append([]*types.Var(nil), members...)
		// Sort by declaration position so that the order of the visited paths, and thus of the
		// triggers they produce, does not depend on map iteration order.
		slices.SortFunc(group, func(a, b *types.Var) int { return cmp.Compare(a.Pos(), b.Pos()) })
		// Store every member under its own key for constant-time lookup.
		for _, member := range group {
			groups[member] = group
		}
	}
	return groups
}
