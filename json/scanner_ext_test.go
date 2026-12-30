package json

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkrop/go-testing/test"
)

// countParams holds parameters for count tests.
type countParams struct {
	input []byte
	lines int
	chars int
}

// countTestCases defines the test cases for count with various inputs,
// ensuring correct line and char counts.
var countTestCases = map[string]countParams{
	"empty": {
		input: []byte{},
	},
	"plain": {
		input: []byte("abc"),
		chars: 3,
	},
	"newline": {
		input: []byte("ab\ncd"),
		lines: 1,
		chars: 2,
	},
	"carriage-return": {
		input: []byte("ab\rcd"),
		lines: 1,
		chars: 2,
	},
	"carriage-return-line-feed": {
		input: []byte("ab\r\ncd"),
		lines: 1,
		chars: 2,
	},
	"mixed-newline": {
		input: []byte("a\nb\ncd"),
		lines: 2,
		chars: 2,
	},
}

// TestScanCount exercises count with various inputs, ensuring correct line
// and char counts.
func TestScanCount(t *testing.T) {
	test.Map(t, countTestCases).
		Run(func(t test.Test, param countParams) {
			// Given

			// When
			lines, chars := count(param.input)

			// Then
			assert.Equal(t, param.lines, lines)
			assert.Equal(t, param.chars, chars)
		})
}

// count_TestCases defines test cases for count_ with extended UTF-8 whitespace
// characters and incomplete sequences, ensuring the bytes>0 uspace branch is
// used and that incomplete UTF-8 sequences are treated as non-whitespace.
var count_TestCases = map[string]countParams{
	"empty": {
		input: []byte{},
	},
	"newline": {
		input: []byte("ab\ncd"),
		lines: 1,
		chars: 2,
	},
	"carriage-return": {
		input: []byte("ab\rcd"),
		lines: 1,
		chars: 2,
	},
	"carriage-return-line-feed": {
		input: []byte("ab\r\ncd"),
		lines: 1,
		chars: 2,
	},
	"line-separator": {
		input: []byte("ab\xE2\x80\xA8cd"),
		lines: 1,
		chars: 2,
	},
	"paragraph-separator": {
		input: []byte("ab\xE2\x80\xA9cd"),
		lines: 1,
		chars: 2,
	},
	"nbsp": {
		input: []byte("a\xC2\xA0b"),
		chars: 3,
	},
	"bom": {
		input: []byte("a\xEF\xBB\xBFb"),
		chars: 3,
	},
	"incomplete-line-separator": {
		input: []byte("a\xE2\x80b"),
		chars: 4,
	},
	"incomplete-nbsp": {
		input: []byte("a\xC2b"),
		chars: 3,
	},
	"incomplete-bom": {
		input: []byte("a\xEF\xBBb"),
		chars: 4,
	},
	"mixed-separators": {
		input: []byte("a\n\xE2\x80\xA8\xE2\x80\xA9z"),
		lines: 3,
		chars: 1,
	},
}

// TestScanCount_ exercises count_ with extended UTF-8 whitespace characters
// and incomplete sequences, ensuring the bytes>0 uspace branch is used and
// that incomplete UTF-8 sequences are treated as non-whitespace.
func TestScanCount_(t *testing.T) {
	test.Map(t, count_TestCases).
		Run(func(t test.Test, param countParams) {
			// Given

			// When
			lines, chars := count_(param.input)

			// Then
			assert.Equal(t, param.lines, lines)
			assert.Equal(t, param.chars, chars)
		})
}

// trimParams holds parameters for trim tests.
type trimParams struct {
	input  []byte
	end    int
	expect int
}

// trimTestCases defines test cases for trim with ASCII and UTF-8 whitespace
// suffixes, plus a mixed suffix that exercises all trimming branches.
var trimTestCases = map[string]trimParams{
	"ascii-space": {
		input:  []byte("a "),
		end:    2,
		expect: 1,
	},
	"nbsp": {
		input:  []byte("a\xC2\xA0"),
		end:    3,
		expect: 1,
	},
	"bom": {
		input:  []byte("a\xEF\xBB\xBF"),
		end:    4,
		expect: 1,
	},
	"line-separator": {
		input:  []byte("a\xE2\x80\xA8"),
		end:    4,
		expect: 1,
	},
	"paragraph-separator": {
		input:  []byte("a\xE2\x80\xA9"),
		end:    4,
		expect: 1,
	},
	"mixed-suffix": {
		input:  []byte("a \xC2\xA0\xEF\xBB\xBF\xE2\x80\xA8"),
		end:    10,
		expect: 1,
	},
	"no-trim": {
		input:  []byte("ab"),
		end:    2,
		expect: 2,
	},
}

// TestScanTrim exercises trim across all supported ASCII and UTF-8
// whitespace suffix branches.
func TestScanTrim(t *testing.T) {
	test.Map(t, trimTestCases).
		Run(func(t test.Test, param trimParams) {
			// Given

			// When
			end := trim(param.input, param.end)

			// Then
			assert.Equal(t, param.expect, end)
		})
}
