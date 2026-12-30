# Go-JSON Implementation Issues

This document lists concrete implementation flaws found against the project
goals in `README.md`, the JSON5 specification, and the JSON specification.
Findings are ordered by severity. This file is for implementation follow-up
only; no project source or tests should be changed while resolving the findings
unless the task explicitly says to do so.


## 1. Expose lossless tokens and allow filtered output

**Status:** Partially mitigated. `Lossless` is defined, but normal `Next` and
`Next_` do not yet implement mode-controlled trivia exposure/filtering.

**Severity:** High

**Affected code:** `json/scanner.go`, `Next`, `Next_`, `skip`, `space_`,
`comment`, `comment_`, `relaxed`, `relaxed_`, `json/wrapper.go`, `RawScanner`

**Misconception or failure:**

Normal `Next` still calls `skip(0)`, whose implementation consumes both
whitespace and comments. `Next_` exposes trivia already, but it is only a
location-aware variant of the scanner and is not part of the public `Scanner`
contract. As a result, `RawScanner` cannot join comment-separated fragments
through ordinary `Scanner.Next` calls and needs concrete implementation
workarounds.

The existing mode system has now introduced `Lossless`, whose description is:
"the scanner will emit additional whitespace and comment tokens to expose the
exact formatting of the input."

**Evidence:**

- `Next` advances past trivia returned by `skip`.
- `skip` explicitly skips whitespace and comments.
- `Next_` always returns `Space`, `Comment`, and `CommentMulti` tokens.
- `TestScanNext` intentionally skips trivia for normal `Next` variants while
  validating raw trivia for `Next_` variants.
- Normal `Next` therefore does not expose exact formatting, and `RawScanner`
  cannot detect comment boundaries through the public scanner contract.
- `Next_` on the other hand always returns trivia tokens regardless of the
  mode and therefore forces the consumer to handle trivia tokens explicitly.

**Expected behavior:**

- In `Lossless` mode, `Next` emits `Space`, `Comment`, and `CommentMulti` tokens
  instead of consuming them. Repeated calls provide leading, trailing, and
  inline trivia as regular token stream items.
- The default non-lossless behavior remains filtered: whitespace and comments
  are consumed according to the existing logical-token behavior.
- `Next_` follows the same two output modes:
  - In `Lossless` mode, it exposes trivia with location tracking.
  - In the default mode, it skips trivia and returns the next logical token.
- In relaxed text, whitespace and comment boundaries must be observable rather
  than being silently folded into `Plain` or removed by `skip`. Lossless plain
  parsing should preserve whitespace and comments as separate tokens where they
  are trivia, while joining behavior remains in `RawScanner`.
- `Lossless` may be combined with `Json`, `Strict`, `Relaxed`, and `Extended`.
  It controls trivia exposure only and must not weaken JSON/JSON5 number,
  string, key, delimiter, or comment validation.
- `Scanner`, `Decoder`, and public construction APIs remain unchanged.
- `RawScanner` remains optional and owns comment joining/hiding. It must consume
  lossless trivia through ordinary `Scanner.Next` calls, without `Next_` type
  assertions or concrete scanner workarounds.
- Mock scanners supply already logical tokens and are not required to implement
  lossless trivia themselves.

**Task 1: Extend normal `Next` with lossless token exposure**

Add lossless behavior to normal `Next`:

- Check `Lossless` before invoking the trivia-skipping path.
- Emit `Space` for leading, trailing, and otherwise exposed whitespace
sequences.
- Emit `Comment` for line comments and `CommentMulti` for block comments.
- Preserve existing context-aware parsing for values, keys, delimiters, and EOF.
- Keep the default behavior filtered so existing callers and tests retain
  compatibility.
- Update normal `Next` scanner tests to exercise lossless whitespace/comments,
  including leading, trailing, inline, Unicode whitespace, and EOF/comment
  boundaries.
- Add no standalone decoder implementation of comment joining.

**Task 2: Make `Next_` mirror normal `Next` in both modes**

Add filtering support to location-aware `Next_`:

- In `Lossless` mode, retain its existing raw `Space`, `Comment`, and
  `CommentMulti` behavior with byte/line/character positions.
- In default mode, skip whitespace and comments and return the next logical
  token, matching normal `Next` rather than always exposing trivia.
- Keep `Next_` as a location-aware variant of `Next`; it must not define a
  separate public scanner contract or become the wrapper implementation path.
- Update `Next_` tests and benchmarks where normal filtering expectations differ
  from lossless exposure.

**Validation:**

