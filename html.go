package main

import (
	"fmt"
	"regexp"
	"strings"
)

// MarkdownToHTML renders the GitHub-flavored Markdown that Convert produces
// into HTML. The point is the rich-text clipboard flow: pasting an HTML table
// into Slack, Gmail, Notion, or a doc yields a real rendered table, which
// plain-text Markdown cannot do.
//
// It handles the subset we emit and commonly encounter: pipe tables (with
// per-column alignment), inline emphasis (**bold**, *italic*, `code`), and
// prose paragraphs. It is not a general CommonMark engine.
func MarkdownToHTML(md string) string {
	var out []string
	for _, b := range htmlBlocks(md) {
		out = append(out, b.html)
	}
	return "<meta charset=\"utf-8\">" + strings.Join(out, "\n")
}

// MarkdownToTableHTML renders only the tables, dropping surrounding prose.
// Slack's paste handler rejects HTML that mixes a <table> with other block
// content, so the clipboard flavor carries the bare table(s). The second
// return reports whether any prose was dropped. Input with no tables falls
// back to the full rendering (an empty flavor would make paste a no-op).
func MarkdownToTableHTML(md string) (string, bool) {
	blocks := htmlBlocks(md)
	var all, tables []string
	for _, b := range blocks {
		all = append(all, b.html)
		if b.table {
			tables = append(tables, b.html)
		}
	}
	if len(tables) == 0 || len(tables) == len(all) {
		return "<meta charset=\"utf-8\">" + strings.Join(all, "\n"), false
	}
	return "<meta charset=\"utf-8\">" + strings.Join(tables, "\n"), true
}

// htmlBlock is one rendered block element: a <table> or a <p> of prose.
type htmlBlock struct {
	html  string
	table bool
}

func htmlBlocks(md string) []htmlBlock {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	lines := strings.Split(md, "\n")

	var out []htmlBlock
	var para []string
	flushPara := func() {
		if len(para) == 0 {
			return
		}
		out = append(out, htmlBlock{html: "<p>" + strings.Join(mapInline(para), "<br>") + "</p>"})
		para = para[:0]
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			flushPara()
			continue
		}
		// A table starts with a pipe row immediately followed by an alignment row.
		if isPipeRow(line) && i+1 < len(lines) && isAlignmentRowLine(lines[i+1]) {
			flushPara()
			tbl, consumed := renderHTMLTable(lines[i:])
			out = append(out, htmlBlock{html: tbl, table: true})
			i += consumed - 1
			continue
		}
		para = append(para, line)
	}
	flushPara()
	return out
}

func mapInline(lines []string) []string {
	res := make([]string, len(lines))
	for i, l := range lines {
		res[i] = inlineMarkdownToHTML(l)
	}
	return res
}

func isPipeRow(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "|") && strings.Count(t, "|") >= 2
}

func isAlignmentRowLine(line string) bool {
	cells := splitRow(strings.TrimSpace(line), map[rune]bool{'|': true})
	_, ok := parseAlignmentRow(cells)
	return ok && len(cells) > 0
}

// renderHTMLTable consumes the table starting at lines[0] and returns the HTML
// plus the number of input lines it used.
func renderHTMLTable(lines []string) (string, int) {
	seps := map[rune]bool{'|': true}
	header := splitRow(strings.TrimSpace(lines[0]), seps)
	aligns, _ := parseAlignmentRow(splitRow(strings.TrimSpace(lines[1]), seps))

	var body [][]string
	consumed := 2
	for _, ln := range lines[2:] {
		if !isPipeRow(ln) {
			break
		}
		body = append(body, splitRow(strings.TrimSpace(ln), seps))
		consumed++
	}

	var sb strings.Builder
	sb.WriteString("<table>\n<thead>\n<tr>")
	for i, h := range header {
		sb.WriteString("<th" + alignAttr(aligns, i) + ">")
		sb.WriteString(inlineMarkdownToHTML(h))
		sb.WriteString("</th>")
	}
	sb.WriteString("</tr>\n</thead>\n<tbody>")
	for _, row := range body {
		sb.WriteString("\n<tr>")
		for i, c := range row {
			sb.WriteString("<td" + alignAttr(aligns, i) + ">")
			sb.WriteString(inlineMarkdownToHTML(c))
			sb.WriteString("</td>")
		}
		sb.WriteString("</tr>")
	}
	sb.WriteString("\n</tbody>\n</table>")
	return sb.String(), consumed
}

