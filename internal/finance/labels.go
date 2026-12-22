package finance

import (
	"net/http"

	"github.com/jackc/pgx/v5"
)

type labelUsage struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Transactions int    `json:"transactions"`
	Rules        int    `json:"rules"`
}

func listLabels(s *scope, _ *http.Request) (any, error) { return s.labelUsage() }

// Only effective classifications and active sources contribute usage.
// A rule retains its references even while it is paused.
func (s *scope) labelUsage() ([]labelUsage, error) {
	accounts, err := s.accounts("")
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	rows, err := s.tx.Query(s.ctx, `WITH labels AS (
		SELECT coalesce(t.correction->>'category',nullif(t.rule_result->>'category',''),r.data->>'category') AS category,
			coalesce(t.details->'tags',t.rule_result->'tags') AS tags,false AS rule,t.split_plan->'parts' AS parts
		FROM pennyos.activity t
		JOIN pennyos.account_sources src ON (src.workspace_id,src.account_id,src.id)=(t.workspace_id,t.account_id,t.source_id)
			AND 'activity'=ANY(src.fields)
		JOIN pennyos.activity_revisions r ON (r.workspace_id,r.entry_id,r.revision)=(t.workspace_id,t.id,t.revision)
		WHERE t.workspace_id=$1 AND t.account_id::text=ANY($2) AND t.removed_at IS NULL
		UNION ALL
		SELECT definition->>'category',definition->'tags',true,NULL FROM pennyos.transaction_rules
		WHERE workspace_id=$1 AND account_id::text=ANY($2)
	), flattened AS (
		SELECT 'category' AS kind,category AS name,rule FROM labels WHERE category<>'' AND parts IS NULL
		UNION ALL
		SELECT 'category',split.name,false FROM labels CROSS JOIN LATERAL (
			SELECT DISTINCT part->>'category' AS name FROM jsonb_array_elements(parts) AS part
		) split
		UNION ALL
		SELECT 'tag',jsonb_array_elements_text(tags),rule FROM labels
	)
	SELECT kind,name,count(*) FILTER (WHERE NOT rule),count(*) FILTER (WHERE rule)
	FROM flattened GROUP BY kind,name ORDER BY kind,name`, s.workspace, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[labelUsage])
}
