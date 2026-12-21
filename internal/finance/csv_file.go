package finance

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	csvHeader  = "external_id,date,description,amount,currency,kind,category,reference,basis"
	maxRows    = 500
	maxCSV     = 512 * 1024
	maxColumns = 256
)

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
		for i, line := range lines[:min(len(lines), 40)] {
			if !strings.Contains(line, delim) {
				continue
			}
			fields, err := csvReader(line, delim).Read()
			if err != nil || len(fields) < 2 || len(fields) > maxColumns {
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

func (c *csvInspection) readRecords(data string) []csvRecord {
	fail := func(line int, message string) []csvRecord {
		return []csvRecord{{line: line, problem: message}}
	}
	if len(data) > maxCSV {
		return fail(1, "Use a file of at most 512 KiB.")
	}
	if !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return fail(1, "Choose the file encoding or save as UTF-8 text without null characters.")
	}
	f := &c.Format
	if f.Quote == "" {
		f.Quote = `"`
	}
	if f.Quote != `"` && f.Quote != "'" && f.Quote != "none" {
		return fail(1, "Choose double quotes, single quotes or no quoting.")
	}
	if f.Delimiter != "" && (!separator(f.Delimiter) || f.Delimiter == f.Quote) {
		return fail(1, "Use a single separator different from the quote character.")
	}
	if f.Header != "" && f.Header != "present" && f.Header != "absent" {
		return fail(1, "Choose whether the first line contains column names.")
	}
	data = strings.TrimPrefix(data, "\ufeff")
	data = strings.ReplaceAll(strings.ReplaceAll(data, "\r\n", "\n"), "\r", "\n")
	var swap *strings.Replacer
	if f.Quote != `"` {
		swap = quoteSwap(f.Quote)
		data = swap.Replace(data)
	}
	lines := strings.Split(data, "\n")
	if f.FirstLine < 0 || f.FirstLine > len(lines) || f.LastLine < 0 || f.LastLine > len(lines) || f.LastLine > 0 && f.LastLine < f.FirstLine {
		return fail(1, "Choose a valid range of lines in the file.")
	}
	if f.LastLine > 0 {
		lines = lines[:f.LastLine]
	}
	start := max(f.FirstLine, 1)
	if s := strings.TrimSpace(lines[start-1]); len(s) > 4 && strings.EqualFold(s[:4], "sep=") && separator(s[4:]) {
		if f.Delimiter == "" {
			f.Delimiter = s[4:]
		}
		start++
	}
	delimiter, offset := detectLayout(lines[start-1:], f.Delimiter)
	f.Delimiter = delimiter
	if f.FirstLine == 0 && f.Header != "absent" {
		start += offset
	}
	f.FirstLine = start
	reader := csvReader(strings.Join(lines[f.FirstLine-1:], "\n"), f.Delimiter)
	var rows []csvRecord
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parse *csv.ParseError
			line := f.FirstLine
			if errors.As(err, &parse) {
				line += parse.Line - 1
			}
			return append(rows, csvRecord{line: line, problem: "Check the separator and quoting on this line."})
		}
		line, _ := reader.FieldPos(0)
		line += f.FirstLine - 1
		if len(fields) > maxColumns {
			return fail(line, "Check the separator. Use at most 256 columns.")
		}
		empty := true
		for i, value := range fields {
			if swap != nil {
				fields[i] = swap.Replace(value)
			}
			empty = empty && strings.TrimSpace(value) == ""
		}
		if empty {
			continue
		}
		if len(c.Columns) == 0 {
			if f.Header == "" {
				f.Header = "present"
				if looksLikeData(fields) && !hasStatementHeader(fields) {
					f.Header = "absent"
				}
			}
			c.Columns = make([]csvColumn, len(fields))
			if f.Header == "present" {
				c.Standard = f.Delimiter == "," && f.Quote == "\"" && line == 1 && slices.Equal(fields, strings.Split(csvHeader, ","))
				for i, label := range fields {
					c.Columns[i].Label = strings.TrimSpace(label)
				}
				continue
			}
		}
		if len(rows) >= maxRows {
			return fail(line, "Choose a range of up to 500 transactions or split the file.")
		}
		// Some exporters append an extra separator to every data record.
		// Drop only empty overflow cells. Never truncate a nonempty value.
		if !c.Standard {
			for len(fields) > len(c.Columns) && strings.TrimSpace(fields[len(fields)-1]) == "" {
				fields = fields[:len(fields)-1]
			}
			for len(fields) < len(c.Columns) && c.Columns[len(fields)].Label == "" && f.Header == "present" {
				fields = append(fields, "")
			}
		}
		row := csvRecord{line: line, fields: fields}
		if len(fields) != len(c.Columns) {
			row.problem = fmt.Sprintf("Expected %d columns. Check the separator and empty fields.", len(c.Columns))
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return fail(f.FirstLine, "Select at least one transaction in the file.")
	}
	return rows
}

func (c *csvInspection) examples(records []csvRecord) {
	for i := range c.Columns {
		c.Columns[i].Example = ""
		for _, row := range records {
			if row.problem == "" {
				if value := strings.TrimSpace(row.cell(i + 1)); value != "" {
					c.Columns[i].Example = value
					break
				}
			}
		}
	}
}
