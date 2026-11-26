package golang

import (
	"path/filepath"
	"testing"

	"github.com/nomad-software/bfg/compiler/internal/compilertest"
	"github.com/nomad-software/bfg/token"
)

var tools = []string{"go"}

func build(tokens []token.Token, dir string) string {
	src := newSource(tokens)
	src.writeFile(filepath.Join(dir, "bfg.go"))
	src.compile(filepath.Join(dir, "bfg"))
	return src.exe
}

func TestCompiling(t *testing.T) {
	compilertest.Test(t, build, tools...)
}

func BenchmarkMandelbrot(b *testing.B) {
	compilertest.Benchmark(b, "mandelbrot.bf", build, tools...)
}

func BenchmarkLong(b *testing.B) {
	compilertest.Benchmark(b, "long.bf", build, tools...)
}

func BenchmarkHanoi(b *testing.B) {
	compilertest.Benchmark(b, "hanoi.bf", build, tools...)
}

func Benchmark99Bottles(b *testing.B) {
	compilertest.Benchmark(b, "99bottles.bf", build, tools...)
}

func BenchmarkTwinkle(b *testing.B) {
	compilertest.Benchmark(b, "twinkle.bf", build, tools...)
}

func BenchmarkSierpinski(b *testing.B) {
	compilertest.Benchmark(b, "sierpinski.bf", build, tools...)
}
