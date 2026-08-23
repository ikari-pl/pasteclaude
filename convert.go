package main

import (
	"regexp"
	"strings"
	"unicode"
)

// Alignment of a Markdown column.
type Alignment int

const (
	AlignLeft Alignment = iota
	AlignRight
	AlignCenter
)

// AlignMode controls how column alignment is chosen for box→Markdown output.
type AlignMode int

const (
	AlignAuto AlignMode = iota // numeric columns right, the rest left
	AlignAllLeft
	AlignAllRight
	AlignAllCenter
)

// Options tunes a conversion.
type Options struct {
	Align       AlignMode
	Passthrough bool // keep non-table text surrounding the tables
	NoMerge     bool // do not merge wrapped-cell continuation lines into rows
}

// DefaultOptions returns the conventional conversion settings.
func DefaultOptions() Options {
	return Options{Align: AlignAuto, Passthrough: true}
}

// unicodeVerticals are the box-drawing column separators. When any of these is
// present, the ASCII pipe '|' is treated as cell content, not a separator.
var unicodeVerticals = map[rune]bool{
	'│': true,                                                        // U+2502 light vertical
	'┃': true,                                                        // U+2503 heavy vertical
	'║': true,                                                        // U+2551 double vertical
	'╎': true, '╏': true, '┆': true, '┇': true, '┊': true, '┋': true, // dashed verticals
}

// verticalSeps is the union used only to detect that a line belongs to a table.
var verticalSeps = map[rune]bool{'|': true}

func init() {
	for r := range unicodeVerticals {
		verticalSeps[r] = true
	}
}

// blockSeps picks the active column separators for a table block: the Unicode
// box verticals if any appear, otherwise the ASCII pipe (Markdown/psql grids).
func blockSeps(block []string) map[rune]bool {
	for _, ln := range block {
		for _, r := range ln {
			if unicodeVerticals[r] {
				return unicodeVerticals
			}
		}
	}
	return map[rune]bool{'|': true}
}

// AsciiToMarkdown converts box-drawing (or ASCII-grid) tables to Markdown,
// preserving any surrounding text. Retained for backward compatibility; new
// callers should use Convert for explicit control.
func AsciiToMarkdown(input string) string {
	return Convert(input, DefaultOptions())
}

// Convert walks the input block by block, rewriting every box-drawing or
// ASCII-grid table it finds into a GitHub-flavored Markdown table. When
// opts.Passthrough is true, text that is not part of a table is emitted
// unchanged so a whole document can be piped through.
func Convert(input string, opts Options) string {
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	lines := strings.Split(input, "\n")

	var out []string
	var block []string
	var tsv []string

	flush := func() {
		if len(block) == 0 {
			return
		}
		if md, ok := tableBlockToMarkdown(block, opts); ok {
			out = append(out, md)
		} else if opts.Passthrough {
			out = append(out, block...)
		}
		block = block[:0]
	}
	flushTSV := func() {
		if len(tsv) == 0 {
			return
		}
		if md, ok := tsvBlockToMarkdown(tsv, opts); ok {
			out = append(out, md)
		} else if opts.Passthrough {
			out = append(out, tsv...)
		}
		tsv = tsv[:0]
	}

	for _, ln := range lines {
		switch {
		case isTableishLine(ln):
			flushTSV()
			block = append(block, ln)
		case strings.Contains(ln, "\t") && strings.TrimSpace(ln) != "":
			flush()
			tsv = append(tsv, ln)
		default:
			flush()
			flushTSV()
			if opts.Passthrough {
				out = append(out, ln)
			}
		}
	}
	flush()
	flushTSV()

	result := strings.Join(out, "\n")
	if !opts.Passthrough {
		result = strings.TrimRight(result, "\n")
	}
	return result
}

// isTableishLine reports whether a line could belong to a table block: either a
// horizontal rule/border, or a row that contains a vertical separator.
func isTableishLine(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return false
	}
	if isRuleOrEmptyRow(t) {
		return true
	}
	return containsVerticalSep(t)
}

