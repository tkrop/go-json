package json

import (
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"unsafe"
)

// DecodeError represents an error that occurred during decoding of the input
// stream.
type DecodeError struct {
	// The error message.
	Msg string
	// The position in the input stream where the error occurred.
	Pos Position
	// The token type that caused the error.
	Typ byte
	// The token string that caused the error.
	Token string
	// The object type that caused the error.
	Type reflect.Type
	// The underlying error that caused the decode error, if any.
	Err error
}

// NewErrState creates a new decoder state error with the given message and
// decoder position.
func NewErrState(
	msg string, pos Position, typ byte, token []byte,
) *DecodeError {
	return &DecodeError{
		Msg:   msg,
		Pos:   pos,
		Typ:   typ,
		Token: viewString(token),
	}
}

// NewErrDecode creates a new decode error with the given message and decoder
// position.
func NewErrDecode(
	msg string, pos Position, typ byte, token []byte, t reflect.Type, err error,
) *DecodeError {
	return &DecodeError{
		Msg:   msg,
		Pos:   pos,
		Typ:   typ,
		Token: viewString(token),
		Type:  t,
		Err:   err,
	}
}

// Error returns the error message for the decode error.
func (e *DecodeError) Error() string {
	if e.Pos.Line == 0 && e.Pos.Char == 0 {
		return fmt.Sprintf("decode %s [type=%v, byte=%d, token=%q]",
			e.Msg, e.Type, e.Pos.Byte, e.Token)
	}

	return fmt.Sprintf("decode %s "+
		"[type=%v, byte=%d, line=%d, char=%d, token=%q]",
		e.Msg, e.Type, e.Pos.Byte, e.Pos.Line, e.Pos.Char, e.Token)
}

// Unwrap returns the underlying error, if any.
func (e *DecodeError) Unwrap() error {
	return e.Err
}

// DecoderState represents the state function used by the decoder to determine
// the next token and its value from the input stream.
type DecoderState func(*Decoder) (byte, []byte, error)

// A Decoder decodes JSON values from an input stream.
type Decoder struct {
	// The scanner used to tokenize the input.
	scanner Scanner
	// The mode used for decoding.
	mode Mode
	// The field mappings cached for this decoder.
	fields map[reflect.Type]*Fields

	// The current state function.
	state DecoderState
	// The stack to keep track of whether we are pushing a new object or array.
	stack []bool
	// Lookback flag to track whether the previous type was a comma.
	//
	// TODO: Consider using a more general lookback mechanism for other token
	// types as well when needed.
	comma bool
}

// NewDecoder creates a new decoder using the provided scanner and sets the
// initial mode based on the scanner's mode.
func NewDecoder(scanner Scanner) *Decoder {
	return &Decoder{
		scanner: scanner,
		mode:    scanner.GetMode(),
		state:   (*Decoder).stateValue,
	}
}

// NewDecoderBuffer creates a new default buffered decoder using the provided buffer.
func NewDecoderBuffer(buffer []byte) *Decoder {
	return NewDecoder(NewCodeScanner(NewScanner(NewBuffer(buffer))))
}

// NewDecoderReader creates a new default buffered decoder for the supplied reader.
func NewDecoderReader(reader io.Reader) *Decoder {
	return NewDecoder(NewCodeScanner(NewScanner(NewReader(reader))))
}

// NewDecoderSource creates a new buffered decoder for the supplier reader
// using the provided buffer as working storage.
func NewDecoderSource(reader io.Reader, buffer []byte) *Decoder {
	return NewDecoder(NewCodeScanner(NewScannerSource(reader, buffer[:0])))
}

// SetMode sets the mode used for reading, scanning, and decoding. The following
// modes can be combined using bitwise OR to enable non-default fine-grained
// features:
//
//   - Retain: forces the reader to retain data in the buffer allowing the
//     decoder to reference the buffer directly. It is the responsibility of the
//     caller to ensure that the buffer is not modified as long as the escaped
//     data structure is used.
//   - Relaxed: enables the decoder to accept a more relaxed JSON5 syntax with
//     missing quotes around object keys.
//   - Extended: enables the decoder to accept non-standard extensions to the
//     JSON5 syntax, e.g., parsing of complex numbers.
//   - CaseIgnore: enables the decoder to ignore the case when comparing object
//     keys for mapping, as is often done in legacy JSON decoders.
//   - CaseDelimSkip: enables the decoder to ignore hyphens and underscores
//     when comparing object keys for mapping.
func (d *Decoder) SetMode(mode Mode) *Decoder {
	d.scanner.SetMode(mode)
	if d.mode&(IgnoreCase|SkipDelims) != mode&(IgnoreCase|SkipDelims) {
		d.fields = nil
	}
	d.mode = mode

	return d
}