- Update normal `Next` and `Next_` tests for both default and lossless modes.
- Verify `RawScanner` can join comment-separated plain/numeric fragments through
  public `Scanner.Next` calls.
- Verify `TestDecDecodeScan` and `TestDecNext` for concrete lossless wrapping.
- Do not change `Scanner` or `Decoder` as part of the two task steps.


## 2. `Json` mode accepts JSON5-only Unicode whitespace

**Severity:** High

**Affected code:** `json/reader.go`, `Reader.skip`; `json/scanner.go`, `s.skip`;
`json/common.go`, `uspace`

**Misconception or failure:**

The shared whitespace routines accept NBSP (`U+00A0`), BOM (`U+FEFF`), vertical
tab, form feed, and JSON5 separator characters before and between tokens. The
JSON mode is intended to enforce strict JSON grammar, so JSON5-specific
whitespace must be rejected.

**Reproduction:**

```text
"\u00a0true"
"\ufefftrue"
```

Both inputs currently decode successfully in `Json` mode.

**Expected behavior:**

In `Json` mode, whitespace between JSON tokens must be limited to space, tab,
LF, and CR. JSON5 whitespace and BOM characters must be rejected. Strict JSON5
and relaxed JSON5 modes should retain their existing extended whitespace sets.

**Task:**

Introduce one mode-aware whitespace predicate and use it consistently in reader
skip logic, scanner skip logic, number parsing, comment parsing, string parsing,
and relaxed/plain parsing. Add JSON mode tests for NBSP, BOM, vertical tab,
form feed, line separator, paragraph separator, and valid JSON whitespace.


## 3. `Json` mode still accepts JSON5 number forms

**Severity:** High

**Affected code:** `json/decoder.go`, `accept`; `json/scanner.go`, `number`

**Misconception or failure:**

JSON mode rejects only selected token categories. It does not validate the
complete JSON number grammar. The scanner can return integer or decimal tokens
for forms that JSON forbids, including leading plus signs,
leading-zero integers, leading decimals, trailing decimals, hexadecimal values,
NaN, and infinity.

**Reproduction:**

```text
+1
01
.1
1.
0x10
NaN
Infinity
```

`+1`, `.1`, `1.`, and hexadecimal/special values are currently accepted or
rejected inconsistently across decode paths. `01` is incorrectly represented or
accepted in relaxed/default paths.

**Expected behavior:**

`Json` mode must accept only:

```text
-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?
```

It must reject plus signs, leading decimal points, trailing decimal points,
leading-zero integers, hexadecimal, NaN, infinity, and multiple exponents.

**Task:**

Keep full JSON number validation at the decoder/scanner mode boundary. Return a
single lexical or decode error shape for every invalid JSON number. Add
table-driven coverage for every allowed and rejected number category.


## 4. `Json` mode accepts JSON5 comments

**Severity:** High

**Affected code:** `json/scanner.go`, `Next`, `Next_`, `s.skip`;
`json/decoder.go`, `stateEnd` and state comma handling

**Misconception or failure:**

The scanner comment branches are selected, but leading and trailing comment
handling is not consistently enforced across `Json` mode. Comments must be
impossible in strict JSON; the public decode path must reject `//...` and
`/*...*/` at the beginning and between/beyond tokens.

**Reproduction:**

```text
// comment
true
/* comment */ true
true // comment
true /* comment */
[1 /* comment */, 2]
```

The strict JSON mode probe does not consistently produce a clean JSON-mode
rejection.

**Expected behavior:**

Every comment form in `Json` mode must produce a lexical/decode error, including
comments before, inside, or after a JSON value.

**Task:**

Centralize comment rejection in the mode-aware scanner entry path. Add tests for
line comments and block comments in root, object, array, between value and
comma, and trailing-position contexts.


## 5. Strict and JSON strings accept invalid escape sequences

**Severity:** High

**Affected code:** `json/scanner.go`, `quoted`, `quoted_`, `relaxed`,
`relaxed_`, `escapes`

**Misconception or failure:**

Two separate escape bugs exist:

1. In strict JSON5, `\xHH` and `\0` are valid JSON5 escape forms, but the
   implementation has no dedicated decoding for them and instead preserves or
   mishandles the escape text.
2. In JSON mode and strict mode, unknown escapes such as `\q` are not
   consistently rejected or normalized. JSON5 actually removes the reverse
   solidus for any character except the decimal digits `1`-`9` when that
   character is not a named escape.

For example, `"a\\qb"` currently remains `"a\\qb"` instead of the JSON5
normalization `"aqb"` or a JSON-mode error.

**Expected behavior:**

