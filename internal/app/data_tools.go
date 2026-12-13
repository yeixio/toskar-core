package app

import (
	"context"
	"errors"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"strings"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/mimir"
)

// Questions over the person's own databases and spreadsheets (#1372):
// data.schema shows what's in a source, data.query runs one read-only
// query, and data.remember keeps what a word means in that data, such as
// "active customer", so the next question uses the same meaning.

// dataSources are the queryable Knowledge sources the chat may ask: the
// chat profile's, or, when it has none, every one for an Admin.
func (a *App) dataSources(ctx context.Context) ([]mimir.Source, error) {
	if a.Mimir == nil {
		return nil, errors.New("knowledge is not available")
	}
	all, err := a.Mimir.List(ctx)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	if id := chatProfileFrom(ctx); id != "" && a.Profiles != nil {
		if p, err := a.Profiles.Get(ctx, id); err == nil {
			for _, s := range p.KnowledgeSources {
				allowed[s] = true
			}
		}
	}
	admin := auth.PrincipalFrom(ctx).Person.Role.AtLeast(auth.RoleAdmin)
	var out []mimir.Source
	for _, s := range all {
		if !mimir.Queryable(s) {
			continue
		}
		if allowed[s.ID] || (len(allowed) == 0 && admin) {
			out = append(out, s)
		}
	}
	return out, nil
}

// dataSource finds the named source among those the chat may ask, by id
// or by name. With one source, an empty name picks it.
func (a *App) dataSource(ctx context.Context, name string) (mimir.Source, []mimir.Source, error) {
	list, err := a.dataSources(ctx)
	if err != nil {
		return mimir.Source{}, nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" && len(list) == 1 {
		return list[0], list, nil
	}
	for _, s := range list {
		if s.ID == name || strings.EqualFold(s.Name, name) {
			return s, list, nil
		}
	}
	for _, s := range list {
		if name != "" && strings.Contains(strings.ToLower(s.Name), strings.ToLower(name)) {
			return s, list, nil
		}
	}
	return mimir.Source{}, list, nil
}

func sourceNames(list []mimir.Source) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, map[string]any{"id": s.ID, "name": s.Name, "kind": string(s.Kind)})
	}
	return out
}

// noDataSource is the answer when no source fits: the ones there are, or
// how to add one.
func noDataSource(name string, list []mimir.Source) map[string]any {
	if len(list) == 0 {
		return map[string]any{"sources": []any{}, "status": "No database or spreadsheet is connected to this chat. Say so, and that an Admin can add one in Knowledge (a database connection, or a .csv or .xlsx file) and pick it for this profile."}
	}
	status := "Pick one of these sources and call again with its name."
	if name != "" {
		status = "No source is called \"" + name + "\". " + status
	}
	return map[string]any{"sources": sourceNames(list), "status": status}
}

func dataAllowed(ctx context.Context) bool { return mayReadOwnData(ctx) }

type dataSchemaTool struct{ app *App }

func (t *dataSchemaTool) ID() string          { return "data.schema" }
func (t *dataSchemaTool) DisplayName() string { return "Data Tables" }
func (t *dataSchemaTool) Description() string {
	return "List a connected database's or spreadsheet's tables and columns"
}

func (t *dataSchemaTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	if !dataAllowed(ctx) {
		return map[string]any{"status": "Data sources aren't available to your account. Say so briefly."}, nil
	}
	name, _ := args["source"].(string)
	src, list, err := t.app.dataSource(ctx, name)
	if err != nil {
		return nil, err
	}
	if src.ID == "" {
		return noDataSource(name, list), nil
	}
	conn, err := t.app.Mimir.OpenData(ctx, src.ID)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	tables, err := conn.Schema(ctx)
	if err != nil {
		return nil, err
	}
	meanings, _ := t.app.Mimir.Meanings(ctx, src.ID)
	out := map[string]any{"source": src.Name, "dialect": conn.Dialect, "tables": tables, "status": "Write one read-only SELECT for data.query in this dialect. If a word in the question could mean more than one thing in these columns, ask the user which they mean before querying."}
	if !turnopts.SpokenFrom(ctx) {
		// Written, the meanings are buttons to pick from (#1587); spoken,
		// the question says them.
		out["status"] = out["status"].(string) + " List the meanings in a ```choices block, one per line."
	}
	if len(meanings) > 0 {
		m := make([]any, 0, len(meanings))
		for _, x := range meanings {
			m = append(m, map[string]any{"term": x.Term, "meaning": x.Meaning})
		}
		out["meanings"] = m
		out["status"] = out["status"].(string) + " Use the saved meanings for their terms."
	}
	if len(list) > 1 {
		out["other_sources"] = sourceNames(list)
	}
	return out, nil
}

