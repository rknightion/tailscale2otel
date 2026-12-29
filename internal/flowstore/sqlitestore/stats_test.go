package sqlitestore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"
)

// Capture the real statements at the database boundary so the test can check
// SQLite's plan instead of asserting on wall-clock time or copying the SQL.
type statsQueryTrace struct {
	driver.Connector
	queries []string
}

func (tr *statsQueryTrace) Connect(ctx context.Context) (driver.Conn, error) {
	c, err := tr.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return statsQueryTraceConn{Conn: c, trace: tr}, nil
}

type statsQueryTraceConn struct {
	driver.Conn
	trace *statsQueryTrace
}

func (c statsQueryTraceConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.trace.queries = append(c.trace.queries, query)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func TestStatsBoundsDoNotScanFlows(t *testing.T) {
	connector, err := sqlite.NewConnector(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	trace := &statsQueryTrace{Connector: connector}
	db := sql.OpenDB(trace)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	for _, ddl := range migrations {
		if _, err := db.Exec(ddl); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO flows(time) VALUES (200), (100)"); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db, opts: Options{QueryTimeout: 5 * time.Second}}
	st := s.Stats()
	if !st.Backend.Healthy || st.Backend.Rows != 2 || st.Earliest.UnixNano() != 100 || st.Latest.UnixNano() != 200 {
		t.Fatalf("Stats() = %+v, want two rows spanning 100–200 ns", st)
	}
	for _, query := range trace.queries {
		// The exact row count may visit the full index. Only the time bounds
		// are required to use endpoint lookups.
		if strings.Contains(query, "COUNT(*)") {
			continue
		}
		rows, err := db.Query("EXPLAIN QUERY PLAN " + query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var node, parent, unused int
			var detail string
			if err := rows.Scan(&node, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(detail, "SCAN flows") {
				t.Errorf("time bounds scan flows: %s", detail)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
}