// fieldsOf returns the cached field mappings for the given type, creating
// them if necessary.
func (d *Decoder) fieldsOf(typ reflect.Type) *Fields {
	if fields, ok := d.fields[typ]; ok {
		return fields
	} else if d.fields == nil {
		d.fields = make(map[reflect.Type]*Fields)
	}

	fields := NewFields(typ, d.mode)
	d.fields[typ] = fields

	return fields
}

//
// Stack management functions for the decoder. The stack is used to keep track
// of whether we are currently parsing an object or an array, which is necessary
// to ensure that delimiters are properly matched and to determine the next state
// function to call.
//
// The stack is a slice of bools, where true represents an object and false
// represents an array. The top of the stack is the last element of the slice.
// When we encounter a new object or array, we push a new state onto the stack.
// When we encounter a closing delimiter, we pop a state from the stack.
//
// The stack management functions are designed to be called by the state
// functions, which manage the decoder's state machine.
//

// push is a convenience method that pushes a new state onto the stack.
func (d *Decoder) push(v bool) {
	d.stack = append(d.stack, v)
}

// pop is a convenience method that pops a state from the stack.
func (d *Decoder) pop() bool {
	d.stack = d.stack[:len(d.stack)-1]
	if len(d.stack) == 0 {
		return false
	}

	return d.stack[len(d.stack)-1]
}

// len is a convenience method that returns the current stack length.
func (d *Decoder) len() int { return len(d.stack) }

// accept reports whether a token type is allowed in the current mode.
func (d *Decoder) accept(typ byte) bool {
	switch typ {
	case Quote:
		return d.mode&Json == 0
	case Plain:
		return d.mode&Relaxed != 0
	case HexaDecimal, NaN, Infinity:
		return d.mode&Json == 0
	case Complex:
		return d.mode&Extended != 0
	default:
		return true
	}
}

// position returns the current scanner position.
func (d *Decoder) position() Position {
	return d.scanner.Position()
}

// next returns the next scanner token.
func (d *Decoder) next(ctx ScanContext) (byte, []byte) {
	return d.scanner.Next(ctx)
}

// Next returns the token type and a []byte referencing the next logical token
// in the stream. The []byte is only valid until Next is called again.  At the
// end of the input stream, Next returns EOF, nil, io.EOF.
//
// Next guarantees that the delimiters [ ] { } it returns are properly nested
// and matched. If Next encounters an unexpected delimiter in the input, it
// will return an error. Commas, colons, comments, and white space sequences
// are elided. In Relaxed mode, omitted object keys produce Zero tokens with
// no token bytes; their colon is consumed. Omitted values produce Zero tokens
// whose token bytes contain the comma or closing brace that followed them.
func (d *Decoder) Next() (byte, []byte, error) {
	return d.state(d)
}

//
// State functions for the decoder. Each state function is responsible for
// consuming the next token in the input stream and updating the decoder's
// state accordingly.
//
// Each state function returns the token type, a []byte referencing the token
// value, and an error if one occurred. The state functions are designed to be
// called in a loop by NextToken, which manages the decoder state.
//

