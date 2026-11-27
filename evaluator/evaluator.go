package evaluator

import (
	"bufio"
	"bytes"
	"unsafe"

	"github.com/nomad-software/bfg/ir"
	"github.com/nomad-software/bfg/token"
)

const (
	stackSize = 1024 * 128
	stackMask = stackSize - 1
)

// Evaluate executes the program as it reads it.
func Evaluate(tokens []token.Token, input *bufio.Reader, output *bufio.Writer) {
	n := len(tokens)
	switch {
	case n < 256:
		evalSmall(tokens, input, output)
	case n < 4096:
		evalMedium(tokens, input, output)
	case n < 12288:
		evalLarge(tokens, input, output)
	default:
		exec(ir.Compile(tokens, nil), input, output)
	}
}

//go:noinline
func evalSmall(tokens []token.Token, input *bufio.Reader, output *bufio.Writer) {
	var buf [256]ir.Op
	exec(ir.Compile(tokens, buf[:0]), input, output)
}

//go:noinline
func evalMedium(tokens []token.Token, input *bufio.Reader, output *bufio.Writer) {
	var buf [4096]ir.Op
	exec(ir.Compile(tokens, buf[:0]), input, output)
}

//go:noinline
func evalLarge(tokens []token.Token, input *bufio.Reader, output *bufio.Writer) {
	var buf [12288]ir.Op
	exec(ir.Compile(tokens, buf[:0]), input, output)
}

