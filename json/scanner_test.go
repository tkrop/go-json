//nolint:gocognit,cyclop,nestif // validating test precondition.
//revive:disable:function-length // priority speed.
//revive:disable:cognitive-complexity // priority speed.
//revive:disable:cyclomatic // priority speed.
package json

import (
	"encoding/json"
	"io"
	"math/big"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tkrop/go-testing/test"
)

// TestType identifies a test used to execute scan test cases.
type TestType byte

// Test types used by scan tests.
const (
	// Next is the test type for basic next scanning tests.
	Next TestType = iota
	// Number is the test type for numeric scanning tests.
	Number
	// Quoted is the test type for quoted string scanning tests.
	Quoted
)

// types filters test cases that should not run for a given test type.
func types(runner TestType) test.FilterFunc[scanParams] {
	return func(_ string, p scanParams) bool {
		return !slices.Contains(p.skip, runner)
	}
}

// Unicode whitespace characters as defined in JSON5 specification.
const (
	// Sequence of whitespace characters in JSON.
	uspaces = "\t\n\v\f\r\u00a0\u2028\u2029\ufeff "
	// Reverse sequence of whitespace characters in JSON.
	uspaces_ = " \ufeff\u2029\u2028\u00a0\r\f\n\v\t"
	// Sequence of escaped control chars plus backslash and unicode heart.
	uescapes = "\n\b\f\v\t\r\\\u2764"
	// Sequence of raw control chars plus backslash and unicode heart.
	uescapes_ = `\n\b\f\v\t\r\\\u2764`
)

// ScanModes keeps only test cases that match one of the provided modes.
func ScanModes(modes ...Mode) test.FilterFunc[scanParams] {
	return func(_ string, param scanParams) bool {
		return slices.Contains(modes, param.mode)
	}
}

// assertPosition asserts expected vs actual stream position based on variant.
// For next-debug (excluding quotedx), it compares bytes/line/char position.
// For other variants, it only compares the byte position.
func assertPosition(
	t assert.TestingT, name string, expected, actual Position, msg ...any,
) {
	if strings.HasPrefix(name, "next-debug") &&
		!strings.Contains(name, "quotedx") {
		assert.Equal(t, expected, actual, msg...)
	} else {
		assert.Equal(t, expected.Byte, actual.Byte, msg...)
	}
}

// scanParams represents the parameters for scanning tests.
type scanParams struct {
	mode   Mode
	input  string
	expect Tokens
	pos    []Position
	skip   []TestType
}

// signedHexPrefixRegex is a regular expression to match signed hexadecimal
// prefixes.
var signedHexPrefixRegex = regexp.MustCompile("^[+-]?0x")

