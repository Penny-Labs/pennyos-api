package finance

import (
	"encoding/hex"
	"net/http"
	"strings"
)

// Alert text is rebuilt from the user's current records. Only fingerprints of
// the occurrences they put aside are retained, scoped like a personal plan.
type alertState struct {
	Version int               `json:"version"`
	Hidden  map[string]string `json:"hidden"`
}

func (s *scope) alertState() (alertState, error) {
	state := alertState{Hidden: map[string]string{}}
	var err error
	state.Version, err = s.planSection("alerts/"+s.user, &state.Hidden)
	return state, err
}

func getAlertState(s *scope, _ *http.Request) (any, error) { return s.alertState() }

func saveAlertState(s *scope, r *http.Request) (any, error) {
	next, err := read[alertState](r)
	if err != nil || next.Hidden == nil {
		return nil, invalid("invalid_request")
	}
	current, err := s.alertState()
	if err != nil {
		return nil, err
	}
	if next.Version != current.Version {
		return nil, conflict
	}
	// A blank date dismisses a single occurrence until explicitly restored.
	for key, until := range next.Hidden {
		if len(key) != 64 || key != strings.ToLower(key) || until != "" && !validDate(until) {
			return nil, invalid("invalid_request")
		}
		if _, err := hex.DecodeString(key); err != nil {
			return nil, invalid("invalid_request")
		}
		if until != "" && until <= s.today {
			delete(next.Hidden, key)
		}
	}
	if err = s.storeSection("alerts/"+s.user, next.Hidden); err != nil {
		return nil, err
	}
	next.Version++
	return next, nil
}
