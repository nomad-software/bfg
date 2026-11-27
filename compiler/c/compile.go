package c

import (
	"github.com/nomad-software/bfg/ir"
	"github.com/nomad-software/bfg/token"
)

// Compile creates an executable and runs it.
func Compile(tokens []token.Token) {
	c := newSource(tokens)
	c.writeFile("/tmp/bfg.c")
	c.compile("/tmp/bfg")
	c.run()
}

func newSource(tokens []token.Token) C {
	ops := ir.Compile(tokens, nil)

	var src C
	src.src.Grow(len(ops) * 32)

	src.write("#include <stdio.h>")
	src.write("#include <stdint.h>")
	src.write("#include <string.h>")
	src.write("static uint8_t mem[1024*128 + 65536];")
	src.write("int main(void) {")
	src.write("uint8_t *p = mem + 32768;")
	src.write("uint8_t v;")

	var ifEnds []int

	for i, inst := range ops {
		for len(ifEnds) > 0 && ifEnds[len(ifEnds)-1] == i {
			src.write("}")
			ifEnds = ifEnds[:len(ifEnds)-1]
		}

		switch inst.Op() {
		case ir.OpAdd:
			src.write("p[%d] += %d;", inst.A(), inst.Val())

		case ir.OpSet:
			src.write("p[%d] = %d;", inst.A(), inst.Val())

		case ir.OpMove:
			src.write("p += %d;", inst.A())

		case ir.OpMoveAdd:
			a := inst.A()
			src.write("v = p[%d]; p[%d] = 0; p[%d] += v;", a, a, inst.Arg())

		case ir.OpMoveSub:
			a := inst.A()
			src.write("v = p[%d]; p[%d] = 0; p[%d] -= v;", a, a, inst.Arg())

		case ir.OpCopy2Add:
			a := inst.A()
			d1, d2 := ir.UnpackTwoInt16(inst.Arg())
			src.write("v = p[%d]; p[%d] = 0; p[%d] += v; p[%d] += v;", a, a, d1, d2)

		case ir.OpCopy2SubAdd:
			a := inst.A()
			subDst, addDst := ir.UnpackTwoInt16(inst.Arg())
			src.write("v = p[%d]; p[%d] = 0; p[%d] -= v; p[%d] += v;", a, a, subDst, addDst)

		case ir.OpAddThrough:
			a := inst.A()
			tmp, dst := ir.UnpackTwoInt16(inst.Arg())
			src.write("v = p[%d] + p[%d]; p[%d] = 0; p[%d] = v; p[%d] += v;", a, tmp, tmp, a, dst)

		case ir.OpMulAdd:
			src.write("p[%d] += (uint8_t)(p[%d] * %d);", inst.Arg(), inst.A(), inst.Val())

		case ir.OpMulAddZero:
			a := inst.A()
			src.write("v = p[%d]; p[%d] = 0; p[%d] += (uint8_t)(v * %d);", a, a, inst.Arg(), inst.Val())

		case ir.OpEvenMulAddZero:
			a := inst.A()
			arg := uint32(inst.Arg())
			dst := int16(arg)
			shift := uint(arg>>16) & 7
			inv := byte(arg >> 24)
			mask := byte((1 << shift) - 1)
			itersMask := byte((1 << (8 - shift)) - 1)
			src.write("if ((v = p[%d]) != 0) { if (v & %d) for (;;) {} p[%d] += (uint8_t)((((v >> %d) * %d) & %d) * %d); p[%d] = 0; }",
				a, mask, dst, shift, inv, itersMask, inst.Val(), a)

		case ir.OpDiv2Carry:
			base := int(inst.A())
			arg := inst.Arg()
			aOff := base + int(int8(arg))
			bOff := base + int(int8(arg>>8))
			cOff := base + int(int8(arg>>16))
			k := inst.Val()
			src.write("if ((v = p[%d]) != 0) { uint8_t b0 = p[%d], b1 = (uint8_t)(p[%d] + %d - b0), m = (uint8_t)(v - 1), fz = (uint8_t)(p[%d] + b0 + (m >> 1) * %d); if (m & 1) { p[%d] = (uint8_t)(%d - b1); fz += b1; } else { p[%d] = b1; } p[%d] = fz; p[%d] = 0; p[%d] = 0; }",
				base, bOff, aOff, k, cOff, k, bOff, k, bOff, cOff, aOff, base)

		case ir.OpLoopMoveAdd:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			srcOff, dstOff := ir.UnpackTwoInt16(inst.Arg())
			step := int(int8(inst.Val()))
			if int(dstOff)+step == int(srcOff) && dstOff != 0 && srcOff != 0 {
				src.write("if (*p) { uint8_t *prev = p + %d; p[%d] += *prev; p += %d; while (*p) { uint8_t *cur = p + %d; *prev = *cur; prev = cur; p += %d; } *prev = 0; }",
					srcOff, dstOff, step, srcOff, step)
			} else {
				src.write("for (; *p; p += %d) { v = p[%d]; p[%d] = 0; p[%d] += v; }", step, srcOff, srcOff, dstOff)
			}

		case ir.OpLoopAdd:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			off, step := ir.UnpackTwoInt16(inst.Arg())
			src.write("for (; *p; p += %d) { p[%d] += %d; }", step, off, inst.Val())

		case ir.OpLoopSet:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			off, step := ir.UnpackTwoInt16(inst.Arg())
			src.write("for (; *p; p += %d) { p[%d] = %d; }", step, off, inst.Val())

		case ir.OpLoopAddThrough:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			arg := inst.Arg()
			srcOff := int(int8(arg))
			tmpOff := int(int8(arg >> 8))
			dstOff := int(int8(arg >> 16))
			step := int(int8(arg >> 24))
			if inst.Val() == 0 {
				src.write("for (; *p; p += %d) { v = p[%d] + p[%d]; p[%d] = 0; p[%d] = v; p[%d] += v; }",
					step, srcOff, tmpOff, tmpOff, srcOff, dstOff)
			} else {
				src.write("for (; *p; p += %d) { v = (uint8_t)(p[%d] + *p - 1); *p = 1; p[%d] = v; p[%d] += v; }",
					step, srcOff, srcOff, dstOff)
			}

		case ir.OpScanRight1:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			src.write("if (*p) { p = (uint8_t *)memchr(p, 0, sizeof(mem)); }")

		case ir.OpScan:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			src.write("for (; *p; p += %d) {}", inst.Arg())

		case ir.OpOpen:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			src.write("while (*p) {")

		case ir.OpIf:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			src.write("if (*p) {")
			ifEnds = append(ifEnds, int(inst.Arg()))

		case ir.OpClose:
			if inst.A() != 0 {
				src.write("p += %d;", inst.A())
			}
			src.write("}")

		case ir.OpIn:
			src.write("{ int ch = getchar(); if (ch != EOF) p[%d] = (uint8_t)ch; }", inst.A())

		case ir.OpOut:
			src.write("putchar(p[%d]);", inst.A())

		case ir.OpEOF:
			// Handled at loop end.
		}
	}

	for len(ifEnds) > 0 {
		src.write("}")
		ifEnds = ifEnds[:len(ifEnds)-1]
	}

	src.write("return 0;")
	src.write("}")

	return src
}
