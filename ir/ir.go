package ir

import (
	"math/bits"

	"github.com/nomad-software/bfg/token"
)

const (
	// MaxOffset is the maximum deferred pointer offset before flushing an explicit OpMove.
	MaxOffset   = 16000
	lookbackMax = 16
)

// OpCode identifies an optimized IR instruction.
type OpCode uint8

const (
	OpEOF OpCode = iota
	OpAdd
	OpSet
	OpMove
	OpMoveAdd
	OpMoveSub
	OpCopy2Add
	OpCopy2SubAdd
	OpAddThrough
	OpMulAdd
	OpMulAddZero
	OpEvenMulAddZero
	OpDiv2Carry
	OpLoopMoveAdd
	OpLoopAdd
	OpLoopSet
	OpLoopAddThrough
	OpScanRight1
	OpScan
	OpOpen
	OpIf
	OpClose
	OpIn
	OpOut
)

// Op packs an optimized IR instruction into a single 64-bit word:
//
//	bits  0.. 7: op  (OpCode)
//	bits  8..15: val (byte)
//	bits 16..31: a   (int16)
//	bits 32..63: arg (int32)
type Op uint64

// MakeOp constructs a packed 64-bit Op.
func MakeOp(op OpCode, a int16, arg int32, val byte) Op {
	return Op(uint64(op) | uint64(val)<<8 | uint64(uint16(a))<<16 | uint64(uint32(arg))<<32)
}

func (o Op) Op() OpCode { return OpCode(o) }
func (o Op) Val() byte  { return byte(o >> 8) }
func (o Op) A() int16   { return int16(o >> 16) }
func (o Op) Arg() int32 { return int32(o >> 32) }

func (o Op) withVal(v byte) Op {
	return (o &^ (0xff << 8)) | Op(uint64(v)<<8)
}

func (o Op) withArg(arg int32) Op {
	return (o & 0xffffffff) | Op(uint64(uint32(arg))<<32)
}

// PackTwoInt16 packs two signed 16-bit integers into one int32.
func PackTwoInt16(a, b int16) int32 {
	return (int32(a) << 16) | int32(uint16(b))
}

// UnpackTwoInt16 unpacks two signed 16-bit integers from one int32.
func UnpackTwoInt16(v int32) (int16, int16) {
	return int16(v >> 16), int16(v)
}

func fitsInt8(v int32) bool {
	return v >= -128 && v <= 127
}

// PackFourInt8 packs four signed 8-bit integers into one int32.
func PackFourInt8(a, b, c, d int8) int32 {
	return int32(uint8(a)) | int32(uint8(b))<<8 | int32(uint8(c))<<16 | int32(uint8(d))<<24
}

type loopFrame struct {
	openIdx     int32
	prevBBStart int32
}

// modInv256 returns the multiplicative inverse of odd byte x modulo 256.
func modInv256(x byte) byte {
	inv := x
	inv *= 2 - x*inv
	inv *= 2 - x*inv
	inv *= 2 - x*inv
	return inv
}

func opReadsOrWrites(inst Op, off int16) (reads bool, writes bool) {
	switch inst.Op() {
	case OpAdd:
		if inst.A() == off {
			return true, true
		}
	case OpSet:
		if inst.A() == off {
			return false, true
		}
	case OpMoveAdd, OpMoveSub, OpMulAddZero, OpEvenMulAddZero:
		if inst.A() == off || int16(inst.Arg()) == off {
			return true, true
		}
	case OpMulAdd:
		if inst.A() == off {
			reads = true
		}
		if int16(inst.Arg()) == off {
			reads, writes = true, true
		}
	case OpCopy2Add, OpCopy2SubAdd, OpAddThrough:
		if inst.A() == off {
			return true, true
		}
		d1, d2 := UnpackTwoInt16(inst.Arg())
		if d1 == off || d2 == off {
			return true, true
		}
	case OpDiv2Carry:
		a := inst.A()
		arg := inst.Arg()
		if a == off || a+int16(int8(arg)) == off || a+int16(int8(arg>>8)) == off || a+int16(int8(arg>>16)) == off {
			return true, true
		}
	case OpOut:
		if inst.A() == off {
			return true, false
		}
	case OpIn:
		if inst.A() == off {
			return false, true
		}
	default:
		return true, true
	}
	return reads, writes
}