func exec(code []ir.Op, input *bufio.Reader, output *bufio.Writer) {
	var stack [stackSize]byte
	ptr := 0
	var pc uintptr
	codeBase := unsafe.Pointer(&code[0])

	for {
		inst := *(*ir.Op)(unsafe.Add(codeBase, pc*8))
		pc++

		switch ir.OpCode(inst) {
		case ir.OpAdd:
			stack[uint(ptr+int(int16(inst>>16)))&stackMask] += byte(inst >> 8)

		case ir.OpSet:
			stack[uint(ptr+int(int16(inst>>16)))&stackMask] = byte(inst >> 8)

		case ir.OpMove:
			ptr += int(int16(inst >> 16))

		case ir.OpMoveAdd:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			v := stack[src]
			stack[src] = 0
			stack[uint(ptr+int(int32(inst>>32)))&stackMask] += v

		case ir.OpMoveSub:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			v := stack[src]
			stack[src] = 0
			stack[uint(ptr+int(int32(inst>>32)))&stackMask] -= v

		case ir.OpCopy2Add:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			v := stack[src]
			stack[src] = 0
			stack[uint(ptr+int(int16(inst>>48)))&stackMask] += v
			stack[uint(ptr+int(int16(inst>>32)))&stackMask] += v

		case ir.OpCopy2SubAdd:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			v := stack[src]
			stack[src] = 0
			stack[uint(ptr+int(int16(inst>>48)))&stackMask] -= v
			stack[uint(ptr+int(int16(inst>>32)))&stackMask] += v

		case ir.OpAddThrough:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			tmp := uint(ptr+int(int16(inst>>48))) & stackMask
			v := stack[src] + stack[tmp]
			stack[tmp] = 0
			stack[src] = v
			stack[uint(ptr+int(int16(inst>>32)))&stackMask] += v

		case ir.OpMulAdd:
			v := stack[uint(ptr+int(int16(inst>>16)))&stackMask]
			stack[uint(ptr+int(int32(inst>>32)))&stackMask] += v * byte(inst>>8)

		case ir.OpMulAddZero:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			v := stack[src]
			stack[src] = 0
			stack[uint(ptr+int(int32(inst>>32)))&stackMask] += v * byte(inst>>8)

		case ir.OpEvenMulAddZero:
			src := uint(ptr+int(int16(inst>>16))) & stackMask
			if v := stack[src]; v != 0 {
				arg := uint32(inst >> 32)
				shift := uint(arg>>16) & 7
				mask := byte((1 << shift) - 1)
				if v&mask == 0 {
					inv := byte(arg >> 24)
					iters := ((v >> shift) * inv) & byte((1<<(8-shift))-1)
					stack[uint(ptr+int(int16(arg)))&stackMask] += iters * byte(inst>>8)
					stack[src] = 0
				} else {
					for {
					}
				}
			}

		case ir.OpDiv2Carry:
			base := ptr + int(int16(inst>>16))
			src := uint(base) & stackMask
			if n := stack[src]; n != 0 {
				arg := int32(inst >> 32)
				aIdx := uint(base+int(int8(arg))) & stackMask
				bIdx := uint(base+int(int8(arg>>8))) & stackMask
				cIdx := uint(base+int(int8(arg>>16))) & stackMask
				k := byte(inst >> 8)
				a0 := stack[aIdx]
				b0 := stack[bIdx]
				b1 := a0 + k - b0
				z1 := stack[cIdx] + b0
				m := n - 1
				fz := z1 + (m>>1)*k
				if m&1 != 0 {
					stack[bIdx] = k - b1
					fz += b1
				} else {
					stack[bIdx] = b1
				}
				stack[cIdx] = fz
				stack[aIdx] = 0
				stack[src] = 0
			}

		case ir.OpLoopMoveAdd:
			p := ptr + int(int16(inst>>16))
			srcOff := int(int16(inst >> 48))
			dstOff := int(int16(inst >> 32))
			step := int(int8(inst >> 8))
			if dstOff+step == srcOff && dstOff != 0 && srcOff != 0 {
				if stack[uint(p)&stackMask] != 0 {
					prev := uint(p+srcOff) & stackMask
					stack[uint(p+dstOff)&stackMask] += stack[prev]
					p += step
					for stack[uint(p)&stackMask] != 0 {
						cur := uint(p+srcOff) & stackMask
						stack[prev] = stack[cur]
						prev = cur
						p += step
					}
					stack[prev] = 0
				}
			} else {
				for stack[uint(p)&stackMask] != 0 {
					s := uint(p+srcOff) & stackMask
					v := stack[s]
					stack[s] = 0
					stack[uint(p+dstOff)&stackMask] += v
					p += step
				}
			}
			ptr = p

		case ir.OpLoopAdd:
			p := ptr + int(int16(inst>>16))
			off := int(int16(inst >> 48))
			step := int(int16(inst >> 32))
			val := byte(inst >> 8)
			for stack[uint(p)&stackMask] != 0 {
				stack[uint(p+off)&stackMask] += val
				p += step
			}
			ptr = p

		case ir.OpLoopSet:
			p := ptr + int(int16(inst>>16))
			off := int(int16(inst >> 48))
			step := int(int16(inst >> 32))
			val := byte(inst >> 8)
			for stack[uint(p)&stackMask] != 0 {
				stack[uint(p+off)&stackMask] = val
				p += step
			}
			ptr = p

		case ir.OpLoopAddThrough:
			p := ptr + int(int16(inst>>16))
			arg := int32(inst >> 32)
			srcOff := int(int8(arg))
			tmpOff := int(int8(arg >> 8))
			dstOff := int(int8(arg >> 16))
			step := int(int8(arg >> 24))
			if byte(inst>>8) == 0 {
				for stack[uint(p)&stackMask] != 0 {
					s := uint(p+srcOff) & stackMask
					t := uint(p+tmpOff) & stackMask
					v := stack[s] + stack[t]
					stack[t] = 0
					stack[s] = v
					stack[uint(p+dstOff)&stackMask] += v
					p += step
				}
			} else {
				for stack[uint(p)&stackMask] != 0 {
					t := uint(p) & stackMask
					s := uint(p+srcOff) & stackMask
					v := stack[s] + stack[t] - 1
					stack[t] = 1
					stack[s] = v
					stack[uint(p+dstOff)&stackMask] += v
					p += step
				}
			}
			ptr = p

		case ir.OpScanRight1:
			ptr += int(int16(inst >> 16))
			if stack[uint(ptr)&stackMask] != 0 {
				idx := bytes.IndexByte(stack[uint(ptr)&stackMask:], 0)
				if idx >= 0 {
					ptr += idx
				}
			}

		case ir.OpScan:
			p := ptr + int(int16(inst>>16))
			step := int(int32(inst >> 32))
			for stack[uint(p)&stackMask] != 0 {
				p += step
			}
			ptr = p

		case ir.OpOpen, ir.OpIf:
			ptr += int(int16(inst >> 16))
			if stack[uint(ptr)&stackMask] == 0 {
				pc = uintptr(int32(inst >> 32))
			}

		case ir.OpClose:
			ptr += int(int16(inst >> 16))
			if stack[uint(ptr)&stackMask] != 0 {
				pc = uintptr(int32(inst >> 32))
			}

		case ir.OpIn:
			stack[uint(ptr+int(int16(inst>>16)))&stackMask], _ = input.ReadByte()

		case ir.OpOut:
			c := stack[uint(ptr+int(int16(inst>>16)))&stackMask]
			output.WriteByte(c)
			if c == '\n' {
				output.Flush()
			}

		case ir.OpEOF:
			output.Flush()
			return
		}
	}
}
