package lexer

import (
	"math"

	"github.com/nomad-software/bfg/token"
)

// Lexer is the instance of the lexer.
type Lexer struct {
	Tokens []token.Token // Lexed tokens
}

// opTable classifies each byte as a Brainfuck operator (non-zero) or comment (0).
var opTable = [256]uint8{
	token.Right: 1,
	token.Left:  2,
	token.Add:   3,
	token.Sub:   4,
	token.In:    5,
	token.Out:   6,
	token.Open:  7,
	token.Close: 8,
}

type mulOp struct {
	move  int16
	value byte
	sub   bool
}

// New creates a new instance of the lexer.
func New(input []byte) *Lexer {
	n := len(input)
	tokens := make([]token.Token, 0, n/2+16)

	var loopBuf [64]int32
	loops := loopBuf[:0]

	var mulBuf [32]mulOp

	i := 0
nextToken:
	for i < n {
		op := opTable[input[i]]
		i++
		if op == 0 {
			continue
		}

		switch op {
		case 1: // Right '>'
			move := 1
			for i < n {
				nb := input[i]
				if nb == token.Right {
					move++
					i++
					if move == math.MaxInt16 {
						break
					}
				} else if opTable[nb] == 0 {
					i++
				} else {
					break
				}
			}
			tokens = append(tokens, token.Token{Type: token.RightType, Move: int16(move)})

		case 2: // Left '<'
			move := 1
			for i < n {
				nb := input[i]
				if nb == token.Left {
					move++
					i++
					if move == math.MaxInt16 {
						break
					}
				} else if opTable[nb] == 0 {
					i++
				} else {
					break
				}
			}
			tokens = append(tokens, token.Token{Type: token.LeftType, Move: int16(move)})

		case 3: // Add '+'
			val := byte(1)
			for i < n {
				nb := input[i]
				if nb == token.Add {
					val++
					i++
				} else if opTable[nb] == 0 {
					i++
				} else {
					break
				}
			}
			tokens = append(tokens, token.Token{Type: token.AddType, Value: val})

		case 4: // Sub '-'
			val := byte(1)
			for i < n {
				nb := input[i]
				if nb == token.Sub {
					val++
					i++
				} else if opTable[nb] == 0 {
					i++
				} else {
					break
				}
			}
			tokens = append(tokens, token.Token{Type: token.SubType, Value: val})

		case 5: // In ','
			tokens = append(tokens, token.Token{Type: token.InType})

		case 6: // Out '.'
			tokens = append(tokens, token.Token{Type: token.OutType})

		case 7: // Open '['
			// Fast path for contiguous [-] or [+] without table lookups.
			if i+1 < n && input[i+1] == token.Close && (input[i] == token.Sub || input[i] == token.Add) {
				tokens = append(tokens, token.Token{Type: token.ZeroType})
				i += 2
				continue
			}

			for i < n && opTable[input[i]] == 0 {
				i++
			}
			if i < n {
				first := input[i]

				// Zero loop with comments/spaces: [ - ] or [ + ]
				if first == token.Sub || first == token.Add {
					j := i + 1
					for j < n && opTable[input[j]] == 0 {
						j++
					}
					if j < n && input[j] == token.Close {
						tokens = append(tokens, token.Token{Type: token.ZeroType})
						i = j + 1
						continue
					}
				}

				// Scan loop: [>>>] or [<<<]
				if first == token.Right || first == token.Left {
					j := i + 1
					cnt := 1
					for j < n {
						nb := input[j]
						if nb == first {
							cnt++
							j++
						} else if opTable[nb] == 0 {
							j++
						} else {
							break
						}
					}
					if j < n && input[j] == token.Close && cnt <= math.MaxInt16 {
						if first == token.Right {
							tokens = append(tokens, token.Token{Type: token.ScanRightType, Move: int16(cnt)})
						} else {
							tokens = append(tokens, token.Token{Type: token.ScanLeftType, Move: int16(cnt)})
						}
						i = j + 1
						continue
					}
				}

				// Multiplication / copy loop: flat loop with netMove == 0 and delta0 == -1.
				if first != token.Open && first != token.Close && first != token.In && first != token.Out {
					j := i
					move := 0
					delta0 := byte(0)
					mOps := mulBuf[:0]
					validMul := true

					for j < n {
						nb := input[j]
						j++
						switch nb {
						case token.Right:
							move++
							for j < n && input[j] == token.Right {
								move++
								j++
							}
						case token.Left:
							move--
							for j < n && input[j] == token.Left {
								move--
								j++
							}
						case token.Add:
							cnt := byte(1)
							for j < n {
								c := input[j]
								if c == token.Add {
									cnt++
									j++
								} else if opTable[c] == 0 {
									j++
								} else {
									break
								}
							}
							if move == 0 {
								delta0 += cnt
							} else if move >= math.MinInt16 && move <= math.MaxInt16 && len(mOps) < len(mulBuf) {
								mOps = append(mOps, mulOp{move: int16(move), value: cnt, sub: false})
							} else {
								validMul = false
							}
						case token.Sub:
							cnt := byte(1)
							for j < n {
								c := input[j]
								if c == token.Sub {
									cnt++
									j++
								} else if opTable[c] == 0 {
									j++
								} else {
									break
								}
							}
							if move == 0 {
								delta0 -= cnt
							} else if move >= math.MinInt16 && move <= math.MaxInt16 && len(mOps) < len(mulBuf) {
								mOps = append(mOps, mulOp{move: int16(move), value: cnt, sub: true})
							} else {
								validMul = false
							}
						case token.Close:
							if validMul && move == 0 && delta0 == 255 {
								for _, m := range mOps {
									if m.sub {
										tokens = append(tokens, token.Token{Type: token.MulSubType, Move: m.move, Value: m.value})
									} else {
										tokens = append(tokens, token.Token{Type: token.MulAddType, Move: m.move, Value: m.value})
									}
								}
								tokens = append(tokens, token.Token{Type: token.ZeroType})
								i = j
								continue nextToken
							}
							validMul = false
						case token.Open, token.In, token.Out:
							validMul = false
						}
						if !validMul {
							break
						}
					}
				}
			}

			loops = append(loops, int32(len(tokens)))
			tokens = append(tokens, token.Token{Type: token.OpenType})

		case 8: // Close ']'
			last := len(loops) - 1
			jump := loops[last]
			loops = loops[:last]
			tokens[jump].Jump = int32(len(tokens))
			tokens = append(tokens, token.Token{Type: token.CloseType, Jump: jump})
		}
	}

	tokens = append(tokens, token.Token{Type: token.EOFType})
	return &Lexer{Tokens: tokens}
}
