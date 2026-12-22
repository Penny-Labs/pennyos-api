package finance

import (
	"cmp"
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

type cashFlowInterval struct {
	From     string `json:"from"`
	Through  string `json:"through"`
	Income   string `json:"income"`
	Spending string `json:"spending"`
}

type cashFlowBucket struct {
	from, through    string
	income, spending decimal.Decimal
}

type cashFlowBuckets []cashFlowBucket

// Bound the overview by chart width, independent of the number of postings.
// Keep empty intervals and clip both edges to the selected UTC dates.
func newCashFlowBuckets(p period) cashFlowBuckets {
	start, _ := time.Parse(time.DateOnly, p.From)
	end, _ := time.Parse(time.DateOnly, p.Through)
	months := 12*(end.Year()-start.Year()) + int(end.Month()-start.Month()) + 1
	daily := start.AddDate(0, 0, 62).After(end)
	years := 1 + (end.Year()-start.Year())/60
	var buckets cashFlowBuckets
	for !start.After(end) {
		var next time.Time
		switch {
		case daily:
			next = start.AddDate(0, 0, 1)
		case months <= 60:
			next = start.AddDate(0, 1, 1-start.Day())
		default:
			next = time.Date(start.Year()+years, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		through := next.AddDate(0, 0, -1)
		if through.After(end) {
			through = end
		}
		buckets = append(buckets, cashFlowBucket{from: start.Format(time.DateOnly), through: through.Format(time.DateOnly)})
		start = next
	}
	return buckets
}

func (b cashFlowBuckets) add(date, treatment string, amount decimal.Decimal) {
	// The report query already restricts the stream to this inclusive range.
	i, _ := slices.BinarySearchFunc(b, date, func(bucket cashFlowBucket, date string) int {
		return cmp.Compare(bucket.through, date)
	})
	if treatment == "income" {
		b[i].income = b[i].income.Add(amount)
	} else {
		b[i].spending = b[i].spending.Add(amount)
	}
}

func (b cashFlowBuckets) history() []cashFlowInterval {
	if b == nil {
		return nil
	}
	result := make([]cashFlowInterval, len(b))
	for i, bucket := range b {
		result[i] = cashFlowInterval{bucket.from, bucket.through, bucket.income.StringFixed(2), bucket.spending.StringFixed(2)}
	}
	return result
}
