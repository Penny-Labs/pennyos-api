package finance

import (
	"cmp"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

type occurrence struct {
	Date    string `json:"date"`
	Amount  string `json:"amount"`
	EntryID string `json:"entryId"`
}

type recurringSeries struct {
	AccountID string       `json:"accountId"`
	Name      string       `json:"name"`
	Match     string       `json:"match"`
	Currency  string       `json:"currency"`
	Kind      string       `json:"kind"`
	Frequency string       `json:"frequency"`
	History   []occurrence `json:"history"`
}

// Strip only obvious trailing statement references. Preserve location,
// service and plan names so unrelated purchases need not look recurring.
var trailingReference = regexp.MustCompile(`(?i)\s+(?:(?:ref(?:erence)?|order|txn)[: #]*[a-z0-9-]{5,}|#[0-9]{5,}|[0-9]{2}/[0-9]{2}(?:/[0-9]{2,4})?)$`)

func seriesName(description string) string {
	return strings.ToLower(strings.Join(strings.Fields(trailingReference.ReplaceAllString(description, "")), " "))
}

func frequency(days int) string {
	switch {
	case days >= 6 && days <= 8:
		return "weekly"
	case days >= 12 && days <= 16:
		return "biweekly"
	case days >= 26 && days <= 35:
		return "monthly"
	case days >= 85 && days <= 97:
		return "quarterly"
	case days >= 175 && days <= 190:
		return "semiannual"
	case days >= 358 && days <= 373:
		return "annual"
	}
	return ""
}

func cadence(history []occurrence) string {
	if len(history) < 2 {
		return ""
	}
	previous, _ := time.Parse(time.DateOnly, history[0].Date)
	found := ""
	for index, item := range history[1:] {
		d, _ := time.Parse(time.DateOnly, item.Date)
		name := frequency(int(previous.Sub(d).Hours() / 24))
		if name == "" || (index > 0 && found != name) {
			return ""
		}
		found, previous = name, d
		// Require two matching intervals for common payments. A yearly
		// renewal can be recognized from two consecutive observations.
		if index == 1 || name == "annual" || name == "semiannual" {
			return name
		}
	}
	return ""
}

func recurringSuggestions(s *scope, _ *http.Request) (any, error) {
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, a := range accounts {
		if a.Included && a.Capabilities.Activity {
			ids = append(ids, a.ID)
		}
	}
	results := []recurringSeries{}
	if len(ids) == 0 {
		return results, nil
	}
	today, _ := time.Parse(time.DateOnly, s.today)
	rows, err := s.activityRows(ids, today.AddDate(-3, 0, 0).Format(time.DateOnly), s.today, nil, 0)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type key struct {
		account, match string
		income         bool
	}
	series := map[key]*recurringSeries{}
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		if e.Details.Ignored || e.Details.Pending || e.Entry.Amount == "0.00" {
			continue
		}
		income := !strings.HasPrefix(e.Entry.Amount, "-")
		switch e.Entry.Kind {
		case "expense", "loan_payment":
			if income {
				continue
			}
		case "income":
			if !income {
				continue
			}
		case "unclassified":
		default:
			continue
		}
		k := key{e.AccountID, seriesName(e.Entry.Description), income}
		item := series[k]
		if item == nil {
			kind := "bill"
			if income {
				kind = "income"
			} else if strings.Contains(strings.ToLower(e.Entry.Category), "subscription") {
				kind = "subscription"
			}
			item = &recurringSeries{AccountID: e.AccountID, Name: e.Entry.Description, Match: k.match, Kind: kind, Currency: e.Entry.Currency}
			series[k] = item
		}
		// The cursor is newest first. Never accumulate an entire ledger.
		if len(item.History) < 6 {
			item.History = append(item.History, occurrence{Date: e.Entry.Date, Amount: strings.TrimPrefix(e.Entry.Amount, "-"), EntryID: e.ID})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, item := range series {
		if item.Frequency = cadence(item.History); item.Frequency != "" {
			results = append(results, *item)
		}
	}
	slices.SortFunc(results, func(a, b recurringSeries) int {
		return cmp.Or(strings.Compare(b.History[0].Date, a.History[0].Date), strings.Compare(a.Match, b.Match), strings.Compare(a.AccountID, b.AccountID))
	})
	return results, nil
}