// stateObjectKey is the state function for parsing the key of an object.
func (d *Decoder) stateObjectKey() (byte, []byte, error) {
	typ, token := d.next(ObjectKey)
	if typ == EOF {
		return 0, nil, io.ErrUnexpectedEOF
	}

	comma := d.comma
	d.comma = false

	switch typ {
	case ObjectEnd:
		if comma {
			return 0, nil, NewErrState("object key",
				d.position(), typ, token)
		}

		inObj := d.pop()
		switch {
		case d.len() == 0:
			d.state = (*Decoder).stateEnd
		case inObj:
			d.state = (*Decoder).stateObjectComma
		case !inObj:
			d.state = (*Decoder).stateArrayComma
		}

		return typ, token, nil
	case String:
		d.state = (*Decoder).stateObjectColon

		return typ, token, nil
	case Quote:
		if d.mode&Json != Json {
			d.state = (*Decoder).stateObjectColon

			return typ, token, nil
		}
	case Plain, True, False, Null, Infinity, NaN:
		if d.mode&Relaxed != 0 || d.mode&Json == 0 {
			d.state = (*Decoder).stateObjectColon

			return typ, token, nil
		}
	case Integer, Decimal, Complex, HexaDecimal:
		if d.mode&Relaxed != 0 {
			d.state = (*Decoder).stateObjectColon

			return typ, token, nil
		}
	case Zero:
		if d.mode&Relaxed != 0 && len(token) != 0 && token[0] == Colon {
			d.state = (*Decoder).stateObjectValue

			return Zero, nil, nil
		}
	}

	return 0, nil, NewErrState("object key",
		d.position(), typ, token)
}

// stateObjectColon is the state function for parsing the colon after a key in
// an object.
func (d *Decoder) stateObjectColon() (byte, []byte, error) {
	typ, token := d.next(ObjectColon)
	if typ == EOF {
		return 0, nil, io.ErrUnexpectedEOF
	}

	switch typ {
	case Colon:
		d.state = (*Decoder).stateObjectValue

		return d.state(d)
	default:
		return 0, nil, NewErrState("object colon",
			d.position(), typ, token)
	}
}

// stateObjectValue is the state function for parsing the value after a colon
// in an object.
func (d *Decoder) stateObjectValue() (byte, []byte, error) {
	typ, token := d.next(ObjectValue)
	switch typ {
	case EOF:
		return 0, nil, io.ErrUnexpectedEOF
	case ERROR:
		return 0, nil, NewErrState("object value",
			d.position(), typ, token)
	case Zero:
		if len(token) == 0 {
			return 0, nil, NewErrState(
				"object value", d.position(), typ, token)
		}

		switch token[0] {
		case Comma:
			d.state = (*Decoder).stateObjectKey
		case ObjectEnd:
			d.state = (*Decoder).stateObjectEnd
		default:
			return 0, nil, NewErrState(
				"object value", d.position(), typ, token)
		}

		return Zero, token, nil
	case ObjectStart:
		d.state = (*Decoder).stateObjectKey
		d.push(true)

		return typ, token, nil
	case ArrayStart:
		d.state = (*Decoder).stateArrayValue
		d.push(false)

		return typ, token, nil
	default:
		if !d.accept(typ) {
			return 0, nil, NewErrState("object value",
				d.position(), typ, token)
		}

		d.state = (*Decoder).stateObjectComma

		return typ, token, nil
	}
}

// stateObjectEnd is the state function for parsing the end of an object.
func (d *Decoder) stateObjectEnd() (byte, []byte, error) {
	inObj := d.pop()
	switch {
	case d.len() == 0:
		d.state = (*Decoder).stateEnd
	case inObj:
		d.state = (*Decoder).stateObjectComma
	default:
		d.state = (*Decoder).stateArrayComma
	}

	return ObjectEnd, []byte{ObjectEnd}, nil
}

// stateObjectComma is the state function for parsing the comma after a value
// in an object.
func (d *Decoder) stateObjectComma() (byte, []byte, error) {
	typ, token := d.next(ObjectKey)
	if typ == EOF {
		return 0, nil, io.ErrUnexpectedEOF
	}
	switch typ {
	case ObjectEnd:
		inObj := d.pop()
		switch {
		case d.len() == 0:
			d.state = (*Decoder).stateEnd
		case inObj:
			d.state = (*Decoder).stateObjectComma
		case !inObj:
			d.state = (*Decoder).stateArrayComma
		}

		return typ, token, nil
	case Comma:
		if d.mode&Json != 0 {
			d.comma = true
		}
		d.state = (*Decoder).stateObjectKey

		return d.state(d)
	default:
		return 0, nil, NewErrState("object comma",
			d.position(), typ, token)
	}
}

