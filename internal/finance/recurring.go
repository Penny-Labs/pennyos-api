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
	AccountID   string       `json:"accountId"`
	Name        string       `json:"name"`
	Match       string       `json:"match"`
	Currency    string       `json:"currency"`
	Kind        string       `json:"kind"`
	Frequency   string       `json:"frequency"`
	TrackedOnly bool         `json:"trackedOnly,omitempty"`
	TrackedBy   []string     `json:"trackedBy,omitempty"`
	History     []occurrence `json:"history"`
}

// Strip only obvious trailing statement references. Preserve location,
// service and plan names so unrelated purchases need not look recurring.
var trailingReference = regexp.MustCompile(`(?i)\s+(?:(?:ref(?:erence)?|order|txn)[: #]*[a-z0-9-]{5,}|#[0-9]{5,}|[0-9]{2}/[0-9]{2}(?:/[0-9]{2,4})?)$`)

func seriesName(description string) string {
	return strings.ToLower(strings.Join(strings.Fields(trailingReference.ReplaceAllString(description, "")), " "))
}

type recurringKey struct {
	account, match string
	income         bool
}

func (e transaction) recurringKey() (recurringKey, bool) {
	if e.ignored() || e.Details.Pending || e.Entry.Amount == "0.00" || e.Split.allIgnored() || (e.Split != nil && e.Split.NeedsReview) {
		return recurringKey{}, false
	}
	income := !strings.HasPrefix(e.Entry.Amount, "-")
	switch e.Entry.Kind {
	case "expense", "loan_payment":
		if income {
			return recurringKey{}, false
		}
	case "income":
		if !income {
			return recurringKey{}, false
		}
	case "unclassified":
	default:
		return recurringKey{}, false
	}
	k := recurringKey{e.AccountID, seriesName(e.Entry.Description), income}
	return k, k.match != ""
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
	for _, key := range []string{"tracked", "suggestions"} {
		if values, ok := s.query[key]; ok && (len(values) != 1 || (values[0] != "true" && values[0] != "false")) {
			return nil, invalid("invalid_selection")
		}
	}
	suggest := s.query.Get("suggestions") != "false"
	tracked := map[recurringKey][]recurringItem{}
	linked := map[string]bool{}
	if s.query.Get("tracked") == "true" {
		plan, err := s.schedule()
		if err != nil {
			return nil, err
		}
		for _, item := range plan.Items {
			if item.AccountID == "" || item.Status == "dismissed" {
				continue
			}
			match := cmp.Or(item.Match, seriesName(item.Name))
			k := recurringKey{item.AccountID, match, item.Kind == "income"}
			tracked[k] = append(tracked[k], item)
			linked[item.AccountID] = true
		}
	}
	results := []recurringSeries{}
	if !suggest && len(linked) == 0 {
		return results, nil
	}
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, a := range accounts {
		if a.Included && a.Capabilities.Activity && (suggest || linked[a.ID]) {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return results, nil
	}
	today, _ := time.Parse(time.DateOnly, s.today)
	rows, err := s.activityRows(ids, today.AddDate(-3, 0, 0).Format(time.DateOnly), s.today, activityFilter{})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	series := map[recurringKey]*recurringSeries{}
	for rows.Next() {
		e, err := scanTransaction(rows)
		if err != nil {
			return nil, err
		}
		k, ok := e.recurringKey()
		if !ok || (!suggest && len(tracked[k]) == 0) {
			continue
		}
		item := series[k]
		if item == nil {
			kind := "bill"
			if k.income {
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
	for key, item := range series {
		for _, match := range tracked[key] {
			item.TrackedBy = append(item.TrackedBy, match.ID)
		}
		item.Frequency = cadence(item.History)
		if item.Frequency == "" {
			if len(item.TrackedBy) == 0 {
				continue
			}
			// A deliberate choice can be tracked before there is enough
			// history to infer an interval. Never suggest it to the user.
			item.TrackedOnly = true
			item.Frequency = tracked[key][0].Frequency
		}
		results = append(results, *item)
	}
	slices.SortFunc(results, func(a, b recurringSeries) int {
		return cmp.Or(strings.Compare(b.History[0].Date, a.History[0].Date), strings.Compare(a.Match, b.Match), strings.Compare(a.AccountID, b.AccountID))
	})
	return results, nil
}