type dataQueryTool struct{ app *App }

func (t *dataQueryTool) ID() string          { return "data.query" }
func (t *dataQueryTool) DisplayName() string { return "Query Data" }
func (t *dataQueryTool) Description() string {
	return "Run a read-only SQL query on a connected database or spreadsheet"
}

// dataQueryRows is the most rows one query gives the model.
const dataQueryRows = 200

func (t *dataQueryTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	if !dataAllowed(ctx) {
		return map[string]any{"status": "Data sources aren't available to your account. Say so briefly."}, nil
	}
	name, _ := args["source"].(string)
	q, _ := args["sql"].(string)
	q = strings.TrimSpace(q)
	if q == "" {
		return map[string]any{"status": "Give the SQL to run in \"sql\". Call data.schema first to see the tables."}, nil
	}
	src, list, err := t.app.dataSource(ctx, name)
	if err != nil {
		return nil, err
	}
	if src.ID == "" {
		return noDataSource(name, list), nil
	}
	conn, err := t.app.Mimir.OpenData(ctx, src.ID)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	res, err := conn.Query(ctx, q, dataQueryRows)
	if err != nil {
		// The model can fix its query: the error goes back, not up.
		return map[string]any{"source": src.Name, "sql": q, "error": err.Error(), "status": "The query failed. Fix it and try again, or call data.schema to check the names."}, nil
	}
	status := "Answer from these rows. Show the query you ran in a sql code block under the answer, so the user can check it."
	// A trend or a comparison reads better as a chart (#1587).
	if len(res.Rows) >= 2 && len(res.Columns) >= 2 {
		status += ` When the rows show a trend over time or compare a few groups, add a chart above the query: a chart code block holding JSON like {"type":"line","title":"Orders per month","labels":["Jan","Feb"],"series":[{"name":"Orders","values":[12,18]}]}, with "type" "bar" to compare groups, numbers only in "values", and at most 4 series.`
	}
	// A spoken answer is heard: a table and a query read aloud are noise
	// (#1587).
	if turnopts.SpokenFrom(ctx) {
		status = "This answer is spoken aloud. Say what the rows show in a sentence or two, with the numbers that matter, rounded. Don't read out the query, the table, or the column names."
	}
	if res.Truncated {
		status += " Only the first rows came back: say so, or aggregate in SQL."
	}
	return map[string]any{"source": src.Name, "sql": q, "columns": res.Columns, "rows": res.Rows, "truncated": res.Truncated, "status": status}, nil
}

type dataRememberTool struct{ app *App }

func (t *dataRememberTool) ID() string          { return "data.remember" }
func (t *dataRememberTool) DisplayName() string { return "Remember Data Meaning" }
func (t *dataRememberTool) Description() string {
	return "Remember what a term means in a connected database or spreadsheet"
}

func (t *dataRememberTool) Execute(ctx context.Context, args map[string]any) (map[string]any, error) {
	if !dataAllowed(ctx) {
		return map[string]any{"status": "Data sources aren't available to your account. Say so briefly."}, nil
	}
	name, _ := args["source"].(string)
	term, _ := args["term"].(string)
	meaning, _ := args["meaning"].(string)
	term, meaning = strings.TrimSpace(term), strings.TrimSpace(meaning)
	if term == "" || meaning == "" {
		return map[string]any{"status": "Give both \"term\" and \"meaning\"."}, nil
	}
	src, list, err := t.app.dataSource(ctx, name)
	if err != nil {
		return nil, err
	}
	if src.ID == "" {
		return noDataSource(name, list), nil
	}
	m, err := t.app.Mimir.Remember(ctx, src.ID, term, meaning)
	if err != nil {
		return nil, err
	}
	return map[string]any{"source": src.Name, "term": m.Term, "meaning": m.Meaning, "status": "Saved. Say briefly that you'll use this meaning from now on."}, nil
}
