package finance

import (
	"net/http"
	"strings"
)

// Each observation refers to a reported score, not an estimate calculated
// from a user's accounts. Different providers and models are separate series.
type creditScore struct {
	Date   string `json:"date"`
	Source string `json:"source"`
	Model  string `json:"model"`
	Score  int    `json:"score"`
}

type creditData struct {
	Scores        []creditScore `json:"scores"`
	ReviewOn      string        `json:"reviewOn"`
	DropThreshold int           `json:"dropThreshold"`
}
type creditHistory struct {
	Version int `json:"version"`
	creditData
}

func (s *scope) credit() (creditHistory, error) {
	h := creditHistory{creditData: creditData{Scores: []creditScore{}}}
	if len(s.views) != 1 || !s.views["personal"] {
		return h, invalid("personal_only")
	}
	var err error
	h.Version, err = s.planSection("credit/"+s.user, &h.creditData)
	return h, err
}

func getCredit(s *scope, _ *http.Request) (any, error) { return s.credit() }

func saveCredit(s *scope, r *http.Request) (any, error) {
	current, err := s.credit()
	if err != nil {
		return nil, err
	}
	next, err := read[creditHistory](r)
	if err != nil {
		return nil, err
	}
	if next.Version != current.Version {
		return nil, conflict
	}
	if next.Scores == nil || next.DropThreshold < 0 || next.DropThreshold > 9999 || (next.ReviewOn != "" && !validDate(next.ReviewOn)) {
		return nil, invalid("invalid_credit_history")
	}
	seen := make(map[[3]string]bool)
	for i := range next.Scores {
		point := &next.Scores[i]
		point.Source = strings.TrimSpace(point.Source)
		point.Model = strings.TrimSpace(point.Model)
		if !validText(point.Source, 80) || !validText(point.Model, 80) || !validDate(point.Date) || point.Date > s.today || point.Score < 1 || point.Score > 9999 {
			return nil, invalid("invalid_credit_history")
		}
		key := [3]string{strings.ToLower(point.Source), strings.ToLower(point.Model), point.Date}
		if seen[key] {
			return nil, invalid("duplicate_score")
		}
		seen[key] = true
	}
	if err = s.storeSection("credit/"+s.user, next.creditData); err != nil {
		return nil, err
	}
	next.Version++
	return next, nil
}
