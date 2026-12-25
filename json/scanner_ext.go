//revive:disable:confusing-results // priority speed.
package json

// unicodex is an alternative implementation of Unicode that uses bitmask
// comparisons instead of two-sided range checks for surrogate detection:
//
//	high surrogates D800–DBFF: (r & 0xFC00) == 0xD800  (top 6 bits = 110110)
//	low  surrogates DC00–DFFF: (r & 0xFC00) == 0xDC00  (top 6 bits = 110111)
//
// Each range check becomes a single AND + equality, eliminating the second
// comparison entirely when the first condition fails.
func (s *scanner) unicodex(
	offset int, window []byte,
) (rune, int, []byte, bool) {
	for offset+4 > len(window) {
		if s.reader.extend() == 0 {
			return 0, offset, window, false
		}
		window = s.reader.window()
	}

	r, ok := unihex(window[offset:])
	if !ok {
		return 0, offset, window, false
	}

	offset += 4
	// High surrogate: top 6 bits == 110110 (0xD800–0xDBFF).
	if r&0xFC00 == 0xD800 {
		for offset+6 > len(window) {
			if s.reader.extend() == 0 {
				break
			}
			window = s.reader.window()
		}

		if offset+6 <= len(window) &&
			window[offset] == Escape && window[offset+1] == 'u' {
			if r2, ok := unihex(window[offset+2:]); ok &&
				r2&0xFC00 == 0xDC00 {
				r = 0x10000 + (r-0xD800)<<10 + (r2 - 0xDC00)
				offset += 6
			}
		}
	}

	return r, offset, window, true
}

// count counts source newlines and chars since the last newline.
//
// TODO: this looks like a hot spot in quoted_x. Consider optimizing with SIMD
// or a small table of byte->(isNewline, charCount) for 16 or 32 bytes at a
// time.
func count(buffer []byte) (int, int) {
	lines, last := 0, -1

	for index := 0; index < len(buffer); index++ {
		//nolint:staticcheck // priority speed.
		if buffer[index] == '\n' {
			lines++
			last = index
		} else if buffer[index] == '\r' {
			lines++
			last = index
			if index+1 < len(buffer) && buffer[index+1] == '\n' {
				index++
				last = index
			}
		}
	}

	if last >= 0 {
		return lines, len(buffer) - last - 1
	}

	return 0, len(buffer)
}

// count_ counts source newlines and chars, treating CR, LF, CRLF, U+2028, and
// U+2029 as line separators.
func count_(buffer []byte) (int, int) {
	lines, chars := 0, 0

	for index := 0; index < len(buffer); {
		if buffer[index] == '\r' {
			lines++
			chars = 0
			index++
			if index < len(buffer) && buffer[index] == '\n' {
				index++
			}

			continue
		}

		if buffer[index] == '\n' {
			lines++
			chars = 0
			index++

			continue
		}

		if index+3 <= len(buffer) &&
			buffer[index] == 0xE2 &&
			buffer[index+1] == 0x80 &&
			(buffer[index+2] == 0xA8 || buffer[index+2] == 0xA9) {
			lines++
			chars = 0
			index += 3

			continue
		}

		if index+3 <= len(buffer) &&
			buffer[index] == 0xEF &&
			buffer[index+1] == 0xBB &&
			buffer[index+2] == 0xBF {
			chars++
			index += 3

			continue
		}

		if index+2 <= len(buffer) &&
			buffer[index] == 0xC2 &&
			buffer[index+1] == 0xA0 {
			chars++
			index += 2

			continue
		}

		chars++
		index++
	}

	return lines, chars
}

// trim trims trailing ASCII space and supported UTF-8 spaces from end.
func trim(buffer []byte, end int) int {
	for end > 0 {
		if mask[buffer[end-1]]&base == space {
			end--

			continue
		}

		if end >= 2 &&
			buffer[end-2] == 0xC2 &&
			buffer[end-1] == 0xA0 {
			end -= 2

			continue
		}

		if end >= 3 &&
			buffer[end-3] == 0xEF &&
			buffer[end-2] == 0xBB &&
			buffer[end-1] == 0xBF {
			end -= 3

			continue
		}

		if end >= 3 &&
			buffer[end-3] == 0xE2 &&
			buffer[end-2] == 0x80 &&
			(buffer[end-1] == 0xA8 || buffer[end-1] == 0xA9) {
			end -= 3

			continue
		}

		break
	}

	return end
}
