//  Copyright (c) 2024 Uber Technologies, Inc.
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

// Package abnormalflow checks code patterns with abnormal control flows (e.g., panic, log.Fatal
// etc.) that may lead to program terminations (such that any subsequent potential nil panics
// will not happen).
package abnormalflow

import (
	"errors"
	"log"
	"os"
	"runtime"
	"testing"

	"stubs/go.uber.org/zap"
)

type testReporter struct{ *testing.T }

// Fatal shadows testing.T's promoted method and returns after reporting the error.
func (r testReporter) Fatal(args ...any) { r.Error(args...) }

// The receiver and arguments are evaluated before a call terminates execution.
func testTerminatingCall(msg string, t *testing.T, tb testing.TB) {
	var p *int
	switch msg {
	case "panic":
		panic(*p) //want "unassigned variable `p` dereferenced"
	case "os.Exit":
		os.Exit(*p) //want "unassigned variable `p` dereferenced"
	case "log.Fatal":
		log.Fatal(*p) //want "unassigned variable `p` dereferenced"
	case "testing.T.Fatal":
		t.Fatal(*p) //want "unassigned variable `p` dereferenced"
	case "testing.TB.Fatal":
		tb.Fatal(*p) //want "unassigned variable `p` dereferenced"
	case "testing.TB.Fatal before return":
		tb.Fatal(*p) //want "unassigned variable `p` dereferenced"
		print(*p)
		return // Give this block no successors even before preprocessing.
	case "nil receiver":
		var reporter testing.TB
		reporter.Fatal("stop") //want "unassigned variable `reporter` called `Fatal"
	}
	print("done")
}

func testDirectDereference(msg string, t *testing.T, b *testing.B, f *testing.F, tb testing.TB) {
	var nilable *int
	switch msg {
	case "print":
		print("123")
		print(*nilable) //want "unassigned variable `nilable` dereferenced"
	case "panic":
		panic("foo")
		print(*nilable)
	case "log.Fatal":
		log.Fatal("foo")
		print(*nilable)
	case "log.Fatalf":
		log.Fatalf("foo")
		print(*nilable)
	case "log.Fatalln":
		log.Fatalln("foo")
		print(*nilable)
	case "log.Print":
		log.Print("foo")
		print(*nilable) //want "unassigned variable `nilable` dereferenced"
	case "os.Exit":
		os.Exit(1)
		print(*nilable)
	case "runtime.Goexit":
		runtime.Goexit()
		print(*nilable)
	case "testing.T.Fatal":
		t.Fatal("foo")
		print(*nilable)
	case "testing.T.Error":
		t.Error("foo")
		print(*nilable) //want "unassigned variable `nilable` dereferenced"
	case "testReporter.Fatal":
		// testReporter.Fatal shadows Fatal on the embedded *testing.T.
		// It calls Error and returns, so the dereference is reachable.
		testReporter{t}.Fatal("foo")
		print(*nilable) //want "unassigned variable `nilable` dereferenced"
	case "testReporter.Fatalf":
		// Fatalf is still promoted from *testing.common through *testing.T.
		testReporter{t}.Fatalf("foo")
		print(*nilable)
	case "testing.T.Fatalf":
		t.Fatalf("foo")
		print(*nilable)
	case "testing.T.SkipNow":
		t.SkipNow()
		print(*nilable)
	case "testing.T.Skip":
		t.Skip()
		print(*nilable)
	case "testing.T.Skipf":
		t.Skipf("msg")
		print(*nilable)
	case "testing.B.Fatal":
		b.Fatal("foo")
		print(*nilable)
	case "testing.B.Fatalf":
		b.Fatalf("foo")
		print(*nilable)
	case "testing.B.SkipNow":
		b.SkipNow()
		print(*nilable)
	case "testing.B.Skip":
		b.Skip()
		print(*nilable)
	case "testing.B.Skipf":
		b.Skipf("msg")
		print(*nilable)
	case "testing.TB.Fatal":
		tb.Fatal("foo")
		print(*nilable)
	case "testing.TB.Fatalf":
		tb.Fatalf("foo")
		print(*nilable)
	case "testing.TB.SkipNow":
		tb.SkipNow()
		print(*nilable)
	case "testing.TB.Skip":
		tb.Skip()
		print(*nilable)
	case "testing.TB.Skipf":
		tb.Skipf("msg")
		print(*nilable)
	case "testing.F.Fatal":
		f.Fatal("foo")
		print(*nilable)
	case "testing.F.Fatalf":
		f.Fatalf("foo")
		print(*nilable)
	case "testing.F.SkipNow":
		f.SkipNow()
		print(*nilable)
	case "testing.F.Skip":
		f.Skip()
		print(*nilable)
	case "testing.F.Skipf":
		f.Skipf("msg")
		print(*nilable)
	case "zap.Logger.Fatal":
		logger, _ := zap.NewProduction()
		logger.Fatal("foo")
		print(*nilable)
	case "zap.SugaredLogger.Fatal":
		logger, _ := zap.NewProduction()
		logger.Sugared().Fatal("foo")
		print(*nilable)
	case "zap.SugaredLogger.Fatalf":
		logger, _ := zap.NewProduction()
		logger.Sugared().Fatalf("msg %s", "foo")
		print(*nilable)
	case "zap.SugaredLogger.Fatalln":
		logger, _ := zap.NewProduction()
		logger.Sugared().Fatalln("foo")
		print(*nilable)
	case "zap.SugaredLogger.Fatalw":
		logger, _ := zap.NewProduction()
		logger.Sugared().Fatalw("msg", "error", "foo")
		print(*nilable)
	}
}

