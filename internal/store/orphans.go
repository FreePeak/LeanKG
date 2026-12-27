package store

import (
	"context"
	"encoding/json"
)

// An edge is an orphan when an endpoint is neither an element nor a file.

// orphanEndSQL is true when the end of an edge in col is neither an element
// nor the path of a file. Its argument is the project.
func orphanEndSQL(col string) string {
	return `(NOT EXISTS (SELECT 1 FROM elem x WHERE x.id = edge.` + col + `) AND NOT EXISTS (
		SELECT 1 FROM sym s JOIN str p ON p.id = s.pre JOIN code_files f ON f.project_id = ? AND f.path = p.text
		WHERE s.id = edge.` + col + ` AND s.local = ''))`
}

// orphanEdgeWhere selects the project's orphan edges.
func orphanEdgeWhere(project string, relTypes []string) (string, []any) {
	where, args := edgeTypeWhere("pj", "rel", project, relTypes)
	return where + " AND (" + orphanEndSQL("src") + " OR " + orphanEndSQL("dst") + ")", append(args, project, project)
}

func edgeTypeWhere(projectCol, relCol, project string, relTypes []string) (string, []any) {
	where, args := projectCol+" = "+projectSQL, []any{project}
	if len(relTypes) > 0 {
		where += " AND " + relCol + " IN (SELECT id FROM edge_rel WHERE rel_type IN (" + sqlPlaceholders(len(relTypes), false) + "))"
		for _, rt := range relTypes {
			args = append(args, rt)
		}
	}
	return where, args
}

// orphanEdgeAmongWhere selects the orphan edges that have one of names as an
// endpoint. The rows come from the key and the target index (the unary plus
// keeps the planner off any other way), so the cost follows len(names), not the
// size of the store.
func orphanEdgeAmongWhere(project string, names, relTypes []string) (string, []any, error) {
	list, err := json.Marshal(names)
	if err != nil {
		return "", nil, err
	}
	where, args := edgeTypeWhere("+pj", "+rel", project, relTypes)
	where += ` AND (src IN (` + symsOfSQL + `) OR dst IN (` + symsOfSQL + `))`
	args = append(args, string(list), project, string(list), project)
	where += " AND (" + orphanEndSQL("src") + " OR " + orphanEndSQL("dst") + ")"
	return where, append(args, project, project), nil
}

// sweepNamesSQL drops the symbols and prefixes nothing names any more. A symbol
// keeps its id while an element or an edge uses it, so a file indexed again
// keeps its ids.
const sweepNamesSQL = `DELETE FROM sym WHERE id NOT IN (SELECT id FROM elem) AND id NOT IN (SELECT src FROM edge)
		AND id NOT IN (SELECT dst FROM edge) AND id NOT IN (SELECT parent FROM elem WHERE parent IS NOT NULL);
	DELETE FROM str WHERE id NOT IN (SELECT pre FROM sym) AND id NOT IN (SELECT file FROM elem)`

// DeleteOrphanRelationships removes every orphan edge of the project. relTypes
// limits the sweep to those edge types; none sweeps every type (gc). The
// watermark bumps only when something actually went.
func (s *Store) DeleteOrphanRelationships(ctx context.Context, relTypes ...string) (int, error) {
	where, args := orphanEdgeWhere(s.project, relTypes)
	n, err := s.deleteEdgesWhere(ctx, where, args)
	if err == nil {
		_, err = s.db.ExecContext(ctx, sweepNamesSQL)
	}
	return n, err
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
	res, err := s.db.ExecContext(ctx, "DELETE FROM edge WHERE "+where, args...)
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