func containsVerticalSep(s string) bool {
	for _, r := range s {
		if verticalSeps[r] {
			return true
		}
	}
	return false
}

// isRuleOrEmptyRow reports whether every non-space rune is a box-drawing
// character or one of the ASCII grid rule characters (- = +). This matches
// borders (┌──┬──┐, +----+, |---|) and visually empty rows (│   │   │).
func isRuleOrEmptyRow(s string) bool {
	seen := false
	for _, r := range s {
		if r == ' ' || r == '\t' {
			continue
		}
		seen = true
		if isBoxDrawing(r) || r == '-' || r == '=' || r == '+' || verticalSeps[r] {
			continue
		}
		return false
	}
	return seen
}

// isBoxDrawing reports whether r is in the Unicode Box Drawing block.
func isBoxDrawing(r rune) bool { return r >= 0x2500 && r <= 0x257F }

// tableBlockToMarkdown converts a contiguous run of table lines to Markdown.
// The second result is false when the block is not actually a convertible
// table (e.g. stray prose with a pipe, or an already-Markdown table that needs
// no rewriting), in which case the caller passes the block through untouched.
func tableBlockToMarkdown(block []string, opts Options) (string, bool) {
	if !blockHasBorders(block) {
		return "", false
	}

	return rowsToMarkdown(assembleRows(block, opts), opts)
}

// rowsToMarkdown renders logical rows (header first) as a Markdown table,
// padding short rows to the widest.
func rowsToMarkdown(rows [][]string, opts Options) (string, bool) {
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

	header := rows[0]
	body := rows[1:]
	aligns := resolveAlignments(body, cols, opts.Align)

	var sb strings.Builder
	writeMarkdownRow(&sb, header)
	sb.WriteByte('\n')
	writeSeparatorRow(&sb, aligns)
	for _, r := range body {
		sb.WriteByte('\n')
		writeMarkdownRow(&sb, r)
	}
	return sb.String(), true
}