// eliminateDeadStores removes or downgrades ops in code[bbStart:] whose writes
// to off are unconditionally overwritten by a subsequent OpSet at off.
func eliminateDeadStores(code []Op, bbStart int, off int16) []Op {
	limit := bbStart
	if len(code)-lookbackMax > limit {
		limit = len(code) - lookbackMax
	}
	for j := len(code) - 1; j >= limit; j-- {
		inst := code[j]
		switch inst.Op() {
		case OpAdd, OpSet:
			if inst.A() == off {
				copy(code[j:], code[j+1:])
				code = code[:len(code)-1]
			}

		case OpMulAdd:
			if inst.A() == off {
				return code
			}
			if int16(inst.Arg()) == off {
				copy(code[j:], code[j+1:])
				code = code[:len(code)-1]
			}

		case OpMoveAdd, OpMoveSub, OpMulAddZero:
			if inst.A() == off {
				return code
			}
			if int16(inst.Arg()) == off {
				src := inst.A()
				code[j] = MakeOp(OpSet, src, 0, 0)
				prefix := eliminateDeadStores(code[:j], bbStart, src)
				removed := j - len(prefix)
				if removed > 0 {
					copy(code[len(prefix):], code[j:])
					code = code[:len(code)-removed]
					j -= removed
				}
			}

		case OpCopy2Add:
			if inst.A() == off {
				return code
			}
			d1, d2 := UnpackTwoInt16(inst.Arg())
			if d1 == off && d2 != off {
				code[j] = MakeOp(OpMoveAdd, inst.A(), int32(d2), 0)
			} else if d2 == off && d1 != off {
				code[j] = MakeOp(OpMoveAdd, inst.A(), int32(d1), 0)
			} else if d1 == off && d2 == off {
				src := inst.A()
				code[j] = MakeOp(OpSet, src, 0, 0)
				prefix := eliminateDeadStores(code[:j], bbStart, src)
				removed := j - len(prefix)
				if removed > 0 {
					copy(code[len(prefix):], code[j:])
					code = code[:len(code)-removed]
					j -= removed
				}
			}

		case OpCopy2SubAdd, OpAddThrough, OpEvenMulAddZero, OpDiv2Carry:
			r, w := opReadsOrWrites(inst, off)
			if r || w {
				return code
			}

		case OpOut, OpIn:
			if inst.A() == off {
				return code
			}

		default:
			return code
		}
	}
	return code
}

func emitAddSlow(code []Op, bbStart int, off int16, delta byte) []Op {
	limit := bbStart
	if len(code)-lookbackMax > limit {
		limit = len(code) - lookbackMax
	}
	for j := len(code) - 1; j >= limit; j-- {
		inst := code[j]
		op := inst.Op()
		if op == OpAdd && inst.A() == off {
			newVal := inst.Val() + delta
			if newVal == 0 {
				copy(code[j:], code[j+1:])
				return code[:len(code)-1]
			}
			code[j] = inst.withVal(newVal)
			return code
		}
		if op == OpSet && inst.A() == off {
			code[j] = inst.withVal(inst.Val() + delta)
			return code
		}
		r, w := opReadsOrWrites(inst, off)
		if r || w {
			break
		}
	}
	return append(code, MakeOp(OpAdd, off, 0, delta))
}

