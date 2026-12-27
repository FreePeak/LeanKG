package store

import "context"

// KVKeys implements KVLister.
func (s *Store) KVKeys(ctx context.Context, namespace string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT substr(key, ?) FROM kv
		WHERE project_id = ? AND key >= ? AND key < ? AND value <> '' ORDER BY key`,
		len(namespace)+2, s.project, namespace+"\x1f", namespace+"\x20")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}

// KVKeys implements KVLister.
func (s *PGStore) KVKeys(ctx context.Context, namespace string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT substr(key, char_length($1) + 1) FROM kv
		WHERE starts_with(key, $1) AND value <> '' ORDER BY key COLLATE "C"`, namespace+"\x1f")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, rows.Err()
}
