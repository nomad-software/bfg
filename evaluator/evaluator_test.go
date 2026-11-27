package evaluator

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/nomad-software/bfg/lexer"
)

func BenchmarkMandelbrot(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatalln(err)
	}

	program, err := os.ReadFile(path.Join(wd, "../programs/mandelbrot.bf"))
	if err != nil {
		log.Fatalln(err)
	}

	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(io.Discard)
	defer output.Flush()

	tokens := lexer.New(program).Tokens

	b.ReportAllocs()
	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		Evaluate(tokens, input, output)
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

func BenchmarkLong(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatalln(err)
	}

	program, err := os.ReadFile(path.Join(wd, "../programs/long.bf"))
	if err != nil {
		log.Fatalln(err)
	}

	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(io.Discard)
	defer output.Flush()

	tokens := lexer.New(program).Tokens

	b.ReportAllocs()
	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		Evaluate(tokens, input, output)
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

func BenchmarkHanoi(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatalln(err)
	}

	program, err := os.ReadFile(path.Join(wd, "../programs/hanoi.bf"))
	if err != nil {
		log.Fatalln(err)
	}

	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(io.Discard)
	defer output.Flush()

	tokens := lexer.New(program).Tokens

	b.ReportAllocs()
	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		Evaluate(tokens, input, output)
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

func Benchmark99Bottles(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatalln(err)
	}

	program, err := os.ReadFile(path.Join(wd, "../programs/99bottles.bf"))
	if err != nil {
		log.Fatalln(err)
	}

	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(io.Discard)
	defer output.Flush()

	tokens := lexer.New(program).Tokens

	b.ReportAllocs()
	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		Evaluate(tokens, input, output)
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

func BenchmarkTwinkle(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatalln(err)
	}

	program, err := os.ReadFile(path.Join(wd, "../programs/twinkle.bf"))
	if err != nil {
		log.Fatalln(err)
	}

	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(io.Discard)
	defer output.Flush()

	tokens := lexer.New(program).Tokens

	b.ReportAllocs()
	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		Evaluate(tokens, input, output)
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

func BenchmarkSierpinski(b *testing.B) {
	wd, err := os.Getwd()
	if err != nil {
		log.Fatalln(err)
	}

	program, err := os.ReadFile(path.Join(wd, "../programs/sierpinski.bf"))
	if err != nil {
		log.Fatalln(err)
	}

	input := bufio.NewReader(os.Stdin)
	output := bufio.NewWriter(io.Discard)
	defer output.Flush()

	tokens := lexer.New(program).Tokens

	b.ReportAllocs()
	b.ResetTimer()

	for x := 0; x < b.N; x++ {
		Evaluate(tokens, input, output)
	}

	b.ReportMetric(float64(len(tokens)), "tokens")
}

func evalString(program string, stdin string) string {
	tokens := lexer.New([]byte(program)).Tokens
	var out bytes.Buffer
	in := bufio.NewReader(strings.NewReader(stdin))
	w := bufio.NewWriter(&out)
	Evaluate(tokens, in, w)
	w.Flush()
	return out.String()
}

func TestEvaluatePrograms(t *testing.T) {
	tests := []struct {
		file string
		hash string
	}{
		{"../programs/helloworld.bf", "03ba204e50d126e4674c005e04d82e84c21366780af1f43bd54a37816b6ab340"},
		{"../programs/squares.bf", "1431177d10e5927b602d86c5091496360be51bad424e723d7d1801c71aa8e048"},
		{"../programs/sierpinski.bf", "a46a563f1cc2f4b17dea932da3d0724a8dc3108487d9382d1a9fa5c4a217f9ca"},
		{"../programs/twinkle.bf", "d10dc4feace54a4c3b15aeeda613e3a4377c53d0266f4eacb362ca100bb954b8"},
		{"../programs/99bottles.bf", "ae4649badc3f1cb550ac02bf6736425eed0ebe7d4be579abd0dc6cb37219d47f"},
		{"../programs/hanoi.bf", "6c0e1c32f8c67e23ef855e44142ef49a71a3f57ffe742bd2bf13f1307bfbd2eb"},
		{"../programs/long.bf", "13598656f10fa962b75f6c4587a61a067c14c1ef7dc9ca3703da76bae4c1beb1"},
	}

	for _, tc := range tests {
		t.Run(path.Base(tc.file), func(t *testing.T) {
			program, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			got := evalString(string(program), "")
			sum := sha256.Sum256([]byte(got))
			gotHash := hex.EncodeToString(sum[:])
			if gotHash != tc.hash {
				t.Fatalf("hash mismatch for %s: got %s, want %s", tc.file, gotHash, tc.hash)
			}
		})
	}
}

func TestEvaluateRot13(t *testing.T) {
	program, err := os.ReadFile("../programs/rot13.bf")
	if err != nil {
		t.Fatal(err)
	}
	got := evalString(string(program), "Hello, World! 123\n")
	want := "Uryyb, Jbeyq! 123\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEvaluateEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		prog string
		want string
	}{
		{"empty", "", ""},
		{"odd_overflow", "-[--->+<]>-.", "T"},
		{"even_overflow_4", "++++++++[---->+<]>+.", "\x03"},
		{"even_overflow_pos2", "--[++>+++++<]>.", "\x05"},
		{"scan_right_1", "+>+>+>+<[<]>[>]<+.", "\x02"},
		{"constant_inline_delay", "+++[>[-]++++[>[-]+++[-]<-]<-]>.", "\x00"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := evalString(tc.prog, "")
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