func emitZero(code []Op, bbStart int, off int16) []Op {
	mulCount := 0
	for j := len(code) - 1; j >= bbStart; j-- {
		inst := code[j]
		if inst.Op() == OpMulAdd && inst.A() == off && int16(inst.Arg()) != off {
			mulCount++
		} else {
			break
		}
	}

	if mulCount == 1 {
		last := len(code) - 1
		inst := code[last]
		switch inst.Val() {
		case 1:
			code[last] = MakeOp(OpMoveAdd, off, inst.Arg(), 0)
		case 255:
			code[last] = MakeOp(OpMoveSub, off, inst.Arg(), 0)
		default:
			code[last] = MakeOp(OpMulAddZero, off, inst.Arg(), inst.Val())
		}
		return code
	}

	if mulCount == 2 {
		i1 := len(code) - 2
		i2 := len(code) - 1
		v1 := code[i1].Val()
		v2 := code[i2].Val()
		d1 := int16(code[i1].Arg())
		d2 := int16(code[i2].Arg())

		if v1 == 1 && v2 == 1 {
			if i1 > bbStart && code[i1-1].Op() == OpMoveAdd && int16(code[i1-1].Arg()) == off {
				src := code[i1-1].A()
				if d1 == src && d2 != src && d2 != off {
					code[i1-1] = MakeOp(OpAddThrough, src, PackTwoInt16(off, d2), 0)
					return code[:i1]
				}
				if d2 == src && d1 != src && d1 != off {
					code[i1-1] = MakeOp(OpAddThrough, src, PackTwoInt16(off, d1), 0)
					return code[:i1]
				}
			}
			code[i1] = MakeOp(OpCopy2Add, off, PackTwoInt16(d1, d2), 0)
			return code[:i2]
		}
		if v1 == 255 && v2 == 1 {
			code[i1] = MakeOp(OpCopy2SubAdd, off, PackTwoInt16(d1, d2), 0)
			return code[:i2]
		}
		if v1 == 1 && v2 == 255 {
			code[i1] = MakeOp(OpCopy2SubAdd, off, PackTwoInt16(d2, d1), 0)
			return code[:i2]
		}
	}

	if mulCount >= 2 {
		last := len(code) - 1
		inst := code[last]
		switch inst.Val() {
		case 1:
			code[last] = MakeOp(OpMoveAdd, off, inst.Arg(), 0)
		case 255:
			code[last] = MakeOp(OpMoveSub, off, inst.Arg(), 0)
		default:
			code[last] = MakeOp(OpMulAddZero, off, inst.Arg(), inst.Val())
		}
		return code
	}

	code = eliminateDeadStores(code, bbStart, off)
	return append(code, MakeOp(OpSet, off, 0, 0))
}

func knownConst(code []Op, bbStart int, off int16) (byte, bool) {
	limit := bbStart
	if len(code)-lookbackMax > limit {
		limit = len(code) - lookbackMax
	}
	for j := len(code) - 1; j >= limit; j-- {
		inst := code[j]
		if inst.Op() == OpSet && inst.A() == off {
			return inst.Val(), true
		}
		_, w := opReadsOrWrites(inst, off)
		if w {
			return 0, false
		}
	}
	return 0, false
}

func tryInlineGuardedBlock(code []Op, openIdx int, prevBBStart int) ([]Op, int32, int, bool) {
	openMove := int32(code[openIdx].A())
	val, known := knownConst(code[:openIdx], prevBBStart, int16(openMove))
	if !known {
		return code, 0, len(code), false
	}

	if val == 0 {
		return code[:openIdx], openMove, prevBBStart, true
	}

	body := code[openIdx+1:]
	if len(body) > 32 {
		return code, 0, len(code), false
	}
	var saved [32]Op
	n := copy(saved[:], body)

	for i := 0; i < n; i++ {
		inst := saved[i]
		switch inst.Op() {
		case OpAdd, OpSet:
			if openMove+int32(inst.A()) > MaxOffset || openMove+int32(inst.A()) < -MaxOffset {
				return code, 0, len(code), false
			}
		case OpMoveAdd, OpMoveSub, OpMulAdd, OpMulAddZero:
			s := openMove + int32(inst.A())
			d := openMove + inst.Arg()
			if s > MaxOffset || s < -MaxOffset || d > MaxOffset || d < -MaxOffset {
				return code, 0, len(code), false
			}
		default:
			return code, 0, len(code), false
		}
	}

	code = code[:openIdx]
	for i := 0; i < n; i++ {
		inst := saved[i]
		switch inst.Op() {
		case OpAdd:
			code = emitAddSlow(code, prevBBStart, int16(openMove+int32(inst.A())), inst.Val())
		case OpSet:
			o := int16(openMove + int32(inst.A()))
			code = eliminateDeadStores(code, prevBBStart, o)
			code = append(code, MakeOp(OpSet, o, 0, inst.Val()))
		case OpMoveAdd, OpMoveSub, OpMulAdd, OpMulAddZero:
			code = append(code, MakeOp(inst.Op(), int16(openMove+int32(inst.A())), openMove+inst.Arg(), inst.Val()))
		}
	}
	return code, openMove, prevBBStart, true
}

