package golang

import (
	"fmt"

	"github.com/nomad-software/bfg/ir"
	"github.com/nomad-software/bfg/token"
)

// Compile creates an executable and runs it.
func Compile(tokens []token.Token) {
	g := newSource(tokens)
	g.writeFile("/tmp/bfg.go")
	g.compile("/tmp/bfg")
	g.run()
}

func idxExpr(off int) string {
	if off == 0 {
		return "stack[uint(ptr)&mask]"
	}
	if off > 0 {
		return fmt.Sprintf("stack[uint(ptr+%d)&mask]", off)
	}
	return fmt.Sprintf("stack[uint(ptr-%d)&mask]", -off)
}

func newSource(tokens []token.Token) Go {
	ops := ir.Compile(tokens, nil)

	hasIn := false
	hasOut := false
	hasScan1 := false
	for _, inst := range ops {
		switch inst.Op() {
		case ir.OpIn:
			hasIn = true
		case ir.OpOut:
			hasOut = true
		case ir.OpScanRight1:
			hasScan1 = true
		}
	}

	var src Go
	src.src.Grow(len(ops) * 40)

	src.write("package main")
	if hasIn || hasOut || hasScan1 {
		src.write("import (")
		if hasIn || hasOut {
			src.write(`"bufio"`)
			src.write(`"os"`)
		}
		if hasScan1 {
			src.write(`"bytes"`)
		}
		src.write(")")
	}

	src.write("func main() {")
	src.write("const mask = 1024*128 - 1")
	src.write("var stack [1024 * 128]byte")
	src.write("ptr := 0")
	src.write("_ = ptr")
	src.write("_ = stack[0]")
	if hasIn {
		src.write("input := bufio.NewReader(os.Stdin)")
	}
	if hasOut {
		src.write("output := bufio.NewWriter(os.Stdout)")
		src.write("defer output.Flush()")
	}

	var ifEnds []int

	for i, inst := range ops {
		for len(ifEnds) > 0 && ifEnds[len(ifEnds)-1] == i {
			src.write("}")
			ifEnds = ifEnds[:len(ifEnds)-1]
		}

		switch inst.Op() {
		case ir.OpAdd:
			src.write("%s += %d", idxExpr(int(inst.A())), inst.Val())

		case ir.OpSet:
			src.write("%s = %d", idxExpr(int(inst.A())), inst.Val())

		case ir.OpMove:
			src.write("ptr += %d", inst.A())

		case ir.OpMoveAdd:
			a := int(inst.A())
			src.write("{ v := %s; %s = 0; %s += v }", idxExpr(a), idxExpr(a), idxExpr(int(inst.Arg())))

		case ir.OpMoveSub:
			a := int(inst.A())
			src.write("{ v := %s; %s = 0; %s -= v }", idxExpr(a), idxExpr(a), idxExpr(int(inst.Arg())))

		case ir.OpCopy2Add:
			a := int(inst.A())
			d1, d2 := ir.UnpackTwoInt16(inst.Arg())
			src.write("{ v := %s; %s = 0; %s += v; %s += v }", idxExpr(a), idxExpr(a), idxExpr(int(d1)), idxExpr(int(d2)))

		case ir.OpCopy2SubAdd:
			a := int(inst.A())
			subDst, addDst := ir.UnpackTwoInt16(inst.Arg())
			src.write("{ v := %s; %s = 0; %s -= v; %s += v }", idxExpr(a), idxExpr(a), idxExpr(int(subDst)), idxExpr(int(addDst)))

		case ir.OpAddThrough:
			a := int(inst.A())
			tmp, dst := ir.UnpackTwoInt16(inst.Arg())
			src.write("{ v := %s + %s; %s = 0; %s = v; %s += v }", idxExpr(a), idxExpr(int(tmp)), idxExpr(int(tmp)), idxExpr(a), idxExpr(int(dst)))

		case ir.OpMulAdd:
			src.write("%s += %s * %d", idxExpr(int(inst.Arg())), idxExpr(int(inst.A())), inst.Val())

		case ir.OpMulAddZero:
			a := int(inst.A())
			src.write("{ v := %s; %s = 0; %s += v * %d }", idxExpr(a), idxExpr(a), idxExpr(int(inst.Arg())), inst.Val())

		case ir.OpEvenMulAddZero:
			a := int(inst.A())
			arg := uint32(inst.Arg())
			dst := int(int16(arg))
			shift := uint(arg>>16) & 7
			inv := byte(arg >> 24)
			mask := byte((1 << shift) - 1)
			itersMask := byte((1 << (8 - shift)) - 1)
			src.write("if v := %s; v != 0 { if v&%d != 0 { for {} }; %s += (((v>>%d)*%d)&%d)*%d; %s = 0 }",
				idxExpr(a), mask, idxExpr(dst), shift, inv, itersMask, inst.Val(), idxExpr(a))

		case ir.OpDiv2Carry:
			base := int(inst.A())
			arg := inst.Arg()
			aOff := base + int(int8(arg))
			bOff := base + int(int8(arg>>8))
			cOff := base + int(int8(arg>>16))
			k := inst.Val()
			src.write("if n := %s; n != 0 { b0 := %s; b1 := %s + %d - b0; m := n - 1; fz := %s + b0 + (m>>1)*%d; if m&1 != 0 { %s = %d - b1; fz += b1 } else { %s = b1 }; %s = fz; %s = 0; %s = 0 }",
				idxExpr(base), idxExpr(bOff), idxExpr(aOff), k, idxExpr(cOff), k, idxExpr(bOff), k, idxExpr(bOff), idxExpr(cOff), idxExpr(aOff), idxExpr(base))

		case ir.OpLoopMoveAdd:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			srcOff, dstOff := ir.UnpackTwoInt16(inst.Arg())
			step := int(int8(inst.Val()))
			if int(dstOff)+step == int(srcOff) && dstOff != 0 && srcOff != 0 {
				src.write("if stack[uint(ptr)&mask] != 0 { prev := uint(ptr+%d)&mask; %s += stack[prev]; ptr += %d; for stack[uint(ptr)&mask] != 0 { cur := uint(ptr+%d)&mask; stack[prev] = stack[cur]; prev = cur; ptr += %d }; stack[prev] = 0 }",
					srcOff, idxExpr(int(dstOff)), step, srcOff, step)
			} else {
				src.write("for stack[uint(ptr)&mask] != 0 { v := %s; %s = 0; %s += v; ptr += %d }",
					idxExpr(int(srcOff)), idxExpr(int(srcOff)), idxExpr(int(dstOff)), step)
			}

		case ir.OpLoopAdd:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			off, step := ir.UnpackTwoInt16(inst.Arg())
			src.write("for stack[uint(ptr)&mask] != 0 { %s += %d; ptr += %d }", idxExpr(int(off)), inst.Val(), step)

		case ir.OpLoopSet:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			off, step := ir.UnpackTwoInt16(inst.Arg())
			src.write("for stack[uint(ptr)&mask] != 0 { %s = %d; ptr += %d }", idxExpr(int(off)), inst.Val(), step)

		case ir.OpLoopAddThrough:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			arg := inst.Arg()
			srcOff := int(int8(arg))
			tmpOff := int(int8(arg >> 8))
			dstOff := int(int8(arg >> 16))
			step := int(int8(arg >> 24))
			if inst.Val() == 0 {
				src.write("for stack[uint(ptr)&mask] != 0 { v := %s + %s; %s = 0; %s = v; %s += v; ptr += %d }",
					idxExpr(srcOff), idxExpr(tmpOff), idxExpr(tmpOff), idxExpr(srcOff), idxExpr(dstOff), step)
			} else {
				src.write("for stack[uint(ptr)&mask] != 0 { v := %s + stack[uint(ptr)&mask] - 1; stack[uint(ptr)&mask] = 1; %s = v; %s += v; ptr += %d }",
					idxExpr(srcOff), idxExpr(srcOff), idxExpr(dstOff), step)
			}

		case ir.OpScanRight1:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			src.write("if stack[uint(ptr)&mask] != 0 { if idx := bytes.IndexByte(stack[uint(ptr)&mask:], 0); idx >= 0 { ptr += idx } }")

		case ir.OpScan:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			src.write("for stack[uint(ptr)&mask] != 0 { ptr += %d }", inst.Arg())

		case ir.OpOpen:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			src.write("for stack[uint(ptr)&mask] != 0 {")

		case ir.OpIf:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			src.write("if stack[uint(ptr)&mask] != 0 {")
			ifEnds = append(ifEnds, int(inst.Arg()))

		case ir.OpClose:
			if inst.A() != 0 {
				src.write("ptr += %d", inst.A())
			}
			src.write("}")

		case ir.OpIn:
			if hasOut {
				src.write("output.Flush()")
			}
			src.write("if b, err := input.ReadByte(); err == nil { %s = b }", idxExpr(int(inst.A())))

		case ir.OpOut:
			src.write("{ c := %s; output.WriteByte(c); if c == '\\n' { output.Flush() } }", idxExpr(int(inst.A())))

		case ir.OpEOF:
			// Handled via defer output.Flush().
		}
	}

	for len(ifEnds) > 0 {
		src.write("}")
		ifEnds = ifEnds[:len(ifEnds)-1]
	}

	src.write("}")

	return src
}
