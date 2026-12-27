package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"sync"
	"time"
)

// Statement is one SQL statement the tracing driver ran, summed over its runs.
type Statement struct {
	SQL  string
	Args []any // the arguments of the first run
	Runs int
	Rows int
	Took time.Duration
}

var (
	traceMu   sync.Mutex
	traced    map[string]*Statement
	traceOnce sync.Once
)

// TraceStatements makes every store opened until stop record its reads and
// writes. statements returns them in first-run order and starts a new record.
func TraceStatements() (statements func() []Statement, stop func()) {
	traceOnce.Do(func() {
		db, err := sql.Open("sqlite", ":memory:")
		if err != nil {
			panic(err)
		}
		defer db.Close()
		sql.Register("sqlite-trace", traceDriver{db.Driver()})
	})
	var order []string
	traceMu.Lock()
	traced = map[string]*Statement{}
	traceMu.Unlock()
	traceOrder = &order
	sqliteDriver = "sqlite-trace"
	return func() []Statement {
		traceMu.Lock()
		defer traceMu.Unlock()
		out := make([]Statement, 0, len(order))
		for _, q := range order {
			out = append(out, *traced[q])
		}
		traced, order = map[string]*Statement{}, nil
		return out
	}, func() { sqliteDriver = "sqlite" }
}

var traceOrder *[]string

func record(query string, args []driver.NamedValue) *Statement {
	traceMu.Lock()
	defer traceMu.Unlock()
	st := traced[query]
	if st == nil {
		st = &Statement{SQL: query}
		for _, a := range args {
			st.Args = append(st.Args, a.Value)
		}
		traced[query] = st
		*traceOrder = append(*traceOrder, query)
	}
	st.Runs++
	return st
}

type traceDriver struct{ driver.Driver }

func (d traceDriver) Open(name string) (driver.Conn, error) {
	c, err := d.Driver.Open(name)
	if err != nil {
		return nil, err
	}
	return traceConn{c}, nil
}

type traceConn struct{ driver.Conn }

func (c traceConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c traceConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	record(q, args)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, args)
}

func (c traceConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	st := record(q, args)
	start := time.Now()
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
	if err != nil {
		return nil, err
	}
	return &traceRows{Rows: rows, st: st, start: start}, nil
}

func (c traceConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	s, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, q)
	return traceStmt{s, q}, err
}

// traceStmt records the reads of a statement the store keeps.
type traceStmt struct {
	driver.Stmt
	q string
}

func (s traceStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	st := record(s.q, args)
	start := time.Now()
	rows, err := s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	return &traceRows{Rows: rows, st: st, start: start}, nil
}

type traceRows struct {
	driver.Rows
	st    *Statement
	start time.Time
	n     int
}

func (r *traceRows) Next(dest []driver.Value) error {
	err := r.Rows.Next(dest)
	if err == nil {
		r.n++
	} else if err != io.EOF {
		return err
	}
	return err
}

func (r *traceRows) Close() error {
	traceMu.Lock()
	r.st.Rows += r.n
	r.st.Took += time.Since(r.start)
	traceMu.Unlock()
	return r.Rows.Close()
}