// Compile lowers and optimizes a lexer token stream into compact IR instructions.
// Callers may pass a pre-allocated buf to avoid heap allocations.
func Compile(tokens []token.Token, buf []Op) []Op {
	var code []Op
	if buf != nil {
		code = buf[:0]
	} else {
		code = make([]Op, 0, len(tokens)+1)
	}

	var loopBuf [64]loopFrame
	loops := loopBuf[:0]

	off := int32(0)
	bbStart := 0

	for _, t := range tokens {
		switch t.Type {
		case token.RightType:
			off += int32(t.Move)
			if off > MaxOffset {
				code = append(code, MakeOp(OpMove, int16(off), 0, 0))
				off = 0
				bbStart = len(code)
			}

		case token.LeftType:
			off -= int32(t.Move)
			if off < -MaxOffset {
				code = append(code, MakeOp(OpMove, int16(off), 0, 0))
				off = 0
				bbStart = len(code)
			}

		case token.AddType:
			delta := t.Value
			if delta != 0 {
				if len(code) == bbStart {
					code = append(code, MakeOp(OpAdd, int16(off), 0, delta))
				} else {
					last := len(code) - 1
					inst := code[last]
					if inst.A() == int16(off) {
						op := inst.Op()
						if op == OpAdd {
							nv := inst.Val() + delta
							if nv == 0 {
								code = code[:last]
							} else {
								code[last] = inst.withVal(nv)
							}
							continue
						}
						if op == OpSet {
							code[last] = inst.withVal(inst.Val() + delta)
							continue
						}
					}
					code = emitAddSlow(code, bbStart, int16(off), delta)
				}
			}

		case token.SubType:
			delta := -t.Value
			if delta != 0 {
				if len(code) == bbStart {
					code = append(code, MakeOp(OpAdd, int16(off), 0, delta))
				} else {
					last := len(code) - 1
					inst := code[last]
					if inst.A() == int16(off) {
						op := inst.Op()
						if op == OpAdd {
							nv := inst.Val() + delta
							if nv == 0 {
								code = code[:last]
							} else {
								code[last] = inst.withVal(nv)
							}
							continue
						}
						if op == OpSet {
							code[last] = inst.withVal(inst.Val() + delta)
							continue
						}
					}
					code = emitAddSlow(code, bbStart, int16(off), delta)
				}
			}

		case token.ZeroType:
			code = emitZero(code, bbStart, int16(off))

		case token.MulAddType:
			dst := off + int32(t.Move)
			if dst > MaxOffset || dst < -MaxOffset {
				if off != 0 {
					code = append(code, MakeOp(OpMove, int16(off), 0, 0))
					off = 0
				}
				bbStart = len(code)
				dst = int32(t.Move)
			}
			if t.Value != 0 {
				code = append(code, MakeOp(OpMulAdd, int16(off), dst, t.Value))
			}

		case token.MulSubType:
			dst := off + int32(t.Move)
			if dst > MaxOffset || dst < -MaxOffset {
				if off != 0 {
					code = append(code, MakeOp(OpMove, int16(off), 0, 0))
					off = 0
				}
				bbStart = len(code)
				dst = int32(t.Move)
			}
			if t.Value != 0 {
				code = append(code, MakeOp(OpMulAdd, int16(off), dst, -t.Value))
			}

		case token.InType:
			code = append(code, MakeOp(OpIn, int16(off), 0, 0))
			bbStart = len(code)

		case token.OutType:
			code = append(code, MakeOp(OpOut, int16(off), 0, 0))
			bbStart = len(code)

		case token.ScanRightType:
			if t.Move == 1 {
				code = append(code, MakeOp(OpScanRight1, int16(off), 0, 0))
			} else {
				code = append(code, MakeOp(OpScan, int16(off), int32(t.Move), 0))
			}
			off = 0
			bbStart = len(code)

		case token.ScanLeftType:
			code = append(code, MakeOp(OpScan, int16(off), -int32(t.Move), 0))
			off = 0
			bbStart = len(code)

		case token.OpenType:
			loops = append(loops, loopFrame{
				openIdx:     int32(len(code)),
				prevBBStart: int32(bbStart),
			})
			code = append(code, MakeOp(OpOpen, int16(off), 0, 0))
			off = 0
			bbStart = len(code)

		case token.CloseType:
			last := len(loops) - 1
			frame := loops[last]
			loops = loops[:last]
			openIdx := int(frame.openIdx)
			body := code[openIdx+1:]

			if off == 0 {
				if newCode, newOff, newBB, handled := tryOptimizeZeroMoveLoop(code, openIdx, int(frame.prevBBStart), body); handled {
					code = newCode
					off = newOff
					bbStart = newBB
					continue
				}
			} else {
				if newCode, handled := tryOptimizeStridedLoop(code, openIdx, off, body); handled {
					code = newCode
					off = 0
					bbStart = len(code)
					continue
				}
			}

			code = append(code, MakeOp(OpClose, int16(off), int32(openIdx+1), 0))
			code[openIdx] = code[openIdx].withArg(int32(len(code)))
			off = 0
			bbStart = len(code)

		case token.EOFType:
			code = append(code, MakeOp(OpEOF, 0, 0, 0))
			return code
		}
	}

	code = append(code, MakeOp(OpEOF, 0, 0, 0))
	return code
}

