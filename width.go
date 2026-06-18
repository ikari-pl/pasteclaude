package main

import "unicode"

// displayWidth returns the number of terminal columns a string occupies.
//
// It is a pragmatic approximation of Unicode East-Asian width plus the common
// emoji ranges Claude likes to print (✅ 🔴 ⚠️ ❓). It is good enough to keep
// box-drawing borders aligned; it is not a full UAX #11 implementation.
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

func runeWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	// Zero-width: combining marks, ZWJ, variation selectors.
	case r == 0x200D, // zero-width joiner
		r == 0x200B,                  // zero-width space
		(r >= 0xFE00 && r <= 0xFE0F), // variation selectors (incl. emoji VS16)
		unicode.Is(unicode.Mn, r),    // non-spacing marks
		unicode.Is(unicode.Me, r):    // enclosing marks
		return 0
	// Control characters render as nothing useful here.
	case r < 0x20 || (r >= 0x7F && r < 0xA0):
		return 0
	case isWide(r):
		return 2
	default:
		return 1
	}
}

// isWide reports whether a rune is rendered two columns wide: CJK ranges and
// the emoji / symbol blocks commonly seen in CLI output.
func isWide(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F, // Hangul Jamo
		r >= 0x2329 && r <= 0x232A,   // angle brackets
		r >= 0x2600 && r <= 0x27BF,   // Misc symbols + Dingbats (✅ ⚠ ❓ …)
		r >= 0x2B00 && r <= 0x2BFF,   // Misc symbols and arrows
		r >= 0x2E80 && r <= 0x303E,   // CJK radicals, Kangxi
		r >= 0x3041 && r <= 0x33FF,   // Hiragana … CJK compat
		r >= 0x3400 && r <= 0x4DBF,   // CJK Ext A
		r >= 0x4E00 && r <= 0x9FFF,   // CJK Unified
		r >= 0xA000 && r <= 0xA4CF,   // Yi
		r >= 0xAC00 && r <= 0xD7A3,   // Hangul syllables
		r >= 0xF900 && r <= 0xFAFF,   // CJK compat ideographs
		r >= 0xFE30 && r <= 0xFE4F,   // CJK compat forms
		r >= 0xFF00 && r <= 0xFF60,   // Fullwidth forms
		r >= 0xFFE0 && r <= 0xFFE6,   // Fullwidth signs
		r >= 0x1F300 && r <= 0x1FAFF, // emoji & pictographs
		r >= 0x20000 && r <= 0x3FFFD: // CJK Ext B+
		return true
	}
	return false
}
