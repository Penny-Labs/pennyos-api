package finance

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Keep the calendar day on the statement, including for timestamps with an
// offset. Converting to UTC first can move a purchase to another day.
var (
	wordDate      = strings.NewReplacer(",", " ", "-", " ", "/", " ")
	statementTime = regexp.MustCompile(`(?i)[T ](?:[01]?\d|2[0-3]):[0-5]\d(?::[0-5]\d(?:[.,]\d+)?)?(?: ?[AP]M)?(?: ?(?:Z|UTC|[+-]\d{2}:?\d{2}))?$`)
	dateParts     = regexp.MustCompile(`^(\d{1,4})[-/. ](\d{1,2})[-/. ](\d{1,4})$`)
)

func statementDate(s, order string) string {
	s = strings.TrimSpace(s)
	if len(s) > 100 {
		return ""
	}
	switch order {
	case "excel", "unix", "unix_ms":
		value, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return ""
		}
		switch order {
		case "excel":
			// Excel's 1900 calendar includes a fictional February 29.
			if value < 61 || value > 2958465 {
				return ""
			}
			return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(value)).Format(time.DateOnly)
		case "unix_ms":
			return time.UnixMilli(value).UTC().Format(time.DateOnly)
		default:
			return time.Unix(value, 0).UTC().Format(time.DateOnly)
		}
	}
	s = statementTime.ReplaceAllString(s, "")
	if len(s) == 8 && digits(s) {
		if order == "mdy" || order == "dmy" {
			s = s[:2] + "-" + s[2:4] + "-" + s[4:]
		} else {
			s = s[:4] + "-" + s[4:6] + "-" + s[6:]
		}
	}
	parts := dateParts.FindStringSubmatch(s)
	if parts == nil {
		words := strings.Join(strings.Fields(wordDate.Replace(s)), " ")
		for _, layout := range []string{"2 Jan 2006", "Jan 2 2006", "2 January 2006", "January 2 2006", "2 Jan 06", "Jan 2 06"} {
			if d, err := time.Parse(layout, words); err == nil {
				return d.Format(time.DateOnly)
			}
		}
		return ""
	}
	year, month, day := parts[3], parts[1], parts[2]
	switch {
	case len(parts[1]) == 4 || order == "ymd":
		year, month, day = parts[1], parts[2], parts[3]
	case order == "dmy":
		month, day = day, month
	case order == "":
		// An order is only optional if both interpretations agree or only
		// one is valid. Use evidence across the whole file when available.
		a, b := calendarDate(year, month, day), calendarDate(year, day, month)
		if a != "" && b != "" && a != b {
			return ""
		}
		return cmp.Or(a, b)
	}
	return calendarDate(year, month, day)
}

func calendarDate(y, m, d string) string {
	if (len(y) != 2 && len(y) != 4) || len(m) > 2 || len(d) > 2 {
		return ""
	}
	layout := "2006-1-2"
	if len(y) == 2 {
		layout = "06-1-2"
	}
	date, err := time.Parse(layout, y+"-"+m+"-"+d)
	if err != nil {
		return ""
	}
	return date.Format(time.DateOnly)
}

type dateEvidence struct {
	monthFirst, dayFirst bool
}

func (e *dateEvidence) observe(value string) {
	mdy, dmy := statementDate(value, "mdy"), statementDate(value, "dmy")
	e.monthFirst = e.monthFirst || mdy != "" && dmy == ""
	e.dayFirst = e.dayFirst || dmy != "" && mdy == ""
}

func (e dateEvidence) order(label string) string {
	key := csvKey(label)
	switch {
	case strings.Contains(key, "mmddyy"):
		return "mdy"
	case strings.Contains(key, "ddmmyy"):
		return "dmy"
	case strings.Contains(key, "yymmdd"):
		return "ymd"
	case e.dayFirst && !e.monthFirst:
		return "dmy"
	case e.monthFirst && !e.dayFirst:
		return "mdy"
	default:
		return ""
	}
}
