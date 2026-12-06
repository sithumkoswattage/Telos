// Package resultfile turns a finished job's result into a file to download
// (TEL-43): plain text, PDF or Word (.docx). JSON needs no help: the API
// sends the result as it is.
//
// Only the Go standard library is used. The PDF and .docx writers are small
// on purpose: one font, plain paragraphs, nothing else.
package resultfile

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Format is one of the download formats.
type Format string

const (
	JSON Format = "json"
	Text Format = "txt"
	PDF  Format = "pdf"
	DOCX Format = "docx"
)

// ParseFormat reads the ?format= value. Empty means JSON, and "doc" is
// accepted as Word. Anything else is an error.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "json":
		return JSON, nil
	case "txt", "text":
		return Text, nil
	case "pdf":
		return PDF, nil
	case "docx", "doc", "word":
		return DOCX, nil
	}
	return "", fmt.Errorf("format must be json, txt, pdf or docx")
}

// ContentType is the MIME type to send for the format.
func (f Format) ContentType() string {
	switch f {
	case Text:
		return "text/plain; charset=utf-8"
	case PDF:
		return "application/pdf"
	case DOCX:
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	return "application/json"
}

// Ext is the file extension, without the dot.
func (f Format) Ext() string { return string(f) }

// Report is what goes into the file.
type Report struct {
	JobID       string
	Name        string
	Type        string
	CompletedAt *time.Time
	Result      json.RawMessage
}

// Line is one line of the report: a heading or ordinary text.
type Line struct {
	Text    string
	Heading bool
}

// Lines lays the report out once, so every format says the same thing.
func (r Report) Lines() []Line {
	name := r.Name
	if name == "" {
		name = "Job"
	}
	completed := "—"
	if r.CompletedAt != nil {
		completed = r.CompletedAt.Format("2 Jan 2006, 15:04 (UTC-07:00)")
	}
	lines := []Line{
		{Text: "Telos job result", Heading: true},
		{Text: "Job: " + name},
		{Text: "Job ID: " + r.JobID},
		{Text: "Type: " + r.Type},
		{Text: "Completed: " + completed},
		{Text: ""},
		{Text: "Result", Heading: true},
	}
	return append(lines, resultLines(r.Result)...)
}

// Count is one number of a result, ready to show: {"Words", "200,000"}.
type Count struct {
	Label string
	Value string
}

// Counts reads a result made only of numbers (a text job's words, lines and
// characters) in a fixed, readable order. ok is false for any other kind of
// result; show Pretty(raw) instead.
func Counts(raw json.RawMessage) (counts []Count, ok bool) {
	var nums map[string]json.Number
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&nums); err != nil || len(nums) == 0 {
		return nil, false
	}
	order := map[string]int{"words": 0, "lines": 1, "characters": 2}
	keys := make([]string, 0, len(nums))
	for k := range nums {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		oi, iok := order[keys[i]]
		oj, jok := order[keys[j]]
		if iok != jok {
			return iok
		}
		if iok {
			return oi < oj
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		counts = append(counts, Count{Label: capitalise(k), Value: groupDigits(nums[k].String())})
	}
	return counts, true
}

// Pretty is the result as indented JSON.
func Pretty(raw json.RawMessage) string {
	pretty, err := json.MarshalIndent(json.RawMessage(raw), "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(pretty)
}

// resultLines shows a text job's counts and falls back to indented JSON for
// any other kind of result.
func resultLines(raw json.RawMessage) []Line {
	if counts, ok := Counts(raw); ok {
		out := make([]Line, 0, len(counts))
		for _, c := range counts {
			out = append(out, Line{Text: c.Label + ": " + c.Value})
		}
		return out
	}
	var out []Line
	for _, l := range strings.Split(Pretty(raw), "\n") {
		out = append(out, Line{Text: l})
	}
	return out
}

// groupDigits writes a whole number with thousands separators:
// "1000000" -> "1,000,000". Anything else (decimals, signs) is left alone.
func groupDigits(s string) string {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return s
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// Render builds the file in the given format. JSON is not handled here.
func Render(f Format, r Report) ([]byte, error) {
	switch f {
	case Text:
		return renderText(r), nil
	case PDF:
		return renderPDF(r), nil
	case DOCX:
		return renderDOCX(r)
	}
	return nil, fmt.Errorf("resultfile: cannot render %q", f)
}

func renderText(r Report) []byte {
	var b strings.Builder
	for _, l := range r.Lines() {
		b.WriteString(l.Text)
		b.WriteString("\r\n") // CRLF so Notepad on older Windows shows lines too
		if l.Heading {
			b.WriteString(strings.Repeat("=", len([]rune(l.Text))))
			b.WriteString("\r\n")
		}
	}
	return []byte(b.String())
}
