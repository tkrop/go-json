package json

// FIXME: temporary interface to support `Next_` method for the raw scanner
// until the raw scanner supports the comments and whitespaces on `Next`.
type tempScanner interface {
	Scanner
	Next_(ctx ScanContext) (byte, []byte)
}

// FIXME: The current implementation of the CodeScanner is experimental since
// there is a huge inefficiency in how it joins comment-separated fragments.
// It would be way more efficient, if we can join fragments directly in the
// underlying scanner without creating new buffers and scanners each time.

// CodeScanner wraps a raw scanner and filters comments and whitespaces from
// the input stream joining plain and numeric fragments separated by comments.
type CodeScanner struct {
	// The underlying scanner being wrapped.
	scanner Scanner
	// The scanning mode used by the wrapper.
	mode Mode

	// Flag indicating whether there is a pending token preserved by the lookahead.
	pending bool
	// The position of the last token returned while lookahead is pending.
	pos Position
	// The type of the pending token preserved by the lookahead.
	typ byte
	// The pending token preserved by the lookahead.
	token []byte
}

// NewCodeScanner creates a new code scanner wrapping the given scanner and
// joining fragments separated by comments.
func NewCodeScanner(scanner Scanner) Scanner {
	return &CodeScanner{scanner: scanner, mode: scanner.GetMode()}
}

// SetMode sets the mode used by the underlying scanner and wrapper.
func (s *CodeScanner) SetMode(mode Mode) Scanner {
	s.scanner.SetMode(mode)
	s.mode = mode
	s.pending = false

	return s
}

// GetMode returns the current scanning mode.
func (s *CodeScanner) GetMode() Mode {
	return s.mode
}

// Position returns the pending lookahead position when one is active.
func (s *CodeScanner) Position() Position {
	if s.pending {
		return s.pos
	}

	return s.scanner.Position()
}

// Error returns the underlying scanner error.
func (s *CodeScanner) Error() error {
	//nolint:wrapcheck // no need to wrap scanner error.
	return s.scanner.Error()
}

// Next returns comment-separated fragments as one logical token.
func (s *CodeScanner) Next(ctx ScanContext) (byte, []byte) {
	if s.pending {
		s.pending = false

		return s.typ, s.token
	} else if s.mode&Relaxed == 0 {
		return s.scanner.Next(ctx)
	}

	typ, token := s.scanner.Next(ctx)
	if s.mode&Json != 0 || (typ != Plain && !s.numeric(typ)) {
		return typ, token
	}

	tokens := append([]byte(nil), token...)
	for {
		var next byte
		comment := false
		s.pos = s.scanner.Position()
		for {
			if scanner, ok := s.scanner.(tempScanner); ok {
				next, token = scanner.Next_(s.next(ctx))
			} else {
				// #no-cover: temporary code that will be removed.
				next, token = s.scanner.Next(s.next(ctx))
			}
			switch next {
			case Space:
				continue
			case Comment, CommentMulti:
				comment = true

				continue
			}

			break
		}

		if !comment || (next != Plain && !s.numeric(next)) {
			s.pending, s.typ, s.token = true, next, token

			return typ, tokens
		}

		tokens, typ = s.join(tokens, token)
	}
}

// join combines comment-separated fragments as a number or plain text.
//
// FIXME: This function is currently not performant since it creates new
// allocations for each join operation. The better approach would be to
// continue operating on the existing buffer/reader if possible. We
// should also avoid creating multiple scanners.
func (s *CodeScanner) join(tokens, token []byte) ([]byte, byte) {
	ntokens := append(append([]byte(nil), tokens...), token...)
	scanner := NewScanner(NewBuffer(ntokens))
	typ, ntoken := scanner.Next(RootValue)
	if s.numeric(typ) && len(ntoken) == len(ntokens) {
		return ntokens, typ
	}

	return append(append(tokens, ' '), token...), Plain
}

// next returns the appropriate next scanning context based on the
// current context. This is used to determine how the scanner should interpret
// the next token in the stream.
func (s *CodeScanner) next(ctx ScanContext) ScanContext {
	switch ctx {
	case ArrayValue:
		return ArrayValue
	case ObjectKey:
		return ObjectColon
	case ObjectColon:
		return ObjectValue
	case ObjectValue:
		return ObjectKey
	default:
		return RootEnd
	}
}

// numeric returns true if the given token type represents a numeric
// value.
func (*CodeScanner) numeric(typ byte) bool {
	switch typ {
	case Integer, Decimal, HexaDecimal, Complex, NaN, Infinity:
		return true
	default:
		return false
	}
}
