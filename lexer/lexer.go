package lexer

import (
	"github.com/nomad-software/bfg/token"
)

// Lexer is the instance of the lexer.
type Lexer struct {
	input   []byte        // The sanitised program being scanned.
	loops   []int32       // Indexes of open token types
	loopBuf [32]int32     // Initial backing store for the loop indexes.
	Tokens  []token.Token // Lexed tokens
}

// Valid contains a one for every byte that is a valid operator.
var valid = [256]uint8{
	token.Add: 1, token.Sub: 1, token.Right: 1, token.Left: 1,
	token.Open: 1, token.Close: 1, token.Out: 1, token.In: 1,
}

// Repeating maps operators that collapse into a single token when repeated
// onto themselves, everything else is mapped to zero.
var repeating = [256]byte{
	token.Add: token.Add, token.Sub: token.Sub,
	token.Right: token.Right, token.Left: token.Left,
}

// New creates a new instance of the lexer.
func New(input []byte) *Lexer {
	l := &Lexer{}
	l.input = sanitise(input)
	l.Tokens = make([]token.Token, 0, countTokens(l.input))
	l.loops = l.loopBuf[:0]
	l.run()
	return l
}

// Sanitise removes all invalid operators from the input.
func sanitise(input []byte) []byte {
	result := make([]byte, len(input))
	n := 0

	// Every byte is written but the write position only moves on for valid
	// operators, this avoids an unpredictable branch on comment heavy input.
	for _, op := range input {
		result[n] = op
		n += int(valid[op])
	}

	return result[:n]
}

// CountTokens returns an upper bound of the amount of tokens the sanitised
// input can produce, so the tokens can be allocated once.
func countTokens(input []byte) int {
	count := 1 // EOF
	prev := byte(0)

	for _, op := range input {
		if op != prev {
			count++
		}
		prev = repeating[op]
	}

	return count
}

// Emit emits a token.
func (l *Lexer) emit(t token.TokenType, move int, value byte) {
	l.Tokens = append(l.Tokens, token.Token{
		Type:  t,
		Move:  int32(move),
		Value: value,
	})
}

// Run runs the lexer.
func (l *Lexer) run() {
	input := l.input

	for i := 0; i < len(input); {
		b := input[i]
		i++

		switch b {
		case token.Right, token.Left, token.Add, token.Sub:
			count := 1
			for i < len(input) && input[i] == b {
				count++
				i++
			}

			switch b {
			case token.Right:
				l.emit(token.RightType, count, 0)
			case token.Left:
				l.emit(token.LeftType, count, 0)
			case token.Add:
				l.emit(token.AddType, 0, byte(count))
			case token.Sub:
				l.emit(token.SubType, 0, byte(count))
			}

		case token.In:
			l.emit(token.InType, 0, 0)

		case token.Out:
			l.emit(token.OutType, 0, 0)

		case token.Open:
			if next, ok := l.lexZeroLoop(i); ok {
				i = next
			} else if next, ok := l.lexScanLoop(i); ok {
				i = next
			} else if next, ok := l.lexMulLoop(i); ok {
				i = next
			} else {
				l.loops = append(l.loops, int32(len(l.Tokens)))
				l.emit(token.OpenType, 0, 0)
			}

		case token.Close:
			open := l.loops[len(l.loops)-1]
			l.loops = l.loops[:len(l.loops)-1]

			l.Tokens[open].Jump = int32(len(l.Tokens))
			l.Tokens = append(l.Tokens, token.Token{Type: token.CloseType, Jump: open})
		}
	}

	l.emit(token.EOFType, 0, 0)
}

// LexZeroLoop tries to lex a loop that zeroes the current cell, e.g. [-]
// The passed position is the one following the open operator. On success the
// position following the loop is returned.
func (l *Lexer) lexZeroLoop(i int) (int, bool) {
	input := l.input

	if i+1 < len(input) && input[i] == token.Sub && input[i+1] == token.Close {
		l.emit(token.ZeroType, 0, 0)
		return i + 2, true
	}

	return 0, false
}

// LexScanLoop tries to lex a loop that only moves the pointer, e.g. [>>]
// The passed position is the one following the open operator. On success the
// position following the loop is returned.
func (l *Lexer) lexScanLoop(i int) (int, bool) {
	input := l.input

	if i >= len(input) || input[i] == token.Close {
		return 0, false
	}

	tok := token.ZeroType
	move := 0

	for ; i < len(input); i++ {
		switch input[i] {
		case token.Right:
			tok = token.ScanRightType
			move++

		case token.Left:
			tok = token.ScanLeftType
			move++

		case token.Close:
			l.emit(tok, move, 0)
			return i + 1, true

		default:
			return 0, false
		}
	}

	return 0, false
}

// LexMulLoop tries to lex a loop that multiplies the current cell into others,
// e.g. [->+++>+++++++<<]
// The passed position is the one following the open operator. On success the
// position following the loop is returned.
func (l *Lexer) lexMulLoop(i int) (int, bool) {
	input := l.input

	if i+1 >= len(input) || input[i] != token.Sub {
		return 0, false
	}

	if b := input[i+1]; b != token.Right && b != token.Left {
		return 0, false
	}

	// Find the end of the loop making sure it's a simple one.
	end := i + 2
	for ; end < len(input); end++ {
		b := input[end]

		if b == token.Open || b == token.In || b == token.Out {
			return 0, false
		}

		if b == token.Close {
			break
		}
	}

	if end == len(input) {
		return 0, false
	}

	body := input[i+1 : end]
	move := 0

	for x := 0; x < len(body); x++ {
		b := body[x]

		switch b {
		case token.Right:
			move++

		case token.Left:
			move--

		case token.Add, token.Sub:
			value := byte(1)
			for x+1 < len(body) && body[x+1] == b {
				value++
				x++
			}

			if b == token.Add {
				l.emit(token.MulAddType, move, value)
			} else {
				l.emit(token.MulSubType, move, value)
			}
		}
	}

	l.emit(token.ZeroType, 0, 0)

	return end + 1, true
}
