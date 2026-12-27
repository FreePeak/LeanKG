package store

import (
	"context"
	"database/sql"
)

// execer is the write half of a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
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
	st := p.stmts[query]
	if st == nil {
		var err error
		if st, err = p.tx.PrepareContext(ctx, query); err != nil {
			return nil, err
		}
		p.stmts[query] = st
	}
	return st.ExecContext(ctx, args...)
}
