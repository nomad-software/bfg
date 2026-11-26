package evaluator

import (
	"github.com/nomad-software/bfg/token"
)

// Opcode is the operation of an instruction.
type opcode uint8

// Opcodes. Every instruction moves the stack pointer before it's performed.
const (
	opAdd          opcode = iota // Add the value to the current cell.
	opSet                        // Set the current cell to the value.
	opZero                       // Zero the current cell.
	opMul                        // Add the current cell multiplied by the value to the cell at the offset.
	opMulZero                    // The same as opMul, then zero the current cell.
	opScan                       // Move the stack pointer in steps of the offset until the current cell is zero.
	opOpen                       // Jump if the current cell is zero.
	opClose                      // Jump if the current cell is not zero.
	opAddClose                   // The same as opAdd, then move the stack pointer again and perform opClose.
	opMulZeroClose               // The same as opMulZero, then move the stack pointer again and perform opClose.
	opIn                         // Read a byte into the current cell.
	opOut                        // Write the current cell.
	opEnd                        // End the program.
	opNone                       // Not an operation.
)

// Instruction is what the evaluator executes. It's a more compact form of the
// lexed tokens where every instruction first moves the stack pointer before
// performing its operation. This removes a lot of the work the evaluator
// needs to dispatch because nearly every operation in a typical program is
// preceded by a pointer move. Subtractions are folded into additions and
// common sequences of operations are fused into a single instruction.
type instruction struct {
	op     opcode // The operation.
	value  byte   // A value to modify a stack cell with.
	move2  int16  // An amount to move the stack pointer by before a fused close.
	move   int32  // An amount to move the stack pointer by before the operation.
	offset int32  // A cell offset or scan step.
	jump   int32  // The position of the instruction to jump to.
}

// Conversion describes how to convert a token into an instruction.
type conversion struct {
	op    opcode // The operation of the instruction or opNone for pointer moves.
	value byte   // Multiplied with the value of the token.
	move  int32  // Multiplied with the move of the token.
}

// Conversions contains the conversion for every token type.
var conversions = [...]conversion{
	token.LeftType:      {opNone, 0, -1},
	token.RightType:     {opNone, 0, 1},
	token.AddType:       {opAdd, 1, 0},
	token.SubType:       {opAdd, negate, 0},
	token.InType:        {opIn, 0, 0},
	token.OutType:       {opOut, 0, 0},
	token.OpenType:      {opOpen, 0, 0},
	token.CloseType:     {opClose, 0, 0},
	token.EOFType:       {opNone, 0, 0},
	token.ZeroType:      {opZero, 0, 0},
	token.MulAddType:    {opMul, 1, 1},
	token.MulSubType:    {opMul, negate, 1},
	token.ScanRightType: {opScan, 0, 1},
	token.ScanLeftType:  {opScan, 0, -1},
}

// Negate is minus one as a byte. Multiplying a byte by it negates it.
const negate = 255

// Assemble converts tokens into instructions, appending them to the passed
// buffer if there's enough room.
func assemble(tokens []token.Token, program []instruction) []instruction {
	if len(tokens)+1 > cap(program) {
		program = make([]instruction, 0, len(tokens)+1)
	}

	var loopBuf [64]int32
	loops := loopBuf[:0]
	move := int32(0)

loop:
	for x := range tokens {
		t := &tokens[x]

		// The conversion is driven by a table instead of a switch because
		// branching on the token type is very hard for the CPU to predict.
		if int(t.Type) >= len(conversions) {
			continue
		}

		c := &conversions[t.Type]

		if c.op == opNone {
			if t.Type == token.EOFType {
				break loop
			}
			move += t.Move * c.move
			continue
		}

		i := instruction{
			op:     c.op,
			value:  t.Value * c.value,
			move:   move,
			offset: t.Move * c.move,
		}

		move = 0

		// Fuse this instruction into the previous one if possible. This is
		// always safe because the only instructions that are jumped to are the
		// ones following an open or close and those are never fused into.
		fused := false

		if len(program) > 0 {
			last := &program[len(program)-1]

			switch {
			case i.op == opZero && i.move == 0 && last.op == opMul:
				last.op = opMulZero
				continue

			case i.op == opAdd && i.move == 0 && last.op == opZero:
				last.op = opSet
				last.value = i.value
				continue

			case i.op == opClose && i.move == int32(int16(i.move)) && last.op == opAdd:
				last.op = opAddClose
				last.move2 = int16(i.move)
				fused = true

			case i.op == opClose && i.move == int32(int16(i.move)) && last.op == opMulZero:
				last.op = opMulZeroClose
				last.move2 = int16(i.move)
				fused = true
			}
		}

		if !fused {
			program = append(program, i)
		}

		// Link the loops. Jumps land on the instruction following their
		// partner.
		this := int32(len(program)) - 1

		switch i.op {
		case opOpen:
			loops = append(loops, this)

		case opClose:
			if len(loops) > 0 {
				open := loops[len(loops)-1]
				loops = loops[:len(loops)-1]

				program[this].jump = open + 1
				program[open].jump = this + 1
			} else {
				program[this].jump = this + 1
			}
		}
	}

	// Unclosed loops end the program when skipped.
	for _, open := range loops {
		program[open].jump = int32(len(program))
	}

	return append(program, instruction{op: opEnd, move: move})
}
