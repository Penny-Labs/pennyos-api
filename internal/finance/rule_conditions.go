package finance

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

// A group joins its terms with all or any. Leaves compare normalized
// source fields. A prior rule's result never changes which leaves match.
type ruleCondition struct {
	Mode          string          `json:"mode,omitempty"`
	Terms         []ruleCondition `json:"terms,omitempty"`
	Field         string          `json:"field,omitempty"`
	Operator      string          `json:"operator,omitempty"`
	Value         string          `json:"value,omitempty"`
	CaseSensitive bool            `json:"caseSensitive,omitempty"`
}

func (c *ruleCondition) normalize(depth int) error {
	if c.Mode != "" {
		if depth >= 5 || c.Mode != "all" && c.Mode != "any" || len(c.Terms) == 0 ||
			c.Field != "" || c.Operator != "" || c.Value != "" || c.CaseSensitive {
			return invalid("invalid_rule_conditions")
		}
		for i := range c.Terms {
			if err := c.Terms[i].normalize(depth + 1); err != nil {
				return err
			}
		}
		return nil
	}
	if depth == 0 || c.Terms != nil {
		return invalid("invalid_rule_conditions")
	}
	c.Value = strings.TrimSpace(c.Value)
	switch c.Field {
	case "description", "category", "kind", "reference", "externalId", "currency":
		if !slices.Contains([]string{"contains", "not_contains", "equals", "not_equals", "starts_with", "ends_with"}, c.Operator) ||
			!validText(c.Value, 240) {
			return invalid("invalid_rule_conditions")
		}
	case "amount", "date":
		if c.CaseSensitive || !slices.Contains([]string{"equals", "not_equals", "lt", "lte", "gt", "gte"}, c.Operator) {
			return invalid("invalid_rule_conditions")
		}
		if c.Field == "amount" {
			return normalizeCash(&c.Value, false)
		}
		if !validDate(c.Value) {
			return invalid("invalid_rule_conditions")
		}
	default:
		return invalid("invalid_rule_conditions")
	}
	return nil
}

func (c ruleCondition) matches(e entryData) bool {
	if c.Mode != "" {
		for _, term := range c.Terms {
			matched := term.matches(e)
			if c.Mode == "any" && matched {
				return true
			}
			if c.Mode == "all" && !matched {
				return false
			}
		}
		return c.Mode == "all"
	}
	var value string
	switch c.Field {
	case "description":
		value = e.Description
	case "category":
		value = e.Category
	case "kind":
		value = e.Kind
	case "reference":
		value = e.Reference
	case "externalId":
		value = e.ExternalID
	case "currency":
		value = e.Currency
	case "amount":
		return orderedMatch(c.Operator, decimal.RequireFromString(e.Amount).Abs().Cmp(decimal.RequireFromString(c.Value)))
	case "date":
		return orderedMatch(c.Operator, strings.Compare(e.Date, c.Value))
	default:
		return false
	}
	return literalMatch(c.Operator, value, c.Value, c.CaseSensitive)
}

func orderedMatch(operator string, order int) bool {
	switch operator {
	case "lt":
		return order < 0
	case "lte":
		return order <= 0
	case "gt":
		return order > 0
	case "gte":
		return order >= 0
	case "equals":
		return order == 0
	case "not_equals":
		return order != 0
	}
	return false
}

func literalMatch(operator, value, pattern string, exactCase bool) bool {
	if !exactCase {
		value, pattern = strings.ToLower(value), strings.ToLower(pattern)
	}
	switch operator {
	case "contains":
		return strings.Contains(value, pattern)
	case "not_contains":
		return !strings.Contains(value, pattern)
	case "starts_with":
		return strings.HasPrefix(value, pattern)
	case "ends_with":
		return strings.HasSuffix(value, pattern)
	case "equals":
		return value == pattern
	case "not_equals":
		return value != pattern
	}
	return false
}