// scanTestCases contains test cases for scanning JSON tokens.
var scanTestCases = map[string]scanParams{
	// Empty token test case.
	"token-empty": {
		pos:  []Position{{Byte: 0, Line: 0, Char: 0}},
		skip: []TestType{Number},
	},
	"empty-root-relaxed": {
		mode:   Relaxed,
		expect: []Token{{ctx: RootValue, typ: Zero}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"empty-root-relaxed-whitespace": {
		mode: Relaxed, input: " ",
		pos:  []Position{{Byte: 1, Line: 0, Char: 1}},
		skip: []TestType{Number},
	},
	"empty-root-relaxed-string-unterminated": {
		mode: Relaxed, input: `"`,
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{Byte: 0, Line: 0, Char: 0}},
		skip:   []TestType{Number},
	},

	// Invalid comments.
	"comment-slash": {
		mode: Relaxed, input: "/",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "/"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"comment-slash-x": {
		mode: Relaxed, input: "/x",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "/x"},
		},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},

	// Single-line comments.
	"comment-single": {
		mode: Strict, input: "// hello world",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: " hello world"},
		},
		pos: []Position{
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"comment-single-newline": {
		mode: Relaxed, input: "// hello\nworld",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: " hello"},
			{ctx: RootValue, typ: Plain, token: "world"},
		},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 14, Line: 1, Char: 5},
			{Byte: 14, Line: 1, Char: 5},
		},
	},
	"comment-single-return": {
		mode: Relaxed, input: "// hello\rworld",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: " hello"},
			{ctx: RootValue, typ: Plain, token: "world"},
		},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 14, Line: 1, Char: 5},
			{Byte: 14, Line: 1, Char: 5},
		},
	},
	"comment-single-nbsp": {
		mode: Relaxed, input: "// hello\u00a0world\nrest",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: " hello\u00a0world"},
			{ctx: RootValue, typ: Plain, token: "rest"},
		},
		pos: []Position{
			{Byte: 15, Line: 0, Char: 14},
			{Byte: 20, Line: 1, Char: 4},
			{Byte: 20, Line: 1, Char: 4},
		},
	},
	"comment-single-u2028": {
		mode: Relaxed, input: "// hello\u2028world",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: " hello"},
			{ctx: RootValue, typ: Plain, token: "world"},
		},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 16, Line: 1, Char: 5},
			{Byte: 16, Line: 1, Char: 5},
		},
	},
	"comment-single-u2029": {
		mode: Relaxed, input: "// hello\u2029world",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: " hello"},
			{ctx: RootValue, typ: Plain, token: "world"},
		},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 16, Line: 1, Char: 5},
			{Byte: 16, Line: 1, Char: 5},
		},
	},
	"comment-single-x": {
		mode: Strict, input: "//x",
		expect: []Token{
			{ctx: RootValue, typ: Comment, token: "x"},
		},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"comment-single-json": {
		mode: Json, input: "// hello",
		expect: []Token{
			{ctx: RootValue, typ: ERROR},
		},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
		skip: []TestType{Number, Quoted},
	},

	// Multi-line comments.
	"comment-multi": {
		mode: Strict, input: "/*x*/",
		expect: []Token{{ctx: RootValue, typ: CommentMulti, token: "x"}},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"comment-multi-null": {
		mode: Strict, input: "/* hello */null",
		expect: []Token{
			{ctx: RootValue, typ: CommentMulti, token: " hello "},
			{ctx: RootValue, typ: Null, token: "null"},
		},
		pos: []Position{
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 15, Line: 0, Char: 15},
		},
	},
	"comment-multi-newline": {
		mode: Strict, input: "/* hello\nworld */",
		expect: []Token{
			{ctx: RootValue, typ: CommentMulti, token: " hello\nworld "},
		},
		pos: []Position{
			{Byte: 17, Line: 1, Char: 8},
			{Byte: 17, Line: 1, Char: 8},
		},
	},
	"comment-multi-carriage-return": {
		mode: Strict, input: "/*a\rb*/",
		expect: []Token{{
			ctx: RootValue, typ: CommentMulti, token: "a\rb",
		}},
		pos: []Position{
			{Byte: 7, Line: 1, Char: 3},
			{Byte: 7, Line: 1, Char: 3},
		},
	},
	"comment-multi-crlf": {
		mode: Strict, input: "/*a\r\nb*/",
		expect: []Token{{
			ctx: RootValue, typ: CommentMulti, token: "a\r\nb",
		}},
		pos: []Position{
			{Byte: 8, Line: 1, Char: 3},
			{Byte: 8, Line: 1, Char: 3},
		},
	},
	"comment-multi-nbsp": {
		mode: Strict, input: "/* hello\u00a0world */",
		expect: []Token{
			{ctx: RootValue, typ: CommentMulti, token: " hello\u00a0world "},
		},
		pos: []Position{
			{Byte: 18, Line: 0, Char: 17},
			{Byte: 18, Line: 0, Char: 17},
		},
	},
	"comment-multi-u2028": {
		mode: Strict, input: "/* hello\u2028world */",
		expect: []Token{
			{ctx: RootValue, typ: CommentMulti, token: " hello\u2028world "},
		},
		pos: []Position{
			{Byte: 19, Line: 1, Char: 8},
			{Byte: 19, Line: 1, Char: 8},
		},
	},
	"comment-multi-u2029": {
		mode: Strict, input: "/* hello\u2029world */",
		expect: []Token{
			{ctx: RootValue, typ: CommentMulti, token: " hello\u2029world "},
		},
		pos: []Position{
			{Byte: 19, Line: 1, Char: 8},
			{Byte: 19, Line: 1, Char: 8},
		},
	},
	"comment-multi-error": {
		mode: Strict, input: "/*error",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"comment-multi-json": {
		mode: Json, input: "/* hello */",
		expect: []Token{
			{ctx: RootValue, typ: ERROR},
		},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
		skip: []TestType{Number, Quoted},
	},

	"plain-block-comment-unterminated": {
		mode: Relaxed, input: "hello /*error",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello"},
			{ctx: RootValue, typ: ERROR},
		},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},
	"plain-line-comment-boundary": {
		mode: Relaxed, input: "hello // comment\nworld",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello"},
			{ctx: RootValue, typ: Comment, token: " comment"},
			{ctx: RootValue, typ: Plain, token: "world"},
		},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 22, Line: 1, Char: 5},
			{Byte: 22, Line: 1, Char: 5},
		},
	},
	"plain-block-comment-trailing-space": {
		mode: Relaxed, input: "hello /* comment */world",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello"},
			{ctx: RootValue, typ: CommentMulti, token: " comment "},
			{ctx: RootValue, typ: Plain, token: "world"},
		},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 24, Line: 0, Char: 24},
			{Byte: 24, Line: 0, Char: 24},
		},
	},

	// Null tokens.
	"token-null": {
		mode: Json, input: "null",
		expect: []Token{{ctx: RootValue, typ: Null, token: "null"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"token-null-part": {
		mode: Relaxed, input: "nul",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "nul"}},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"token-null-mismatch": {
		mode: Relaxed, input: "nulx",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "nulx"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"token-null-extend": {
		mode: Relaxed, input: "nullx",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "nullx"}},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"token-null-space": {
		mode: Strict, input: uspaces + "null" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Null, token: "null"}},
		pos: []Position{
			{Byte: 21, Line: 4, Char: 6},
			{Byte: 38, Line: 8, Char: 2},
		},
	},
	"token-null-double": {
		mode: Relaxed, input: "null" + uspaces_ + "null",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "null" + uspaces_ + "null"},
		},
		pos: []Position{
			{Byte: 25, Line: 4, Char: 6},
			{Byte: 25, Line: 4, Char: 6},
		},
	},
	"token-null-comma": {
		mode: Json, input: "null,",
		expect: []Token{
			{ctx: RootValue, typ: Null, token: "null"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"token-null-space-comma": {
		mode: Strict, input: "null" + uspaces_ + ",",
		expect: []Token{
			{ctx: RootValue, typ: Null, token: "null"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 22, Line: 4, Char: 3},
			{Byte: 22, Line: 4, Char: 3},
		},
	},
	"token-null-comment": {
		mode: Strict, input: "null" + uspaces_ + "// comment\n" + ",",
		expect: []Token{
			{ctx: RootValue, typ: Null, token: "null"},
			{ctx: RootValue, typ: Comment, token: " comment"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 31, Line: 4, Char: 12},
			{Byte: 33, Line: 5, Char: 1},
			{Byte: 33, Line: 5, Char: 1},
		},
	},
	"token-null-comment-multi": {
		mode: Strict, input: "null" + "/* comment */" + ",",
		expect: []Token{
			{ctx: RootValue, typ: Null, token: "null"},
			{ctx: RootValue, typ: CommentMulti, token: " comment "},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 18, Line: 0, Char: 18},
		},
	},
	"token-null-comment-bool": {
		mode: Relaxed, input: "null /* comment */ false",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "null"},
			{ctx: RootValue, typ: CommentMulti, token: " comment "},
			{ctx: RootValue, typ: False, token: "false"},
		},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 24, Line: 0, Char: 24},
			{Byte: 24, Line: 0, Char: 24},
		},
	},

	// Boolean tokens.
	"token-bool-true": {
		mode: Json, input: "true",
		expect: []Token{{ctx: RootValue, typ: True, token: "true"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"token-true-mismatch": {
		mode: Relaxed, input: "trux",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "trux"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"token-bool-true-extend": {
		mode: Relaxed, input: "truex",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "truex"}},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"token-bool-false": {
		mode: Json, input: "false",
		expect: []Token{{ctx: RootValue, typ: False, token: "false"}},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"token-false-mismatch": {
		mode: Relaxed, input: "falsx",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "falsx"}},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"token-bool-false-extend": {
		mode: Relaxed, input: "falsex",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "falsex"}},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},
	"token-bool-space": {
		mode: Strict, input: uspaces + "true" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: True, token: "true"}},
		pos: []Position{
			{Byte: 21, Line: 4, Char: 6},
			{Byte: 38, Line: 8, Char: 2},
		},
	},
	"token-bool-double": {
		mode: Relaxed, input: "true" + uspaces_ + "false",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "true" + uspaces_ + "false"},
		},
		pos: []Position{
			{Byte: 26, Line: 4, Char: 7},
			{Byte: 26, Line: 4, Char: 7},
		},
	},
	"token-bool-comma": {
		mode: Json, input: "true,",
		expect: []Token{
			{ctx: RootValue, typ: True, token: "true"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"token-bool-space-comma": {
		mode: Strict, input: "false" + uspaces_ + ",",
		expect: []Token{
			{ctx: RootValue, typ: False, token: "false"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 23, Line: 4, Char: 3},
			{Byte: 23, Line: 4, Char: 3},
		},
	},
	"token-bool-comment": {
		mode: Strict, input: "false" + uspaces_ + "// comment\n" + ",",
		expect: []Token{
			{ctx: RootValue, typ: False, token: "false"},
			{ctx: RootValue, typ: Comment, token: " comment"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 32, Line: 4, Char: 12},
			{Byte: 34, Line: 5, Char: 1},
			{Byte: 34, Line: 5, Char: 1},
		},
	},
	"token-bool-comment-multi": {
		mode: Strict, input: "true" + "/* comment */" + ",",
		expect: []Token{
			{ctx: RootValue, typ: True, token: "true"},
			{ctx: RootValue, typ: CommentMulti, token: " comment "},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 18, Line: 0, Char: 18},
		},
	},
	"token-bool-comment-bool": {
		mode: Relaxed, input: "true /* comment */ false",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "true"},
			{ctx: RootValue, typ: CommentMulti, token: " comment "},
			{ctx: RootValue, typ: False, token: "false"},
		},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 24, Line: 0, Char: 24},
			{Byte: 24, Line: 0, Char: 24},
		},
	},

	// Special numbers.
	"number-nan": {
		mode: Strict, input: "NaN",
		expect: []Token{{ctx: RootValue, typ: NaN, token: "NaN"}},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"number-nan-part": {
		mode: Relaxed, input: "Na",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "Na"}},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"number-nan-error": {
		mode: Relaxed, input: "NaNx",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "NaNx"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-nan-space": {
		mode: Strict, input: uspaces + "NaN" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: NaN, token: "NaN"}},
		pos: []Position{
			{Byte: 20, Line: 4, Char: 5},
			{Byte: 37, Line: 8, Char: 2},
		},
	},
	"number-nan-comma": {
		mode: Strict, input: "NaN,",
		expect: []Token{
			{ctx: RootValue, typ: NaN, token: "NaN"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-nan-pos": {
		mode: Strict, input: "+NaN",
		expect: []Token{{ctx: RootValue, typ: NaN, token: "+NaN"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-nan-neg": {
		mode: Strict, input: "-NaN",
		expect: []Token{{ctx: RootValue, typ: NaN, token: "-NaN"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-infinity": {
		mode: Strict, input: "Infinity",
		expect: []Token{{ctx: RootValue, typ: Infinity, token: "Infinity"}},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"number-infinity-space": {
		mode: Strict, input: uspaces + "Infinity" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Infinity, token: "Infinity"}},
		pos: []Position{
			{Byte: 25, Line: 4, Char: 10},
			{Byte: 42, Line: 8, Char: 2},
		},
	},
	"number-infinity-comma": {
		mode: Strict, input: "Infinity,",
		expect: []Token{
			{ctx: RootValue, typ: Infinity, token: "Infinity"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"number-infinity-neg": {
		mode: Strict, input: "-Infinity",
		expect: []Token{{ctx: RootValue, typ: Infinity, token: "-Infinity"}},
		pos: []Position{
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"number-infinity-pos": {
		mode: Strict, input: "+Infinity",
		expect: []Token{{ctx: RootValue, typ: Infinity, token: "+Infinity"}},
		pos: []Position{
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},

	// Zero numbers.
	"number-zero": {
		mode: Json, input: "0",
		expect: []Token{{ctx: RootValue, typ: Integer, token: "0"}},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"number-zero-space": {
		mode: Strict, input: uspaces + "0" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Integer, token: "0"}},
		pos: []Position{
			{Byte: 18, Line: 4, Char: 3},
			{Byte: 35, Line: 8, Char: 2},
		},
	},
	"number-zero-comma": {
		mode: Json, input: "0,",
		expect: []Token{
			{ctx: RootValue, typ: Integer, token: "0"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"number-zero-twice": {
		mode: Relaxed, input: "0 0",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0 0"}},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"number-zero-neg": {
		mode: Json, input: "-0",
		expect: []Token{{ctx: RootValue, typ: Integer, token: "-0"}},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"number-zero-pos": {
		mode: Strict, input: "+0",
		expect: []Token{{ctx: RootValue, typ: Integer, token: "+0"}},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"number-zero-int": {
		mode: Relaxed, input: "0000",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0000"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-zero-float": {
		mode: Relaxed, input: "0000.0000",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0000.0000"}},
		pos: []Position{
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"number-zero-hex": {
		mode: Relaxed, input: "0000x1010",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0000x1010"}},
		pos: []Position{
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"number-zero-complex": {
		mode: Relaxed, input: "0000+0000i",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0000+0000i"}},
		pos: []Position{
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 10, Line: 0, Char: 10},
		},
	},

	// Integer numbers.
	"number-int": {
		mode: Json, input: "12345678",
		expect: []Token{{ctx: RootValue, typ: Integer, token: "12345678"}},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"number-int-space": {
		mode: Strict, input: uspaces + "12345678" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Integer, token: "12345678"}},
		pos: []Position{
			{Byte: 25, Line: 4, Char: 10},
			{Byte: 42, Line: 8, Char: 2},
		},
	},
	"number-int-comma": {
		mode: Json, input: "12345678,",
		expect: []Token{
			{ctx: RootValue, typ: Integer, token: "12345678"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"number-int-neg": {
		mode: Json, input: "-2197191237916642",
		expect: []Token{
			{ctx: RootValue, typ: Integer, token: "-2197191237916642"},
		},
		pos: []Position{
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"number-int-pos": {
		mode: Strict, input: "+2198137762017356",
		expect: []Token{
			{ctx: RootValue, typ: Integer, token: "+2198137762017356"},
		},
		pos: []Position{
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"number-int-extend": {
		mode: Strict, input: "1\xC2\xA0,",
		expect: []Token{
			{ctx: RootValue, typ: Integer, token: "1"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 4, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 3},
		},
	},
	"number-int-uspace-eof": {
		mode: Strict, input: "1\xC2",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"number-int-uspace-fallback": {
		mode: Strict, input: "1\xC2",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},

	// Dot non-decimal numbers.
	"number-dot-alpha": {
		mode: Relaxed, input: ".abc",
		expect: []Token{{ctx: RootValue, typ: Plain, token: ".abc"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-dot-space": {
		mode: Relaxed, input: uspaces + "." + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Plain, token: "."}},
		pos: []Position{
			{Byte: 35, Line: 8, Char: 2},
			{Byte: 35, Line: 8, Char: 2},
		},
	},
	"number-dot-comma": {
		mode: Relaxed, input: ".,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "."},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},

	// Decimal numbers.
	"number-float": {
		mode: Json, input: "12345678901.23456789012",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "12345678901.23456789012"},
		},
		pos: []Position{
			{Byte: 23, Line: 0, Char: 23},
			{Byte: 23, Line: 0, Char: 23},
		},
	},
	"number-float-zero": {
		mode: Json, input: "0.123456789012",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "0.123456789012"},
		},
		pos: []Position{
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"number-float-zero-exp": {
		mode: Json, input: "0e5",
		expect: []Token{{ctx: RootValue, typ: Decimal, token: "0e5"}},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"number-float-dot-stop": {
		mode: Strict, input: "12345678901234.",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "12345678901234."},
		},
		pos: []Position{
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 15, Line: 0, Char: 15},
		},
	},
	"number-float-dot-start": {
		mode: Strict, input: ".123456789012e-12",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: ".123456789012e-12"},
		},
		pos: []Position{
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"number-float-space": {
		mode: Strict, input: uspaces + "12345678901.23456789012e-12" + uspaces_,
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "12345678901.23456789012e-12"},
		},
		pos: []Position{
			{Byte: 44, Line: 4, Char: 29},
			{Byte: 61, Line: 8, Char: 2},
		},
	},
	"number-float-comma": {
		mode: Json, input: "12345678901.23456789012e-12,",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "12345678901.23456789012e-12"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 27, Line: 0, Char: 27},
			{Byte: 28, Line: 0, Char: 28},
			{Byte: 28, Line: 0, Char: 28},
		},
	},
	"number-float-neg": {
		mode: Json, input: "-987654321012345.6789098e-12",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "-987654321012345.6789098e-12"},
		},
		pos: []Position{
			{Byte: 28, Line: 0, Char: 28},
			{Byte: 28, Line: 0, Char: 28},
		},
	},
	"number-float-pos": {
		mode: Strict, input: "+543.2101234567890123456e+7",
		expect: []Token{
			{ctx: RootValue, typ: Decimal, token: "+543.2101234567890123456e+7"},
		},
		pos: []Position{
			{Byte: 27, Line: 0, Char: 27},
			{Byte: 27, Line: 0, Char: 27},
		},
	},

	// Invalid decimal numbers.
	"number-float-sign-invalid": {
		mode: Relaxed, input: "0e+a",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0e+a"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-float-invalid-char": {
		mode: Relaxed, input: "1.2a",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "1.2a"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-float-invalid-sign": {
		mode: Relaxed, input: "1e+a",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "1e+a"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-float-invalid-digit": {
		mode: Relaxed, input: "1e2a",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "1e2a"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-float-invalid-letter": {
		mode: Relaxed, input: "1ea",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "1ea"}},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},

	// Hexadecimal numbers.
	"number-hex": {
		mode: Strict, input: "0x98ca3fe4",
		expect: []Token{
			{ctx: RootValue, typ: HexaDecimal, token: "0x98ca3fe4"},
		},
		pos: []Position{
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 10, Line: 0, Char: 10},
		},
	},
	"number-hex-space": {
		mode: Strict, input: uspaces + "0x98ca3fe4" + uspaces_,
		expect: []Token{
			{ctx: RootValue, typ: HexaDecimal, token: "0x98ca3fe4"},
		},
		pos: []Position{
			{Byte: 27, Line: 4, Char: 12},
			{Byte: 44, Line: 8, Char: 2},
		},
	},
	"number-hex-comma": {
		mode: Strict, input: "0x98ca3fe4,",
		expect: []Token{
			{ctx: RootValue, typ: HexaDecimal, token: "0x98ca3fe4"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"number-hex-neg": {
		mode: Strict, input: "-0x0101010101010101",
		expect: []Token{
			{ctx: RootValue, typ: HexaDecimal, token: "-0x0101010101010101"},
		},
		pos: []Position{
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 19, Line: 0, Char: 19},
		},
	},
	"number-hex-pos": {
		mode: Strict, input: "+0xefefefefefefefef",
		expect: []Token{
			{ctx: RootValue, typ: HexaDecimal, token: "+0xefefefefefefefef"},
		},
		pos: []Position{
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 19, Line: 0, Char: 19},
		},
	},
	"number-hex-invalid": {
		mode: Relaxed, input: "0xG",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "0xG"}},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"number-hex-digit-prefix": {
		mode: Strict, input: "1x2,",
		expect: []Token{
			{ctx: RootValue, typ: HexaDecimal, token: "1x2"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},

	// Complex numbers.
	"number-complex": {
		mode: Extended, input: "123.45+67.89e-2i",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "123.45+67.89e-2i"},
		},
		pos: []Position{
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 16, Line: 0, Char: 16},
		},
	},
	"number-complex-zero": {
		mode: Extended, input: "0i,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "0i"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"number-complex-one": {
		mode: Extended, input: "1i,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "1i"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"number-complex-zero-sign": {
		mode: Extended, input: "0+1i,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "0+1i"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"number-complex-virtual": {
		mode: Extended, input: "123.45i",
		expect: []Token{{ctx: RootValue, typ: Complex, token: "123.45i"}},
		pos: []Position{
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 7, Line: 0, Char: 7},
		},
	},
	"number-complex-short-comma": {
		mode: Relaxed | Extended, input: "1+i,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "1+i"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-complex-space": {
		mode: Extended, input: uspaces + "123.45+67.89e-2i" + uspaces_,
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "123.45+67.89e-2i"},
		},
		pos: []Position{
			{Byte: 33, Line: 4, Char: 18},
			{Byte: 50, Line: 8, Char: 2},
		},
	},
	"number-complex-comma": {
		mode: Extended, input: "123.45+67.89e-2i,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "123.45+67.89e-2i"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"number-complex-neg": {
		mode: Extended, input: "-987.65e-2-43.21e-2i",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "-987.65e-2-43.21e-2i"},
		},
		pos: []Position{
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 20, Line: 0, Char: 20},
		},
	},
	"number-complex-pos": {
		mode: Extended, input: "+456.78e+2+98.76e+2i",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "+456.78e+2+98.76e+2i"},
		},
		pos: []Position{
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 20, Line: 0, Char: 20},
		},
	},
	"number-complex-first-plus": {
		mode: Extended, input: "1i+2,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "1i+2"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"number-complex-first-minus": {
		mode: Extended, input: "1i-2,",
		expect: []Token{
			{ctx: RootValue, typ: Complex, token: "1i-2"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"number-complex-first-no-sign": {
		mode: Relaxed | Extended, input: "i386,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "i386"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"number-complex-terminal-numeric": {
		mode: Extended, input: "1+2+3i,",
		expect: []Token{{ctx: RootValue, typ: EOF, token: ""}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
		skip: []TestType{Next},
	},
	"number-complex-terminal-invalid": {
		mode: Extended, input: "1+2a,",
		expect: []Token{{ctx: RootValue, typ: EOF, token: ""}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
		skip: []TestType{Next},
	},
	"number-complex-fail-numeric": {
		mode: Relaxed, input: "1+2+3i,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "1+2+3i"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 7, Line: 0, Char: 7},
		},
	},
	"number-complex-fail-invalid": {
		mode: Relaxed, input: "1+2a,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "1+2a"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"number-complex-invalid": {
		mode: Relaxed | Extended, input: "invalid",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "invalid"},
		},
		pos: []Position{
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 7, Line: 0, Char: 7},
		},
	},
	"number-complex-first-tail": {
		mode: Relaxed | Extended, input: "1ix,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "1ix"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"number-complex-second-plus": {
		mode: Relaxed | Extended, input: "1+2i+3,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "1+2i+3"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 7, Line: 0, Char: 7},
		},
	},
	"number-complex-second-minus": {
		mode: Relaxed | Extended, input: "1+2i-3,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "1+2i-3"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 7, Line: 0, Char: 7},
		},
	},
	"number-complex-second-tail": {
		mode: Relaxed | Extended, input: "1+2ix,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "1+2ix"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},

	// Simple strings.
	"string-short": {
		mode: Relaxed, input: "hi",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hi"}},
		pos: []Position{
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"string-word": {
		mode: Relaxed, input: "hello",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello"}},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 5, Line: 0, Char: 5},
		},
	},
	"string-word-space": {
		mode: Relaxed, input: uspaces + "hello" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello"}},
		pos: []Position{
			{Byte: 39, Line: 8, Char: 2},
			{Byte: 39, Line: 8, Char: 2},
		},
	},
	"string-word-newline": {
		mode: Relaxed, input: "\nhello",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello"}},
		pos: []Position{
			{Byte: 6, Line: 1, Char: 5},
			{Byte: 6, Line: 1, Char: 5},
		},
	},
	"string-word-comma": {
		mode: Relaxed, input: " hello ,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"string-words": {
		mode: Relaxed, input: "hello world",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello world"}},
		pos: []Position{
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"string-words-space": {
		mode: Relaxed, input: uspaces + "hello world" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello world"}},
		pos: []Position{
			{Byte: 45, Line: 8, Char: 2},
			{Byte: 45, Line: 8, Char: 2},
		},
	},
	"string-words-comma": {
		mode: Relaxed, input: " hello world ,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello world"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"string-text-nested-delimiter": {
		mode: Relaxed, input: "hello[world]",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello"},
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Plain, token: "world"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 12, Line: 0, Char: 12},
		},
	},
	"string-text": {
		mode: Relaxed,
		input: "A long sentence that represents a typical " +
			"description field without any escaping needed here.",
		expect: []Token{{
			ctx: RootValue, typ: Plain,
			token: "A long sentence that represents a typical " +
				"description field without any escaping needed here.",
		}},
		pos: []Position{
			{Byte: 93, Line: 0, Char: 93},
			{Byte: 93, Line: 0, Char: 93},
		},
	},
	"string-text-raw": {
		mode: Relaxed, input: "hello 'world'" + uescapes_,
		expect: []Token{{
			ctx: RootValue, typ: Plain, token: "hello 'world'" + uescapes,
		}},
		pos: []Position{
			{Byte: 33, Line: 0, Char: 33},
			{Byte: 33, Line: 0, Char: 33},
		},
	},
	"string-text-escape": {
		mode: Relaxed, input: "hello 'world'" + uescapes,
		expect: []Token{{
			ctx: RootValue, typ: Plain, token: "hello 'world'" + uescapes,
		}},
		pos: []Position{
			{Byte: 23, Line: 2, Char: 4},
			{Byte: 23, Line: 2, Char: 4},
		},
	},
	"string-text-continuation-lf": {
		mode: Relaxed, input: "hello\\\nworld",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "helloworld"}},
		pos: []Position{
			{Byte: 12, Line: 1, Char: 5},
			{Byte: 12, Line: 1, Char: 5},
		},
	},
	"string-text-continuation-crlf": {
		mode: Relaxed, input: "hello\\\r\nworld",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "helloworld"}},
		pos: []Position{
			{Byte: 13, Line: 1, Char: 5},
			{Byte: 13, Line: 1, Char: 5},
		},
	},
	"string-text-literal-crlf": {
		mode: Relaxed, input: "hello\r\nworld",
		expect: []Token{{
			ctx: RootValue, typ: Plain,
			token: "hello\r\nworld",
		}},
		pos: []Position{
			{Byte: 12, Line: 1, Char: 5},
			{Byte: 12, Line: 1, Char: 5},
		},
	},
	"string-text-continuation-cr": {
		mode: Relaxed, input: "hello\\\rworld",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "helloworld"}},
		pos: []Position{
			{Byte: 12, Line: 1, Char: 5},
			{Byte: 12, Line: 1, Char: 5},
		},
	},
	"string-text-continuation-u2028": {
		mode: Relaxed, input: "hello\\\u2028world",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "helloworld"}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 5},
			{Byte: 14, Line: 1, Char: 5},
		},
	},
	"string-text-continuation-u2029": {
		mode: Relaxed, input: "hello\\\u2029world",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "helloworld"}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 5},
			{Byte: 14, Line: 1, Char: 5},
		},
	},
	"string-text-continuation-spaces": {
		mode: Relaxed, input: "hello \\\n world",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello  world"}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-text-escape-rare": {
		mode: Relaxed,
		input: "First segment of about forty characters long. " +
			"'Then' second segment of equal length too.",
		expect: []Token{{
			ctx: RootValue, typ: Plain,
			token: "First segment of about forty characters long. " +
				"'Then' second segment of equal length too.",
		}},
		pos: []Position{
			{Byte: 88, Line: 0, Char: 88},
			{Byte: 88, Line: 0, Char: 88},
		},
	},
	"string-text-escape-known": {
		mode: Relaxed, input: "hello\\nworld",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hello\nworld"}},
		pos: []Position{
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 12, Line: 0, Char: 12},
		},
	},
	"string-text-escape-known-delim": {
		mode: Relaxed, input: "hello\\nworld,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello\nworld"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 13, Line: 0, Char: 13},
		},
	},
	"string-text-escape-delim": {
		mode: Relaxed, input: "hello\\n,",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello\n"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"string-text-escape-unicode": {
		mode: Relaxed, input: "hi\\u0041bye",
		expect: []Token{{ctx: RootValue, typ: Plain, token: "hiAbye"}},
		pos: []Position{
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"string-text-escape-probe-unknown": {
		mode: Relaxed, input: "hello\\n\\qworld",
		expect: []Token{
			{ctx: RootValue, typ: Plain, token: "hello\n\\qworld"},
		},
		pos: []Position{
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"string-text-eof-escape": {
		mode: Strict, input: "hello\\",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Next, Number},
	},
	"string-text-eof-uspace": {
		mode: Strict, input: "hello\xC2",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Next, Number},
	},
	"string-text-unicode-invalid": {
		mode: Strict, input: "hello\\u!!!!,",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Next, Number},
	},
	"string-text-continuation-cr-json": {
		mode: Json, input: "hello\\\rworld",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Next, Number},
	},
	"string-text-eof-escape-relaxed": {
		mode: Relaxed, input: "hello\\",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},
	"string-text-eof-uspace-relaxed": {
		mode: Relaxed, input: "hello\xC2",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},
	"string-text-unicode-invalid-relaxed": {
		mode: Relaxed, input: "hello\\u!!!!,",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},

	// Single quoted strings.
	"string-quote-single-short": {
		mode: Strict, input: "'hi'",
		expect: []Token{{ctx: RootValue, typ: Quote, token: "hi"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"string-quote-single-word": {
		mode: Strict, input: "'hello!'",
		expect: []Token{{ctx: RootValue, typ: Quote, token: "hello!"}},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"string-quote-single-words": {
		mode: Strict, input: "'hello \"world\"'",
		expect: []Token{
			{ctx: RootValue, typ: Quote, token: "hello \"world\""},
		},
		pos: []Position{
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 15, Line: 0, Char: 15},
		},
	},
	"string-quote-single-space": {
		mode: Strict, input: uspaces + "'hello \\'world\\''" + uspaces_,
		expect: []Token{
			{ctx: RootValue, typ: Quote, token: "hello 'world'"},
		},
		pos: []Position{
			{Byte: 34, Line: 4, Char: 19},
			{Byte: 51, Line: 8, Char: 2},
		},
	},
	"string-quote-single-comma": {
		mode: Strict, input: "'hello \\'world\\'' ,",
		expect: []Token{
			{ctx: RootValue, typ: Quote, token: "hello 'world'"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 19, Line: 0, Char: 19},
		},
	},
	"string-quote-single-text": {
		mode: Strict,
		input: "'A long sentence that represents a typical " +
			"description field without any escaping needed here.'",
		expect: []Token{{
			ctx: RootValue, typ: Quote,
			token: "A long sentence that represents a typical " +
				"description field without any escaping needed here.",
		}},
		pos: []Position{
			{Byte: 95, Line: 0, Char: 95},
			{Byte: 95, Line: 0, Char: 95},
		},
	},
	"string-quote-single-raw": {
		mode: Extended, input: "'hello \\'world\\'" + uescapes_ + "'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "hello 'world'" + uescapes,
		}},
		pos: []Position{
			{Byte: 37, Line: 0, Char: 37},
			{Byte: 37, Line: 0, Char: 37},
		},
	},
	"string-quote-single-escape": {
		mode:  Relaxed | Extended,
		input: "'hello \\'world\\'" + uescapes + "'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "hello 'world'" + uescapes,
		}},
		pos: []Position{
			{Byte: 27, Line: 2, Char: 5},
			{Byte: 27, Line: 2, Char: 5},
		},
	},
	"string-quote-single-escape-rare": {
		mode: Strict,
		input: "'First segment of about forty characters long. " +
			"\\'Then\\' second segment of equal length too.'",
		expect: []Token{{
			ctx: RootValue, typ: Quote,
			token: "First segment of about forty characters long. " +
				"'Then' second segment of equal length too.",
		}},
		pos: []Position{
			{Byte: 92, Line: 0, Char: 92},
			{Byte: 92, Line: 0, Char: 92},
		},
	},
	"string-quote-single-bulk-unicode": {
		mode: Strict, input: "'\\u0041'",
		expect: []Token{{ctx: RootValue, typ: Quote, token: "A"}},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"string-quote-single-newline": {
		mode: Strict, input: "'hello\nworld'",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-single-newline-short": {
		mode: Strict, input: "'\n'",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-single-carriage-return": {
		mode: Strict, input: "'hello\rworld'",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-single-newline-relaxed": {
		mode: Relaxed, input: "'hello\nworld'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "hello\nworld",
		}},
		pos: []Position{
			{Byte: 13, Line: 1, Char: 6},
			{Byte: 13, Line: 1, Char: 6},
		},
	},
	"string-quote-single-escaped-newline": {
		mode: Strict, input: "'hello\\nworld'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "hello\nworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"string-quote-single-continuation": {
		mode: Strict, input: "'hello\\\nworld'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-single-continuation-crlf": {
		mode: Strict, input: "'hello\\\r\nworld'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 15, Line: 1, Char: 6},
			{Byte: 15, Line: 1, Char: 6},
		},
	},
	"string-quote-single-continuation-cr": {
		mode: Strict, input: "'hello\\\rworld'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-single-continuation-u2028": {
		mode: Strict, input: "'hello\\\u2028world'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 16, Line: 1, Char: 6},
			{Byte: 16, Line: 1, Char: 6},
		},
	},
	"string-quote-single-continuation-u2029": {
		mode: Strict, input: "'hello\\\u2029world'",
		expect: []Token{{
			ctx: RootValue, typ: Quote, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 16, Line: 1, Char: 6},
			{Byte: 16, Line: 1, Char: 6},
		},
	},
	"string-quote-single-eof": {
		mode: Strict, input: "'hello",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-single-eof-escape": {
		mode: Strict, input: "'hello\\",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-single-eof-probe": {
		mode: Strict, input: "'hello\\n",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-single-probe-unknown": {
		mode: Strict, input: "'hello\\n\\q'",
		expect: []Token{
			{ctx: RootValue, typ: Quote, token: "hello\n\\q"},
		},
		pos: []Position{
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"string-quote-single-probe-unicode": {
		mode: Strict, input: "'hello\\n\\u0041'",
		expect: []Token{
			{ctx: RootValue, typ: Quote, token: "hello\nA"},
		},
		pos: []Position{
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 15, Line: 0, Char: 15},
		},
	},

	// Double quoted strings.
	"string-quote-double-short": {
		mode: Json, input: "\"hi\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "hi"}},
		pos: []Position{
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"string-quote-double-word": {
		mode: Json, input: "\"hello!\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "hello!"}},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"string-quote-double-words": {
		mode: Json, input: "\"hello world\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "hello world"}},
		pos: []Position{
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 13, Line: 0, Char: 13},
		},
	},
	"string-quote-double-space": {
		mode: Strict, input: uspaces + "\"hello world\"" + uspaces_,
		expect: []Token{{ctx: RootValue, typ: String, token: "hello world"}},
		pos: []Position{
			{Byte: 30, Line: 4, Char: 15},
			{Byte: 47, Line: 8, Char: 2},
		},
	},
	"string-quote-double-comma": {
		mode: Strict, input: "\"hello world\" ,",
		expect: []Token{
			{ctx: RootValue, typ: String, token: "hello world"},
			{ctx: RootValue, typ: Comma, token: ","},
		},
		pos: []Position{
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 15, Line: 0, Char: 15},
		},
	},
	"string-quote-double-text": {
		mode: Strict,
		input: "\"A long sentence that represents a typical " +
			"description field without any escaping needed here.\"",
		expect: []Token{{
			ctx: RootValue, typ: String,
			token: "A long sentence that represents a typical " +
				"description field without any escaping needed here.",
		}},
		pos: []Position{
			{Byte: 95, Line: 0, Char: 95},
			{Byte: 95, Line: 0, Char: 95},
		},
	},
	"string-quote-double-raw": {
		mode: Strict, input: "\"hello \\\"world\\\"" + uescapes_ + "\"",
		expect: []Token{
			{ctx: RootValue, typ: String, token: "hello \"world\"" + uescapes},
		},
		pos: []Position{
			{Byte: 37, Line: 0, Char: 37},
			{Byte: 37, Line: 0, Char: 37},
		},
	},
	"string-quote-double-escape": {
		mode: Relaxed, input: "\"hello \\\"world\\\"" + uescapes + "\"",
		expect: []Token{
			{ctx: RootValue, typ: String, token: "hello \"world\"" + uescapes},
		},
		pos: []Position{
			{Byte: 27, Line: 2, Char: 5},
			{Byte: 27, Line: 2, Char: 5},
		},
	},
	"string-quote-double-escape-rare": {
		mode: Strict,
		input: "\"First segment of about forty characters long. " +
			"\\\"Then\\\" second segment of equal length too.\"",
		expect: []Token{{
			ctx: RootValue, typ: String,
			token: "First segment of about forty characters long. " +
				"\"Then\" second segment of equal length too.",
		}},
		pos: []Position{
			{Byte: 92, Line: 0, Char: 92},
			{Byte: 92, Line: 0, Char: 92},
		},
	},
	"string-quote-double-bulk-unicode": {
		mode: Json, input: "\"\\u0041\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "A"}},
		pos: []Position{
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"string-quote-double-newline": {
		mode: Strict, input: "\"hello\nworld\"",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-newline-short": {
		mode: Strict, input: "\"\n\"",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-newline-json-relaxed": {
		mode: Json | Relaxed, input: "\"hello\nworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello\nworld",
		}},
		pos: []Position{
			{Byte: 13, Line: 1, Char: 6},
			{Byte: 13, Line: 1, Char: 6},
		},
	},
	"string-quote-double-carriage-return-json-relaxed": {
		mode: Json | Relaxed, input: "\"hello\rworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello\rworld",
		}},
		pos: []Position{
			{Byte: 13, Line: 1, Char: 6},
			{Byte: 13, Line: 1, Char: 6},
		},
	},
	"string-quote-double-crlf-json-relaxed": {
		mode: Json | Relaxed, input: "\"hello\r\nworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello\r\nworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-double-escaped-newline-json": {
		mode: Json, input: "\"hello\\nworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello\nworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"string-quote-double-continuation-crlf-chunked": {
		mode: Strict, input: "\"hello\\\r\nworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 15, Line: 1, Char: 6},
			{Byte: 15, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-crlf": {
		mode: Strict, input: "\"hello\\\r\nworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 15, Line: 1, Char: 6},
			{Byte: 15, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-lf": {
		mode: Strict, input: "\"hello\\\nworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-cr": {
		mode: Strict, input: "\"hello\\\rworld\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-u2028": {
		mode: Strict, input: "\"hello\\\u2028world\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 16, Line: 1, Char: 6},
			{Byte: 16, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-u2029": {
		mode: Strict, input: "\"hello\\\u2029world\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "helloworld",
		}},
		pos: []Position{
			{Byte: 16, Line: 1, Char: 6},
			{Byte: 16, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-json-relaxed-lf": {
		mode: Json | Relaxed, input: "\"hello\\\nworld\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "helloworld"}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-json-relaxed-crlf": {
		mode: Json | Relaxed, input: "\"hello\\\r\nworld\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "helloworld"}},
		pos: []Position{
			{Byte: 15, Line: 1, Char: 6},
			{Byte: 15, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-json-relaxed-cr": {
		mode: Json | Relaxed, input: "\"hello\\\rworld\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "helloworld"}},
		pos: []Position{
			{Byte: 14, Line: 1, Char: 6},
			{Byte: 14, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-json-relaxed-u2028": {
		mode: Json | Relaxed, input: "\"hello\\\u2028world\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "helloworld"}},
		pos: []Position{
			{Byte: 16, Line: 1, Char: 6},
			{Byte: 16, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-json-relaxed-u2029": {
		mode: Json | Relaxed, input: "\"hello\\\u2029world\"",
		expect: []Token{{ctx: RootValue, typ: String, token: "helloworld"}},
		pos: []Position{
			{Byte: 16, Line: 1, Char: 6},
			{Byte: 16, Line: 1, Char: 6},
		},
	},
	"string-quote-double-continuation-json": {
		mode: Json, input: "\"hello\\\nworld\"",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-continuation-cr-json": {
		mode: Json, input: "\"hello\\\rworld\"",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-continuation-u2028-json": {
		mode: Json, input: "\"hello\\\u2028world\"",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-continuation-u2029-json": {
		mode: Json, input: "\"hello\\\u2029world\"",
		expect: []Token{{ctx: RootValue, typ: ERROR}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-nbsp": {
		mode: Strict, input: "\"hello\u00a0world\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello\u00a0world",
		}},
		pos: []Position{
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"string-quote-double-line-separator": {
		mode: Strict, input: "\"hello\u2028world\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello\u2028world",
		}},
		pos: []Position{
			{Byte: 15, Line: 1, Char: 6},
			{Byte: 15, Line: 1, Char: 6},
		},
	},
	"string-quote-double-utf8": {
		mode: Strict, input: "\"hello \u2764 world\"",
		expect: []Token{{
			ctx: RootValue, typ: String, token: "hello \u2764 world",
		}},
		pos: []Position{
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"string-quote-double-eof": {
		mode: Strict, input: "\"hello",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-eof-escape": {
		mode: Strict, input: "\"hello\\",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-eof-uspace": {
		mode: Strict, input: "\"\xC2",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},
	"string-quote-double-unicode-invalid": {
		mode: Strict, input: "\"\\u!!!!\"",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},
	"string-quote-double-unicode-eof": {
		mode: Strict, input: "\"\\u",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},
	"string-quote-double-surrogate-eof": {
		mode: Strict, input: "\"\\uD800",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos:    []Position{{}, {}},
		skip:   []TestType{Number},
	},
	"string-quote-double-eof-probe": {
		mode: Strict, input: "\"hello\\n",
		expect: []Token{{ctx: RootValue, typ: EOF}},
		pos: []Position{
			{Byte: 0, Line: 0, Char: 0},
			{Byte: 0, Line: 0, Char: 0},
		},
	},
	"string-quote-double-probe-unknown": {
		mode: Strict, input: "\"hello\\n\\q\"",
		expect: []Token{
			{ctx: RootValue, typ: String, token: "hello\n\\q"},
		},
		pos: []Position{
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"string-quote-double-probe-unicode": {
		mode: Json, input: "\"hello\\n\\u0041\"",
		expect: []Token{
			{ctx: RootValue, typ: String, token: "hello\nA"},
		},
		pos: []Position{
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 15, Line: 0, Char: 15},
		},
	},

	// Simple and complex arrays.
	"array-empty": {
		mode: Json, input: "[]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"array-empty-space": {
		mode: Strict, input: uspaces + "[ ]" + uspaces_,
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 18, Line: 4, Char: 3},
			{Byte: 20, Line: 4, Char: 5},
			{Byte: 37, Line: 8, Char: 2},
		},
	},
	"array-token": {
		mode: Json, input: "[null,true,false]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Null, token: "null"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: True, token: "true"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: False, token: "false"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"array-token-space": {
		mode: Json, input: "[ null , true , false ]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Null, token: "null"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: True, token: "true"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: False, token: "false"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 21, Line: 0, Char: 21},
			{Byte: 23, Line: 0, Char: 23},
			{Byte: 23, Line: 0, Char: 23},
		},
	},
	"array-string": {
		mode: Json, input: "[\"hello\",\"world\"]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: String, token: "hello"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: String, token: "world"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"array-string-space": {
		mode: Json, input: "[ \"hello\" , \"world\" ]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: String, token: "hello"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: String, token: "world"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 21, Line: 0, Char: 21},
			{Byte: 21, Line: 0, Char: 21},
		},
	},
	"array-number": {
		mode: Extended, input: "[9,0.123e-4]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Integer, token: "9"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Decimal, token: "0.123e-4"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 12, Line: 0, Char: 12},
		},
	},
	"array-number-space": {
		mode: Extended, input: "[ 9 , 0.123e-4 ]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Integer, token: "9"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Decimal, token: "0.123e-4"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 16, Line: 0, Char: 16},
		},
	},
	"array-number-ext": {
		mode: Extended, input: "[NaN,Infinity,0x1a3f,1+2i]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: NaN, token: "NaN"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Infinity, token: "Infinity"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: HexaDecimal, token: "0x1a3f"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Complex, token: "1+2i"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 21, Line: 0, Char: 21},
			{Byte: 25, Line: 0, Char: 25},
			{Byte: 26, Line: 0, Char: 26},
			{Byte: 26, Line: 0, Char: 26},
		},
	},
	"array-number-ext-space": {
		mode: Extended, input: "[ NaN , Infinity , 0x1a3f , 1+2i ]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: NaN, token: "NaN"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Infinity, token: "Infinity"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: HexaDecimal, token: "0x1a3f"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Complex, token: "1+2i"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 25, Line: 0, Char: 25},
			{Byte: 27, Line: 0, Char: 27},
			{Byte: 32, Line: 0, Char: 32},
			{Byte: 34, Line: 0, Char: 34},
			{Byte: 34, Line: 0, Char: 34},
		},
	},
	"array-object-empty": {
		mode: Json, input: "[{},{}]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 7, Line: 0, Char: 7},
		},
	},
	"array-object-minimal": {
		mode: Json, input: "[{\"key\":\"value\"}]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: String, token: "value"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 17, Line: 0, Char: 17},
		},
	},
	"array-object-relaxed": {
		mode: Relaxed, input: "[,{key:value,},]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Plain, token: "value"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 16, Line: 0, Char: 16},
		},
	},

	// Multi-comma array cases.
	"array-comma-leading": {
		mode: Extended, input: "[,1,2]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Integer, token: "1"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Integer, token: "2"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},
	"array-comma-trailing": {
		mode: Extended, input: "[1,2,]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Integer, token: "1"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Integer, token: "2"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},
	"array-comma-multi": {
		mode: Extended, input: "[1,,2]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Integer, token: "1"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Integer, token: "2"},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},
	"array-comma-only": {
		mode: Extended, input: "[,,,,]",
		expect: []Token{
			{ctx: RootValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 6, Line: 0, Char: 6},
		},
	},

	// Simple and complex objects.
	"object-empty": {
		mode: Json, input: "{}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 2, Line: 0, Char: 2},
		},
	},
	"object-empty-crlf": {
		mode: Strict, input: "\r\n{}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 3, Line: 1, Char: 1},
			{Byte: 4, Line: 1, Char: 2},
			{Byte: 4, Line: 1, Char: 2},
		},
	},
	"object-empty-space": {
		mode: Strict, input: uspaces + "{ }" + uspaces_,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 18, Line: 4, Char: 3},
			{Byte: 20, Line: 4, Char: 5},
			{Byte: 37, Line: 8, Char: 2},
		},
	},
	"object-value-comma": {
		mode: Relaxed, input: `{"key":,}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Zero, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"object-value-end": {
		mode: Relaxed, input: `{"key":}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Zero, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"object-key-zero": {
		mode: Relaxed, input: `{:1}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Zero, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "1"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"object-value-comma-strict": {
		mode: Strict, input: `{"key":,}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"object-simple": {
		mode: Json, input: "{\"null\":null,\"key\":\"value\"}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "null"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Null, token: "null"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: String, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: String, token: "value"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 26, Line: 0, Char: 26},
			{Byte: 27, Line: 0, Char: 27},
			{Byte: 27, Line: 0, Char: 27},
		},
	},
	"object-simple-space": {
		mode: Json, input: "{ \"null\" : null , \"key\" : \"value\" }",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "null"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Null, token: "null"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: String, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: String, token: "value"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 23, Line: 0, Char: 23},
			{Byte: 25, Line: 0, Char: 25},
			{Byte: 33, Line: 0, Char: 33},
			{Byte: 35, Line: 0, Char: 35},
			{Byte: 35, Line: 0, Char: 35},
		},
	},
	"object-array-empty": {
		mode: Json, input: "{\"array\":[]}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: String, token: "array"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 12, Line: 0, Char: 12},
		},
	},
	"object-array-ext": {
		mode: Extended, input: "{:[NaN,Infinity,],:,}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: ArrayStart, token: "["},
			{ctx: ArrayValue, typ: NaN, token: "NaN"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: Infinity, token: "Infinity"},
			{ctx: ArrayValue, typ: Comma, token: ","},
			{ctx: ArrayValue, typ: ArrayEnd, token: "]"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 21, Line: 0, Char: 21},
			{Byte: 21, Line: 0, Char: 21},
		},
	},

	// Multi-comma object cases.
	"object-comma": {
		mode: Relaxed, input: "{,key:val,}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: Plain, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Plain, token: "val"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"object-comma-multi": {
		mode: Relaxed, input: "{key:val,,,other:val}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "key"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Plain, token: "val"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: Plain, token: "other"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Plain, token: "val"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 21, Line: 0, Char: 21},
			{Byte: 21, Line: 0, Char: 21},
		},
	},
	"object-comma-only": {
		mode: Extended, input: "{,,}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},

	// Object keys that are also values.
	"object-identifier-strict": {
		mode: Strict, input: "{name:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "name"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 8, Line: 0, Char: 8},
		},
	},
	"object-identifier-strict-continuation": {
		mode: Strict, input: "{_name2$:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "_name2$"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
	"object-identifier-strict-unicode": {
		mode: Strict, input: `{é́2:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "é́2"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 7, Line: 0, Char: 7},
			{Byte: 8, Line: 0, Char: 8},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 9, Line: 0, Char: 9},
		},
	},
	"object-identifier-strict-unicode-parts": {
		mode: Strict, input: "{a১‿\u200c\u200dো:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "a১‿\u200c\u200dো"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 17, Line: 0, Char: 17},
			{Byte: 18, Line: 0, Char: 18},
			{Byte: 19, Line: 0, Char: 19},
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 20, Line: 0, Char: 20},
		},
	},
	"object-identifier-strict-escaped": {
		mode: Strict, input: `{\u0061\u0032:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "a2"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 16, Line: 0, Char: 16},
		},
	},
	"object-identifier-strict-mixed-escaped-ascii": {
		mode: Strict, input: `{\u0061name:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "aname"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 14, Line: 0, Char: 14},
		},
	},
	"object-identifier-strict-mixed-escaped-unicode": {
		mode: Strict, input: `{\u0061é:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "aé"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 9, Line: 0, Char: 9},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 12, Line: 0, Char: 12},
			{Byte: 12, Line: 0, Char: 12},
		},
	},
	"object-identifier-strict-surrogate": {
		mode: Strict, input: `{\uD801\uDC00:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Plain, token: "𐐀"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 13, Line: 0, Char: 13},
			{Byte: 14, Line: 0, Char: 14},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 16, Line: 0, Char: 16},
		},
	},
	"object-identifier-strict-invalid-escaped-start": {
		mode: Strict, input: `{\u0031:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-empty": {
		mode: Strict, input: "{:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Colon, token: ":"},
			{ctx: ObjectKey, typ: Integer, token: "0"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 4, Line: 0, Char: 4},
			{Byte: 4, Line: 0, Char: 4},
		},
	},
	"object-identifier-strict-delimiter": {
		mode: Strict, input: "{,}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 2, Line: 0, Char: 2},
			{Byte: 3, Line: 0, Char: 3},
			{Byte: 3, Line: 0, Char: 3},
		},
	},
	"object-identifier-strict-invalid-slash": {
		mode: Strict, input: "{/}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-invalid-punctuation": {
		mode: Strict, input: "{@:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-unterminated": {
		mode: Strict, input: "{a",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-incomplete-unicode": {
		mode: Strict, input: "{a\xC2",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-invalid-rune": {
		mode: Strict, input: "{\xFF:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-incomplete-escape": {
		mode: Strict, input: `{\u`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-invalid-escape": {
		mode: Strict, input: `{\x61:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-strict-invalid-hex": {
		mode: Strict, input: `{\uZZZZ:0}`,
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-identifier-json": {
		mode: Json, input: "{name:0}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: ERROR},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 1, Line: 0, Char: 1},
		},
	},
	"object-token": {
		mode: Strict, input: "{null:null,true:true,false:false}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Null, token: "null"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Null, token: "null"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: True, token: "true"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: True, token: "true"},
			{ctx: ObjectKey, typ: Comma, token: ","},
			{ctx: ObjectKey, typ: False, token: "false"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: False, token: "false"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 15, Line: 0, Char: 15},
			{Byte: 16, Line: 0, Char: 16},
			{Byte: 20, Line: 0, Char: 20},
			{Byte: 21, Line: 0, Char: 21},
			{Byte: 26, Line: 0, Char: 26},
			{Byte: 27, Line: 0, Char: 27},
			{Byte: 32, Line: 0, Char: 32},
			{Byte: 33, Line: 0, Char: 33},
			{Byte: 33, Line: 0, Char: 33},
		},
	},
	"object-complex": {
		mode: Extended, input: "{1+2i:1+2i}",
		expect: []Token{
			{ctx: RootValue, typ: ObjectStart, token: "{"},
			{ctx: ObjectKey, typ: Complex, token: "1+2i"},
			{ctx: ObjectColon, typ: Colon, token: ":"},
			{ctx: ObjectValue, typ: Complex, token: "1+2i"},
			{ctx: ObjectKey, typ: ObjectEnd, token: "}"},
		},
		pos: []Position{
			{Byte: 1, Line: 0, Char: 1},
			{Byte: 5, Line: 0, Char: 5},
			{Byte: 6, Line: 0, Char: 6},
			{Byte: 10, Line: 0, Char: 10},
			{Byte: 11, Line: 0, Char: 11},
			{Byte: 11, Line: 0, Char: 11},
		},
	},
}

// setupScanNext returns a scanning function that uses the provided functions
// for scanning quoted strings, numbers, and relaxed tokens. This allows for
// flexible tokenization strategies while maintaining a consistent scanning
// loop.
func setupScanNext(
	quoted_ func(*scanner, byte) (byte, []byte, int),
	numbers_ func(*scanner, int, []byte) (byte, int, int),
	relaxed_ func(*scanner) (byte, []byte, int),
) func(*scanner, ScanContext) (byte, []byte) {
	return func(s *scanner, ctx ScanContext) (byte, []byte) {
		eof := s.reader.err != nil
		relaxed := s.mode&Relaxed != 0
		if skip := s.skip(0); skip < 0 {
			return ERROR, nil
		} else if skip != 0 {
			s.reader.advance(skip)
		}

		char, ok := s.reader.peek()
		if !ok {
			if relaxed && !eof && s.zeroRoot(ctx) {
				return Zero, nil
			}

			return EOF, nil
		}

		switch mask[char] & base {
		case delim:
			if relaxed && s.zeroToken(ctx, char) {
				return s.commit(Zero, s.reader.tokens(1), 1)
			}

			return s.commit(char, s.reader.tokens(1), 1)

		case keyword:
			if offset, _ := s.keyword(char); offset != 0 {
				token := s.reader.tokens(offset)

				return s.commit(char, token, offset)
			}

		case number:
			if typ, offset, _ := numbers_(s, 0, s.reader.window()); typ != EOF {
				token := s.reader.tokens(offset)

				return s.commit(typ, token, offset)
			}

		case strng:
			return s.commit(quoted_(s, char))
		}

		if relaxed {
			return s.commit(relaxed_(s))
		} else if ctx == ObjectKey && s.mode&(Json|Relaxed) == 0 {
			if typ, token, offset, ok := s.identifier(); ok {
				return s.commit(typ, token, offset)
			}
		}

		return ERROR, nil
	}
}

// setupScanNextx returns a scanning function that uses the provided functions
// for scanning quoted strings, numbers, and relaxed tokens. This allows for
// flexible tokenization strategies while maintaining a consistent scanning
// loop.
func setupScanNextx(
	quoted_ func(*scanner, byte) (byte, []byte, int),
	numbers_ func(*scanner, int, []byte) (byte, int, int),
	relaxed_ func(*scanner) (byte, []byte, int),
) func(*scanner, ScanContext) (byte, []byte) {
	return func(s *scanner, ctx ScanContext) (byte, []byte) {
		eof := s.reader.err != nil
		relaxed := s.mode&Relaxed != 0
		if skip := s.skip(0); skip < 0 {
			return ERROR, nil
		} else if skip != 0 {
			s.reader.advance(skip)
		}

		ch, ok := s.reader.peek()
		if !ok {
			if relaxed && !eof && s.zeroRoot(ctx) {
				return Zero, nil
			}

			return EOF, nil
		}

		kind := mask[ch] & base
		//nolint:staticcheck // priority speed.
		if kind == delim {
			if relaxed && s.zeroToken(ctx, ch) {
				return s.commit(Zero, s.reader.tokens(1), 1)
			}

			return s.commit(ch, s.reader.tokens(1), 1)
		} else if kind == strng {
			return s.commit(quoted_(s, ch))
		} else if kind == keyword {
			if offset, _ := s.keyword(ch); offset != 0 {
				token := s.reader.tokens(offset)

				return s.commit(ch, token, offset)
			}
		} else if kind == number {
			if typ, offset, _ := numbers_(s, 0, s.reader.window()); typ != EOF {
				token := s.reader.tokens(offset)

				return s.commit(typ, token, offset)
			}
		}

		if relaxed {
			return s.commit(relaxed_(s))
		} else if ctx == ObjectKey && s.mode&(Json|Relaxed) == 0 {
			if typ, token, offset, ok := s.identifier(); ok {
				return s.commit(typ, token, offset)
			}
		}

		return ERROR, nil
	}
}

// setupScanNext_ returns a location aware scanning function that uses the
// provided functions for scanning quoted strings, numbers, and relaxed tokens.
// This allows for flexible tokenization strategies for testing while
// maintaining a consistent scanning loop.
func setupScanNext_(
	quoted_ func(*scanner, byte) (byte, []byte, int, int, int),
	numbers_ func(*scanner, int, []byte) (byte, int, int),
	relaxed_ func(*scanner) (byte, []byte, int, int, int),
) func(*scanner, ScanContext) (byte, []byte) {
	return func(s *scanner, ctx ScanContext) (byte, []byte) {
		eof := s.reader.err != nil
		relaxed := s.mode&Relaxed != 0
		offset, line, char, token := s.space_()
		if offset != 0 {
			return s.commit_(Space, token, offset, line, char)
		}

		ch, ok := s.reader.peek()
		if !ok {
			if relaxed && !eof && s.zeroRoot(ctx) {
				return Zero, nil
			}

			return EOF, nil
		}

		switch mask[ch] & base {
		case delim:
			if relaxed && s.zeroToken(ctx, ch) {
				return s.commit_(Zero, s.reader.tokens(1), 1, 0, 1)
			}

			return s.commit_(ch, s.reader.tokens(1), 1, 0, 1)

		case comment:
			if s.mode&Json != 0 {
				return ERROR, nil
			}

			if typ, token, offset, line, char := s.comment_(0); offset != 0 {
				return s.commit_(typ, token, offset, line, char)
			} else if typ == ERROR {
				return typ, token
			}

		case keyword:
			if offset, _ := s.keyword(ch); offset != 0 {
				token := s.reader.tokens(offset)

				return s.commit_(ch, token, offset, 0, offset)
			}

		case number:
			ch, offset, _ := numbers_(s, 0, s.reader.window())
			if ch != EOF {
				token := s.reader.tokens(offset)

				return s.commit_(ch, token, offset, 0, offset)
			}

		case strng:
			return s.commit_(quoted_(s, ch))
		}

		if relaxed {
			return s.commit_(relaxed_(s))
		} else if ctx == ObjectKey && s.mode&(Json|Relaxed) == 0 {
			if typ, token, offset, ok := s.identifier(); ok {
				return s.commit_(typ, token, offset, 0, offset)
			}
		}

		return ERROR, nil
	}
}

// setupScanNext_x returns a location aware scanning function that uses the
// provided functions for scanning quoted strings, numbers, and relaxed tokens.
// This allows for flexible tokenization strategies for testing while
// maintaining a consistent scanning loop.
//
//revive:disable:max-control-nesting // prioritize speed.
func setupScanNext_x(
	quoted_ func(*scanner, byte) (byte, []byte, int, int, int),
	numbers_ func(*scanner, int, []byte) (byte, int, int),
	relaxed_ func(*scanner) (byte, []byte, int, int, int),
) func(*scanner, ScanContext) (byte, []byte) {
	return func(s *scanner, ctx ScanContext) (byte, []byte) {
		eof := s.reader.err != nil
		relaxed := s.mode&Relaxed != 0
		offset, line, char, token := s.space_()
		if offset != 0 {
			return s.commit_(Space, token, offset, line, char)
		}

		ch, ok := s.reader.peek()
		if !ok {
			if relaxed && !eof && s.zeroRoot(ctx) {
				return Zero, nil
			}

			return EOF, nil
		}

		kind := mask[ch] & base
		//nolint:staticcheck // priority speed.
		if kind == delim {
			if relaxed && s.zeroToken(ctx, ch) {
				return s.commit_(Zero, s.reader.tokens(1), 1, 0, 1)
			}

			return s.commit_(ch, s.reader.tokens(1), 1, 0, 1)
		} else if kind == strng {
			return s.commit_(quoted_(s, ch))
		} else if kind == keyword {
			if offset, _ := s.keyword(ch); offset != 0 {
				token := s.reader.tokens(offset)

				return s.commit_(ch, token, offset, 0, offset)
			}
		} else if kind == number {
			typ, offset, _ := numbers_(s, 0, s.reader.window())
			if typ != EOF {
				token := s.reader.tokens(offset)

				return s.commit_(typ, token, offset, 0, offset)
			}
		} else if kind == comment {
			if s.mode&Json != 0 {
				return ERROR, nil
			}

			if typ, token, offset, line, char := s.comment_(0); offset != 0 {
				return s.commit_(typ, token, offset, line, char)
			} else if typ == ERROR {
				return typ, token
			}
		}

		if relaxed {
			return s.commit_(relaxed_(s))
		} else if ctx == ObjectKey && s.mode&(Json|Relaxed) == 0 {
			if typ, token, offset, ok := s.identifier(); ok {
				return s.commit_(typ, token, offset, 0, offset)
			}
		}

		return ERROR, nil
	}
}

//revive:enable:max-control-nesting

// testScanNext tests the scanning of tokens using the provided next function.
// It iterates through the expected tokens and positions, comparing them
// against the actual results produced by the scanner. It also checks for the
// EOF error at the end of the input.
func testScanNext(
	t *testing.T, name string, size int, skip bool,
	next func(*scanner, ScanContext) (byte, []byte),
	filter ...test.FilterFunc[scanParams],
) {
	test.Map(t, scanTestCases).
		Prefix("method=" + name + "/test=").
		Filter(filter...).Filter(types(Next)).
		// Filter(test.Pattern[scanParams]("next/test=token-bool-space$")).
		Run(func(t test.Test, param scanParams) {
			// Given
			scanner := test.Cast[*scanner](NewScannerSource(NewTestReader(
				strings.NewReader(param.input), 1), make([]byte, 0, size),
			))
			scanner.SetMode(param.mode)

			pos := append([]Position{{Byte: 0, Line: 0, Char: 0}}, param.pos...)
			expect := slices.Clone(param.expect)
			if !expect.Matches(ERROR, EOF) {
				expect = append(expect, Token{ctx: RootValue, typ: EOF})
			}

			skipped := 0
			for index, expect := range expect {
				if skip && (expect.typ == Space ||
					expect.typ == Comment ||
					expect.typ == CommentMulti) {
					skipped++

					continue
				}

				// When
				before := scanner.Position()
				typ, token := next(scanner, expect.ctx)
				after := scanner.Position()

				// Drain Space tokens; they are trivia not in param.expect.
				for !skip && typ == Space {
					typ, token = next(scanner, expect.ctx)
					after = scanner.Position()
				}

				// Then
				assert.Equal(t, string(expect.typ), string(typ),
					"type: %d, msg: %s", index, param.input)
				assert.Equal(t, expect.token, string(token),
					"token: %d, msg: %s", index, param.input)
				assertPosition(t, name, pos[index-skipped], before,
					"pos: %d, msg: %s", index, param.input)
				assertPosition(t, name, pos[index+1], after,
					"pos: %d, msg: %s", index+1, param.input)
				skipped = 0
			}

			assert.Equal(t, param.mode, scanner.GetMode())
			if !param.expect.Matches(ERROR, EOF) {
				assert.Equal(t, io.EOF, scanner.Error())
			}
		})
}

// TestScanNext tests the scanning of tokens using various next functions,
// including the location-aware next function.
func TestScanNext(t *testing.T) {
	size := 1 << 6

	testScanNext(t, "next", size+1, true, (*scanner).Next)
	testScanNext(t, "next-numbers", size+1, true, setupScanNext(
		(*scanner).quoted, (*scanner).numbers, (*scanner).relaxed),
		ScanModes(Strict, Json))
	testScanNext(t, "next-quoted", size, true, setupScanNext(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))
	testScanNext(t, "nextx-quoted", size, true, setupScanNextx(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))

	testScanNext(t, "next-debug", size+1, false,
		(*scanner).Next_, test.All[scanParams]())
	testScanNext(t, "next-debug-quoted", size+1, false, setupScanNext_(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
	testScanNext(t, "nextx-debug-quoted", size+1, false, setupScanNext_x(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
}

// benchmarkScanNext benchmarks the scanning of tokens using the provided next
// function. It iterates through the expected tokens and positions, comparing
// them against the actual results produced by the scanner. It also checks for
// the EOF error at the end of the input.
func benchmarkScanNext(
	b *testing.B, name string, size int,
	next func(*scanner, ScanContext) (byte, []byte),
	filter ...test.FilterFunc[scanParams],
) {
	buffer := make([]byte, 0, size)

	test.Map(test.Benchmark(b), scanTestCases).
		Prefix("method=" + name + "/test=").
		Filter(filter...).Filter(types(Next)).
		Benchmark(func(b *testing.B, param scanParams) func(*testing.B) {
			// Setup
			reader := strings.NewReader(param.input)
			scanner := scanner{}

			b.SetBytes(reader.Size())

			// Loop
			return func(*testing.B) {
				test.Must(reader.Seek(0, 0))
				scanner.reader = *NewSource(reader, buffer[:0])
				scanner.SetMode(param.mode)

				for {
					typ, token := next(&scanner, Unknown)
					if typ == EOF || typ == ERROR {
						break
					}
					runtime.KeepAlive(token)
				}
			}
		})
}

// BenchmarkScanNext benchmarks the scanning of tokens using various next
// functions, including the location-aware next function.
func BenchmarkScanNext(b *testing.B) {
	size := 1 << 12

	benchmarkScanNext(b, "next", size+1, (*scanner).Next)
	benchmarkScanNext(b, "next-numbers", size+1, setupScanNext(
		(*scanner).quoted, (*scanner).numbers, (*scanner).relaxed),
		ScanModes(Strict, Json))
	benchmarkScanNext(b, "next-quoted", size, setupScanNext(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))
	benchmarkScanNext(b, "nextx-quoted", size, setupScanNextx(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))

	benchmarkScanNext(b, "next-debug", size+1,
		(*scanner).Next_, test.All[scanParams]())
	benchmarkScanNext(b, "next-debug-quoted", size, setupScanNext_(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
	benchmarkScanNext(b, "nextx-debug-quoted", size, setupScanNext_x(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
}

// testScanFile tests the scanning of tokens from a file using the provided next
// function. It counts the number of tokens produced by the scanner and compares
// it against the expected number of tokens for the given file. It also checks
// for any errors encountered during scanning.
func testScanFile(
	t *testing.T, name string, size int,
	next func(*scanner, ScanContext) (byte, []byte),
) {
	test.Map(t, fileTestCase).
		Prefix("method=" + name + "/test=").
		Run(func(t test.Test, param fileParams) {
			// Given
			scanner := test.Cast[*scanner](NewScannerSource(
				getFixtureReader(t, param.name), make([]byte, 0, size)))

			tokens, chars, spaces := 0, 0, 0
			for {
				// When
				typ, token := next(scanner, Unknown)

				// Then
				if typ == EOF || typ == ERROR {
					break
				} else if typ == Space {
					spaces += len(token)
				} else {
					chars += len(token)
					tokens++
				}
			}

			assert.Equal(t, param.tokens, tokens, "tokens")
			assert.Equal(t, param.chars, chars, "chars")
			if spaces != 0 {
				assert.Equal(t, param.spaces, spaces, "spaces")
			}
			assert.Equal(t, io.EOF, scanner.Error(), "error")
		})
}

// TestScanFile tests the scanning of tokens from various files using different
// next functions.
func TestScanFile(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}

	size := 1 << 12

	testScanFile(t, "next", size, (*scanner).Next)
	testScanFile(t, "next-numbers", size+1, setupScanNext(
		(*scanner).quoted, (*scanner).numbers, (*scanner).relaxed))
	testScanFile(t, "next-quoted", size, setupScanNext(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))

	testScanFile(t, "next-debug", size, (*scanner).Next_)
	testScanFile(t, "next-debug-quoted", size, setupScanNext_(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
}

// benchmarkScanFile benchmarks the scanning of tokens from a file using the
// provided next function. It counts the number of tokens produced by the
// scanner and compares it against the expected number of tokens for the given
// file. It also checks for any errors encountered during scanning.
func benchmarkScanFile(
	b *testing.B, name string, size int,
	next func(*scanner, ScanContext) (byte, []byte),
) {
	test.Map(test.Benchmark(b), fileTestCase).
		Prefix("method=" + name + "/test=").
		Benchmark(func(b *testing.B, param fileParams) func(*testing.B) {
			// Setup
			buffer := make([]byte, 0, size)
			reader := getFixtureReader(b, param.name)
			scanner := scanner{}

			b.SetBytes(reader.Size())

			// Loop
			return func(*testing.B) {
				test.Must(reader.Seek(0, 0))
				scanner.reader = *NewSource(reader, buffer[:0])

				tokens, chars, spaces := 0, 0, 0
				for {
					// When
					typ, token := next(&scanner, Unknown)

					// Then
					if typ == EOF || typ == ERROR {
						break
					} else if typ == Space {
						spaces += len(token)
					} else {
						chars += len(token)
						tokens++
					}
				}

				if tokens != param.tokens {
					b.Fatalf("expected %v tokens, got %v",
						param.tokens, tokens)
				} else if chars != param.chars {
					b.Fatalf("expected %v chars, got %v",
						param.chars, chars)
				}
			}
		})
}

// BenchmarkScanFile benchmarks the scanning of tokens from various files using
// different next functions. It measures the performance of the scanning process
// for each file and next function combination.
func BenchmarkScanFile(b *testing.B) {
	size := 8 << 10

	benchmarkScanFile(b, "next", size+1, (*scanner).Next)
	benchmarkScanFile(b, "next-numbers", size+1, setupScanNext(
		(*scanner).quoted, (*scanner).numbers, (*scanner).relaxed))
	benchmarkScanFile(b, "next-quoted", size, setupScanNext(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))
	benchmarkScanFile(b, "nextx-quoted", size, setupScanNextx(
		(*scanner).quoted, (*scanner).number, (*scanner).relaxed))

	benchmarkScanFile(b, "next-debug", size+1, (*scanner).Next_)
	benchmarkScanFile(b, "next-debug-quoted", size, setupScanNext_(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
	benchmarkScanFile(b, "nextx-debug-quoted", size, setupScanNext_x(
		(*scanner).quoted_, (*scanner).number, (*scanner).relaxed_))
}

//
// Scanning JSON keywords (true, false, null, Infinity, NaN).
//

// keywordParams defines the parameters for testing the scanning of JSON
// keywords.
type keywordParams struct {
	input  string
	char   byte
	expect int
	skip   int
	ok     bool
}

// keywordTestCases defines a set of test cases for scanning JSON keywords.
var keywordTestCases = map[string]keywordParams{
	"invalid": {
		input: "x", char: 'x',
		expect: 0, skip: 0, ok: false,
	},
	"true": {
		input: "true", char: 't',
		expect: 4, skip: 0, ok: true,
	},
	"true-invalid": {
		char: 't', input: "trux",
		expect: 0, skip: 0, ok: false,
	},
	"false": {
		char: 'f', input: "false",
		expect: 5, skip: 0, ok: true,
	},
	"false-invalid": {
		char: 'f', input: "falsx",
		expect: 0, skip: 0, ok: false,
	},
	"null": {
		char: 'n', input: "null",
		expect: 4, skip: 0, ok: true,
	},
	"null-invalid": {
		char: 'n', input: "nulx",
		expect: 0, skip: 0, ok: false,
	},
	"infinity": {
		char: 'I', input: "Infinity",
		expect: 8, skip: 0, ok: true,
	},
	"infinity-invalid": {
		char: 'I', input: "Infinitx",
		expect: 0, skip: 0, ok: false,
	},
	"nan": {
		char: 'N', input: "NaN",
		expect: 3, skip: 0, ok: true,
	},
	"nan-invalid": {
		char: 'N', input: "NaX",
		expect: 0, skip: 0, ok: false,
	},
}

// testScanKeyword tests the scanning of JSON keywords using the provided
// function. It iterates through the test cases, checking both valid and
// invalid inputs to ensure correct behavior.
func testScanKeyword(
	t *testing.T, name string,
	call func(*scanner, byte) (int, int),
) {
	test.Map(t, keywordTestCases).
		Prefix("method=" + name + "/test=").
		Filter(func(name string, p keywordParams) bool {
			if strings.Contains(name, "method=keywordx/") {
				return keywords[p.char] != nil
			}

			return true
		}).
		Run(func(t test.Test, param keywordParams) {
			// Given
			scanner := test.Cast[*scanner](NewScannerSource(NewTestReader(
				strings.NewReader(param.input), 1), make([]byte, 0, 64)))
			scanner.reader.extend()

			// When
			offset, skip := call(scanner, param.char)

			// Then
			if param.ok {
				assert.Equal(t, param.expect, offset)
				assert.Equal(t, param.skip, skip)
			} else {
				assert.Equal(t, 0, offset)
				assert.Equal(t, 0, skip)
			}
		})
}

// benchmarkScanKeyword benchmarks the scanning of JSON keywords using the
// provided function. It iterates through the test cases, measuring the
// performance of the keyword scanning function for valid and invalid inputs.
func benchmarkScanKeyword(
	b *testing.B, name string,
	call func(*scanner, byte) (int, int),
) {
	test.Map(test.Benchmark(b), keywordTestCases).
		Prefix("method=" + name + "/test=").
		Filter(func(_ string, p keywordParams) bool { return p.ok }).
		Benchmark(func(b *testing.B, param keywordParams) func(*testing.B) {
			// Setup
			scanner := test.Cast[*scanner](NewScannerSource(
				NewTestReader(strings.NewReader(param.input), 1),
				make([]byte, 0, 64)))
			scanner.reader.extend()

			b.SetBytes(int64(len(param.input)))

			// Loop
			return func(*testing.B) {
				offset, skip := call(scanner, param.char)

				runtime.KeepAlive(offset)
				runtime.KeepAlive(skip)
			}
		})
}

// TestScanKeyword tests the scanning of JSON keywords using both the standard
// keyword function and the extended keywordx function, ensuring that they
// correctly identify valid keywords and reject invalid ones.
func TestScanKeyword(t *testing.T) {
	testScanKeyword(t, "keyword", (*scanner).keyword)
	testScanKeyword(t, "keywordx", (*scanner).keywordx)
}

// BenchmarkScanKeyword benchmarks the scanning of JSON keywords using both the
// standard keyword function and the extended keywordx function, measuring their
// performance for valid keyword inputs.
func BenchmarkScanKeyword(b *testing.B) {
	benchmarkScanKeyword(b, "keyword", (*scanner).keyword)
	benchmarkScanKeyword(b, "keywordx", (*scanner).keywordx)
}

//
// Scanning numbers.
//

func setupValidNumber(
	t test.Test, param scanParams, fail ...Mode,
) (string, []Token) {
	input, expect := param.input, slices.Clone(param.expect)
	name := t.Name()[strings.LastIndex(t.Name(), "=")+1:]

	switch expect[0].typ {
	case Integer:
		_, ok := new(big.Int).SetString(expect[0].token, 0)
		assert.True(t, ok, "invalid big integer number: '%s'", input)
		_, err := strconv.ParseInt(expect[0].token, 0, 64)
		assert.NoError(t, err, "invalid integer number: '%s'", input)
		if param.mode&Json == Json {
			err = json.Unmarshal([]byte(expect[0].token), new(big.Int))
			assert.NoError(t, err, "invalid big integer number: '%s'", input)
			err = json.Unmarshal([]byte(expect[0].token), new(int64))
			assert.NoError(t, err, "invalid integer number: '%s'", input)
		}
	case HexaDecimal:
		if signedHexPrefixRegex.MatchString(expect[0].token) {
			_, ok := new(big.Int).SetString(expect[0].token, 0)
			assert.True(t, ok, "invalid big hexadecimal number: '%s'", input)
		}
	case Decimal:
		_, ok := new(big.Float).SetString(expect[0].token)
		assert.True(t, ok, "invalid big decimal number: '%s'", input)
		_, err := strconv.ParseFloat(expect[0].token, 64)
		assert.NoError(t, err, "invalid decimal number: '%s'", input)
		if param.mode&Json == Json {
			if name != "number-float" &&
				name != "number-float-zero" &&
				name != "number-float-zero-exp" &&
				name != "number-float-dot-start" &&
				name != "number-float-dot-stop" &&
				name != "number-float-space" &&
				name != "number-float-comma" &&
				name != "number-float-neg" {
				err = json.Unmarshal([]byte(expect[0].token), new(big.Float))
				assert.NoError(t, err, "invalid big decimal number: '%s'", input)
			}
			if name != "number-float-dot-start" &&
				name != "number-float-dot-stop" {
				err = json.Unmarshal([]byte(expect[0].token), new(float64))
				assert.NoError(t, err, "invalid decimal number: '%s'", input)
			}
		}
	case Infinity, NaN:
		if strings.HasPrefix(expect[0].token, "+") ||
			strings.HasPrefix(expect[0].token, "-") {
			_, err := strconv.ParseFloat(expect[0].token[1:], 64)
			assert.NoError(t, err, "invalid decimal number: '%s'", input)
			if param.mode&Json == Json {
				err = json.Unmarshal([]byte(expect[0].token[1:]), new(float64))
				assert.NoError(t, err, "invalid decimal number: '%s'", input)
			}
		} else {
			_, err := strconv.ParseFloat(expect[0].token, 64)
			assert.NoError(t, err, "invalid decimal number: '%s'", input)
			if param.mode&Json == Json {
				err = json.Unmarshal([]byte(expect[0].token), new(float64))
				assert.NoError(t, err, "invalid decimal number: '%s'", input)
			}
		}
	case Complex:
		token := normcomplex(expect[0].token)
		_, err := strconv.ParseComplex(token, 128)
		assert.NoError(t, err, "invalid complex number: '%s'", input)
		if param.mode&Json == Json {
			err = json.Unmarshal([]byte(token), new(complex128))
			assert.NoError(t, err, "invalid complex number: '%s'", input)
		}
	default:
		expect[0].typ = EOF
		expect[0].token = ""
	}

	// Could be at begin, but we want to test the json abilities.
	for _, mode := range fail {
		if param.mode&mode == mode {
			expect[0].typ = EOF
			expect[0].token = ""

			break
		}
	}

	return input, expect
}

func testScanNumber(
	t *testing.T, name string,
	call func(*scanner, int, []byte) (byte, int, int),
	fail ...Mode,
) {
	test.Map(t, scanTestCases).
		Prefix("method=" + name + "/test=").Filter(types(Number)).
		// Filter(test.Pattern[scanParams]("number-complex-.*$")).
		Run(func(t test.Test, param scanParams) {
			input, expect := setupValidNumber(t, param, fail...)

			// Given
			scanner := test.Cast[*scanner](NewScannerSource(NewTestReader(
				strings.NewReader(input), 1), make([]byte, 0, 64)))
			scanner.SetMode(param.mode)
			scanner.reader.skip()

			// When
			typ, offset, _ := call(scanner, 0, scanner.reader.window())

			// Then
			assert.Equal(t, len(expect)+1, len(param.pos), "'%s'", input)
			assert.Equal(t, string(expect[0].typ), string(typ), "'%s'", input)
			assert.Equal(t, expect[0].token,
				string(scanner.reader.tokens(offset)), "'%s'", input)
		})
}

// TestScanNumber tests the scanning of numbers using various number scanning
// functions, ensuring that they correctly identify valid numbers and reject
// invalid ones based on the provided test cases and JSON mode.
func TestScanNumber(t *testing.T) {
	testScanNumber(t, "number", (*scanner).number)
	testScanNumber(t, "numberx", (*scanner).numberx)
	testScanNumber(t, "numbery", (*scanner).numbery)
	testScanNumber(t, "numberz", (*scanner).numberz)
	testScanNumber(t, "numbers", (*scanner).numbers, Extended)
}

// benchmarkScanNumber benchmarks the scanning of numbers using the provided
// function. It iterates through the test cases, measuring the performance of
// the number scanning function for valid number inputs, while also considering
// any JSON mode restrictions specified in the test cases.
func benchmarkScanNumber(
	b *testing.B, name string,
	call func(*scanner, int, []byte) (byte, int, int),
	fail ...Mode,
) {
	var buffer [1 << 12]byte

	test.Map(test.Benchmark(b), scanTestCases).
		Prefix("method=" + name + "/test=").Filter(types(Number)).
		Filter(test.Pattern[scanParams]("test=number-")).
		Benchmark(func(b *testing.B, param scanParams) func(*testing.B) {
			// Setup
			input, _ := setupValidNumber(test.Benchmark(b), param, fail...)
			reader := strings.NewReader(input)
			scanner := scanner{}

			b.SetBytes(reader.Size())

			// Loop
			return func(*testing.B) {
				test.Must(reader.Seek(0, 0))
				scanner.reader = *NewSource(reader, buffer[:0])
				scanner.SetMode(param.mode)
				scanner.reader.extend()
				window := scanner.reader.window()
				typ, offset, skip := call(&scanner, 0, window)

				runtime.KeepAlive(typ)
				runtime.KeepAlive(offset)
				runtime.KeepAlive(skip)
			}
		})
}

// BenchmarkScanNumber benchmarks the scanning of numbers using various number
// scanning functions, measuring their performance for valid number inputs while
// considering any JSON mode restrictions specified in the test cases.
func BenchmarkScanNumber(b *testing.B) {
	benchmarkScanNumber(b, "number", (*scanner).number)
	benchmarkScanNumber(b, "numberx", (*scanner).numberx)
	benchmarkScanNumber(b, "numbery", (*scanner).numbery)
	benchmarkScanNumber(b, "numberz", (*scanner).numberz)
	benchmarkScanNumber(b, "numbers", (*scanner).numbers, Extended)
}

//
// Scanning strings.
//

func setupValidString(
	t test.Test, param scanParams,
) (string, []Token) {
	input, expect := param.input, slices.Clone(param.expect)
	if param.mode&Json == Json && param.mode&Relaxed == 0 &&
		expect[0].typ == String {
		err := json.Unmarshal([]byte(input), new(string))
		assert.NoError(t, err, "invalid string: '%s'", input)
	}

	switch expect[0].typ {
	case ArrayStart, ArrayEnd, ObjectStart, ObjectEnd, Colon, Comma:
		expect[0].typ = EOF
		expect[0].token = ""
	}

	return input, expect
}

func filterScanString(
	quoted func(*scanner, byte) (byte, []byte, int),
	relaxed func(*scanner) (byte, []byte, int),
) test.FilterFunc[scanParams] {
	if quoted != nil && relaxed == nil {
		return test.Pattern[scanParams]("test=string-quote-")
	} else if quoted == nil && relaxed != nil {
		return test.And(test.Pattern[scanParams]("test=string-"),
			test.Not(test.Pattern[scanParams]("test=string-quote-")))
	}

	return test.Not(test.Pattern[scanParams]("test=token-empty$"))
}

func wrapQuoted(
	quoted func(*scanner, byte) (byte, []byte, int),
) func(*scanner, byte) (byte, []byte, int) {
	return func(s *scanner, b byte) (byte, []byte, int) {
		return quoted(s, b)
	}
}

func wrapQuoted_(
	quoted func(*scanner, byte) (byte, []byte, int, int, int),
) func(*scanner, byte) (byte, []byte, int) {
	return func(s *scanner, b byte) (byte, []byte, int) {
		typ, token, offset, _, _ := quoted(s, b)

		return typ, token, offset
	}
}

func wrapRelaxed(
	relaxed func(*scanner) (byte, []byte, int),
) func(*scanner) (byte, []byte, int) {
	return func(s *scanner) (byte, []byte, int) {
		return relaxed(s)
	}
}

func wrapRelaxed_(
	relaxed func(*scanner) (byte, []byte, int, int, int),
) func(*scanner) (byte, []byte, int) {
	return func(s *scanner) (byte, []byte, int) {
		typ, token, offset, _, _ := relaxed(s)

		return typ, token, offset
	}
}

var (
	quoted   = wrapQuoted((*scanner).quoted)
	quotedO  = wrapQuoted_((*scanner).quoted_)
	relaxed  = wrapRelaxed((*scanner).relaxed)
	relaxedO = wrapRelaxed_((*scanner).relaxed_)
)

func testScanString(
	t *testing.T, name string,
	quoted func(*scanner, byte) (byte, []byte, int),
	relaxed func(*scanner) (byte, []byte, int),
) {
	test.Map(t, scanTestCases).
		Prefix("method=" + name + "/test=").Filter(types(Quoted)).
		Filter(filterScanString(quoted, relaxed)).
		Run(func(t test.Test, param scanParams) {
			input, expect := setupValidString(t, param)

			// Given
			scanner := test.Cast[*scanner](NewScannerSource(NewTestReader(
				strings.NewReader(input), 1), make([]byte, 0, 64)))
			scanner.SetMode(param.mode)
			scanner.reader.skip()
			window := scanner.reader.window()
			typ, buffer, offset := byte(0), []byte(nil), 0

			// When
			if window[0] == Quote || window[0] == String {
				if quoted != nil {
					typ, buffer, offset = quoted(scanner, window[0])
				}
			} else if relaxed != nil {
				typ, buffer, offset = relaxed(scanner)
			}

			// Then
			assert.Equal(t, string(expect[0].typ), string(typ),
				"string: %s", input)
			assert.Equal(t, expect[0].token, string(buffer),
				"string: %s", input)
			assert.Equal(t, len(expect[0].token), len(buffer),
				"string: %s", input)
			if expect[0].typ == EOF || expect[0].typ == ERROR {
				assert.Nil(t, buffer, "string: %s", input)
				// TODO: find a way to test the offset.
				assert.Equal(t, 0, offset, "string: %s", input)
			}
		})
}

func TestScanString(t *testing.T) {
	testScanString(t, "quoted", quoted, nil)
	testScanString(t, "quotedo", quotedO, nil)
	testScanString(t, "relaxed", nil, relaxed)
	testScanString(t, "relaxedo", nil, relaxedO)
}

func benchmarkScanString(
	b *testing.B, name string,
	quoted func(*scanner, byte) (byte, []byte, int),
	relaxed func(*scanner) (byte, []byte, int),
) {
	var buffer [1 << 12]byte

	test.Map(test.Benchmark(b), scanTestCases).
		Prefix("method=" + name + "/test=").Filter(types(Quoted)).
		Filter(filterScanString(quoted, relaxed)).
		// Filter(test.Pattern[scanParams]("test=string-text")).
		Benchmark(func(b *testing.B, param scanParams) func(b *testing.B) {
			// Setup
			input, _ := setupValidString(test.Benchmark(b), param)
			reader := strings.NewReader(input)
			scanner := scanner{}

			b.SetBytes(reader.Size())

			// Loop
			return func(*testing.B) {
				test.Must(reader.Seek(0, 0))
				scanner.reader = *NewSource(reader, buffer[:0])
				scanner.SetMode(param.mode)
				scanner.reader.extend()
				window := scanner.reader.window()

				var offset int
				if window[0] == Quote || window[0] == String {
					if quoted != nil {
						_, _, offset = quoted(&scanner, window[0])
					}
				} else if relaxed != nil {
					_, _, offset = relaxed(&scanner)
				}

				runtime.KeepAlive(offset)
			}
		})
}

func BenchmarkScanString(b *testing.B) {
	benchmarkScanString(b, "quoted", quoted, nil)
	benchmarkScanString(b, "quotedo", quotedO, nil)
	benchmarkScanString(b, "relaxed", nil, relaxed)
	benchmarkScanString(b, "relaxedo", nil, relaxedO)
}

//
// Scanning unicode escape sequences.
//

// unicodeParams defines the parameters for testing the scanning of unicode
// escape sequences in JSON strings.
type unicodeParams struct {
	input   string
	offset  int
	chunked bool
	erune   rune
	eoffset int
	ok      bool
}

var unicodeTestCases = map[string]unicodeParams{
	// EOF before 4 hex digits can be read.
	"too-short-eof": {input: "AB", ok: false},
	// Invalid hex digits (all 4 already in window).
	"invalid-hex": {input: "XXXX", ok: false},
	// Invalid hex digits arriving via window extension (chunked reader).
	"invalid-hex-extend": {input: "XXXX", chunked: true, ok: false},

	// BMP characters (no surrogate handling).
	"bmp-nul":   {input: "0000", erune: 0x0000, eoffset: 4, ok: true},
	"bmp-ascii": {input: "0041", erune: 'A', eoffset: 4, ok: true},
	"bmp-heart": {input: "2764", erune: 0x2764, eoffset: 4, ok: true},
	"bmp-max":   {input: "D7FF", erune: 0xD7FF, eoffset: 4, ok: true},

	// Low surrogate alone: not in D800-DBFF, treated as plain rune.
	"low-surrogate-alone": {
		input: "DC00", erune: 0xDC00, eoffset: 4, ok: true,
	},

	// High surrogate with EOF before any pair data: returned unpaired.
	"surrogate-high-eof": {
		input: "D800", erune: 0xD800, eoffset: 4, ok: true,
	},
	// High surrogate followed by non-backslash: no pair detected.
	"surrogate-high-no-escape": {
		input: "D800ABCD", erune: 0xD800, eoffset: 4, ok: true,
	},
	// High surrogate: backslash present but not 'u'.
	"surrogate-high-not-u": {
		input: "D800\\xDC00", erune: 0xD800, eoffset: 4, ok: true,
	},
	// High surrogate: \u present but followed by invalid hex.
	"surrogate-high-invalid-hex": {
		input: "D800\\uXXXX", erune: 0xD800, eoffset: 4, ok: true,
	},
	// High surrogate: \u followed by another high surrogate (not DC00-DFFF).
	"surrogate-high-not-low": {
		input: "D800\\uD800", erune: 0xD800, eoffset: 4, ok: true,
	},

	// Valid surrogate pairs.
	"surrogate-pair-min": {
		input: "D800\\uDC00", erune: 0x10000, eoffset: 10, ok: true,
	},
	"surrogate-pair-max": {
		input: "DBFF\\uDFFF", erune: 0x10FFFF, eoffset: 10, ok: true,
	},
	"surrogate-pair-emoji": {
		input: "D83D\\uDE0A", erune: 0x1F60A, eoffset: 10, ok: true,
	},

	// Extend path: 4 hex digits split across window boundary.
	"extend-bmp": {
		input: "2764", chunked: true, erune: 0x2764, eoffset: 4, ok: true,
	},
	// Extend path: surrogate pair split across window boundary.
	"extend-surrogate-pair": {
		input:   "D800\\uDC00",
		chunked: true, erune: 0x10000, eoffset: 10, ok: true,
	},
}

func testScanUnicode(
	t *testing.T, name string,
	call func(*scanner, int, []byte) (rune, int, []byte, bool),
) {
	test.Map(t, unicodeTestCases).
		Prefix("method=" + name + "/test=").
		Run(func(t test.Test, param unicodeParams) {
			// Given
			scanner := test.Cast[*scanner](NewScannerSource(NewTestReader(
				strings.NewReader(param.input), 1), make([]byte, 0, 64)))
			scanner.reader.extend()
			window := scanner.reader.window()

			// When
			rune, offset, _, ok := call(scanner, param.offset, window)

			// Then
			assert.Equal(t, param.ok, ok)
			if param.ok {
				assert.Equal(t, param.erune, rune)
				assert.Equal(t, param.eoffset, offset)
			}
		})
}

func TestScanUnicode(t *testing.T) {
	testScanUnicode(t, "unicode", (*scanner).unicode)
	testScanUnicode(t, "unicodex", (*scanner).unicodex)
}

func benchmarkScanUnicode(
	b *testing.B, name string,
	call func(*scanner, int, []byte) (rune, int, []byte, bool),
) {
	test.Map(test.Benchmark(b), unicodeTestCases).
		Prefix("method=" + name + "/test=").
		// Skip failed, chunked, and high-surrogate cases where the inner
		// extend loop would fire (input too short to satisfy offset+6).
		Filter(func(_ string, p unicodeParams) bool {
			return p.ok && !p.chunked &&
				(p.erune < 0xD800 || p.erune > 0xDBFF ||
					len(p.input) >= 10)
		}).
		Benchmark(func(b *testing.B, param unicodeParams) func(*testing.B) {
			// Setup
			scanner := test.Cast[*scanner](NewScannerSource(
				strings.NewReader(param.input), make([]byte, 0, 64)))
			scanner.reader.extend()
			window := scanner.reader.window()

			b.SetBytes(int64(len(param.input)))

			// Loop
			return func(*testing.B) {
				got, offset, _, ok := call(scanner, param.offset, window)

				runtime.KeepAlive(got)
				runtime.KeepAlive(offset)
				runtime.KeepAlive(ok)
			}
		})
}

func BenchmarkScanUnicode(b *testing.B) {
	benchmarkScanUnicode(b, "unicode", (*scanner).unicode)
	benchmarkScanUnicode(b, "unicodex", (*scanner).unicodex)
}
