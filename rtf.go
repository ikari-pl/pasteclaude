package main

import (
	"strings"
	"unicode/utf16"
)

// looksLikeRTF reports whether s is an RTF document.
func looksLikeRTF(s string) bool {
	return strings.HasPrefix(strings.TrimSpace(s), `{\rtf`)
}

// styleKind classifies how a run of text should be wrapped in Markdown.
type styleKind int

const (
	kindPlain styleKind = iota
	kindCode
	kindBold
	kindItalic
	kindBoldItalic
)

// rtfRun is a maximal run of text sharing the same character formatting.
type rtfRun struct {
	text   string
	bold   bool
	italic bool
	color  int // \cfN color-table index; 0 == default/auto
}

// rtfState is the formatting in effect, copied on '{' and restored on '}'.
type rtfState struct {
	bold    bool
	italic  bool
	color   int
	uc      int  // unicode replacement-skip count (\ucN)
	emit    bool // false inside header/destination groups we don't render
	field   bool // inside a {\field …} group (a hyperlink)
	fldinst bool // inside the field's {\*\fldinst …} instruction
}

// RTFToMarkdownText converts an RTF document (such as iTerm's "Copy with
// styles" output) into plain text with Markdown inline formatting:
//
//	bold   (\b)            → **text**
//	italic (\i)            → *text*
//	colored runs (\cfN)    → `text`   (terminal code/identifiers are syntax-
//	                         colored; everything in the body color is left bare)
//
// The result is then run through the normal table conversion, so a copied
// Claude table keeps its emphasis and code spans in the Markdown output.
//
// Terminal caveat: a terminal renders all glyphs in one monospace font, so we
// cannot use font to detect code — color is the only available signal, and it
// is theme-dependent. Bold/italic are reliable; code detection is best effort.
func RTFToMarkdownText(rtf string) string {
	runs := parseRTFRuns(rtf)
	if len(runs) == 0 {
		return ""
	}
	body := dominantColor(runs)
	return runsToMarkdown(runs, body)
}

func parseRTFRuns(rtf string) []rtfRun {
	pendingHighSurrogate = 0
	var runs []rtfRun
	cur := rtfState{uc: 1, emit: true}
	stack := []rtfState{}
	var buf strings.Builder

	flush := func() {
		if buf.Len() == 0 {
			return
		}
		runs = append(runs, rtfRun{text: buf.String(), bold: cur.bold, italic: cur.italic, color: cur.color})
		buf.Reset()
	}
	var urlBuf strings.Builder
	fieldStart := 0
	put := func(s string) {
		if s == "" {
			return
		}
		if cur.fldinst {
			urlBuf.WriteString(s)
			return
		}
		if cur.emit {
			buf.WriteString(s)
		}
	}

	rs := []rune(rtf)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch c {
		case '{':
			flush()
			stack = append(stack, cur)
		case '}':
			flush()
			wasField := cur.field
			if n := len(stack); n > 0 {
				cur = stack[n-1]
				stack = stack[:n-1]
			}
			if wasField && !cur.field {
				runs = closeField(runs, fieldStart, urlBuf.String())
				urlBuf.Reset()
			}
		case '\\':
			if i+1 >= len(rs) {
				break
			}
			next := rs[i+1]
			// Control symbols (single non-letter after backslash).
			if !isASCIILetter(next) {
				switch next {
				case '\\', '{', '}':
					put(string(next))
					i++
				case '\'': // \'hh hex byte (cp1252)
					if i+3 < len(rs) {
						b := hexVal(rs[i+2])<<4 | hexVal(rs[i+3])
						put(string(cp1252Rune(b)))
						i += 3
					} else {
						i++
					}
				case '~':
					put(" ")
					i++
				case '_':
					put("-") // nonbreaking hyphen: a visible character
					i++
				case '-', '*':
					i++ // optional (soft) hyphen / ignorable destination marker
				case '\n', '\r':
					put("\n")
					i++
				default:
					i++
				}
				continue
			}
			// Control word: letters + optional signed integer + optional space.
			flush()
			j := i + 1
			for j < len(rs) && isASCIILetter(rs[j]) {
				j++
			}
			word := string(rs[i+1 : j])
			k := j
			neg := false
			if k < len(rs) && rs[k] == '-' {
				neg = true
				k++
			}
			hasNum := false
			num := 0
			for k < len(rs) && rs[k] >= '0' && rs[k] <= '9' {
				hasNum = true
				num = num*10 + int(rs[k]-'0')
				k++
			}
			if neg {
				num = -num
			}
			if k < len(rs) && rs[k] == ' ' {
				k++ // a single trailing space delimits the control word
			}
			i = k - 1

			// Paragraph and line breaks become newlines; tab becomes a tab.
			switch word {
			case "par", "line":
				put("\n")
				continue
			case "tab":
				put("\t")
				continue
			}

			if word == "field" && !cur.field {
				cur.field = true
				fieldStart = len(runs)
			}
			if word == "u" && hasNum {
				appendUnicode(put, num)
				// Skip the next cur.uc replacement characters/runes.
				skip := cur.uc
				for skip > 0 && i+1 < len(rs) {
					i++
					// A skipped group counts its braces normally; here we only
					// skip plain replacement chars or \'hh / \uN pairs simply.
					if rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == '\'' {
						i += 3
					}
					skip--
				}
				continue
			}
			applyControlWord(&cur, word, num, hasNum)
		case '\r', '\n':
			// Raw line breaks in RTF source are not content.
		default:
			put(string(c))
		}
	}
	flush()
	return runs
}

