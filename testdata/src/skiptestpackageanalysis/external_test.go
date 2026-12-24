package skiptestpackageanalysis_test

func externalTest() {
	var p *int
	print(*p)
}

func ExternalTestIdentity(p *int) *int { return p }

//nolint:nilaway
func externalTestSuppression() {}
