package golang

import (
	"fmt"

	"github.com/nomad-software/bfg/token"
)

// Compile creates an executable and runs it.
func Compile(tokens []token.Token) {
	g := newSource(tokens)
	g.writeFile("/tmp/bfg.go")
	g.compile("/tmp/bfg")
	g.run()
}

// NewSource generates the source code of the program.
//
// The stack and its pointer are local variables so the compiler can keep the
// pointer in a register. The pointer is always masked to the size of the stack
// when it's used, this makes the stack wrap around and lets the compiler
// remove all the bounds checks. Pointer moves are not generated directly, they
// are accumulated into an offset used by the following operations and only
// applied to the stack pointer when a loop starts or ends.
func newSource(tokens []token.Token) Go {
	var src Go

	src.write("package main")

	src.write("import (")
	src.write(`"bufio"`)
	src.write(`"os"`)
	src.write(")")

	src.write("const mask = 1024*128 - 1")

	src.write("var (")
	src.write("input = bufio.NewReader(os.Stdin)")
	src.write("output = bufio.NewWriter(os.Stdout)")
	src.write(")")

	src.write("func main() {")
	src.write("var stack [mask + 1]byte")
	src.write("ptr := 0")

	offset := 0

	// Cell generates the code to access a cell relative to the stack pointer.
	cell := func(offset int) string {
		if offset == 0 {
			return "stack[ptr&mask]"
		}
		return fmt.Sprintf("stack[(ptr+%d)&mask]", offset)
	}

	// Flush applies any pending moves to the stack pointer.
	flush := func() {
		if offset != 0 {
			src.write("ptr += %d", offset)
			offset = 0
		}
	}

	for _, t := range tokens {
		switch t.Type {

		case token.RightType:
			offset += int(t.Move)

		case token.LeftType:
			offset -= int(t.Move)

		case token.AddType:
			src.write("%s += %d", cell(offset), t.Value)

		case token.SubType:
			src.write("%s -= %d", cell(offset), t.Value)

		case token.InType:
			src.write("%s, _ = input.ReadByte()", cell(offset))

		case token.OutType:
			src.write("output.WriteByte(%s)", cell(offset))
			src.write("if %s == '\\n' {", cell(offset))
			src.write("output.Flush()")
			src.write("}")

		case token.OpenType:
			flush()
			src.write("for stack[ptr&mask] != 0 {")

		case token.CloseType:
			flush()
			src.write("}")

		case token.MulAddType:
			src.write("%s += %s * %d", cell(offset+int(t.Move)), cell(offset), t.Value)

		case token.MulSubType:
			src.write("%s -= %s * %d", cell(offset+int(t.Move)), cell(offset), t.Value)

		case token.ScanRightType:
			flush()
			src.write("for ; stack[ptr&mask] != 0; ptr += %d {}", t.Move)

		case token.ScanLeftType:
			flush()
			src.write("for ; stack[ptr&mask] != 0; ptr -= %d {}", t.Move)

		case token.ZeroType:
			src.write("%s = 0", cell(offset))
		}
	}

	src.write("_, _ = stack, ptr")
	src.write("output.Flush()")
	src.write("}")

	return src
}
