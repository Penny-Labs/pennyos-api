package finance

func (s *scope) validateSelection() error {
	views := s.query.Get("views")
	if views != "" && views != "personal" {
		return disabled
	}
	return nil
}

func (s *scope) authorizeOwner(input accountInput) error {
	if input.Owner != "personal" || input.BusinessID != "" || input.Kind == "ownership" {
		return disabled
	}
	return nil
}

func (s *scope) selected(input accountInput) bool {
	return input.Owner == "personal" && input.Kind != "ownership"
}
