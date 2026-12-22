package finance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

type savedMapping struct {
	Name      string     `json:"name"`
	ColumnKey string     `json:"columnKey"`
	Mapping   csvMapping `json:"mapping"`
}

type savedMappings struct {
	Version int            `json:"version"`
	Items   []savedMapping `json:"items"`
}

// Compare the ordered labels, including duplicate or blank headers. A file
// with no header can only be matched by its width. Examples never enter the key.
func (info csvInspection) columnKey() string {
	if len(info.Columns) == 0 {
		return ""
	}
	fields := []string{info.Format.Header}
	for _, col := range info.Columns {
		fields = append(fields, strings.ToLower(strings.TrimSpace(col.Label)))
	}
	data, _ := json.Marshal(fields)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *scope) mappings(r *http.Request) (*account, string, savedMappings, error) {
	list := savedMappings{Items: []savedMapping{}}
	a, err := s.activityAccount(r)
	if err != nil {
		return nil, "", list, err
	}
	if s.query.Get("sourceId") == "" {
		return nil, "", list, invalid("activity_source_required")
	}
	key := "mappings/" + a.ID + "/" + a.authority("activity")
	list.Version, err = s.planSection(key, &list.Items)
	return a, key, list, err
}

func getMappings(s *scope, r *http.Request) (any, error) {
	_, _, list, err := s.mappings(r)
	return list, err
}

func changeMapping(s *scope, r *http.Request) (any, error) {
	a, key, list, err := s.mappings(r)
	if err != nil {
		return nil, err
	}
	input, err := read[struct {
		Version   *int         `json:"version"`
		Action    string       `json:"action"`
		Name      string       `json:"name"`
		Statement *importInput `json:"statement"`
	}](r)
	if err != nil || input.Version == nil {
		return nil, invalid("invalid_request")
	}
	if *input.Version != list.Version {
		return nil, conflict
	}
	name := strings.TrimSpace(input.Name)
	if !validText(name, 80) {
		return nil, invalid("invalid_mapping_name")
	}
	idx := slices.IndexFunc(list.Items, func(item savedMapping) bool { return strings.EqualFold(item.Name, name) })
	switch input.Action {
	case "remove":
		if idx < 0 || input.Statement != nil {
			return nil, invalid("invalid_request")
		}
		list.Items = slices.Delete(list.Items, idx, idx+1)
	case "save", "replace":
		if (input.Action == "save") != (idx < 0) {
			return nil, invalid("invalid_mapping_name")
		}
		if input.Statement == nil || input.Statement.Mapping == nil {
			return nil, invalid("invalid_request")
		}
		if err := s.prepareStatement(a, input.Statement); err != nil {
			return nil, err
		}
		// Recheck the proposed mapping on the same temporary upload. Saving
		// preferences neither applies entries nor consumes the upload.
		var summary csvInspection
		info, err := input.Statement.stream(a.Currency, s.today, func(rows []importRow) error {
			summary.summarize(rows, 0)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if summary.Failed != 0 || summary.Total == 0 {
			return nil, invalid("invalid_preview")
		}
		info.Mapping.AccountValue = ""
		item := savedMapping{Name: name, ColumnKey: info.columnKey(), Mapping: info.Mapping}
		if idx < 0 {
			list.Items = append(list.Items, item)
		} else {
			list.Items[idx] = item
		}
	default:
		return nil, invalid("invalid_request")
	}
	if err = s.storeSection(key, list.Items); err != nil {
		return nil, err
	}
	list.Version++
	return list, nil
}
