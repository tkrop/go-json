package json

import (
	"bytes"
	"errors"
	"io"
)

// Unmarshal parses the JSON-encoded data and stores the result in the value
// pointed to by value. If value is nil or not a pointer, Unmarshal returns an
// error.
//
// To unmarshal JSON into a struct, Unmarshal matches incoming object keys
// exactly to the struct field name or its JSON tag by default. A `case:ignore`
// tag option enables case-insensitive matching for an individual field. For
// case-insensitive matching across fields, use a Decoder with IgnoreCase set
// via `Decoder.SetMode`.
func Unmarshal(data []byte, value any) error {
	decoder := NewDecoderSource(
		bytes.NewReader(data), make([]byte, 0, len(data)))
	if err := decoder.Decode(value); err != nil {
		return err
	}

	_, _, err := decoder.Next()
	if errors.Is(err, io.EOF) {
		return nil
	}

	return err
}
