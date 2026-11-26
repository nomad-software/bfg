package c

import (
	"github.com/nomad-software/bfg/token"
)

// Compile creates an executable and runs it.
func Compile(tokens []token.Token) {
	c := newSource(tokens)
	c.writeFile("/tmp/bfg.c")
	c.compile("/tmp/bfg")
	c.run()
}

// NewSource generates the source code of the program.
//
// The stack pointer is a local variable, this is important because a global
// one has to be reloaded after every write to the stack as the compiler can't
// prove they don't alias. Pointer moves are not generated directly, they are
// accumulated into an offset used by the following operations and only
// applied to the stack pointer when a loop starts or ends.
func newSource(tokens []token.Token) C {
	var src C

	src.write("#include <stdio.h>")

	src.write("static unsigned char stack[1024*128];")

	src.write("int main(void) {")
	src.write("unsigned char *p = stack;")

	offset := 0

	// Flush applies any pending moves to the stack pointer.
	flush := func() {
		if offset != 0 {
			src.write("p += %d;", offset)
			offset = 0
		}
	}

	// True while generating the operations of a multiplication loop. These
	// are guarded as a group because they must not touch any cells if the
	// loop wouldn't have been entered, the cells may be outside the stack.
	guarded := false

	for _, t := range tokens {
		mul := t.Type == token.MulAddType || t.Type == token.MulSubType

		if mul && !guarded {
			src.write("if (p[%d]) {", offset)
		} else if !mul && guarded {
			src.write("}")
		}
		guarded = mul

		switch t.Type {

		case token.RightType:
			offset += int(t.Move)

		case token.LeftType:
			offset -= int(t.Move)

		case token.AddType:
			src.write("p[%d] += %d;", offset, t.Value)

		case token.SubType:
			src.write("p[%d] -= %d;", offset, t.Value)

		case token.InType:
			src.write("{ int c = getchar_unlocked(); p[%d] = c == EOF ? 0 : c; }", offset)

		case token.OutType:
			src.write("putchar_unlocked(p[%d]);", offset)

		case token.OpenType:
			flush()
			src.write("while (*p) {")

		case token.CloseType:
			flush()
			src.write("}")

		case token.MulAddType:
			src.write("p[%d] += p[%d] * %d;", offset+int(t.Move), offset, t.Value)

		case token.MulSubType:
			src.write("p[%d] -= p[%d] * %d;", offset+int(t.Move), offset, t.Value)

		case token.ScanRightType:
			flush()
			src.write("for (; *p; p += %d) {}", t.Move)

		case token.ScanLeftType:
			flush()
			src.write("for (; *p; p -= %d) {}", t.Move)

		case token.ZeroType:
			src.write("p[%d] = 0;", offset)
		}
	}

	src.write("return 0;")
	src.write("}")

	return src
}
