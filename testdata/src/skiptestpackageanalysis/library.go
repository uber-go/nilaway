// Package skiptestpackageanalysis exercises analysis of library and test variants.
package skiptestpackageanalysis

func library() {
	var p *int
	print(*p)
}

func LibraryIdentity(p *int) *int { return p }

//nolint:nilaway
func librarySuppression() {}