// closeField rewrites the runs emitted inside a {\field …} group into a single
// Markdown link, pairing the visible \fldrslt text with the URL captured from
// the \fldinst instruction ("HYPERLINK \"url\""). Without a usable URL the
// visible runs are kept as-is.
func closeField(runs []rtfRun, start int, inst string) []rtfRun {
	if start > len(runs) {
		return runs
	}
	url := ""
	if a := strings.IndexByte(inst, '"'); a >= 0 {
		if b := strings.IndexByte(inst[a+1:], '"'); b >= 0 {
			url = inst[a+1 : a+1+b]
		}
	}
	var text strings.Builder
	for _, r := range runs[start:] {
		text.WriteString(r.text)
	}
	label := strings.TrimSpace(text.String())
	if url == "" || label == "" {
		return runs
	}
	return append(runs[:start], rtfRun{text: "[" + label + "](" + url + ")"})
}

// cp1252Rune maps a \'hh byte to its Unicode code point. RTF hex escapes are
// in the document's ANSI code page (cp1252 here); bytes 0x80–0x9F are printable
// there (em dash, curly quotes, …) but C1 controls in Unicode.
func cp1252Rune(b int) rune {
	if b < 0x80 || b > 0x9F {
		return rune(b) // ASCII and 0xA0–0xFF match Latin-1
	}
	table := [32]rune{
		'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡',
		'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 'Ž', 0x8F,
		0x90, '‘', '’', '“', '”', '•', '–', '—',
		'˜', '™', 'š', '›', 'œ', 0x9D, 'ž', 'Ÿ',
	}
	return table[b-0x80]
}

func applyControlWord(st *rtfState, word string, num int, hasNum bool) {
	switch word {
	case "b":
		st.bold = !hasNum || num != 0
	case "i":
		st.italic = !hasNum || num != 0
	case "cf":
		st.color = num
	case "uc":
		if hasNum {
			st.uc = num
		}
	case "fldinst":
		st.fldinst = true
	case "plain":
		st.bold = false
		st.italic = false
		st.color = 0
	// Destinations whose contents must not be rendered as text.
	case "fonttbl", "colortbl", "stylesheet", "info", "generator", "pict",
		"themedata", "colorschememapping", "datastore", "header", "footer",
		"pgdsctbl", "listtable", "listoverridetable", "rsidtbl", "mmathPr",
		"latentstyles", "filetbl", "expandedcolortbl":
		st.emit = false
	}
}

