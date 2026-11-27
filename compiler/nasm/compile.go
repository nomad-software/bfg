package nasm

import (
	"fmt"

	"github.com/nomad-software/bfg/ir"
	"github.com/nomad-software/bfg/token"
)

// Compile creates an executable and runs it.
func Compile(tokens []token.Token) {
	asm := newSource(tokens)
	asm.writeFile("/tmp/bfg.asm")
	asm.compile("elf64")
	asm.link("elf_x86_64", "/tmp/bfg")
	asm.run()
}

func memRef(off int) string {
	if off == 0 {
		return "[r8]"
	}
	if off > 0 {
		return fmt.Sprintf("[r8+%d]", off)
	}
	return fmt.Sprintf("[r8-%d]", -off)
}

func (a *Nasm) emitMove(delta int) {
	if delta > 0 {
		a.write("add r8, %d", delta)
	} else if delta < 0 {
		a.write("sub r8, %d", -delta)
	}
}

func newSource(tokens []token.Token) Nasm {
	ops := ir.Compile(tokens, nil)

	hasOut := false
	for _, inst := range ops {
		if inst.Op() == ir.OpOut {
			hasOut = true
			break
		}
	}

	var asm Nasm
	asm.src.Grow(len(ops) * 48)

	asm.write("global _start")
	asm.write("section .text")
	asm.write("_start:")
	asm.write("mov r8, stack")
	if hasOut {
		asm.write("mov r12, outbuf")
		asm.write("xor r13, r13")
	}

	type ifEndEntry struct {
		target int
		id     int
	}
	var ifEnds []ifEndEntry

	for i, inst := range ops {
		for len(ifEnds) > 0 && ifEnds[len(ifEnds)-1].target == i {
			asm.write("if_end_%d:", ifEnds[len(ifEnds)-1].id)
			ifEnds = ifEnds[:len(ifEnds)-1]
		}

		switch inst.Op() {
		case ir.OpAdd:
			v := inst.Val()
			m := memRef(int(inst.A()))
			if v == 1 {
				asm.write("inc byte %s", m)
			} else if v == 255 {
				asm.write("dec byte %s", m)
			} else {
				asm.write("add byte %s, %d", m, v)
			}

		case ir.OpSet:
			asm.write("mov byte %s, %d", memRef(int(inst.A())), inst.Val())

		case ir.OpMove:
			asm.emitMove(int(inst.A()))

		case ir.OpMoveAdd:
			s := memRef(int(inst.A()))
			d := memRef(int(inst.Arg()))
			asm.write("mov al, %s", s)
			asm.write("mov byte %s, 0", s)
			asm.write("add %s, al", d)

		case ir.OpMoveSub:
			s := memRef(int(inst.A()))
			d := memRef(int(inst.Arg()))
			asm.write("mov al, %s", s)
			asm.write("mov byte %s, 0", s)
			asm.write("sub %s, al", d)

		case ir.OpCopy2Add:
			s := memRef(int(inst.A()))
			d1, d2 := ir.UnpackTwoInt16(inst.Arg())
			asm.write("mov al, %s", s)
			asm.write("mov byte %s, 0", s)
			asm.write("add %s, al", memRef(int(d1)))
			asm.write("add %s, al", memRef(int(d2)))

		case ir.OpCopy2SubAdd:
			s := memRef(int(inst.A()))
			subDst, addDst := ir.UnpackTwoInt16(inst.Arg())
			asm.write("mov al, %s", s)
			asm.write("mov byte %s, 0", s)
			asm.write("sub %s, al", memRef(int(subDst)))
			asm.write("add %s, al", memRef(int(addDst)))

		case ir.OpAddThrough:
			s := memRef(int(inst.A()))
			tmp, dst := ir.UnpackTwoInt16(inst.Arg())
			t := memRef(int(tmp))
			asm.write("mov al, %s", s)
			asm.write("add al, %s", t)
			asm.write("mov byte %s, 0", t)
			asm.write("mov %s, al", s)
			asm.write("add %s, al", memRef(int(dst)))

		case ir.OpMulAdd:
			asm.write("movzx eax, byte %s", memRef(int(inst.A())))
			asm.write("imul eax, eax, %d", inst.Val())
			asm.write("add %s, al", memRef(int(inst.Arg())))

		case ir.OpMulAddZero:
			s := memRef(int(inst.A()))
			asm.write("movzx eax, byte %s", s)
			asm.write("mov byte %s, 0", s)
			asm.write("imul eax, eax, %d", inst.Val())
			asm.write("add %s, al", memRef(int(inst.Arg())))

		case ir.OpEvenMulAddZero:
			s := memRef(int(inst.A()))
			arg := uint32(inst.Arg())
			d := memRef(int(int16(arg)))
			shift := uint(arg>>16) & 7
			inv := byte(arg >> 24)
			mask := byte((1 << shift) - 1)
			itersMask := byte((1 << (8 - shift)) - 1)
			asm.write("movzx eax, byte %s", s)
			asm.write("test eax, eax")
			asm.write("jz em_done_%d", i)
			asm.write("test eax, %d", mask)
			asm.write("jnz em_inf_%d", i)
			asm.write("shr eax, %d", shift)
			if inv != 1 {
				asm.write("imul eax, eax, %d", inv)
			}
			asm.write("and eax, %d", itersMask)
			if inst.Val() != 1 {
				asm.write("imul eax, eax, %d", inst.Val())
			}
			asm.write("add %s, al", d)
			asm.write("mov byte %s, 0", s)
			asm.write("jmp em_done_%d", i)
			asm.write("em_inf_%d:", i)
			asm.write("jmp em_inf_%d", i)
			asm.write("em_done_%d:", i)

		case ir.OpDiv2Carry:
			base := int(inst.A())
			arg := inst.Arg()
			aOff := base + int(int8(arg))
			bOff := base + int(int8(arg>>8))
			cOff := base + int(int8(arg>>16))
			k := inst.Val()
			asm.write("movzx eax, byte %s", memRef(base))
			asm.write("test eax, eax")
			asm.write("jz d2c_done_%d", i)
			asm.write("movzx ecx, byte %s", memRef(aOff))
			asm.write("movzx edx, byte %s", memRef(bOff))
			asm.write("movzx r9d, byte %s", memRef(cOff))
			asm.write("add r9d, edx")
			asm.write("add ecx, %d", k)
			asm.write("sub ecx, edx")
			asm.write("movzx ecx, cl")
			asm.write("dec eax")
			asm.write("mov edx, eax")
			asm.write("shr edx, 1")
			if k != 1 {
				asm.write("imul edx, edx, %d", k)
			}
			asm.write("add r9d, edx")
			asm.write("test eax, 1")
			asm.write("jz d2c_even_%d", i)
			asm.write("add r9d, ecx")
			asm.write("mov eax, %d", k)
			asm.write("sub eax, ecx")
			asm.write("mov byte %s, al", memRef(bOff))
			asm.write("jmp d2c_store_%d", i)
			asm.write("d2c_even_%d:", i)
			asm.write("mov byte %s, cl", memRef(bOff))
			asm.write("d2c_store_%d:", i)
			asm.write("mov byte %s, r9b", memRef(cOff))
			asm.write("mov byte %s, 0", memRef(aOff))
			asm.write("mov byte %s, 0", memRef(base))
			asm.write("d2c_done_%d:", i)

		case ir.OpLoopMoveAdd:
			asm.emitMove(int(inst.A()))
			srcOff, dstOff := ir.UnpackTwoInt16(inst.Arg())
			step := int(int8(inst.Val()))
			s := memRef(int(srcOff))
			d := memRef(int(dstOff))
			if int(dstOff)+step == int(srcOff) && dstOff != 0 && srcOff != 0 {
				asm.write("cmp byte [r8], 0")
				asm.write("je lma_done_%d", i)
				asm.write("mov al, %s", s)
				asm.write("add %s, al", d)
				asm.write("lea r9, %s", s)
				asm.emitMove(step)
				asm.write("cmp byte [r8], 0")
				asm.write("je lma_fin_%d", i)
				asm.write("lma_loop_%d:", i)
				asm.write("mov al, %s", s)
				asm.write("mov [r9], al")
				asm.write("lea r9, %s", s)
				asm.emitMove(step)
				asm.write("cmp byte [r8], 0")
				asm.write("jne lma_loop_%d", i)
				asm.write("lma_fin_%d:", i)
				asm.write("mov byte [r9], 0")
				asm.write("lma_done_%d:", i)
			} else {
				asm.write("cmp byte [r8], 0")
				asm.write("je lma_done_%d", i)
				asm.write("lma_loop_%d:", i)
				asm.write("mov al, %s", s)
				asm.write("mov byte %s, 0", s)
				asm.write("add %s, al", d)
				asm.emitMove(step)
				asm.write("cmp byte [r8], 0")
				asm.write("jne lma_loop_%d", i)
				asm.write("lma_done_%d:", i)
			}

		case ir.OpLoopAdd:
			asm.emitMove(int(inst.A()))
			off, step := ir.UnpackTwoInt16(inst.Arg())
			asm.write("cmp byte [r8], 0")
			asm.write("je la_done_%d", i)
			asm.write("la_loop_%d:", i)
			asm.write("add byte %s, %d", memRef(int(off)), inst.Val())
			asm.emitMove(int(step))
			asm.write("cmp byte [r8], 0")
			asm.write("jne la_loop_%d", i)
			asm.write("la_done_%d:", i)

		case ir.OpLoopSet:
			asm.emitMove(int(inst.A()))
			off, step := ir.UnpackTwoInt16(inst.Arg())
			asm.write("cmp byte [r8], 0")
			asm.write("je ls_done_%d", i)
			asm.write("ls_loop_%d:", i)
			asm.write("mov byte %s, %d", memRef(int(off)), inst.Val())
			asm.emitMove(int(step))
			asm.write("cmp byte [r8], 0")
			asm.write("jne ls_loop_%d", i)
			asm.write("ls_done_%d:", i)

		case ir.OpLoopAddThrough:
			asm.emitMove(int(inst.A()))
			arg := inst.Arg()
			srcOff := int(int8(arg))
			tmpOff := int(int8(arg >> 8))
			dstOff := int(int8(arg >> 16))
			step := int(int8(arg >> 24))
			s := memRef(srcOff)
			d := memRef(dstOff)
			asm.write("cmp byte [r8], 0")
			asm.write("je lat_done_%d", i)
			asm.write("lat_loop_%d:", i)
			if inst.Val() == 0 {
				t := memRef(tmpOff)
				asm.write("mov al, %s", s)
				asm.write("add al, %s", t)
				asm.write("mov byte %s, 0", t)
				asm.write("mov %s, al", s)
				asm.write("add %s, al", d)
			} else {
				asm.write("mov al, %s", s)
				asm.write("add al, [r8]")
				asm.write("dec al")
				asm.write("mov byte [r8], 1")
				asm.write("mov %s, al", s)
				asm.write("add %s, al", d)
			}
			asm.emitMove(step)
			asm.write("cmp byte [r8], 0")
			asm.write("jne lat_loop_%d", i)
			asm.write("lat_done_%d:", i)

		case ir.OpScanRight1:
			asm.emitMove(int(inst.A()))
			asm.write("cmp byte [r8], 0")
			asm.write("je sc_done_%d", i)
			asm.write("sc_loop_%d:", i)
			asm.write("inc r8")
			asm.write("cmp byte [r8], 0")
			asm.write("jne sc_loop_%d", i)
			asm.write("sc_done_%d:", i)

		case ir.OpScan:
			asm.emitMove(int(inst.A()))
			asm.write("cmp byte [r8], 0")
			asm.write("je sc_done_%d", i)
			asm.write("sc_loop_%d:", i)
			asm.emitMove(int(inst.Arg()))
			asm.write("cmp byte [r8], 0")
			asm.write("jne sc_loop_%d", i)
			asm.write("sc_done_%d:", i)

		case ir.OpOpen:
			asm.emitMove(int(inst.A()))
			asm.write("cmp byte [r8], 0")
			asm.write("je close_%d", i)
			asm.write("open_%d:", i)

		case ir.OpIf:
			asm.emitMove(int(inst.A()))
			asm.write("cmp byte [r8], 0")
			asm.write("je if_end_%d", i)
			ifEnds = append(ifEnds, ifEndEntry{target: int(inst.Arg()), id: i})

		case ir.OpClose:
			asm.emitMove(int(inst.A()))
			openIdx := int(inst.Arg()) - 1
			asm.write("cmp byte [r8], 0")
			asm.write("jne open_%d", openIdx)
			asm.write("close_%d:", openIdx)

		case ir.OpIn:
			if hasOut {
				asm.write("call _flush")
			}
			asm.write("xor eax, eax")
			asm.write("xor edi, edi")
			asm.write("lea rsi, %s", memRef(int(inst.A())))
			asm.write("mov edx, 1")
			asm.write("syscall")

		case ir.OpOut:
			asm.write("mov al, %s", memRef(int(inst.A())))
			asm.write("call _putc")

		case ir.OpEOF:
			// Handled after loop.
		}
	}

	for len(ifEnds) > 0 {
		asm.write("if_end_%d:", ifEnds[len(ifEnds)-1].id)
		ifEnds = ifEnds[:len(ifEnds)-1]
	}

	if hasOut {
		asm.write("call _flush")
	}
	asm.write("mov eax, 60")
	asm.write("xor edi, edi")
	asm.write("syscall")

	if hasOut {
		asm.write("_putc:")
		asm.write("mov [r12+r13], al")
		asm.write("inc r13")
		asm.write("cmp al, 10")
		asm.write("je _flush")
		asm.write("cmp r13, 4096")
		asm.write("jae _flush")
		asm.write("ret")

		asm.write("_flush:")
		asm.write("test r13, r13")
		asm.write("jz .ret")
		asm.write("mov eax, 1")
		asm.write("mov edi, 1")
		asm.write("mov rsi, r12")
		asm.write("mov rdx, r13")
		asm.write("syscall")
		asm.write("xor r13, r13")
		asm.write(".ret:")
		asm.write("ret")
	}

	asm.write("section .bss")
	asm.write("resb 32768")
	asm.write("stack: resb %d", 1024*128)
	asm.write("resb 32768")
	if hasOut {
		asm.write("outbuf: resb 4096")
	}

	return asm
}