// stateArrayValue is the state function for parsing a value in an array.
func (d *Decoder) stateArrayValue() (byte, []byte, error) {
	comma := d.comma
	d.comma = false

	typ, token := d.next(ArrayValue)
	if typ == EOF {
		return 0, nil, io.ErrUnexpectedEOF
	}
	if typ == ERROR {
		return 0, nil, NewErrState("array value",
			d.position(), typ, token)
	}

	switch typ {
	case ObjectStart:
		d.state = (*Decoder).stateObjectKey
		d.push(true)

		return typ, token, nil
	case ArrayStart:
		d.state = (*Decoder).stateArrayValue
		d.push(false)

		return typ, token, nil
	case ArrayEnd:
		if comma {
			return 0, nil, NewErrState("array value",
				d.position(), typ, token)
		}

		inObj := d.pop()
		switch {
		case d.len() == 0:
			d.state = (*Decoder).stateEnd
		case inObj:
			d.state = (*Decoder).stateObjectComma
		case !inObj:
			d.state = (*Decoder).stateArrayComma
		}

		return typ, token, nil
	case Comma:
		return 0, nil, NewErrState("array value",
			d.position(), typ, token)
	default:
		if !d.accept(typ) {
			return 0, nil, NewErrState("array value",
				d.position(), typ, token)
		}

		d.state = (*Decoder).stateArrayComma

		return typ, token, nil
	}
}

// stateArrayComma is the state function for parsing the comma after a value
// in an array.
func (d *Decoder) stateArrayComma() (byte, []byte, error) {
	typ, token := d.next(ArrayValue)
	if typ == EOF {
		return 0, nil, io.ErrUnexpectedEOF
	}
	switch typ {
	case ArrayEnd:
		inObj := d.pop()
		switch {
		case d.len() == 0:
			d.state = (*Decoder).stateEnd
		case inObj:
			d.state = (*Decoder).stateObjectComma
		case !inObj:
			d.state = (*Decoder).stateArrayComma
		}

		return typ, token, nil
	case Comma:
		if d.mode&Json != 0 {
			d.comma = true
		}
		d.state = (*Decoder).stateArrayValue

		return d.state(d)
	default:
		return 0, nil, NewErrState("array comma",
			d.position(), typ, token)
	}
}

// stateValue is the state function for parsing a value in the root of the JSON
// document.
func (d *Decoder) stateValue() (byte, []byte, error) {
	typ, token := d.next(RootValue)
	switch typ {
	case EOF:
		return 0, nil, io.ErrUnexpectedEOF
	case ERROR:
		return 0, nil, NewErrState("value",
			d.position(), typ, token)
	}

	switch typ {
	case ObjectStart:
		d.state = (*Decoder).stateObjectKey
		d.push(true)

		return typ, token, nil
	case ArrayStart:
		d.state = (*Decoder).stateArrayValue
		d.push(false)

		return typ, token, nil
	case Comma:
		return 0, nil, NewErrState("value",
			d.position(), typ, token)
	default:
		if !d.accept(typ) {
			return 0, nil, NewErrState("value",
				d.position(), typ, token)
		}

		d.state = (*Decoder).stateEnd

		return typ, token, nil
	}
}

// stateEnd validates the end of the JSON document, allowing only trailing
// whitespace and comments.
func (d *Decoder) stateEnd() (byte, []byte, error) {
	typ, token := d.next(RootEnd)
	if typ != EOF {
		return 0, nil, NewErrState(
			"root end", d.position(), typ, token)
	}

	err := d.scanner.Error()
	if errors.Is(err, io.EOF) {
		return EOF, nil, io.EOF
	}
	if err != nil {
		return 0, nil, fmt.Errorf("scanner error: %w", err)
	}

	return 0, nil, NewErrState(
		"root end", d.position(), EOF, nil)
}

//
// Decoder functions for decoding JSON values into Go values. These functions
// are responsible for decoding JSON values into Go values of the appropriate
// type. They are called by Decode and are responsible for recursively decoding
// nested objects and arrays.
//