// appendUnicode writes a code point given by a possibly-signed RTF \u value,
// stitching surrogate halves into a single rune.
var pendingHighSurrogate rune

func appendUnicode(put func(string), num int) {
	r := rune(uint16(num)) // RTF \u values are 16-bit, may be signed
	if utf16.IsSurrogate(r) {
		if pendingHighSurrogate == 0 {
			pendingHighSurrogate = r
			return
		}
		combined := utf16.DecodeRune(pendingHighSurrogate, r)
		pendingHighSurrogate = 0
		put(string(combined))
		return
	}
	put(string(r))
}

func dominantColor(runs []rtfRun) int {
	counts := map[int]int{}
	for _, r := range runs {
		n := len(strings.TrimSpace(r.text))
		if n == 0 {
			continue
		}
		counts[r.color] += n
	}
	best, bestN := 0, -1
	for color, n := range counts {
		if n > bestN {
			best, bestN = color, n
		}
	}
	return best
}

func runsToMarkdown(runs []rtfRun, body int) string {
	// Assign a kind to each run, then merge adjacent runs of the same kind.
	type seg struct {
		kind styleKind
		text string
	}
	var segs []seg
	for _, r := range runs {
		k := kindOf(r, body)
		if n := len(segs); n > 0 && segs[n-1].kind == k {
			segs[n-1].text += r.text
		} else {
			segs = append(segs, seg{kind: k, text: r.text})
		}
	}

	var sb strings.Builder
	for _, s := range segs {
		sb.WriteString(wrapSegment(s.kind, s.text))
	}
	return sb.String()
}

func kindOf(r rtfRun, body int) styleKind {
	if r.color != body && r.color != 0 {
		return kindCode
	}
	switch {
	case r.bold && r.italic:
		return kindBoldItalic
	case r.bold:
		return kindBold
	case r.italic:
		return kindItalic
	default:
		return kindPlain
	}
}

// wrapSegment applies Markdown markers around a styled segment. Crucially, the
// markers wrap only the visible text *between* structural characters: a
// terminal applies bold/color to an entire row including its │ separators, so
// wrapping naively would put markers around the column borders. We therefore
// emit each separator/box character bare and wrap each text span on its own,
// keeping leading/trailing whitespace and newlines outside the markers.
func wrapSegment(kind styleKind, text string) string {
	if kind == kindPlain || strings.TrimSpace(text) == "" {
		return text
	}
	open, close := markersFor(kind)

	var sb strings.Builder
	var span strings.Builder
	flush := func() {
		s := span.String()
		span.Reset()
		if s == "" {
			return
		}
		core := strings.TrimSpace(s)
		if core == "" {
			sb.WriteString(s)
			return
		}
		lead := s[:len(s)-len(strings.TrimLeft(s, " \t"))]
		trail := s[len(strings.TrimRight(s, " \t")):]
		sb.WriteString(lead + open + core + close + trail)
	}
	for _, r := range text {
		if r == '\n' || isStructural(r) {
			flush()
			sb.WriteRune(r)
			continue
		}
		span.WriteRune(r)
	}
	flush()
	return sb.String()
}

// isStructural reports whether a rune is table scaffolding (a box-drawing
// character or an ASCII pipe) that must stay outside Markdown style markers.
func isStructural(r rune) bool {
	return isBoxDrawing(r) || r == '|'
}

func markersFor(kind styleKind) (string, string) {
	switch kind {
	case kindCode:
		return "`", "`"
	case kindBold:
		return "**", "**"
	case kindItalic:
		return "*", "*"
	case kindBoldItalic:
		return "***", "***"
	default:
		return "", ""
	}
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func hexVal(r rune) int {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0')
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10
	case r >= 'A' && r <= 'F':
		return int(r-'A') + 10
	}
	return 0
}
