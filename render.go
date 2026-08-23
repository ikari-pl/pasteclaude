package main

import (
	"regexp"
	"strings"
)

// boxStyle describes the glyphs used to draw a table in a given style.
type boxStyle struct {
	h, v                      string // horizontal, vertical
	tl, tr, bl, br            string // corners
	topT, botT, leftT, rightT string // edge tees
	cross                     string // interior junction
}

var boxStyles = map[string]boxStyle{
	"single":  {h: "─", v: "│", tl: "┌", tr: "┐", bl: "└", br: "┘", topT: "┬", botT: "┴", leftT: "├", rightT: "┤", cross: "┼"},
	"rounded": {h: "─", v: "│", tl: "╭", tr: "╮", bl: "╰", br: "╯", topT: "┬", botT: "┴", leftT: "├", rightT: "┤", cross: "┼"},
	"heavy":   {h: "━", v: "┃", tl: "┏", tr: "┓", bl: "┗", br: "┛", topT: "┳", botT: "┻", leftT: "┣", rightT: "┫", cross: "╋"},
	"double":  {h: "═", v: "║", tl: "╔", tr: "╗", bl: "╚", br: "╝", topT: "╦", botT: "╩", leftT: "╠", rightT: "╣", cross: "╬"},
	"ascii":   {h: "-", v: "|", tl: "+", tr: "+", bl: "+", br: "+", topT: "+", botT: "+", leftT: "+", rightT: "+", cross: "+"},
}

// StyleNames lists the supported box styles, for help text and validation.
var StyleNames = []string{"single", "rounded", "heavy", "double", "ascii"}

// ToBox walks the input and renders every Markdown (or grid) table it finds as
// a box-drawing table in the requested style, passing other text through when
// opts.Passthrough is set. Unknown style names fall back to "rounded".
func ToBox(input, style string, opts Options) string {
	bs, ok := boxStyles[style]
	if !ok {
		bs = boxStyles["rounded"]
	}

	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	lines := strings.Split(input, "\n")

	var out []string
	var block []string

	flush := func() {
		if len(block) == 0 {
			return
		}
		if rendered, ok := renderBlock(block, bs); ok {
			out = append(out, rendered)
		} else if opts.Passthrough {
			out = append(out, block...)
		}
		block = block[:0]
	}

	for _, ln := range lines {
		if isTableishLine(ln) {
			block = append(block, ln)
			continue
		}
		flush()
		if opts.Passthrough {
			out = append(out, ln)
		}
	}
	flush()

	result := strings.Join(out, "\n")
	if !opts.Passthrough {
		result = strings.TrimRight(result, "\n")
	}
	return result
}

// mdSepCell matches a Markdown alignment cell: optional colons around dashes.
var mdSepCell = regexp.MustCompile(`^:?-+:?$`)

func renderBlock(block []string, bs boxStyle) (string, bool) {
	seps := blockSeps(block)
	var rows [][]string
	var aligns []Alignment
	haveAligns := false

	for _, ln := range block {
		t := strings.TrimSpace(ln)
		if t == "" {
			continue
		}
		if !containsVerticalSep(t) {
			// A box border line from a source box table — ignore it; we redraw.
			if isRuleOrEmptyRow(t) {
				continue
			}
			return "", false
		}
		cells := splitRow(t, seps)
		if a, ok := parseAlignmentRow(cells); ok {
			aligns = a
			haveAligns = true
			continue
		}
		if isRuleOrEmptyRow(t) { // visually empty / border-only row
			continue
		}
		// The input may be Markdown this tool produced, where cell text carries
		// Markdown escapes; a box table shows the literal characters.
		for i := range cells {
			cells[i] = unescapeCell(cells[i])
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return "", false
	}

	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	for i := range rows {
		for len(rows[i]) < cols {
			rows[i] = append(rows[i], "")
		}
	}
	if !haveAligns {
		aligns = make([]Alignment, cols)
	}
	for len(aligns) < cols {
		aligns = append(aligns, AlignLeft)
	}

	widths := make([]int, cols)
	for _, r := range rows {
		for c := range cols {
			if w := displayWidth(r[c]); w > widths[c] {
				widths[c] = w
			}
		}
	}
	for c := range widths {
		if widths[c] < 1 {
			widths[c] = 1
		}
	}

	var sb strings.Builder
	sb.WriteString(border(bs, widths, bs.tl, bs.topT, bs.tr))
	sb.WriteByte('\n')
	sb.WriteString(dataRow(bs, rows[0], widths, aligns))
	for _, r := range rows[1:] {
		sb.WriteByte('\n')
		sb.WriteString(border(bs, widths, bs.leftT, bs.cross, bs.rightT))
		sb.WriteByte('\n')
		sb.WriteString(dataRow(bs, r, widths, aligns))
	}
	sb.WriteByte('\n')
	sb.WriteString(border(bs, widths, bs.bl, bs.botT, bs.br))
	return sb.String(), true
}

// parseAlignmentRow returns per-column alignments if cells form a Markdown
// separator row (every cell matches :?-+:?), else ok=false.
func parseAlignmentRow(cells []string) ([]Alignment, bool) {
	if len(cells) == 0 {
		return nil, false
	}
	aligns := make([]Alignment, len(cells))
	for i, c := range cells {
		c = strings.TrimSpace(c)
		if !mdSepCell.MatchString(c) {
			return nil, false
		}
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		switch {
		case left && right:
			aligns[i] = AlignCenter
		case right:
			aligns[i] = AlignRight
		default:
			aligns[i] = AlignLeft
		}
	}
	return aligns, true
}

func border(bs boxStyle, widths []int, left, mid, right string) string {
	var sb strings.Builder
	sb.WriteString(left)
	for i, w := range widths {
		if i > 0 {
			sb.WriteString(mid)
		}
		sb.WriteString(strings.Repeat(bs.h, w+2))
	}
	sb.WriteString(right)
	return sb.String()
}

func dataRow(bs boxStyle, cells []string, widths []int, aligns []Alignment) string {
	var sb strings.Builder
	sb.WriteString(bs.v)
	for i, w := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		sb.WriteByte(' ')
		sb.WriteString(pad(cell, w, aligns[i]))
		sb.WriteByte(' ')
		sb.WriteString(bs.v)
	}
	return sb.String()
}

// pad fits text into width columns using the given alignment, measuring with
// displayWidth so emoji and CJK stay aligned.
func pad(text string, width int, align Alignment) string {
	gap := width - displayWidth(text)
	if gap <= 0 {
		return text
	}
	switch align {
	case AlignRight:
		return strings.Repeat(" ", gap) + text
	case AlignCenter:
		l := gap / 2
		return strings.Repeat(" ", l) + text + strings.Repeat(" ", gap-l)
	default:
		return text + strings.Repeat(" ", gap)
	}
}