- JSON mode: accept only JSON double-quoted strings and JSON escape sequences.
  Reject `\q`, `\x41`, `\0`, `\v`, and literal line breaks.
- Strict JSON5 mode: decode `\b`, `\f`, `\n`, `\r`, `\t`, `\v`, `\0`, `\xHH`,
  `\uHHHH`, surrogate pairs, slash, quote, and backslash correctly.
- Unknown JSON5 escapes except decimal digits `1`-`9` remove the backslash.
- A decimal `1`-`9` after a backslash must remain invalid JSON5.

**Task:**

Implement a complete escape parser with separate JSON and JSON5 branches.
Add tests for `\x41`, `\0`, `\01`, `\1`, `\q`, `/`, quote, all named escapes,
literal CR/LF, U+2028, U+2029, incomplete escapes, and surrogate pairs.


## 6. `Retain` mode is vulnerable to slice backing-array and offset mistakes

**Severity:** Medium

**Affected code:** `json/reader.go`, `extend`, `Reader.buffer`, `Reader.offset`

**Misconception or failure:**

`Retain` mode promises that returned token slices remain valid and that the
reader keeps the entire input. The extension code appends at `len(r.buffer)` but
preserves `r.offset`, whereas eviction mode explicitly moves or compacts data.
This is correct only if every path preserves the intended buffer layout. There
are many direct reads from `r.buffer[r.offset:]`, `remain := len(r.buffer)`, and
buffer growth with `offset` still set, creating several places where a token can
become inconsistent after extension or mode changes.

**Expected behavior:**

A scanner in `Retain` mode must retain already-issued token bytes and current
window bytes in one coherent buffer without resetting or overwriting `offset`.
Changing from `Evict` to `Retain` mid-stream must not invalidate the current
scanner token or future token offsets.

**Task:**

Write one buffer-layout invariant and test `SetMode(Retain)` before/after read,
small and large tokens, crossing a read boundary, `advance`, `release`, and
`extend` in both directions. Simplify `extend` into explicit append/compact
branches and add token-lifetime assertions.


## 7. Test coverage misses parser contracts and invalid comments

**Status:** Partially mitigated. Unterminated block comments are now tested as
`ERROR`, but the issue's remaining struct-matching and negative parser coverage
has not been completed.

**Severity:** Medium as a process flaw

**Affected code:** `json/scanner_test.go`, `comment-multi-error` and TODO;
`json/static_test.go`, `case-insensitive-struct`

**Misconception or failure:**

The suite contains an explicit TODO for unterminated multiline comments and
currently expects that incomplete comment to be accepted. The case-insensitive
`Unmarshal` test also compares the input object to an empty struct expectation,
so it does not prove matching behavior and can miss a regression.

**Expected behavior:**

Tests should assert externally meaningful behavior and should not normalize
invalid JSON5 syntax into a successful token. Every success and error test
should match the actual public contract.

**Task:**

Replace the unterminated-comment expectation with `ERROR`. Strengthen struct
matching tests so exact, case-insensitive, delimiter-skipping, unknown fields,
and tag behavior produce non-empty, asserted values. Add negative tests for all
mode combinations.


## 8. Decoder state handling can hide reader errors

**Severity:** Medium

**Affected code:** `json/decoder.go`, decoder state functions;
`json/scanner.go`, `Next` and `Error`

**Misconception or failure:**

The scanner retains the underlying reader error and exposes it through `Error`,
but most decoder state functions only inspect the token returned by `Next`.
When a reader fails before a value is available, the scanner may return `EOF`
and the decoder reports `io.ErrUnexpectedEOF`, losing the actual cause. Other
states may replace an `ERROR` token with a generic state error. `stateEnd`
checks `Scanner.Error` for `EOF`, but returns a state error immediately for
other tokens.

**Reproduction:**

```go
cause := errors.New("reader failed")
decoder := json.NewDecoderReader(iotest.ErrReader(cause))
var value any
err := decoder.Decode(&value)
```

The decoder reports `io.ErrUnexpectedEOF`; `errors.Is(err, cause)` is false.

**Expected behavior:**

When tokenization is interrupted by a non-EOF reader error, the decoder should
preserve that cause for callers. Normal end-of-input, truncated input, and
lexical errors without an underlying reader error should retain their intended
behavior.

**Task:**

Review error propagation at each decoder state boundary, including `stateEnd`,
without masking lexical errors or misclassifying ordinary EOF. Add tests for
reader failures at the root, within objects and arrays, and after a complete
value. Verify that callers can identify the underlying error with `errors.Is`.