// tsvBlockToMarkdown converts a run of tab-separated lines (a paste from a
// spreadsheet, Slack, or a rendered rich-text table) into a Markdown table,
// treating the first line as the header. To avoid mangling prose or code that
// merely contains tabs, it requires at least two lines and the same tab count
// on every line; otherwise the block passes through untouched.
func tsvBlockToMarkdown(block []string, opts Options) (string, bool) {
	if len(block) < 2 {
		return "", false
	}
	tabs := strings.Count(block[0], "\t")
	if tabs == 0 {
		return "", false
	}
	rows := make([][]string, 0, len(block))
	for _, ln := range block {
		if strings.Count(ln, "\t") != tabs {
			return "", false
		}
		// A leading tab is indentation (tab-indented code), not an empty first
		// column — no spreadsheet copy starts every row with a blank cell.
		if strings.HasPrefix(ln, "\t") {
			return "", false
		}
		cells := strings.Split(ln, "\t")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	return rowsToMarkdown(rows, opts)
}

// blockHasBorders reports whether a block contains real table borders: any
// box-drawing rune, or an ASCII grid border line using '+'. This is what
// distinguishes a convertible table from an already-Markdown table (which we
// leave alone) or incidental prose containing a pipe.
func blockHasBorders(block []string) bool {
	for _, ln := range block {
		for _, r := range ln {
			if isBoxDrawing(r) {
				return true
			}
		}
		t := strings.TrimSpace(ln)
		if strings.Contains(t, "+") && isRuleOrEmptyRow(t) {
			return true
		}
	}
	return false
}

// splitRow splits a content row on the given column separators and trims each
// cell, dropping the empty cells produced by the leading and trailing borders.
func splitRow(s string, seps map[rune]bool) []string {
	var cells []string
	var cur strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		// A backslash-escaped separator is cell content, not a boundary. The
		// backslash is kept; callers that render the cell strip it.
		if r == '\\' && i+1 < len(rs) && seps[rs[i+1]] {
			cur.WriteRune(r)
			cur.WriteRune(rs[i+1])
			i++
			continue
		}
		if seps[r] {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	cells = append(cells, strings.TrimSpace(cur.String()))

	if len(cells) > 0 && cells[0] == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

// assembleRows turns a table block into logical rows, handling cells that wrap
// across several physical lines.
//
// Tables come in two shapes. A *fully ruled* table puts a horizontal rule
// (├──┼──┤) between every row, so each run of content lines between rules is
// exactly one logical row — folded together regardless of which line carries
// which column (a centered "#" id may sit on the middle line). A table ruled
// only under the header has no such separators, so each content line is its
// own row, except wrapped-cell continuations (empty first column) which fold
// into the row above.
func assembleRows(block []string, opts Options) [][]string {
	seps := blockSeps(block)

	// Group consecutive content lines; rule lines are the group boundaries.
	var groups [][][]string
	inGroup := false
	for _, ln := range block {
		t := strings.TrimSpace(ln)
		if t == "" || isRuleOrEmptyRow(t) {
			inGroup = false
			continue
		}
		if !containsVerticalSep(t) {
			continue
		}
		cells := splitRow(t, seps)
		if !inGroup {
			groups = append(groups, nil)
			inGroup = true
		}
		g := len(groups) - 1
		groups[g] = append(groups[g], cells)
	}

	var rows [][]string
	switch {
	case opts.NoMerge:
		// Each physical content line becomes its own row.
		for _, g := range groups {
			rows = append(rows, g...)
		}
	case len(groups) >= 3:
		// Fully ruled: fold each rule-delimited group into one row.
		for _, g := range groups {
			row := append([]string(nil), g[0]...)
			for _, cont := range g[1:] {
				row = mergeRow(row, cont)
			}
			rows = append(rows, row)
		}
	default:
		// Header-ruled (or unruled body): split per line, folding wrapped-cell
		// continuations (empty first column) into the row above.
		for _, g := range groups {
			for i, cells := range g {
				if i > 0 && len(rows) > 0 && isContinuation(cells) {
					rows[len(rows)-1] = mergeRow(rows[len(rows)-1], cells)
					continue
				}
				rows = append(rows, cells)
			}
		}
	}
	return rows
}

// isContinuation reports whether a row is a wrapped-cell continuation of the
// preceding row, signalled by an empty first column (the leftmost columns —
// ids, priorities, labels — rarely wrap, while wide description columns do).
func isContinuation(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	if strings.TrimSpace(cells[0]) != "" {
		return false
	}
	// Require at least one non-empty cell so a fully blank line never merges.
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return true
		}
	}
	return false
}

// mergeRow folds a continuation row into the row above, joining each column's
// wrapped fragments with a single space.
func mergeRow(row, cont []string) []string {
	for len(row) < len(cont) {
		row = append(row, "")
	}
	for i, c := range cont {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if row[i] == "" {
			row[i] = c
		} else {
			row[i] = joinStyled(row[i], c)
		}
	}
	return row
}

// joinStyled joins two wrapped-cell fragments with a space, bridging a style
// span split across the wrap: "**browser**" + "**lifecycle**" is one bold
// phrase, so the inner markers dissolve into "**browser lifecycle**".
func joinStyled(a, b string) string {
	for _, m := range []string{"***", "**", "*", "`"} {
		if strings.HasSuffix(a, m) && strings.HasPrefix(b, m) {
			return a[:len(a)-len(m)] + " " + b[len(m):]
		}
	}
	return a + " " + b
}

func writeMarkdownRow(sb *strings.Builder, cells []string) {
	sb.WriteByte('|')
	for _, c := range cells {
		sb.WriteByte(' ')
		sb.WriteString(escapeCell(c))
		sb.WriteString(" |")
	}
}

// escapeCell makes cell text safe as Markdown table content.
//
// Pipes would end the cell, so they are always escaped. Underscores are
// escaped where they could act as an emphasis delimiter: we never emit '_' as
// a marker ourselves (bold/italic use '*'), so every '_' here is literal text
// and "__init__" would otherwise render bold. An underscore between two
// alphanumerics is inert in GFM, so identifiers like snake_case stay bare and
// readable. Code spans and link targets are copied verbatim — a backslash
// inside backticks would display, and one inside a URL would break the link.
func escapeCell(s string) string {
	rs := []rune(s)
	var sb strings.Builder
	inCode := false
	urlDepth := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '|':
			// Cells are split on '|' before inline parsing, so escape it even
			// inside a code span.
			sb.WriteString(`\|`)
		case urlDepth > 0:
			switch r {
			case '(':
				urlDepth++
			case ')':
				urlDepth--
			}
			sb.WriteRune(r)
		case r == '`':
			inCode = !inCode
			sb.WriteRune(r)
		case !inCode && r == ']' && i+1 < len(rs) && rs[i+1] == '(':
			sb.WriteString("](")
			urlDepth = 1
			i++
		case !inCode && r == '_' && !intrawordAt(rs, i):
			sb.WriteString(`\_`)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// unescapeCell reverses escapeCell: a backslash before ASCII punctuation was
// added to protect Markdown syntax and is not part of the text.
func unescapeCell(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	rs := []rune(s)
	var sb strings.Builder
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) && isASCIIPunct(rs[i+1]) {
			sb.WriteRune(rs[i+1])
			i++
			continue
		}
		sb.WriteRune(rs[i])
	}
	return sb.String()
}

