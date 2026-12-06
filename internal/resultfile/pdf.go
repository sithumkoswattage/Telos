package resultfile

import (
	"bytes"
	"fmt"
	"strings"
)

// A minimal PDF writer: A4 pages, the built-in Helvetica font, one line of
// text after another. Long lines are wrapped and the report continues on a
// new page when a page is full.

const (
	pageW, pageH    = 595, 842 // A4 in points
	margin          = 56
	bodySize        = 11
	headSize        = 16
	lineGap         = 16 // points from one body line to the next
	headGap         = 24
	maxCharsPerLine = 85 // Helvetica 11pt fits about this many on A4
)

// pdfLine is a line placed on a page.
type pdfLine struct {
	text string
	size int
	bold bool
	y    int
}

func renderPDF(r Report) []byte {
	// Lay the lines out on pages.
	var pages [][]pdfLine
	var page []pdfLine
	y := pageH - margin
	for _, l := range r.Lines() {
		size, gap := bodySize, lineGap
		if l.Heading {
			size, gap = headSize, headGap
		}
		for _, part := range wrap(l.Text, maxCharsPerLine) {
			if y-gap < margin {
				pages = append(pages, page)
				page, y = nil, pageH-margin
			}
			y -= gap
			page = append(page, pdfLine{text: part, size: size, bold: l.Heading, y: y})
		}
	}
	pages = append(pages, page)

	// Objects: 1 catalog, 2 page tree, 3 regular font, 4 bold font,
	// then a page and its content stream for every page.
	var objs []string
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 5+2*i)
	}
	objs = append(objs,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
	)
	for i, p := range pages {
		var s strings.Builder
		for _, l := range p {
			font := "F1"
			if l.bold {
				font = "F2"
			}
			fmt.Fprintf(&s, "BT /%s %d Tf %d %d Td (%s) Tj ET\n", font, l.size, margin, l.y, pdfString(l.text))
		}
		content := s.String()
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] "+
				"/Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
				pageW, pageH, 6+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		)
	}

	// Write the objects, remembering where each one starts for the xref table.
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// wrap splits text into lines of at most width characters, breaking at
// spaces where it can. An empty line stays one empty line.
func wrap(text string, width int) []string {
	runes := []rune(text)
	if len(runes) <= width {
		return []string{text}
	}
	var out []string
	for len(runes) > width {
		cut := width
		for i := width; i > width/2; i-- {
			if runes[i] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, string(runes[:cut]))
		runes = runes[cut:]
		if len(runes) > 0 && runes[0] == ' ' {
			runes = runes[1:]
		}
	}
	return append(out, string(runes))
}

// pdfString escapes text for a PDF literal string in WinAnsi encoding.
// Characters the built-in fonts cannot show become "?".
func pdfString(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '—':
			b.WriteString(`\227`) // em dash in WinAnsi
		case r >= 0x20 && r < 0x7f:
			b.WriteRune(r)
		case r >= 0xa0 && r <= 0xff:
			fmt.Fprintf(&b, "\\%03o", r) // Latin-1 letters such as é
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}
