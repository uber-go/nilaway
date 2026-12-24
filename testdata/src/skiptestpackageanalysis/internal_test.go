package skiptestpackageanalysis

func internalTest() {
	var p *int
	print(*p)
}

func InternalTestIdentity(p *int) *int { return p }

//nolint:nilaway
func internalTestSuppression() {}