func isASCIIPunct(r rune) bool {
	return r < 128 && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", r)
}

// intrawordAt reports whether the rune at i sits between two alphanumerics,
// where GFM gives an underscore no emphasis meaning.
func intrawordAt(rs []rune, i int) bool {
	if i == 0 || i+1 >= len(rs) {
		return false
	}
	return isAlnum(rs[i-1]) && isAlnum(rs[i+1])
}

func isAlnum(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func writeSeparatorRow(sb *strings.Builder, aligns []Alignment) {
	sb.WriteByte('|')
	for _, a := range aligns {
		switch a {
		case AlignRight:
			sb.WriteString(" ---: |")
		case AlignCenter:
			sb.WriteString(" :--: |")
		default:
			sb.WriteString(" :--- |")
		}
	}
}

func resolveAlignments(body [][]string, cols int, mode AlignMode) []Alignment {
	aligns := make([]Alignment, cols)
	switch mode {
	case AlignAllRight:
		fill(aligns, AlignRight)
	case AlignAllCenter:
		fill(aligns, AlignCenter)
	case AlignAllLeft:
		fill(aligns, AlignLeft)
	default: // AlignAuto
		for c := range cols {
			if columnIsNumeric(body, c) {
				aligns[c] = AlignRight
			} else {
				aligns[c] = AlignLeft
			}
		}
	}
	return aligns
}

func fill(a []Alignment, v Alignment) {
	for i := range a {
		a[i] = v
	}
}

// numericRe matches counts, percentages and currency-ish numbers such as
// "273", "79.1%", "$1,234.00", "-3", "+12.5".
var numericRe = regexp.MustCompile(`^[-+]?[$€£¥]?\s?\d[\d,\s]*(\.\d+)?\s*%?$`)

// neutralCells do not count for or against a column being numeric.
var neutralCells = map[string]bool{"": true, "-": true, "—": true, "–": true, "n/a": true, "N/A": true}

// columnIsNumeric reports whether every non-neutral body cell in a column is a
// number, with at least one real number present.
func columnIsNumeric(body [][]string, c int) bool {
	hasNumber := false
	for _, row := range body {
		if c >= len(row) {
			continue
		}
		cell := strings.TrimSpace(row[c])
		if neutralCells[cell] {
			continue
		}
		if !numericRe.MatchString(cell) {
			return false
		}
		hasNumber = true
	}
	return hasNumber
}
