package evaluator

import (
	"bufio"

	"github.com/nomad-software/bfg/token"
)

const (
	stackSize = 1024 * 128 // Must be a power of two.
	stackMask = stackSize - 1

	// Programs up to this many instructions are kept entirely on the
	// goroutine's stack, avoiding an allocation.
	inlineProgramSize = 4096
)

// Evaluate executes the program as it reads it.
func Evaluate(tokens []token.Token, input *bufio.Reader, output *bufio.Writer) {
	var buf [inlineProgramSize]instruction
	run(assemble(tokens, buf[:0]), input, output)
}

// Run executes the instructions.
func run(program []instruction, input *bufio.Reader, output *bufio.Writer) {

	// The stack pointer is always masked to the size of the stack when it's
	// used. This makes the stack wrap around and allows the compiler to prove
	// every access is in range and remove all the bounds checks.
	stack := [stackSize]byte{}
	ptr := 0
	pc := 0

	for {
		var i *instruction

		// The hot loop. This must not contain any function calls, otherwise
		// the compiler is forced to keep its state in memory instead of in
		// registers. Instructions needing calls break out to be handled below.
	hot:
		for {
			i = &program[pc]
			pc++
			ptr += int(i.move)

			// The instructions are split over two small switches because
			// the compiler turns a single large one into a jump table, which
			// is slower here than the comparisons it generates for small ones.
			if i.op < opOpen {
				switch i.op {

				case opAdd:
					stack[ptr&stackMask] += i.value

				case opSet:
					stack[ptr&stackMask] = i.value

				case opZero:
					stack[ptr&stackMask] = 0

				case opMul:
					stack[(ptr+int(i.offset))&stackMask] += stack[ptr&stackMask] * i.value

				case opMulZero:
					stack[(ptr+int(i.offset))&stackMask] += stack[ptr&stackMask] * i.value
					stack[ptr&stackMask] = 0

				case opScan:
					for stack[ptr&stackMask] != 0 {
						ptr += int(i.offset)
					}
				}

				continue
			}

			switch i.op {

			case opOpen:
				if stack[ptr&stackMask] == 0 {
					pc = int(i.jump)
				}

			case opClose:
				if stack[ptr&stackMask] != 0 {
					pc = int(i.jump)
				}

			case opAddClose:
				stack[ptr&stackMask] += i.value
				ptr += int(i.move2)
				if stack[ptr&stackMask] != 0 {
					pc = int(i.jump)
				}

			case opMulZeroClose:
				stack[(ptr+int(i.offset))&stackMask] += stack[ptr&stackMask] * i.value
				stack[ptr&stackMask] = 0
				ptr += int(i.move2)
				if stack[ptr&stackMask] != 0 {
					pc = int(i.jump)
				}

			default:
				break hot
			}
		}

		switch i.op {

		case opIn:
			stack[ptr&stackMask], _ = input.ReadByte()

		case opOut:
			b := stack[ptr&stackMask]
			output.WriteByte(b)
			if b == '\n' {
				output.Flush()
			}

		default:
			output.Flush()
			return
		}
	}
}
