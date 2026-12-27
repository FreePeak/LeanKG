package store

import (
	"context"
	"database/sql"
)

// execer is the write half of a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// read runs one of the reads a walk repeats thousands of times, compiled once
// per store: a statement over the views takes longer to compile than to run.
func (s *Store) read(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	st, ok := s.stmts.Load(query)
	if !ok {
		prepared, err := s.db.PrepareContext(ctx, query)
		if err != nil {
			return nil, err
		}
		var kept bool
		if st, kept = s.stmts.LoadOrStore(query, prepared); kept {
			_ = prepared.Close()
		}
	}
	return st.(*sql.Stmt).QueryContext(ctx, args...)
}

// preparedTx compiles each statement of a transaction once. A batch writes one
// row per statement, and compiling each time cost a tenth of a first index. The
// transaction closes the statements when it ends.
type preparedTx struct {
	tx    *sql.Tx
	stmts map[string]*sql.Stmt
}

func prepared(tx *sql.Tx) preparedTx { return preparedTx{tx: tx, stmts: map[string]*sql.Stmt{}} }

func (p preparedTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	st, err := p.stmt(ctx, query)
	if err != nil {
		return nil, err
	}
	return st.ExecContext(ctx, args...)
}

func (p preparedTx) queryRow(ctx context.Context, query string, args ...any) (*sql.Row, error) {
	st, err := p.stmt(ctx, query)
	if err != nil {
		return nil, err
	}
	return st.QueryRowContext(ctx, args...), nil
}

func (p preparedTx) stmt(ctx context.Context, query string) (*sql.Stmt, error) {
	st := p.stmts[query]
	if st == nil {
		var err error
		if st, err = p.tx.PrepareContext(ctx, query); err != nil {
			return nil, err
		}
		p.stmts[query] = st
	}
	return st, nil
}