// Decode reads the next JSON-encoded value from the input and stores it
// in the given value pointer.
func (d *Decoder) Decode(value any) error {
	rv := reflect.ValueOf(value)
	switch {
	case !rv.IsValid():
		return NewErrDecode("invalid", d.position(), EOF, nil, nil, nil)
	case rv.Kind() != reflect.Pointer:
		return NewErrDecode("no-pointer", d.position(), EOF, nil, rv.Type(), nil)
	case rv.IsNil():
		return NewErrDecode("nil", d.position(), EOF, nil, rv.Type(), nil)
	default:
		return d.decodeValue(rv.Elem())
	}
}

// decodeValue decodes the next JSON value from the input stream and stores it
// in the given reflect.Value. The value must be settable. The function is
// responsible for recursively decoding nested objects and arrays.
func (d *Decoder) decodeValue(v reflect.Value) error {
	typ, token, err := d.state(d)
	if err != nil {
		return err
	}

	return d.decodeValueToken(v, typ, token)
}

// decodeValueToken decodes a JSON token already read from the input stream
// and stores it in the given reflect.Value.
//
//nolint:gocognit,gocyclo,cyclop,funlen,maintidx // prioritize speed.
//revive:disable:function-length // prioritize speed.
//revive:disable:cognitive-complexity // prioritize speed.
//revive:disable:cyclomatic // prioritize speed.
func (d *Decoder) decodeValueToken(
	v reflect.Value, typ byte, token []byte,
) error {
	if v.Kind() == reflect.Pointer && typ != Null && typ != Zero {
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}

		return d.decodeValueToken(v.Elem(), typ, token)
	}

	switch typ {
	case Zero:
		v.Set(reflect.Zero(v.Type()))

		return nil

	case ObjectStart:
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("object",
					d.position(), typ, token, v.Type(), nil)
			}
			m, err := d.decodeMapAny()
			if err != nil {
				return err
			}
			v.Set(reflect.ValueOf(m))
		case reflect.Map:
			return d.decodeMap(v)
		case reflect.Struct:
			return d.decodeStruct(v)
		default:
			return NewErrDecode("object type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case ArrayStart:
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("array",
					d.position(), typ, token, v.Type(), nil)
			}
			s, err := d.decodeSliceAny()
			if err != nil {
				return err
			}
			v.Set(reflect.ValueOf(s))
		case reflect.Slice:
			return d.decodeSlice(v)
		case reflect.Array:
			return d.decodeArray(v)
		default:
			return NewErrDecode("array type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case True, False:
		value := typ == True
		switch v.Kind() {
		case reflect.Bool:
			v.SetBool(value)
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("bool",
					d.position(), typ, token, v.Type(), nil)
			}
			v.Set(reflect.ValueOf(value))
		default:
			return NewErrDecode("bool type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case Null:
		switch v.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
			v.Set(reflect.Zero(v.Type()))

			return nil
		default:
			return NewErrDecode("null type",
				d.position(), typ, token, v.Type(), nil)
		}

	case String, Quote, Plain:
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("string",
					d.position(), typ, token, v.Type(), nil)
			}
			v.Set(reflect.ValueOf(string(token)))
		case reflect.String:
			v.SetString(string(token))
		default:
			return NewErrDecode("string type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case Integer, Decimal:
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("number",
					d.position(), typ, token, v.Type(), nil)
			}
			num, err := d.decodeNumberAny(typ, token)
			if err != nil {
				return err
			}
			v.Set(reflect.ValueOf(num))

		case reflect.Int, reflect.Int8, reflect.Int16,
			reflect.Int32, reflect.Int64:

			num, err := strconv.ParseInt(viewString(token), 10, 64)
			if err != nil || v.OverflowInt(num) {
				return NewErrDecode("number int",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetInt(num)

		case reflect.Uint, reflect.Uint8, reflect.Uint16,
			reflect.Uint32, reflect.Uint64:

			num, err := strconv.ParseUint(viewString(token), 10, 64)
			if err != nil || v.OverflowUint(num) {
				return NewErrDecode("number uint",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetUint(num)

		case reflect.Float64, reflect.Float32:
			num, err := strconv.ParseFloat(viewString(token), v.Type().Bits())
			if err != nil || v.OverflowFloat(num) {
				return NewErrDecode("number float",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetFloat(num)

		default:
			return NewErrDecode("number type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case HexaDecimal:
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("hexa-decimal number",
					d.position(), typ, token, v.Type(), nil)
			}
			value, err := d.decodeNumberAny(typ, token)
			if err != nil {
				return err
			}
			v.Set(reflect.ValueOf(value))

		case reflect.Int, reflect.Int8, reflect.Int16,
			reflect.Int32, reflect.Int64:

			num, err := strconv.ParseInt(viewString(token), 0, 64)
			if err != nil || v.OverflowInt(num) {
				return NewErrDecode("hexa-decimal number int overflow",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetInt(num)

		case reflect.Uint, reflect.Uint8, reflect.Uint16,
			reflect.Uint32, reflect.Uint64:

			text := strings.TrimPrefix(viewString(token), "+")
			num, err := strconv.ParseUint(text, 0, 64)
			if err != nil || v.OverflowUint(num) {
				return NewErrDecode("hexa-decimal number uint overflow",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetUint(num)

		case reflect.Float64, reflect.Float32:
			num, err := strconv.ParseFloat(
				viewString(token)+"p0", v.Type().Bits())
			if err != nil {
				return NewErrDecode("hexa-decimal number float",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetFloat(num)

		default:
			return NewErrDecode("hexa-decimal number type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case Complex:
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("complex number",
					d.position(), typ, token, v.Type(), nil)
			}
			num, err := strconv.ParseComplex(
				normcomplex(viewString(token)), 128)
			if err != nil {
				return NewErrDecode("complex number",
					d.position(), typ, token, v.Type(), err)
			}
			v.Set(reflect.ValueOf(num))

		case reflect.Complex64:
			num, err := strconv.ParseComplex(
				normcomplex(viewString(token)), 64)
			if err != nil {
				return NewErrDecode("complex number",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetComplex(num)

		case reflect.Complex128:
			num, err := strconv.ParseComplex(
				normcomplex(viewString(token)), 128)
			if err != nil {
				return NewErrDecode("complex number",
					d.position(), typ, token, v.Type(), err)
			}
			v.SetComplex(num)

		default:
			return NewErrDecode("complex number type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case Infinity:
		sign := 1
		if len(token) > 0 && token[0] == '-' {
			sign = -1
		}
		num := math.Inf(sign)

		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("infinity",
					d.position(), typ, token, v.Type(), nil)
			}
			v.Set(reflect.ValueOf(num))
		case reflect.Float64, reflect.Float32:
			v.SetFloat(num)
		default:
			return NewErrDecode("infinity type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	case NaN:
		num := math.NaN()
		switch v.Kind() {
		case reflect.Interface:
			if v.NumMethod() > 0 {
				return NewErrDecode("nan",
					d.position(), typ, token, v.Type(), nil)
			}
			v.Set(reflect.ValueOf(num))

		case reflect.Float64, reflect.Float32:
			v.SetFloat(num)

		default:
			return NewErrDecode("nan type",
				d.position(), typ, token, v.Type(), nil)
		}

		return nil

	default:
		return NewErrDecode("unknown",
			d.position(), typ, token, v.Type(), nil)
	}
}

// decodeNumberAny decodes a JSON number token into an any value, handling
// integers, decimals, and hexadecimal numbers. It returns the decoded value
// or an error if the token cannot be parsed correctly.
func (d *Decoder) decodeNumberAny(typ byte, token []byte) (any, error) {
	if d.mode&Precise != 0 {
		return d.decodeNumberPrecise(typ, token)
	}

	return d.decodeNumberNative(token, typ)
}

// decodeNumberNative decodes a JSON number token into an any value using native Go
// types. It handles integers, hexadecimal numbers, and decimals, applying the
// consistent overflow policy for integers outside the int64 range. It returns the
// decoded value or an error if the token cannot be parsed correctly.
func (d *Decoder) decodeNumberNative(token []byte, typ byte) (any, error) {
	text := viewString(token)
	//nolint:nestif // prioritize speed.
	if typ == Integer || typ == HexaDecimal {
		base, msg := 10, "number integer"
		if typ == HexaDecimal {
			base, msg = 0, "hexa-decimal number"
		}

		num, err := strconv.ParseInt(text, base, 64)
		if err == nil {
			return num, nil
		} else if !errors.Is(err, strconv.ErrRange) {
			return nil, NewErrDecode(msg,
				d.position(), typ, token, nil, err)
		}

		if typ == HexaDecimal {
			text += "p0"
		}
		value, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, NewErrDecode(msg,
				d.position(), typ, token, nil, err)
		}

		return value, nil
	}

	num, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, NewErrDecode("number decimal",
			d.position(), typ, token, nil, err)
	}

	return num, nil
}

// decodeNumberPrecise decodes a JSON number token into an any value with
// precise representation using big.Int or big.Rat. It returns the decoded
// value or an error if the token cannot be parsed correctly.
func (d *Decoder) decodeNumberPrecise(
	typ byte, token []byte,
) (any, error) {
	text := viewString(token)
	if typ == Decimal {
		if num, ok := new(big.Rat).SetString(text); ok {
			return num, nil
		}

		return nil, NewErrDecode("number decimal",
			d.position(), typ, token, nil, nil)
	}

	base, msg := 10, "number integer"
	if typ == HexaDecimal {
		base, msg = 0, "hexa-decimal number"
	}
	num, ok := new(big.Int).SetString(text, base)
	if !ok {
		return nil, NewErrDecode(msg,
			d.position(), typ, token, nil, nil)
	}

	return num, nil
}

// decodeValueAny decodes the next JSON value from the input stream and returns
// it as an any. This is used for decoding into interface{} values, where the
// type of the value is not known in advance. The function is responsible for
// recursively decoding nested objects and arrays.
func (d *Decoder) decodeValueAny() (any, error) {
	typ, token, err := d.state(d)
	if err != nil {
		return nil, err
	}

	switch typ {
	case ObjectStart:
		return d.decodeMapAny()
	case ArrayStart:
		return d.decodeSliceAny()
	case True:
		return true, nil
	case False:
		return false, nil
	case String, Quote, Plain:
		return string(token), nil
	case Null, Zero:
		//nolint:nilnil // compatibility with encoding/json.
		return nil, nil

	case Integer, Decimal, HexaDecimal:
		return d.decodeNumberAny(typ, token)

	case Complex: // TODO: check optimal type for complex numbers.
		num, err := strconv.ParseComplex(
			normcomplex(viewString(token)), 128)
		if err != nil {
			return nil, NewErrDecode("complex number",
				d.position(), typ, token, nil, err)
		}

		return num, nil

	case Infinity:
		if len(token) > 0 && token[0] == '-' {
			return math.Inf(-1), nil
		}

		return math.Inf(1), nil
	case NaN:
		return math.NaN(), nil
	default:
		return nil, NewErrDecode("unknown",
			d.position(), typ, token, nil, nil)
	}
}

// decodeMapAny decodes the next JSON object from the input stream and returns
// it as a map[string]any. This is used for decoding into values, where the
// type of the value is not known in advance. The function is responsible for
// recursively decoding nested objects and arrays.
func (d *Decoder) decodeMapAny() (map[string]any, error) {
	m := make(map[string]any)
	for {
		typ, token, err := d.state(d)
		if err != nil {
			return nil, err
		} else if typ == ObjectEnd {
			return m, nil
		}

		key := string(token)
		val, err := d.decodeValueAny()
		if err != nil {
			return nil, err
		}
		m[key] = val
	}
}

// decodeMap decodes the next JSON object from the input stream and stores it
// in the given reflect.Value, which must be a map. The function is responsible
// for recursively decoding nested objects and arrays.
func (d *Decoder) decodeMap(v reflect.Value) error {
	t := v.Type()
	kt := t.Key()
	if kt.Kind() != reflect.String {
		return NewErrDecode("map key",
			d.position(), ObjectStart, nil, t, nil)
	}
	if v.IsNil() {
		v.Set(reflect.MakeMap(t))
	}

	for {
		typ, token, err := d.state(d)
		if err != nil {
			return err
		}
		if typ == ObjectEnd {
			return nil
		}
		key := string(token)
		kv := reflect.ValueOf(key).Convert(kt)

		value := reflect.New(t.Elem()).Elem()
		if err := d.decodeValue(value); err != nil {
			return err
		}
		v.SetMapIndex(kv, value)
	}
}

// decodeStruct decodes the next JSON object recursively from the input stream
// and stores it in the given struct value.
func (d *Decoder) decodeStruct(v reflect.Value) error {
	fields := d.fieldsOf(v.Type())

	for {
		typ, token, err := d.state(d)
		if err != nil {
			return err
		}

		if typ == ObjectEnd {
			return nil
		}

		field, ok := fields.Lookup(string(token))

		if !ok {
			// Decode and discard the value for unknown fields.
			err := d.decodeValue(reflect.ValueOf(new(any)).Elem())
			if err != nil {
				return err
			}

			continue
		}

		if err := d.decodeValue(v.Field(field)); err != nil {
			return err
		}
	}
}

// decodeSlice decodes the next JSON array from the input stream and stores it
// in the given slice value.
func (d *Decoder) decodeSlice(v reflect.Value) error {
	if v.IsNil() {
		v.Set(reflect.MakeSlice(v.Type(), 0, 0))
	}
	v.SetLen(0)

	for {
		typ, token, err := d.state(d)
		if err != nil {
			return err
		}

		if typ == ArrayEnd {
			return nil
		}

		elem := reflect.New(v.Type().Elem()).Elem()
		if err := d.decodeValueToken(elem, typ, token); err != nil {
			return err
		}

		v.Set(reflect.Append(v, elem))
	}
}

// decodeArray decodes the next JSON array from the input stream and stores
// it in the given array value. The function is responsible for recursively
// decoding nested objects and arrays.
func (d *Decoder) decodeArray(v reflect.Value) error {
	for i := range v.Len() {
		v.Index(i).Set(reflect.Zero(v.Type().Elem()))
	}

	index := 0
	for {
		typ, token, err := d.state(d)
		if err != nil {
			return err
		}
		if typ == ArrayEnd {
			return nil
		}

		target := reflect.ValueOf(new(any)).Elem()
		if index < v.Len() {
			target = v.Index(index)
		}
		if err := d.decodeValueToken(target, typ, token); err != nil {
			return err
		}
		index++
	}
}

// decodeSliceAny decodes the next JSON array from the input stream and returns
// it as a []any. This is used for decoding into interface{} values, where the
// type of the value is not known in advance. The function is responsible for
// recursively decoding nested objects and arrays.
//
//nolint:gocognit,funlen // prioritize speed.
//revive:disable-next-line:cyclomatic // prioritize speed.
//revive:disable-next-line:cognitive-complexity // prioritize speed.
func (d *Decoder) decodeSliceAny() ([]any, error) {
	s := make([]any, 0, 1)
	for {
		typ, token, err := d.state(d)
		if err != nil {
			return nil, err
		}
		switch typ {
		case ArrayEnd:
			return s, nil
		case ObjectStart:
			m, err := d.decodeMapAny()
			if err != nil {
				return nil, err
			}
			s = append(s, m)
		case ArrayStart:
			sv, err := d.decodeSliceAny()
			if err != nil {
				return nil, err
			}
			s = append(s, sv)
		case True:
			s = append(s, true)
		case False:
			s = append(s, false)
		case String, Quote, Plain:
			s = append(s, string(token))
		case Null:
			s = append(s, nil)

		case Integer, Decimal, HexaDecimal:
			num, err := d.decodeNumberAny(typ, token)
			if err != nil {
				return nil, err
			}
			s = append(s, num)

		case Complex: // TODO: check optimal type for complex numbers.
			num, err := strconv.ParseComplex(
				normcomplex(viewString(token)), 128)
			if err != nil {
				return nil, NewErrDecode("complex number",
					d.position(), typ, token, nil, err)
			}
			s = append(s, num)

		case Infinity:
			if len(token) > 0 && token[0] == '-' {
				s = append(s, math.Inf(-1))
			} else {
				s = append(s, math.Inf(1))
			}

		case NaN:
			s = append(s, math.NaN())
		}
	}
}

// viewString converts a []byte to a string without copying. The caller must
// ensure that the []byte is not modified while the string is in use. This is
// used to avoid unnecessary allocations when parsing numbers.
//
// #nosec G103 -- only used for internal purposes.
func viewString(bytes []byte) string {
	return unsafe.String(unsafe.SliceData(bytes), len(bytes))
}
