package finance

type importInput struct {
	SourceID string      `json:"sourceId"`
	CSV      string      `json:"csv"`
	Format   csvFormat   `json:"format"`
	Mapping  *csvMapping `json:"mapping,omitempty"`
}

type csvIssue struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type csvInspection struct {
	Format       csvFormat     `json:"format"`
	Columns      []csvColumn   `json:"columns"`
	Standard     bool          `json:"standard"`
	Mapping      csvMapping    `json:"mapping"`
	Types        []csvKindRule `json:"types,omitempty"`
	Accounts     []string      `json:"accounts"`
	Skipped      int           `json:"skipped"`
	Total        int           `json:"total"`
	Failed       int           `json:"failed"`
	Unclassified int           `json:"unclassified"`
	Issues       []csvIssue    `json:"issues,omitempty"`
	Samples      []importRow   `json:"samples"`
}
