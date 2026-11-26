package evaluator

import (
	"bufio"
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

func TestEvaluating(t *testing.T) {
	tests := []struct {
		name    string
		program string
		input   string
		output  string
	}{
		{"hello world", "++++++++[>++++[>++>+++>+++>+<<<<-]>+>+>->>+[<]<-]>>.>---.+++++++..+++.>>.<-.<.+++.------.--------.>>+.>++.", "", "Hello World!\n"},
		{"echo", ",[.,]", "echo", "echo"},
		{"moves", "+++>++>+<<[->>>+<<<]>>>.<<.<.", "", "\x03\x02\x00"},
		{"zero and set", "+++++[-]++.[-].", "", "\x02\x00"},
		{"multiply", "+++[->++>---<<]>.>.<<.", "", "\x06\xf7\x00"},
		{"multiply then close", "++>+++<[[->>>+<<<]>]>.>.", "", "\x02\x03"},
		{"scan", "+>+>+>>++<<<<[>]<.>>.[<]>.", "", "\x01\x02\x02"},
		{"add then close", "+++[>++<-]>.", "", "\x06"},
		{"add then move and close", "+>+<[>+>]<.<.", "", "\x02\x01"},
		{"nested loops", "++[>++[>++<-]<-]>>.", "", "\x08"},
		{"skipped loop", "[+.]>+.", "", "\x01"},
		{"wrapping", "-.+.", "", "\xff\x00"},
		{"trailing move", "+.>>", "", "\x01"},
	}

	for _, test := range tests {
		var out strings.Builder

		input := bufio.NewReader(strings.NewReader(test.input))
		output := bufio.NewWriter(&out)

		Evaluate(lexer.New([]byte(test.program)).Tokens, input, output)
		output.Flush()

		if out.String() != test.output {
			t.Errorf("%s: expected %q, actual %q", test.name, test.output, out.String())
		}
	}
}
