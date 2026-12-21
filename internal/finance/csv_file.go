package finance

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

const csvHeader = "external_id,date,description,amount,currency,kind,category,reference,basis"

// Line numbers refer to physical lines in the original file. The first line
// includes the header when present. Zero means auto-start or read to the end.
type csvFormat struct {
	Delimiter string `json:"delimiter"`
	Quote     string `json:"quote"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
	Header    string `json:"header"`
}

type csvColumn struct {
	Label   string `json:"label"`
	Example string `json:"example"`
}

type csvRecord struct {
	line    int
	fields  []string
	problem string
}

func (r csvRecord) cell(column int) string {
	if column < 1 || column > len(r.fields) {
		return ""
	}
	return r.fields[column-1]
}

func separator(s string) bool {
	return utf8.RuneCountInString(s) == 1 && !strings.ContainsAny(s, "\"\r\n\x00\ufffd")
}

func csvReader(data, delimiter string) *csv.Reader {
	r := csv.NewReader(strings.NewReader(data))
	r.Comma, _ = utf8.DecodeRuneInString(delimiter)
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = strings.TrimSpace(delimiter) != "" && strings.Contains(data, delimiter+" \"")
	return r
}

// Probe individual lines so an institution's title or other non-tabular
// preamble cannot break CSV quoting in the transaction section. Use the real
// CSV reader on the chosen range, including records spanning multiple lines.
func detectLayout(lines []string, delimiter string) (string, int) {
	delimiters := []string{",", ";", "\t", "|", "^", "~", ":"}
	if delimiter != "" {
		delimiters = []string{delimiter}
	}
	best, offset := 0, 0
	for _, delim := range delimiters {
		widths := map[int]int{}
		score, header := 0, 0
		dataBeforeHeader := false
		for i, line := range lines {
			if !strings.Contains(line, delim) {
				continue
			}
			fields, err := csvReader(line, delim).Read()
			if err != nil || len(fields) < 2 {
				continue
			}
			widths[len(fields)]++
			score = max(score, widths[len(fields)]*10+min(len(fields), 10))
			if header == 0 {
				if hasStatementHeader(fields) {
					header = i + 1
				} else if looksLikeData(fields) {
					dataBeforeHeader = true
				}
			}
		}
		if header > 0 {
			score += 1000
		}
		if score > best {
			best, delimiter, offset = score, delim, 0
			if header > 0 && !dataBeforeHeader {
				offset = header - 1
			}
		}
	}
	if delimiter == "" {
		delimiter = ","
	}
	return delimiter, offset
}

// encoding/csv handles escaped quotes and physical line numbers. Swap an
// alternate quote with double quotes on the way in and undo it on each cell.
func quoteSwap(quote string) *strings.Replacer {
	if quote == "none" {
		quote = "\x00" // input NULs are rejected before parsing
	}
	return strings.NewReplacer(quote, `"`, `"`, quote)
}

// A table can be read several times. Infer a single mapping for the whole
// statement before emitting rows, even if the decisive value is near the end.
type csvTable struct {
	*csvInspection
	open func() io.Reader
	swap *strings.Replacer
	trim bool
}

// Normalize CR, LF and CRLF even when the two bytes arrive in different parts.
type newlines struct {
	io.Reader
	afterCR bool
}

func (n *newlines) Read(p []byte) (int, error) {
	size, err := n.Reader.Read(p)
	out := 0
	for _, b := range p[:size] {
		skip := n.afterCR && b == '\n'
		n.afterCR = b == '\r'
		if skip {
			continue
		}
		if n.afterCR {
			b = '\n'
		}
		p[out] = b
		out++
	}
	return out, err
}

// Apply the physical line range before CSV quoting. In particular, an
// unmatched quote in a title or footer must not swallow the transaction table.
type csvLines struct {
	source  *bufio.Reader
	format  csvFormat
	swap    *strings.Replacer
	line    int
	pending string
}

func (t *csvTable) lines() *csvLines {
	return &csvLines{source: bufio.NewReader(&newlines{Reader: t.open()}), format: t.Format, swap: t.swap}
}

func (l *csvLines) next() (string, error) {
	for l.format.LastLine == 0 || l.line < l.format.LastLine {
		line, err := l.source.ReadString('\n')
		if err == io.EOF && line == "" && (l.line < l.format.LastLine || l.line < l.format.FirstLine) {
			return "", &csvIssue{1, "Choose a valid range of lines in the file."}
		}
		if err != nil && (err != io.EOF || line == "") {
			return "", err
		}
		l.line++
		if l.line < l.format.FirstLine {
			continue
		}
		if l.line == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if !utf8.ValidString(line) || strings.ContainsRune(line, 0) {
			return "", &csvIssue{l.line, "Choose the file encoding or save as UTF-8 text without null characters."}
		}
		if l.swap != nil {
			line = l.swap.Replace(line)
		}
		return line, nil
	}
	return "", io.EOF
}

func (l *csvLines) Read(p []byte) (int, error) {
	if l.pending == "" {
		line, err := l.next()
		if err != nil {
			return 0, err
		}
		l.pending = line
	}
	n := copy(p, l.pending)
	l.pending = l.pending[n:]
	return n, nil
}

func (t *csvTable) detect() error {
	f := &t.Format
	if f.Quote == "" {
		f.Quote = "\""
	}
	if f.Quote != "\"" && f.Quote != "'" && f.Quote != "none" {
		return &csvIssue{1, "Choose double quotes, single quotes or no quoting."}
	}
	if f.Delimiter != "" && (!separator(f.Delimiter) || f.Delimiter == f.Quote) {
		return &csvIssue{1, "Use a single separator different from the quote character."}
	}
	if f.Header != "" && f.Header != "present" && f.Header != "absent" {
		return &csvIssue{1, "Choose whether the first line contains column names."}
	}
	if f.FirstLine < 0 || f.LastLine < 0 || f.LastLine > 0 && f.LastLine < f.FirstLine {
		return &csvIssue{1, "Choose a valid range of lines in the file."}
	}
	if f.Quote != "\"" {
		t.swap = quoteSwap(f.Quote)
	}
	lines := t.lines()
	start := max(f.FirstLine, 1)
	var sample []string
	for len(sample) < 40 {
		line, err := lines.next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if lines.line == max(f.FirstLine, 1) {
			if s := strings.TrimSpace(line); len(s) > 4 && strings.EqualFold(s[:4], "sep=") && separator(s[4:]) {
				if f.Delimiter == "" {
					f.Delimiter = s[4:]
				}
				start++
				continue
			}
		}
		sample = append(sample, strings.TrimSuffix(line, "\n"))
	}
	delimiter, offset := detectLayout(sample, f.Delimiter)
	f.Delimiter = delimiter
	if f.FirstLine == 0 && f.Header != "absent" {
		start += offset
	}
	f.FirstLine = start
	for _, line := range sample {
		if strings.TrimSpace(delimiter) != "" && strings.Contains(line, delimiter+" \"") {
			t.trim = true
			break
		}
	}
	return nil
}

func (t *csvTable) scan(visit func(csvRecord) error) error {
	f := &t.Format
	reader := csv.NewReader(t.lines())
	reader.Comma, _ = utf8.DecodeRuneInString(f.Delimiter)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = t.trim
	first := true
	haveData := false
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parse *csv.ParseError
			if !errors.As(err, &parse) {
				return err
			}
			return visit(csvRecord{line: f.FirstLine + parse.Line - 1, problem: "Check the separator and quoting on this line."})
		}
		line, _ := reader.FieldPos(0)
		line += f.FirstLine - 1
		empty := true
		for i, value := range fields {
			if t.swap != nil {
				fields[i] = t.swap.Replace(value)
			}
			empty = empty && strings.TrimSpace(value) == ""
		}
		if empty {
			continue
		}
		if first {
			first = false
			if len(t.Columns) == 0 {
				if f.Header == "" {
					f.Header = "present"
					if looksLikeData(fields) && !hasStatementHeader(fields) {
						f.Header = "absent"
					}
				}
				t.Columns = make([]csvColumn, len(fields))
				if f.Header == "present" {
					t.Standard = f.Delimiter == "," && f.Quote == "\"" && line == 1 && slices.Equal(fields, strings.Split(csvHeader, ","))
					for i, label := range fields {
						t.Columns[i].Label = strings.TrimSpace(label)
					}
				}
			}
			if f.Header == "present" {
				continue
			}
		}
		haveData = true
		// Some exporters append an extra separator to every data record.
		// Drop only empty overflow cells. Never truncate a nonempty value.
		if !t.Standard {
			for len(fields) > len(t.Columns) && strings.TrimSpace(fields[len(fields)-1]) == "" {
				fields = fields[:len(fields)-1]
			}
			for len(fields) < len(t.Columns) && t.Columns[len(fields)].Label == "" && f.Header == "present" {
				fields = append(fields, "")
			}
		}
		row := csvRecord{line: line, fields: fields}
		if len(fields) != len(t.Columns) {
			row.problem = fmt.Sprintf("Expected %d columns. Check the separator and empty fields.", len(t.Columns))
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	if !haveData {
		return &csvIssue{f.FirstLine, "Select at least one transaction in the file."}
	}
	return nil
}

func (c *csvInspection) example(row csvRecord) {
	for i := range c.Columns {
		if c.Columns[i].Example == "" {
			c.Columns[i].Example = strings.Clone(strings.TrimSpace(row.cell(i + 1)))
		}
	}
}