func tryOptimizeStridedLoop(code []Op, openIdx int, step int32, body []Op) ([]Op, bool) {
	preMove := code[openIdx].A()

	if len(body) == 1 {
		inst := body[0]
		switch inst.Op() {
		case OpMoveAdd:
			if fitsInt8(step) {
				code[openIdx] = MakeOp(OpLoopMoveAdd, preMove, PackTwoInt16(inst.A(), int16(inst.Arg())), byte(int8(step)))
				return code[:openIdx+1], true
			}

		case OpAdd:
			if step >= -32768 && step <= 32767 {
				code[openIdx] = MakeOp(OpLoopAdd, preMove, PackTwoInt16(inst.A(), int16(step)), inst.Val())
				return code[:openIdx+1], true
			}

		case OpSet:
			if step >= -32768 && step <= 32767 {
				code[openIdx] = MakeOp(OpLoopSet, preMove, PackTwoInt16(inst.A(), int16(step)), inst.Val())
				return code[:openIdx+1], true
			}

		case OpAddThrough:
			tmp, dst := UnpackTwoInt16(inst.Arg())
			if fitsInt8(int32(inst.A())) && fitsInt8(int32(tmp)) && fitsInt8(int32(dst)) && fitsInt8(step) {
				code[openIdx] = MakeOp(OpLoopAddThrough, preMove, PackFourInt8(int8(inst.A()), int8(tmp), int8(dst), int8(step)), 0)
				return code[:openIdx+1], true
			}
		}
	}

	if len(body) == 3 &&
		body[0].Op() == OpAdd && body[0].A() == 0 && body[0].Val() == 255 &&
		body[1].Op() == OpAddThrough &&
		body[2].Op() == OpAdd && body[2].A() == 0 && body[2].Val() == 1 {
		tmp, dst := UnpackTwoInt16(body[1].Arg())
		if tmp == 0 && fitsInt8(int32(body[1].A())) && fitsInt8(int32(dst)) && fitsInt8(step) {
			code[openIdx] = MakeOp(OpLoopAddThrough, preMove, PackFourInt8(int8(body[1].A()), 0, int8(dst), int8(step)), 1)
			return code[:openIdx+1], true
		}
	}

	return code, false
}

