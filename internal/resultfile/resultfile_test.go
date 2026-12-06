package resultfile

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func sample() Report {
	done := time.Date(2026, 12, 7, 0, 9, 32, 0, time.UTC)
	return Report{
		JobID:       "1ff36e00-f3c5-43a0-8f15-a1598a487b67",
		Name:        `Report (Q4) \ "draft" <b>&`,
		Type:        "text_processing",
		CompletedAt: &done,
		Result:      []byte(`{"characters":13,"lines":1,"words":3}`),
	}
}

func TestParseFormat(t *testing.T) {
	cases := map[string]Format{"": JSON, "json": JSON, "TXT": Text, "text": Text,
		"pdf": PDF, "doc": DOCX, "docx": DOCX, "word": DOCX}
	for in, want := range cases {
		if got, err := ParseFormat(in); err != nil || got != want {
			t.Errorf("ParseFormat(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseFormat("xls"); err == nil {
		t.Error("xls should be rejected")
	}
}

func TestLinesOrderTextCounts(t *testing.T) {
	var got []string
	for _, l := range sample().Lines() {
		got = append(got, l.Text)
	}
	joined := strings.Join(got, "\n")
	// words, lines, characters: the order people read them, not alphabetical.
	if !strings.Contains(joined, "Words: 3\nLines: 1\nCharacters: 13") {
		t.Errorf("counts out of order:\n%s", joined)
	}
	if !strings.Contains(joined, "Completed: 7 Dec 2026, 00:09 (UTC+00:00)") {
		t.Errorf("missing completed time:\n%s", joined)
	}
}

func TestGroupDigits(t *testing.T) {
	for in, want := range map[string]string{"0": "0", "999": "999", "1000": "1,000",
		"200000": "200,000", "1000000": "1,000,000", "1.5": "1.5", "-1000": "-1000"} {
		if got := groupDigits(in); got != want {
			t.Errorf("groupDigits(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLinesFallBackToJSON(t *testing.T) {
	r := sample()
	r.Result = []byte(`{"rows":[[1,2],[3,4]]}`)
	var text []string
	for _, l := range r.Lines() {
		text = append(text, l.Text)
	}
	if !strings.Contains(strings.Join(text, "\n"), `"rows": [`) {
		t.Errorf("non-count result should be shown as indented JSON:\n%s", strings.Join(text, "\n"))
	}
}

func TestText(t *testing.T) {
	out, err := Render(Text, sample())
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"Telos job result\r\n================", "Words: 3\r\n", sample().Name} {
		if !strings.Contains(s, want) {
			t.Errorf("text file missing %q:\n%s", want, s)
		}
	}
}

// TestPDFStructure checks the file starts and ends like a PDF and that every
// xref offset points at the object it names: the part viewers are picky about.
func TestPDFStructure(t *testing.T) {
	out, err := Render(PDF, sample())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-1.4")) || !bytes.HasSuffix(out, []byte("%%EOF\n")) {
		t.Fatal("not a PDF")
	}
	m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(out)
	if m == nil {
		t.Fatal("no startxref")
	}
	xref, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(out[xref:], []byte("xref\n")) {
		t.Fatalf("startxref %d does not point at xref", xref)
	}
	entries := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(out[xref:], -1)
	for i, e := range entries {
		off, _ := strconv.Atoi(string(e[1]))
		want := strconv.Itoa(i+1) + " 0 obj"
		if !bytes.HasPrefix(out[off:], []byte(want)) {
			t.Errorf("xref entry %d -> %q, want %q", i+1, out[off:off+10], want)
		}
	}
	// Brackets and backslashes in the name must be escaped.
	if !bytes.Contains(out, []byte(`Report \(Q4\) \\ "draft"`)) {
		t.Error("PDF string not escaped")
	}
}

func TestPDFManyPages(t *testing.T) {
	r := sample()
	r.Result = []byte(`{"items":[` + strings.Repeat(`"x",`, 200) + `"x"]}`)
	out, _ := Render(PDF, r)
	if n := bytes.Count(out, []byte("/Type /Page ")); n < 2 {
		t.Errorf("a long result should take several pages, got %d", n)
	}
}

func TestWrap(t *testing.T) {
	got := wrap("aaa bbb ccc ddd", 8)
	if strings.Join(got, "|") != "aaa bbb|ccc ddd" {
		t.Errorf("wrap = %q", got)
	}
	if got := wrap("", 8); len(got) != 1 || got[0] != "" {
		t.Errorf("empty line should stay one line, got %q", got)
	}
}

// TestDOCX opens the zip and parses document.xml, as Word would.
func TestDOCX(t *testing.T) {
	out, err := Render(DOCX, sample())
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]*zip.File{}
	for _, f := range zr.File {
		names[f.Name] = f
	}
	for _, n := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"} {
		if names[n] == nil {
			t.Fatalf("docx missing %s", n)
		}
	}
	rc, _ := names["word/document.xml"].Open()
	body, _ := io.ReadAll(rc)
	rc.Close()

	// Well-formed XML, and the awkward name comes back out unchanged.
	dec := xml.NewDecoder(bytes.NewReader(body))
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("document.xml is not valid XML: %v", err)
		}
		if cd, ok := tok.(xml.CharData); ok {
			text.Write(cd)
		}
	}
	if !strings.Contains(text.String(), sample().Name) || !strings.Contains(text.String(), "Words: 3") {
		t.Errorf("docx text = %q", text.String())
	}
}