func alignAttr(aligns []Alignment, i int) string {
	if i >= len(aligns) {
		return ""
	}
	switch aligns[i] {
	case AlignRight:
		return ` align="right" style="text-align:right"`
	case AlignCenter:
		return ` align="center" style="text-align:center"`
	default:
		return ` align="left" style="text-align:left"`
	}
}

// MarkdownToText renders the Markdown that Convert produces into plain text
// with tab-separated table columns — the clean fallback flavor a rich paste
// uses if the target ignores HTML. Crucially it is NOT Markdown: no pipes, no
// alignment row, no inline markers, so a paste never shows raw "| … |" syntax.
func MarkdownToText(md string) string {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	var out []string
	for _, line := range strings.Split(md, "\n") {
		if isAlignmentRowLine(line) {
			continue
		}
		if isPipeRow(line) {
			cells := splitRow(strings.TrimSpace(line), map[rune]bool{'|': true})
			for i, c := range cells {
				cells[i] = stripInlineMarkdown(c)
			}
			out = append(out, strings.Join(cells, "\t"))
			continue
		}
		out = append(out, stripInlineMarkdown(line))
	}
	return strings.Join(out, "\n")
}

// stripInlineMarkdown removes the inline emphasis markers, leaving plain text.
func stripInlineMarkdown(s string) string {
	s = strings.ReplaceAll(s, `\|`, "|")
	s = strings.ReplaceAll(s, `\_`, sentinelUnderscore)
	s = reCode.ReplaceAllString(s, "$1")
	s = reBoldItalic.ReplaceAllString(s, "$1")
	s = reBold.ReplaceAllString(s, "$1")
	s = reItalic.ReplaceAllString(s, "$1")
	s = reItalicU.ReplaceAllString(s, "$1")
	return strings.ReplaceAll(s, sentinelUnderscore, "_")
}

var (
	reCode       = regexp.MustCompile("`([^`]+)`")
	reBoldItalic = regexp.MustCompile(`\*\*\*([^*]+)\*\*\*`)
	reBold       = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic     = regexp.MustCompile(`\*([^*]+)\*`)
	reItalicU    = regexp.MustCompile(`_([^_]+)_`)
)

// inlineMarkdownToHTML converts inline emphasis to HTML, escaping everything
// else. Code spans are extracted first so their contents are never reinterpreted
// as emphasis.
func inlineMarkdownToHTML(s string) string {
	// Unescape the pipes Convert escaped inside cells. Escaped underscores are
	// parked behind a sentinel so the emphasis passes below cannot read them as
	// delimiters; they come back as literal '_' at the end.
	s = strings.ReplaceAll(s, `\|`, "|")
	s = strings.ReplaceAll(s, `\_`, sentinelUnderscore)

	// Protect code spans with placeholders before escaping/emphasis.
	var codes []string
	s = reCode.ReplaceAllStringFunc(s, func(m string) string {
		inner := reCode.FindStringSubmatch(m)[1]
		codes = append(codes, inner)
		return fmt.Sprintf("\x00CODE%d\x00", len(codes)-1)
	})

	s = escapeHTML(s)
	s = reBoldItalic.ReplaceAllString(s, "<strong><em>$1</em></strong>")
	s = reBold.ReplaceAllString(s, "<strong>$1</strong>")
	s = reItalic.ReplaceAllString(s, "<em>$1</em>")
	s = reItalicU.ReplaceAllString(s, "<em>$1</em>")

	// Restore code spans (escaped content inside <code>).
	for i, c := range codes {
		token := fmt.Sprintf("\x00CODE%d\x00", i)
		s = strings.Replace(s, token, "<code>"+escapeHTML(c)+"</code>", 1)
	}
	return strings.ReplaceAll(s, sentinelUnderscore, "_")
}

// sentinelUnderscore stands in for an escaped underscore while the emphasis
// passes run, so "\_" can never be mistaken for a delimiter.
const sentinelUnderscore = "\x00US\x00"

func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
