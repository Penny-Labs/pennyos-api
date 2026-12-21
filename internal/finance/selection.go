package finance

import (
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

type businessInput struct {
	Name             string  `json:"name"`
	OwnershipPercent *string `json:"ownershipPercent"`
}

type business struct {
	ID string `json:"id"`
	businessInput
}

func (s *scope) validateSelection() error {
	s.views = map[string]bool{}
	if s.business {
		if err := s.loadBusinesses(); err != nil {
			return err
		}
	}
	raw := s.query.Get("views")
	if raw == "" {
		raw = "personal"
	}
	for _, view := range strings.Split(raw, ",") {
		switch view {
		case "personal":
		case "household":
			if !s.household {
				return disabled
			}
		default:
			if !s.business {
				return disabled
			}
			if !s.hasBusiness(view) {
				return missing
			}
		}
		s.views[view] = true
	}
	return nil
}

func (s *scope) hasBusiness(id string) bool {
	return slices.ContainsFunc(s.businesses, func(b business) bool { return b.ID == id })
}

func (s *scope) authorizeOwner(input accountInput) error {
	if input.Kind == "ownership" && input.Owner != "personal" {
		return invalid("invalid_owner")
	}
	if input.Owner == "business" || input.Kind == "ownership" {
		if !s.business {
			return disabled
		}
		if !s.hasBusiness(input.BusinessID) {
			return missing
		}
		return nil
	}
	if input.BusinessID != "" {
		return invalid("invalid_owner")
	}
	switch input.Owner {
	case "personal":
		return nil
	case "joint", "household":
		if !s.household {
			return disabled
		}
		return nil
	default:
		return invalid("invalid_owner")
	}
}

func (s *scope) selected(input accountInput) bool {
	switch input.Owner {
	case "personal":
		return s.views["personal"] && (input.Kind != "ownership" || s.hasBusiness(input.BusinessID))
	case "joint":
		return s.household && (s.views["personal"] || s.views["household"])
	case "household":
		return s.household && s.views["household"]
	case "business":
		return s.business && s.views[input.BusinessID]
	default:
		return false
	}
}

func (s *scope) loadBusinesses() error {
	rows, err := s.tx.Query(s.ctx, `SELECT id::text,name,ownership_percent::text FROM pennyos.businesses
        WHERE workspace_id=$1::uuid AND mode=$2 ORDER BY lower(name),id`, s.workspace, s.mode)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.businesses = []business{}
	for rows.Next() {
		var b business
		if err := rows.Scan(&b.ID, &b.Name, &b.OwnershipPercent); err != nil {
			return err
		}
		s.businesses = append(s.businesses, b)
	}
	return rows.Err()
}

func listBusinesses(s *scope, _ *http.Request) (any, error) {
	if !s.business {
		return nil, disabled
	}
	return s.businesses, nil
}

var percentPattern = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,4})?$`)

func businessDetails(r *http.Request) (businessInput, error) {
	input, err := read[businessInput](r)
	if err != nil {
		return input, err
	}
	input.Name = strings.TrimSpace(input.Name)
	if !validText(input.Name, 100) {
		return input, invalid("invalid_name")
	}
	if p := input.OwnershipPercent; p != nil {
		if !percentPattern.MatchString(*p) || decimal.RequireFromString(*p).GreaterThan(decimal.NewFromInt(100)) {
			return input, invalid("invalid_ownership")
		}
	}
	return input, nil
}

func createBusiness(s *scope, r *http.Request) (any, error) {
	if !s.business {
		return nil, disabled
	}
	input, err := businessDetails(r)
	if err != nil {
		return nil, err
	}
	var result business
	err = s.tx.QueryRow(s.ctx, `INSERT INTO pennyos.businesses(workspace_id,mode,name,ownership_percent)
        VALUES($1::uuid,$2,$3,$4::text::numeric) RETURNING id::text,name,ownership_percent::text`,
		s.workspace, s.mode, input.Name, input.OwnershipPercent).Scan(&result.ID, &result.Name, &result.OwnershipPercent)
	return result, err
}

func editBusiness(s *scope, r *http.Request) (any, error) {
	if !s.business {
		return nil, disabled
	}
	id := chi.URLParam(r, "businessId")
	if !s.hasBusiness(id) {
		return nil, missing
	}
	input, err := businessDetails(r)
	if err != nil {
		return nil, err
	}
	var result business
	err = s.tx.QueryRow(s.ctx, `UPDATE pennyos.businesses SET name=$1,ownership_percent=$2::text::numeric
        WHERE workspace_id=$3::uuid AND mode=$4 AND id=$5::uuid RETURNING id::text,name,ownership_percent::text`,
		input.Name, input.OwnershipPercent, s.workspace, s.mode, id).Scan(&result.ID, &result.Name, &result.OwnershipPercent)
	return result, err
}
