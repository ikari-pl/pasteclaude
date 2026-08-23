package main

import (
	"strings"
	"testing"
)

func TestConvertSingleBoxTable(t *testing.T) {
	in := `┌─────────────────────────┬───────┬───────┐
│         Outcome         │ Count │ Share │
├─────────────────────────┼───────┼───────┤
│ ✅ Confirmed completed  │ 273   │ 79.1% │
│ 🔴 Fatal                │ 58    │ 16.8% │
└─────────────────────────┴───────┴───────┘`

	got := Convert(in, DefaultOptions())
	want := strings.Join([]string{
		"| Outcome | Count | Share |",
		"| :--- | ---: | ---: |",
		"| ✅ Confirmed completed | 273 | 79.1% |",
		"| 🔴 Fatal | 58 | 16.8% |",
	}, "\n")
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestConvertASCIIGrid(t *testing.T) {
	in := "+------+-------+\n" +
		"| Name | Score |\n" +
		"+------+-------+\n" +
		"| Ann  | 42    |\n" +
		"| Bob  | 7     |\n" +
		"+------+-------+"

	got := Convert(in, DefaultOptions())
	want := strings.Join([]string{
		"| Name | Score |",
		"| :--- | ---: |",
		"| Ann | 42 |",
		"| Bob | 7 |",
	}, "\n")
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestConvertPassthroughMixedText(t *testing.T) {
	in := strings.Join([]string{
		"Here is a summary:",
		"",
		"┌──────┬───────┐",
		"│ Name │ Score │",
		"├──────┼───────┤",
		"│ Ann  │ 42    │",
		"└──────┴───────┘",
		"",
		"That's all.",
	}, "\n")

	got := Convert(in, DefaultOptions())
	if !strings.Contains(got, "Here is a summary:") || !strings.Contains(got, "That's all.") {
		t.Fatalf("prose not preserved:\n%s", got)
	}
	if !strings.Contains(got, "| Name | Score |") || !strings.Contains(got, "| :--- | ---: |") {
		t.Fatalf("table not converted:\n%s", got)
	}
}

func TestConvertLeavesMarkdownAlone(t *testing.T) {
	in := strings.Join([]string{
		"| Name | Score |",
		"| --- | --- |",
		"| Ann | 42 |",
	}, "\n")
	got := Convert(in, DefaultOptions())
	if got != in {
		t.Fatalf("existing Markdown should pass through unchanged:\ngot:\n%s\nwant:\n%s", got, in)
	}
}

func TestAlignModes(t *testing.T) {
	src := "┌───┬───┐\n│ a │ 1 │\n├───┼───┤\n│ b │ 2 │\n└───┴───┘"
	got := Convert(src, Options{Align: AlignAllCenter, Passthrough: true})
	if !strings.Contains(got, "| :--: | :--: |") {
		t.Fatalf("center alignment missing:\n%s", got)
	}
	got = Convert(src, Options{Align: AlignAllLeft, Passthrough: true})
	if !strings.Contains(got, "| :--- | :--- |") {
		t.Fatalf("left alignment missing:\n%s", got)
	}
}

func TestPipeEscaping(t *testing.T) {
	// A cell literally containing a pipe should be escaped in the output.
	src := "┌────────┬───┐\n│ a | b  │ 1 │\n└────────┴───┘"
	got := Convert(src, DefaultOptions())
	if !strings.Contains(got, `a \| b`) {
		t.Fatalf("pipe not escaped:\n%s", got)
	}
}

func TestRoundTripToBox(t *testing.T) {
	md := strings.Join([]string{
		"| Name | Score |",
		"| :--- | ---: |",
		"| Ann | 42 |",
		"| Bob | 7 |",
	}, "\n")

	box := ToBox(md, "single", Options{Passthrough: true})
	if !strings.Contains(box, "┌") || !strings.Contains(box, "│ Name") {
		t.Fatalf("to-box did not render a box table:\n%s", box)
	}
	// Converting back should reproduce the Markdown structure.
	back := Convert(box, DefaultOptions())
	if !strings.Contains(back, "| Name | Score |") {
		t.Fatalf("round trip lost header:\n%s", back)
	}
	if !strings.Contains(back, "| Ann | 42 |") {
		t.Fatalf("round trip lost row:\n%s", back)
	}
}

func TestToBoxStyles(t *testing.T) {
	md := "| a | b |\n| --- | --- |\n| 1 | 2 |"
	cases := map[string]string{
		"rounded": "╭",
		"heavy":   "┏",
		"double":  "╔",
		"ascii":   "+",
	}
	for style, marker := range cases {
		got := ToBox(md, style, Options{Passthrough: true})
		if !strings.Contains(got, marker) {
			t.Errorf("style %q missing marker %q:\n%s", style, marker, got)
		}
	}
}

func TestDisplayWidth(t *testing.T) {
	cases := []struct {
		s    string
		want int
	}{
		{"abc", 3},
		{"✅", 2},
		{"⚠️", 2}, // base symbol (2) + variation selector (0)
		{"日本", 4},
		{"", 0},
	}
	for _, c := range cases {
		if got := displayWidth(c.s); got != c.want {
			t.Errorf("displayWidth(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestRTFBoldAndCode(t *testing.T) {
	// A minimal RTF doc: a bold word, a color-table "code" word, body text.
	// colortbl defines color 1 (black, the body) and color 2 (red, "code").
	rtf := `{\rtf1\ansi\ansicpg1252` +
		`{\colortbl;\red0\green0\blue0;\red200\green0\blue0;}` +
		`\cf1 run \b bold\b0  and \cf2 code\cf1  here}`

	got := RTFToMarkdownText(rtf)
	if !strings.Contains(got, "**bold**") {
		t.Errorf("bold not recovered: %q", got)
	}
	if !strings.Contains(got, "`code`") {
		t.Errorf("code (colored run) not recovered: %q", got)
	}
	if !strings.Contains(got, "run") || !strings.Contains(got, "here") {
		t.Errorf("body text lost: %q", got)
	}
}

func TestRTFUnicodeAndTable(t *testing.T) {
	// \u8212 is an em dash (—); box-drawing chars arrive the same way.
	// The '?' after it is the replacement char that \uc1 (default) skips.
	rtf := `{\rtf1\ansi \u8212 ?dash}`
	got := RTFToMarkdownText(rtf)
	if !strings.Contains(got, "—") {
		t.Errorf("unicode escape not decoded: %q", got)
	}
	if strings.Contains(got, "?") {
		t.Errorf("replacement char not skipped: %q", got)
	}
}

func TestRTFCP1252HighBytes(t *testing.T) {
	// \'hh hex escapes are cp1252 bytes: 0x97 is an em dash, 0x93/0x94 are
	// curly quotes. Emitting the raw byte value yields invisible C1 controls.
	rtf := `{\rtf1\ansi\ansicpg1252 nothing \'97 it\'92s \'93quoted\'94}`
	got := RTFToMarkdownText(rtf)
	if !strings.Contains(got, "nothing — it’s “quoted”") {
		t.Errorf("cp1252 high bytes not mapped: %q", got)
	}
	if strings.ContainsRune(got, '') {
		t.Errorf("raw C1 control char leaked: %q", got)
	}
}

func TestRTFHyphenControlSymbols(t *testing.T) {
	// \_ is a nonbreaking hyphen and must render; \- is an optional (soft)
	// hyphen and must not, being invisible unless the line wraps there.
	got := RTFToMarkdownText(`{\rtf1\ansi tax\_year and soft\-break}`)
	if !strings.Contains(got, "tax-year") {
		t.Errorf("nonbreaking hyphen dropped: %q", got)
	}
	if !strings.Contains(got, "softbreak") {
		t.Errorf("optional hyphen should be invisible: %q", got)
	}
}

func TestRTFHyperlinkField(t *testing.T) {
	// Cocoa RTF embeds links as {\field{\*\fldinst{HYPERLINK "url"}}{\fldrslt text}}.
	// The field instruction must not leak; the result becomes a Markdown link.
	rtf := `{\rtf1\ansi see {\field{\*\fldinst{HYPERLINK "https://example.com/pull/1"}}{\fldrslt \cf4 #119290}} now}`
	got := RTFToMarkdownText(rtf)
	if strings.Contains(got, "HYPERLINK") {
		t.Fatalf("field instruction leaked into output: %q", got)
	}
	if !strings.Contains(got, "[#119290](https://example.com/pull/1)") {
		t.Errorf("markdown link not produced: %q", got)
	}
}

func TestWrappedCellMergeJoinsStyledSpans(t *testing.T) {
	// A styled cell wrapped across two terminal lines arrives as two separate
	// spans ("**browser**" + "**lifecycle**"); merging must bridge the markers.
	got := mergeRow([]string{"**browser**"}, []string{"**lifecycle**"})
	if got[0] != "**browser lifecycle**" {
		t.Errorf("bold spans not bridged: %q", got[0])
	}
	got = mergeRow([]string{"`select`"}, []string{"`writer`"})
	if got[0] != "`select writer`" {
		t.Errorf("code spans not bridged: %q", got[0])
	}
	got = mergeRow([]string{"plain"}, []string{"**bold**"})
	if got[0] != "plain **bold**" {
		t.Errorf("mixed spans wrongly bridged: %q", got[0])
	}
}

func TestRTFBoldDoesNotWrapSeparators(t *testing.T) {
	// A terminal applies bold to a whole row including its │ separators. The
	// markers must land inside each cell, never around the borders.
	rtf := `{\rtf1\ansi\cf1 \b │ Name │ Score │\b0 }`
	got := RTFToMarkdownText(rtf)
	if strings.Contains(got, "**│") || strings.Contains(got, "│**") || strings.Contains(got, "**|") {
		t.Fatalf("style markers wrapped a separator: %q", got)
	}
	if !strings.Contains(got, "**Name**") || !strings.Contains(got, "**Score**") {
		t.Fatalf("cell text not bolded: %q", got)
	}
}

func TestMarkdownToHTMLTable(t *testing.T) {
	md := strings.Join([]string{
		"| Name | Count |",
		"| :--- | ---: |",
		"| Ann | 273 |",
	}, "\n")
	got := MarkdownToHTML(md)
	for _, want := range []string{
		"<table>",
		`<th align="left" style="text-align:left">Name</th>`,
		`<th align="right" style="text-align:right">Count</th>`,
		`<td align="right" style="text-align:right">273</td>`,
		"</table>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("HTML missing %q in:\n%s", want, got)
		}
	}
}

func TestTSVToMarkdown(t *testing.T) {
	src := strings.Join([]string{
		"Some intro text",
		"Name\tCount",
		"Ann\t273",
		"Bob\t9",
		"trailing prose",
	}, "\n")
	got := Convert(src, DefaultOptions())
	want := strings.Join([]string{
		"Some intro text",
		"| Name | Count |",
		"| :--- | ---: |",
		"| Ann | 273 |",
		"| Bob | 9 |",
		"trailing prose",
	}, "\n")
	if got != want {
		t.Errorf("TSV conversion:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestTSVPassthroughWhenNotTabular(t *testing.T) {
	cases := []string{
		"just one\tline with a tab",                    // single line: not a table
		"a\tb\nc\td\te",                                // inconsistent tab counts
		"code:\n\tindented line\n\tanother\twith more", // inconsistent again
		// Tab-indented code has a consistent tab count, but a leading tab is
		// indentation, not a column separator — an empty first cell every time.
		"func main() {\n\tx := 1\n\ty := 2\n}",
		"\tone\ttwo\n\tthree\tfour",
	}
	for _, src := range cases {
		if got := Convert(src, DefaultOptions()); got != src {
			t.Errorf("expected passthrough for %q, got %q", src, got)
		}
	}
}

func TestToBoxUnescapesCells(t *testing.T) {
	// --to-box consumes the Markdown Convert produces, so it must undo the
	// escapes: an escaped pipe is cell content, not a column boundary.
	md := strings.Join([]string{
		"| field | note |",
		"| :--- | :--- |",
		`| \_\_init\_\_ | a x\|y b |`,
	}, "\n")
	got := ToBox(md, "rounded", DefaultOptions())
	if strings.Contains(got, `\_`) || strings.Contains(got, `\|`) {
		t.Errorf("escapes leaked into box output:\n%s", got)
	}
	if !strings.Contains(got, "__init__") {
		t.Errorf("underscores lost:\n%s", got)
	}
	if !strings.Contains(got, "x|y") {
		t.Errorf("escaped pipe not restored as content:\n%s", got)
	}
	// Three header cells wide, not four: the escaped pipe must not split a cell.
	for _, line := range strings.Split(got, "\n") {
		if strings.Count(line, "│") > 3 {
			t.Errorf("escaped pipe split a cell:\n%s", got)
			break
		}
	}
}

func TestCellUnderscoreEscaping(t *testing.T) {
	// A literal underscore in cell text must not become an emphasis delimiter.
	// Intraword underscores are inert in GFM and stay bare, keeping identifiers
	// readable in the source; code spans and link targets are never touched.
	for _, c := range []struct{ in, want string }{
		{"__init__", `\_\_init\_\_`},
		{"_private_", `\_private\_`},
		{"snake_case_name", "snake_case_name"},
		{"tax_year and create_listing", "tax_year and create_listing"},
		{"`snake_case`", "`snake_case`"},
		{"[#1](https://x.test/a_b_c)", "[#1](https://x.test/a_b_c)"},
		{"a|b", `a\|b`},
	} {
		if got := escapeCell(c.in); got != c.want {
			t.Errorf("escapeCell(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEscapedUnderscoreRendersLiterally(t *testing.T) {
	// The escapes Convert writes must not leak into the rich-text output, and
	// must not be reinterpreted as emphasis on the way there.
	md := "| field |\n| :--- |\n| " + `\_\_init\_\_` + " |"

	html := MarkdownToHTML(md)
	if strings.Contains(html, `\_`) {
		t.Errorf("backslash leaked into HTML: %s", html)
	}
	if strings.Contains(html, "<em>") {
		t.Errorf("escaped underscore became emphasis: %s", html)
	}
	if !strings.Contains(html, "__init__") {
		t.Errorf("underscores lost in HTML: %s", html)
	}

	txt := MarkdownToText(md)
	if !strings.Contains(txt, "__init__") || strings.Contains(txt, `\_`) {
		t.Errorf("plain-text flavor wrong: %q", txt)
	}
}

func TestMarkdownToTableHTML(t *testing.T) {
	table := strings.Join([]string{
		"| Name | Count |",
		"| :--- | ---: |",
		"| Ann | 273 |",
	}, "\n")

	// Prose around the table is dropped — Slack rejects mixed pastes.
	got, dropped := MarkdownToTableHTML("A header line\n\n" + table + "\n\nA footer line")
	if !dropped {
		t.Error("expected dropped=true for prose+table input")
	}
	if strings.Contains(got, "<p>") || strings.Contains(got, "header") {
		t.Errorf("table-only HTML still contains prose:\n%s", got)
	}
	if !strings.Contains(got, "<table>") {
		t.Errorf("table-only HTML missing the table:\n%s", got)
	}

	// A bare table passes through unchanged.
	got, dropped = MarkdownToTableHTML(table)
	if dropped {
		t.Error("expected dropped=false for table-only input")
	}
	if got != MarkdownToHTML(table) {
		t.Errorf("table-only input diverged from MarkdownToHTML:\n%s", got)
	}

	// No table at all: fall back to the full rendering, never an empty flavor.
	got, dropped = MarkdownToTableHTML("just some text")
	if dropped {
		t.Error("expected dropped=false for prose-only input")
	}
	if !strings.Contains(got, "<p>just some text</p>") {
		t.Errorf("prose-only input lost its content:\n%s", got)
	}
}

func TestInlineMarkdownToHTML(t *testing.T) {
	cases := map[string]string{
		"**bold**":   "<strong>bold</strong>",
		"*it*":       "<em>it</em>",
		"`code()`":   "<code>code()</code>",
		"a < b & c":  "a &lt; b &amp; c",
		`pipe \| in`: "pipe | in",
	}
	for in, want := range cases {
		if got := inlineMarkdownToHTML(in); !strings.Contains(got, want) {
			t.Errorf("inlineMarkdownToHTML(%q) = %q, want it to contain %q", in, got, want)
		}
	}
}

func TestMarkdownToTextIsTabSeparated(t *testing.T) {
	md := strings.Join([]string{
		"| Name | Count |",
		"| :--- | ---: |",
		"| **Ann** | 273 |",
	}, "\n")
	got := MarkdownToText(md)
	want := "Name\tCount\nAnn\t273"
	if got != want {
		t.Fatalf("MarkdownToText = %q, want %q", got, want)
	}
	if strings.Contains(got, "|") || strings.Contains(got, "*") || strings.Contains(got, "---") {
		t.Fatalf("plain fallback still looks like Markdown: %q", got)
	}
}

func TestEndToEndBoxToHTML(t *testing.T) {
	src := "┌──────┬───────┐\n│ Name │ Count │\n├──────┼───────┤\n│ Ann  │ 273   │\n└──────┴───────┘"
	html := MarkdownToHTML(Convert(src, DefaultOptions()))
	if !strings.Contains(html, "<table>") || !strings.Contains(html, `<td align="right" style="text-align:right">273</td>`) {
		t.Fatalf("box→HTML pipeline wrong:\n%s", html)
	}
}

func TestWrappedCellMerge(t *testing.T) {
	src := strings.Join([]string{
		"┌──────────┬───────────────┐",
		"│ Priority │    Action     │",
		"├──────────┼───────────────┤",
		"│ P0       │ Fix the login │",
		"│          │ then rerun    │",
		"├──────────┼───────────────┤",
		"│ P1       │ Single line   │",
		"└──────────┴───────────────┘",
	}, "\n")

	got := Convert(src, DefaultOptions())
	if !strings.Contains(got, "| P0 | Fix the login then rerun |") {
		t.Fatalf("wrapped cell not merged:\n%s", got)
	}
	if strings.Contains(got, "|  | then rerun |") {
		t.Fatalf("continuation leaked as its own row:\n%s", got)
	}
	if !strings.Contains(got, "| P1 | Single line |") {
		t.Fatalf("non-wrapped row mangled:\n%s", got)
	}

	// --no-merge keeps the continuation as a separate row.
	raw := Convert(src, Options{Align: AlignAuto, Passthrough: true, NoMerge: true})
	if !strings.Contains(raw, "|  | then rerun |") {
		t.Fatalf("--no-merge should preserve continuation row:\n%s", raw)
	}
}

func TestFullyRuledCenteredID(t *testing.T) {
	// The id column is vertically centered, so its value lands on the *middle*
	// physical line. A fully ruled table must fold by rule-group, not by
	// empty-first-column, or the id would split into its own row.
	src := strings.Join([]string{
		"┌─────┬─────────────────┐",
		"│  #  │     Detail      │",
		"├─────┼─────────────────┤",
		"│     │ first fragment  │",
		"│ 1   │ second fragment │",
		"│     │ third fragment  │",
		"├─────┼─────────────────┤",
		"│ 2   │ lone row        │",
		"└─────┴─────────────────┘",
	}, "\n")

	got := Convert(src, DefaultOptions())
	if !strings.Contains(got, "| 1 | first fragment second fragment third fragment |") {
		t.Fatalf("centered id row not folded correctly:\n%s", got)
	}
	if !strings.Contains(got, "| 2 | lone row |") {
		t.Fatalf("second row wrong:\n%s", got)
	}
	if strings.Contains(got, "|  | first fragment |") {
		t.Fatalf("fragment leaked as its own row:\n%s", got)
	}
}

func TestEmptyInput(t *testing.T) {
	if got := Convert("", DefaultOptions()); got != "" {
		t.Errorf("empty input should produce empty output, got %q", got)
	}
	if got := Convert("just prose, no table", DefaultOptions()); got != "just prose, no table" {
		t.Errorf("prose-only changed: %q", got)
	}
}
