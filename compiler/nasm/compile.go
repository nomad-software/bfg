package nasm

import (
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

const (
	bufferSize = 4096 // The size of the input and output buffers.
)

// NewSource generates the source code of the program.
//
// Registers:
//
//	r8  The stack pointer.
//	r9  The amount of bytes in the output buffer.
//	r10 The address of the output buffer.
//	r12 The position of the next byte to read from the input buffer.
//	r13 The amount of bytes in the input buffer.
//
// Pointer moves are not generated directly, they are accumulated into an
// offset used by the following operations and only applied to the stack
// pointer when a loop starts or ends.
func newSource(tokens []token.Token) Nasm {
	var asm Nasm

	asm.write("global _start")
	asm.write("section .text")
	asm.write("_start:")
	asm.write("mov r8, stack")
	asm.write("mov r10, output")
	asm.write("xor r9d, r9d")
	asm.write("xor r12d, r12d")
	asm.write("xor r13d, r13d")

	offset := 0

	// True if the zero flag reflects the value of the cell at the stack
	// pointer, making a comparison against zero unnecessary.
	flags := false

	// True if cl contains the value of the cell at the current offset.
	loaded := false

	// Flush applies any pending moves to the stack pointer.
	flush := func() {
		if offset != 0 {
			asm.write("add r8, %d", offset)
			offset = 0
			flags = false
		}
	}

	// Compare sets the zero flag for the cell at the stack pointer.
	compare := func() {
		flush()
		if !flags {
			asm.write("cmp byte [r8], 0")
		}
	}

	// The index of the first token of the multiplication loop being
	// generated or -1. The operations of these loops are guarded as a group
	// because they must not touch any cells if the loop wouldn't have been
	// entered, the cells may be outside the stack.
	guard := -1

	for i, t := range tokens {
		mul := t.Type == token.MulAddType || t.Type == token.MulSubType
		loaded = loaded && mul

		if mul && guard < 0 {
			guard = i
			asm.write("movzx ecx, byte [r8+%d]", offset)
			asm.write("test ecx, ecx")
			asm.write("jz mul_done_%d", guard)
			loaded = true
		} else if !mul && guard >= 0 {
			asm.write("mul_done_%d:", guard)
			guard = -1
		}

		switch t.Type {

		case token.RightType:
			offset += int(t.Move)

		case token.LeftType:
			offset -= int(t.Move)

		case token.AddType:
			asm.write("add byte [r8+%d], %d", offset, t.Value)
			flags = offset == 0

		case token.SubType:
			asm.write("sub byte [r8+%d], %d", offset, t.Value)
			flags = offset == 0

		case token.InType:
			asm.write("call read")
			asm.write("mov [r8+%d], al", offset)
			flags = false

		case token.OutType:
			asm.write("mov al, [r8+%d]", offset)
			asm.write("call write")
			flags = false

		case token.OpenType:
			compare()
			asm.write("je close_loop_%d", i)
			asm.write("open_loop_%d:", i)
			flags = false

		case token.CloseType:
			compare()
			asm.write("jne open_loop_%d", t.Jump)
			asm.write("close_loop_%d:", t.Jump)
			flags = false

		case token.MulAddType, token.MulSubType:
			if !loaded {
				asm.write("movzx ecx, byte [r8+%d]", offset)
			}

			op := "add"
			if t.Type == token.MulSubType {
				op = "sub"
			}

			if t.Value == 1 {
				asm.write("%s [r8+%d], cl", op, offset+int(t.Move))
			} else {
				asm.write("imul eax, ecx, %d", t.Value)
				asm.write("%s [r8+%d], al", op, offset+int(t.Move))
			}

			// The loaded value is stale if its own cell was just modified.
			loaded = t.Move != 0
			flags = false

		case token.ScanRightType, token.ScanLeftType:
			flush()

			step := int(t.Move)
			if t.Type == token.ScanLeftType {
				step = -step
			}

			asm.write("jmp scan_test_%d", i)
			asm.write("scan_%d:", i)
			asm.write("add r8, %d", step)
			asm.write("scan_test_%d:", i)
			asm.write("cmp byte [r8], 0")
			asm.write("jne scan_%d", i)
			flags = false

		case token.ZeroType:
			asm.write("mov byte [r8+%d], 0", offset)
			flags = false
		}
	}

	asm.write("call flush")
	asm.write("mov eax, 60")
	asm.write("xor edi, edi")
	asm.write("syscall")

	// Write adds the byte in al to the output buffer, flushing it if it's
	// full or the byte is a newline.
	asm.write("write:")
	asm.write("mov [r10+r9], al")
	asm.write("inc r9")
	asm.write("cmp al, 10")
	asm.write("je flush")
	asm.write("cmp r9, %d", bufferSize)
	asm.write("je flush")
	asm.write("ret")

	// Flush writes the output buffer to stdout.
	asm.write("flush:")
	asm.write("xor ebx, ebx")
	asm.write("flush_next:")
	asm.write("cmp rbx, r9")
	asm.write("jae flush_done")
	asm.write("mov eax, 1")
	asm.write("mov edi, 1")
	asm.write("lea rsi, [r10+rbx]")
	asm.write("mov rdx, r9")
	asm.write("sub rdx, rbx")
	asm.write("syscall")
	asm.write("test rax, rax")
	asm.write("jle flush_done")
	asm.write("add rbx, rax")
	asm.write("jmp flush_next")
	asm.write("flush_done:")
	asm.write("xor r9d, r9d")
	asm.write("ret")

	// Read returns the next byte of input in al, refilling the input buffer
	// from stdin if it's empty. Zero is returned at the end of the input.
	asm.write("read:")
	asm.write("cmp r12, r13")
	asm.write("jb read_next")
	asm.write("call flush")
	asm.write("xor r12d, r12d")
	asm.write("xor r13d, r13d")
	asm.write("xor eax, eax")
	asm.write("xor edi, edi")
	asm.write("mov rsi, input")
	asm.write("mov edx, %d", bufferSize)
	asm.write("syscall")
	asm.write("test rax, rax")
	asm.write("jg read_filled")
	asm.write("xor eax, eax")
	asm.write("ret")
	asm.write("read_filled:")
	asm.write("mov r13, rax")
	asm.write("read_next:")
	asm.write("mov al, [input+r12]")
	asm.write("inc r12")
	asm.write("ret")

	asm.write("section .bss")
	asm.write("stack: resb %d", 1024*128) // 128K
	asm.write("output: resb %d", bufferSize)
	asm.write("input: resb %d", bufferSize)

	return asm
}
