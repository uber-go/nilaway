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

// Package main implements the expected-failure comparison CLI.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"go.uber.org/nilaway/tools/internal/expectedfailures"
)

func main() {
	base := flag.String("base", "", "base Git revision")
	candidate := flag.String("candidate", "", "candidate Git revision (merge SHA in PR mode)")
	head := flag.String("head", "", "PR head SHA (required in PR mode)")
	pr := flag.Bool("pr", false, "verify a pull request merge snapshot")
	flag.Parse()
	if (!*pr && (*base == "" || *candidate == "")) || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}

	failed, err := expectedfailures.Run(context.Background(), ".", *base, *candidate, *head, *pr, os.Stdout)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stdout, "**No comparison:** snapshot, corpus or analysis validation failed. See the command log.")
		fmt.Fprintf(os.Stderr, "expected-failures: %q\n", err)
		os.Exit(2)
	}

	if failed {
		os.Exit(1)
	}
}
