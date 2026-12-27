package store

import (
	"context"
	"encoding/json"
	"strings"
)

// An edge is an orphan when an endpoint is neither an element nor a file.

// orphanEdgeWhere selects the project's orphan edges. Each test is its own NOT
// IN, so SQLite uses the two unique indexes; one NOT IN over their UNION built a
// temporary table of every name on each run.
func orphanEdgeWhere(project string, relTypes []string) (string, []any) {
	where, args := edgeTypeWhere("project_id", "rel_type", project, relTypes)
	var gone []string
	for _, col := range []string{"source_qualified", "target_qualified"} {
		gone = append(gone, "("+col+" NOT IN (SELECT qualified_name FROM code_elements WHERE project_id = ?) AND "+
			col+" NOT IN (SELECT path FROM code_files WHERE project_id = ?))")
		args = append(args, project, project)
	}
	return where + " AND (" + strings.Join(gone, " OR ") + ")", args
}

func edgeTypeWhere(projectCol, typeCol, project string, relTypes []string) (string, []any) {
	where, args := projectCol+" = ?", []any{project}
	if len(relTypes) > 0 {
		where += " AND " + typeCol + " IN (" + sqlPlaceholders(len(relTypes), false) + ")"
		for _, rt := range relTypes {
			args = append(args, rt)
		}
	}
	return where, args
}

// orphanEdgeAmongWhere selects the orphan edges that have one of names as an
// endpoint. The rows come from the source and target indexes and are read by id
// (the unary plus keeps the planner off the project indexes), so the cost
// follows len(names), not the size of the store.
func orphanEdgeAmongWhere(project string, names, relTypes []string) (string, []any, error) {
	list, err := json.Marshal(names)
	if err != nil {
		return "", nil, err
	}
	where, args := edgeTypeWhere("+project_id", "+rel_type", project, relTypes)
	where += ` AND id IN (
		SELECT id FROM relationships WHERE project_id = ? AND source_qualified IN (SELECT value FROM json_each(?))
		UNION ALL
		SELECT id FROM relationships WHERE project_id = ? AND target_qualified IN (SELECT value FROM json_each(?)))`
	args = append(args, project, string(list), project, string(list))
	var gone []string
	for _, col := range []string{"source_qualified", "target_qualified"} {
		gone = append(gone, "(NOT EXISTS (SELECT 1 FROM code_elements e WHERE e.project_id = ? AND e.qualified_name = relationships."+col+") AND "+
			"NOT EXISTS (SELECT 1 FROM code_files f WHERE f.project_id = ? AND f.path = relationships."+col+"))")
		args = append(args, project, project)
	}
	return where + " AND (" + strings.Join(gone, " OR ") + ")", args, nil
}

// DeleteOrphanRelationships removes every orphan edge of the project. relTypes
// limits the sweep to those edge types; none sweeps every type (gc). The
// watermark bumps only when something actually went.
func (s *Store) DeleteOrphanRelationships(ctx context.Context, relTypes ...string) (int, error) {
	where, args := orphanEdgeWhere(s.project, relTypes)
	return s.deleteEdgesWhere(ctx, where, args)
}

// DeleteOrphanRelationshipsAmong is DeleteOrphanRelationships for the edges
// that touch names: what an incremental index run wrote or removed.
func (s *Store) DeleteOrphanRelationshipsAmong(ctx context.Context, names []string, relTypes ...string) (int, error) {
	if len(names) == 0 {
		return 0, nil
	}
	where, args, err := orphanEdgeAmongWhere(s.project, names, relTypes)
	if err != nil {
		return 0, err
	}
	return s.deleteEdgesWhere(ctx, where, args)
}

func (s *Store) deleteEdgesWhere(ctx context.Context, where string, args []any) (int, error) {
	if err := requireWritable(s.mode); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM relationships WHERE "+where, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	return int(n), s.BumpWatermark(context.WithoutCancel(ctx))
}
