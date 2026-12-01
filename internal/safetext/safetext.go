// Package safetext neutralizes terminal control characters in text that comes
// from the analyzed repository (source code, file names, commit metadata).
//
// funcfind is meant to be run on code you don't control. Raw control bytes in
// that code, such as ESC, would reach the terminal as escape sequences, which
// can hide or fake output, retitle the window or, on some terminals, write to
// the clipboard. Cleaning text where it enters the program means every screen
// and printout is safe without each having to remember to escape.
package safetext

// Replacement is shown in place of each control byte.
const Replacement = '?'

// Bytes replaces control characters in b, in place, and returns b. Tabs,
// newlines and CRLF line endings are kept; anything else in C0, DEL, and the
// C1 range (U+0080–U+009F, two bytes in UTF-8) becomes Replacement.
//
// Length is preserved byte for byte, so line and column positions computed
// from the cleaned text match the file on disk.
func Bytes(b []byte) []byte {
	for i := 0; i < len(b); {
		n := control(b, i)
		if n == 0 {
			i++
			continue
		}
		for end := i + n; i < end; i++ {
			b[i] = Replacement
		}
	}
	return b
}

// String is Bytes for a string.
func String(s string) string {
	if !HasControl(s) {
		return s
	}
	return string(Bytes([]byte(s)))
}

// HasControl reports whether s contains a character that Bytes would replace.
func HasControl(s string) bool {
	b := []byte(s)
	for i := range b {
		if control(b, i) > 0 {
			return true
		}
	}
	return false
}

// control returns the length in bytes of the control character starting at
// b[i], or 0 if there is none.
func control(b []byte, i int) int {
	switch c := b[i]; {
	case c == '\t' || c == '\n':
		return 0
	case c == '\r' && i+1 < len(b) && b[i+1] == '\n':
		return 0
	case c < 0x20 || c == 0x7f:
		return 1
	case c == 0xc2 && i+1 < len(b) && b[i+1] >= 0x80 && b[i+1] <= 0x9f:
		return 2
	}
	return 0
}
