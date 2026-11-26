// Package compilertest contains the tests and benchmarks shared by all of the
// compilers.
package compilertest

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nomad-software/bfg/evaluator"
	"github.com/nomad-software/bfg/lexer"
	"github.com/nomad-software/bfg/token"
)

// Builder compiles tokens into an executable placed in the passed directory
// and returns its path.
type Builder func(tokens []token.Token, dir string) string

// Lex reads and lexes one of the example programs.
func lex(tb testing.TB, name string) []token.Token {
	tb.Helper()

	program, err := os.ReadFile(filepath.Join("..", "..", "programs", name))
	if err != nil {
		tb.Fatal(err)
	}

	return lexer.New(program).Tokens
}

// Require skips the test or benchmark if any of the tools are not installed.
func require(tb testing.TB, tools []string) {
	tb.Helper()

	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			tb.Skipf("%s is not installed", tool)
		}
	}
}

// Benchmark measures the time taken to run a compiled example program. The
// time taken to compile it is not included.
func Benchmark(b *testing.B, name string, build Builder, tools ...string) {
	require(b, tools)

	tokens := lex(b, name)
	exe := build(tokens, b.TempDir())

	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		cmd := exec.Command(exe)
		cmd.Stdout = io.Discard

		if err := cmd.Run(); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

// Test checks that compiled example programs produce the same output as the
// evaluator.
func Test(t *testing.T, build Builder, tools ...string) {
	require(t, tools)

	tests := []struct {
		name  string
		input string
	}{
		{"helloworld.bf", ""},
		{"squares.bf", ""},
		{"sierpinski.bf", ""},
		{"99bottles.bf", ""},
		{"twinkle.bf", ""},
		{"rot13.bf", "Hello World!\n"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tokens := lex(t, test.name)

			var expected bytes.Buffer
			output := bufio.NewWriter(&expected)
			evaluator.Evaluate(tokens, bufio.NewReader(strings.NewReader(test.input)), output)
			output.Flush()

			var actual bytes.Buffer
			cmd := exec.Command(build(tokens, t.TempDir()))
			cmd.Stdin = strings.NewReader(test.input)
			cmd.Stdout = &actual

			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(expected.Bytes(), actual.Bytes()) {
				t.Errorf("expected %q, actual %q", expected.String(), actual.String())
			}
		})
	}
}