// A terminating call makes only the statements after it unreachable.
func testBeforeTermination(msg string, t *testing.T) {
	var p *int
	switch msg {
	case "panic":
		print(*p) //want "unassigned variable `p` dereferenced"
		panic("stop")
	case "runtime.Goexit":
		print(*p) //want "unassigned variable `p` dereferenced"
		runtime.Goexit()
	case "os.Exit":
		print(*p) //want "unassigned variable `p` dereferenced"
		os.Exit(1)
	case "log.Fatal":
		print(*p) //want "unassigned variable `p` dereferenced"
		log.Fatal("stop")
	case "testing.T.Fatal":
		print(*p) //want "unassigned variable `p` dereferenced"
		t.Fatal("stop")
	}
	print("done")
}

// Both branches terminate. Backpropagation must still reach their predecessor.
func testBeforeTerminatingBranches(stop bool, tb testing.TB) {
	var p *int
	print(*p) //want "unassigned variable `p` dereferenced"
	if stop {
		tb.Fatal("stop")
	} else {
		tb.Skip("skip")
	}
}

func errReturn(a bool) (*int, error) {
	i := 42
	if a {
		return &i, nil
	}
	return nil, errors.New("some error")
}

func testErrReturn(msg string, val bool, t *testing.T, b *testing.B, f *testing.F, tb testing.TB) {
	ptr, err := errReturn(val)
	switch msg {
	case "print":
		if err != nil {
			print(err)
		}
		print(*ptr) //want "dereferenced"
	case "print_and_return":
		if err != nil {
			print(err)
			return
		}
		print(*ptr)
	case "panic":
		if err != nil {
			panic(err)
		}
		print(*ptr)
	case "log.Fatal":
		if err != nil {
			log.Fatal(err)
		}
		print(*ptr)
	case "log.Fatalf":
		if err != nil {
			log.Fatalf("msg %s", err)
		}
		print(*ptr)
	case "log.Fatalln":
		if err != nil {
			log.Fatalln(err)
		}
		print(*ptr)
	case "os.Exit":
		if err != nil {
			os.Exit(1)
		}
		print(*ptr)
	case "runtime.Goexit":
		if err != nil {
			runtime.Goexit()
		}
		print(*ptr)
	case "testing.T.Fatal":
		if err != nil {
			t.Fatal(err)
		}
		print(*ptr)
	case "testing.T.Fatalf":
		if err != nil {
			t.Fatalf("msg %s", err)
		}
		print(*ptr)
	case "testing.T.SkipNow":
		if err != nil {
			t.SkipNow()
		}
		print(*ptr)
	case "testing.T.Skip":
		if err != nil {
			t.Skip(err)
		}
		print(*ptr)
	case "testing.T.Skipf":
		if err != nil {
			t.Skipf("msg %s", err)
		}
		print(*ptr)
	case "testing.B.Fatal":
		if err != nil {
			b.Fatal(err)
		}
		print(*ptr)
	case "testing.B.Fatalf":
		if err != nil {
			b.Fatalf("msg %s", err)
		}
		print(*ptr)
	case "testing.B.SkipNow":
		if err != nil {
			b.SkipNow()
		}
		print(*ptr)
	case "testing.B.Skip":
		if err != nil {
			b.Skip(err)
		}
		print(*ptr)
	case "testing.B.Skipf":
		if err != nil {
			b.Skipf("msg %s", err)
		}
		print(*ptr)
	case "testing.F.Fatal":
		if err != nil {
			f.Fatal(err)
		}
		print(*ptr)
	case "testing.F.Fatalf":
		if err != nil {
			f.Fatalf("msg %s", err)
		}
		print(*ptr)
	case "testing.F.SkipNow":
		if err != nil {
			f.SkipNow()
		}
		print(*ptr)
	case "testing.F.Skip":
		if err != nil {
			f.Skip(err)
		}
		print(*ptr)
	case "testing.F.Skipf":
		if err != nil {
			f.Skipf("msg %s", err)
		}
		print(*ptr)
	case "testing.TB.Fatal":
		if err != nil {
			tb.Fatal(err)
		}
		print(*ptr)
	case "testing.TB.Fatalf":
		if err != nil {
			tb.Fatalf("msg %s", err)
		}
		print(*ptr)
	case "testing.TB.SkipNow":
		if err != nil {
			tb.SkipNow()
		}
		print(*ptr)
	case "testing.TB.Skip":
		if err != nil {
			tb.Skip(err)
		}
		print(*ptr)
	case "testing.TB.Skipf":
		if err != nil {
			tb.Skipf("msg %s", err)
		}
		print(*ptr)
	case "zap.Logger.Fatal":
		if err != nil {
			logger, _ := zap.NewProduction()
			logger.Fatal("error")
		}
		print(*ptr)
	case "zap.SugaredLogger.Fatal":
		if err != nil {
			logger, _ := zap.NewProduction()
			logger.Sugared().Fatal(err)
		}
		print(*ptr)
	case "zap.SugaredLogger.Fatalf":
		if err != nil {
			logger, _ := zap.NewProduction()
			logger.Sugared().Fatalf("msg %s", err)
		}
		print(*ptr)
	case "zap.SugaredLogger.Fatalln":
		if err != nil {
			logger, _ := zap.NewProduction()
			logger.Sugared().Fatalln(err)
		}
		print(*ptr)
	case "zap.SugaredLogger.Fatalw":
		if err != nil {
			logger, _ := zap.NewProduction()
			logger.Sugared().Fatalw("msg", "error", err)
		}
		print(*ptr)
	}
}