func tryOptimizeZeroMoveLoop(code []Op, openIdx int, prevBBStart int, body []Op) ([]Op, int32, int, bool) {
	if len(body) == 4 &&
		body[0].Op() == OpAdd && body[0].A() == 0 && body[0].Val() == 255 &&
		body[1].Op() == OpAdd &&
		body[2].Op() == OpCopy2SubAdd &&
		body[3].Op() == OpMoveAdd {
		aOff := body[1].A()
		bOff := body[2].A()
		subDst, cOff := UnpackTwoInt16(body[2].Arg())
		if subDst == aOff && body[3].A() == aOff && int16(body[3].Arg()) == bOff &&
			aOff != 0 && bOff != 0 && cOff != 0 && aOff != bOff && aOff != cOff && bOff != cOff &&
			fitsInt8(int32(aOff)) && fitsInt8(int32(bOff)) && fitsInt8(int32(cOff)) {
			openMove := int32(code[openIdx].A())
			code = code[:openIdx]
			bb := prevBBStart
			if openMove > MaxOffset-128 || openMove < -MaxOffset+128 {
				if openMove != 0 {
					code = append(code, MakeOp(OpMove, int16(openMove), 0, 0))
					openMove = 0
				}
				bb = len(code)
			}
			code = append(code, MakeOp(OpDiv2Carry, int16(openMove), PackFourInt8(int8(aOff), int8(bOff), int8(cOff), 0), body[1].Val()))
			return code, openMove, bb, true
		}
	}

	onlyAddSet := true
	hasSet := false
	zero0 := false

	for _, inst := range body {
		switch inst.Op() {
		case OpOpen, OpIf, OpClose, OpScan, OpScanRight1, OpMove,
			OpLoopMoveAdd, OpLoopAdd, OpLoopSet, OpLoopAddThrough:
			return code, 0, len(code), false
		case OpIn, OpOut:
			onlyAddSet = false
			if inst.Op() == OpIn && inst.A() == 0 {
				zero0 = false
			}
		case OpAdd:
			if inst.A() == 0 {
				zero0 = false
			}
		case OpSet:
			hasSet = true
			if inst.A() == 0 {
				zero0 = (inst.Val() == 0)
			}
		case OpMoveAdd, OpMoveSub, OpMulAddZero:
			onlyAddSet = false
			if inst.A() == 0 {
				zero0 = true
			}
			if int16(inst.Arg()) == 0 {
				zero0 = false
			}
		case OpCopy2Add, OpCopy2SubAdd:
			onlyAddSet = false
			if inst.A() == 0 {
				zero0 = true
			}
			d1, d2 := UnpackTwoInt16(inst.Arg())
			if d1 == 0 || d2 == 0 {
				zero0 = false
			}
		case OpAddThrough:
			onlyAddSet = false
			tmp, dst := UnpackTwoInt16(inst.Arg())
			if tmp == 0 {
				zero0 = true
			}
			if inst.A() == 0 || dst == 0 {
				zero0 = false
			}
		case OpMulAdd, OpEvenMulAddZero:
			onlyAddSet = false
			if int16(inst.Arg()) == 0 {
				zero0 = false
			}
		case OpDiv2Carry:
			onlyAddSet = false
			a := inst.A()
			arg := inst.Arg()
			if a == 0 || a+int16(int8(arg)) == 0 {
				zero0 = true
			}
			if a+int16(int8(arg>>8)) == 0 || a+int16(int8(arg>>16)) == 0 {
				zero0 = false
			}
		default:
			return code, 0, len(code), false
		}
	}

	if onlyAddSet {
		type addEntry struct {
			off int16
			val byte
		}
		var addsBuf [16]addEntry
		adds := addsBuf[:0]
		var setsBuf [16]addEntry
		sets := setsBuf[:0]

		delta0 := byte(0)
		ok := true

		for _, inst := range body {
			if inst.Op() == OpAdd {
				a := inst.A()
				if a == 0 {
					delta0 += inst.Val()
					continue
				}
				found := false
				for k := range adds {
					if adds[k].off == a {
						adds[k].val += inst.Val()
						found = true
						break
					}
				}
				if !found {
					if len(adds) == len(addsBuf) {
						ok = false
						break
					}
					adds = append(adds, addEntry{off: a, val: inst.Val()})
				}
			} else if inst.Op() == OpSet {
				a := inst.A()
				if a == 0 {
					ok = false
					break
				}
				found := false
				for k := range sets {
					if sets[k].off == a {
						sets[k].val = inst.Val()
						found = true
						break
					}
				}
				if !found {
					if len(sets) == len(setsBuf) {
						ok = false
						break
					}
					sets = append(sets, addEntry{off: a, val: inst.Val()})
				}
			}
		}

		if ok && hasSet {
			for _, s := range sets {
				for _, a := range adds {
					if s.off == a.off {
						ok = false
						break
					}
				}
				if !ok {
					break
				}
			}
		}

		if ok && delta0 != 0 {
			if delta0&1 == 1 {
				inv := modInv256(-delta0)

				if !hasSet {
					openMove := int32(code[openIdx].A())
					code = code[:openIdx]
					bb := prevBBStart

					fits := true
					for _, a := range adds {
						if a.val != 0 {
							dst := openMove + int32(a.off)
							if dst > MaxOffset || dst < -MaxOffset {
								fits = false
								break
							}
						}
					}
					if !fits {
						if openMove != 0 {
							code = append(code, MakeOp(OpMove, int16(openMove), 0, 0))
							openMove = 0
						}
						bb = len(code)
					}

					for _, a := range adds {
						factor := inv * a.val
						if factor != 0 {
							code = append(code, MakeOp(OpMulAdd, int16(openMove), openMove+int32(a.off), factor))
						}
					}
					code = emitZero(code, bb, int16(openMove))
					return code, openMove, bb, true
				}

				code = code[:openIdx+1]
				bb := len(code)
				for _, s := range sets {
					code = append(code, MakeOp(OpSet, s.off, 0, s.val))
				}
				for _, a := range adds {
					factor := inv * a.val
					if factor != 0 {
						code = append(code, MakeOp(OpMulAdd, 0, int32(a.off), factor))
					}
				}
				code = emitZero(code, bb, 0)
				if newCode, newOff, newBB, inlined := tryInlineGuardedBlock(code, openIdx, prevBBStart); inlined {
					return newCode, newOff, newBB, true
				}
				code[openIdx] = MakeOp(OpIf, code[openIdx].A(), int32(len(code)), 0)
				return code, 0, len(code), true
			}

			if !hasSet {
				var target addEntry
				nonZeroAdds := 0
				for _, a := range adds {
					if a.val != 0 {
						target = a
						nonZeroAdds++
					}
				}
				if nonZeroAdds == 1 {
					d := -delta0
					shift := uint32(bits.TrailingZeros8(d))
					odd := d >> shift
					inv := uint32(modInv256(odd))

					openMove := int32(code[openIdx].A())
					dst := openMove + int32(target.off)
					code = code[:openIdx]
					bb := prevBBStart
					if dst > MaxOffset || dst < -MaxOffset {
						if openMove != 0 {
							code = append(code, MakeOp(OpMove, int16(openMove), 0, 0))
							openMove = 0
						}
						dst = int32(target.off)
						bb = len(code)
					}
					packed := int32(uint16(int16(dst))) | int32(shift<<16) | int32(inv<<24)
					code = append(code, MakeOp(OpEvenMulAddZero, int16(openMove), packed, target.val))
					return code, openMove, bb, true
				}
			}
		}
	}

	if zero0 {
		if newCode, newOff, newBB, inlined := tryInlineGuardedBlock(code, openIdx, prevBBStart); inlined {
			return newCode, newOff, newBB, true
		}
		code[openIdx] = MakeOp(OpIf, code[openIdx].A(), int32(len(code)), 0)
		return code, 0, len(code), true
	}

	return code, 0, len(code), false
}
