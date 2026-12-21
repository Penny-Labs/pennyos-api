package finance

// Keep the outcome even if the rule is renamed, paused or deleted. Neither
// the source revision nor a manual correction is a rule's scratch space.
type ruleResult struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
}

func (e entryData) classified(rule *ruleResult, correction *classification) classification {
	if correction != nil {
		return *correction
	}
	result := e.classification
	if rule != nil {
		if rule.Kind != "" {
			result.Kind = rule.Kind
		}
		if rule.Category != "" {
			result.Category = rule.Category
		}
	}
	return result
}
