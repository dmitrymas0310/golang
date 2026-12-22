package ledger

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"ledger/internal/cache"
)

func TestOpenFailure(t *testing.T) {
	t.Run("invalid configuration", func(t *testing.T) {
		t.Setenv("DATABASE_URL", "postgres://user:private-password@localhost:invalid/cashapp")
		application, closeFn, err := Open(context.Background())
		if err == nil || application != nil || closeFn != nil {
			t.Fatalf("failed startup returned service=%v closeFn=%t error=%v", application, closeFn != nil, err)
		}
		if strings.Contains(err.Error(), "private-password") {
			t.Fatal("startup error exposes password")
		}
	})
	for _, canceled := range []bool{true, false} {
		name := "deadline"
		if canceled {
			name = "canceled"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://localhost/cashapp?sslmode=disable")
			ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel()
			wantErr := error(context.DeadlineExceeded)
			if canceled {
				ctx, cancel = context.WithCancel(context.Background())
				cancel()
				wantErr = context.Canceled
			}
			application, closeFn, err := Open(ctx)
			if !errors.Is(err, wantErr) || application != nil || closeFn != nil {
				t.Fatalf("startup returned service=%v closeFn=%t error=%v, want %v", application, closeFn != nil, err, wantErr)
			}
		})
	}
}

func TestFactoryLifecycle(t *testing.T) {
	server := miniredis.RunT(t)
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	if err := cache.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cache.Close() })
	previousDB := DB
	state := &factoryDBState{}
	connection := sql.OpenDB(factoryConnector{state})
	t.Cleanup(func() { connection.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	application, closeFn, err := openWithDatabase(ctx, func(got context.Context) (*sql.DB, error) {
		if got != ctx {
			t.Fatal("factory did not forward startup context")
		}
		return connection, connection.PingContext(got)
	})
	if err != nil || application == nil || closeFn == nil {
		t.Fatalf("startup returned service=%v closeFn=%t error=%v", application, closeFn != nil, err)
	}
	t.Cleanup(closeFn)
	if DB != previousDB || state.queries.Load() != 0 {
		t.Fatal("factory changed legacy DB or executed queries/migrations")
	}
	if state.pingContext != ctx {
		t.Fatal("startup context did not reach Ping")
	}
	// Startup context must not become the lifetime of the running application.
	cancel()
	budgets, err := application.ListBudgets(context.Background())
	if err != nil || len(budgets) != 1 || budgets[0].Category != "Food" {
		t.Fatalf("service after startup context cancellation: %v, %v", budgets, err)
	}
	const key = "report:summary:2026-01-01:2026-01-31"
	server.Set(key, `[{"category":"Food","total":12.5}]`)
	summary, err := application.GetReportSummary(context.Background(), "2026-01-01", "2026-01-31")
	if err != nil || len(summary) != 1 || summary[0].Total != 12.5 || state.queries.Load() != 1 {
		t.Fatalf("factory service report cache: %v, %v", summary, err)
	}
	var callers sync.WaitGroup
	for i := 0; i < 10; i++ {
		callers.Add(1)
		go func() { defer callers.Done(); closeFn() }()
	}
	callers.Wait()
	if state.closed.Load() != 1 {
		t.Fatalf("DB closed %d times, want 1", state.closed.Load())
	}
	if _, err := application.ListBudgets(context.Background()); err == nil {
		t.Fatal("service still uses DB after cleanup")
	}
	// Closing an application must not close the legacy global Redis client.
	if _, found, err := cache.Get(context.Background(), key); err != nil || !found {
		t.Fatalf("factory closed legacy Redis: found=%t error=%v", found, err)
	}
	if _, err := application.GetReportSummary(context.Background(), "2026-01-01", "2026-01-31"); err == nil {
		t.Fatal("factory service still returns cached data after its resources were closed")
	}
}

func TestFactoryCleansUpCanceledStartup(t *testing.T) {
	t.Setenv("REDIS_DB", "invalid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := &factoryDBState{}
	connection := sql.OpenDB(factoryConnector{state})
	t.Cleanup(func() { connection.Close() })
	application, closeFn, err := openWithDatabase(ctx, func(got context.Context) (*sql.DB, error) {
		if err := connection.PingContext(got); err != nil {
			return nil, err
		}
		cancel()
		return connection, nil
	})
	if !errors.Is(err, context.Canceled) || application != nil || closeFn != nil || state.closed.Load() != 1 {
		t.Fatalf("canceled startup leaked resources: service=%v closeFn=%t error=%v closed=%d", application, closeFn != nil, err, state.closed.Load())
	}
}

func TestFactoryWithoutRedis(t *testing.T) {
	t.Setenv("REDIS_DB", "invalid")
	state := &factoryDBState{}
	connection := sql.OpenDB(factoryConnector{state})
	t.Cleanup(func() { connection.Close() })
	application, closeFn, err := openWithDatabase(context.Background(), func(ctx context.Context) (*sql.DB, error) {
		return connection, connection.PingContext(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	summary, err := application.GetReportSummary(context.Background(), "2026-01-01", "2026-01-31")
	if err != nil || len(summary) != 1 || state.queries.Load() != 2 {
		t.Fatalf("report without Redis: %v, %v", summary, err)
	}
}

func TestFactoryBudgetCacheDoesNotMaskDatabaseHealth(t *testing.T) {
	server := miniredis.RunT(t)
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	state := &factoryDBState{}
	connection := sql.OpenDB(factoryConnector{state})
	application, closeFn, err := openWithDatabase(t.Context(), func(ctx context.Context) (*sql.DB, error) {
		return connection, connection.PingContext(ctx)
	})
	if err != nil {
		connection.Close()
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	for i := 0; i < 2; i++ {
		if budgets, err := application.ListBudgets(t.Context()); err != nil || len(budgets) != 1 {
			t.Fatal(budgets, err)
		}
	}
	if state.queries.Load() != 1 || server.TTL("user:legacy:budgets:list") != 30*time.Second {
		t.Fatal("factory did not inject budget cache", state.queries.Load())
	}
	if err := application.Check(t.Context()); err != nil || state.queries.Load() != 2 {
		t.Fatal(err)
	}
	connection.Close()
	if budgets, err := application.ListBudgets(t.Context()); err != nil || len(budgets) != 1 {
		t.Fatal("cached read", budgets, err)
	}
	if err := application.Check(t.Context()); err == nil {
		t.Fatal("warm cache hid database failure")
	}
}

// The SQL connector exercises resource ownership without a running PostgreSQL.
// Any query during initialization would be counted, including migration SQL.
type factoryDBState struct {
	closed      atomic.Int64
	queries     atomic.Int64
	pingContext context.Context
}

type factoryConnector struct{ state *factoryDBState }

func (c factoryConnector) Connect(context.Context) (driver.Conn, error) {
	return factoryConn{c.state}, nil
}
func (c factoryConnector) Driver() driver.Driver { return factoryDriver{} }

type factoryDriver struct{}

func (factoryDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type factoryConn struct{ state *factoryDBState }

func (c factoryConn) Close() error { c.state.closed.Add(1); return nil }
func (c factoryConn) Ping(ctx context.Context) error {
	c.state.pingContext = ctx
	return ctx.Err()
}
func (c factoryConn) Prepare(string) (driver.Stmt, error) {
	c.state.queries.Add(1)
	return nil, errors.New("unexpected prepared query")
}
func (c factoryConn) Begin() (driver.Tx, error) {
	c.state.queries.Add(1)
	return nil, errors.New("unexpected transaction")
}
func (c factoryConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	c.state.queries.Add(1)
	switch {
	case strings.Contains(query, "SELECT DISTINCT category"):
		return &factoryRows{columns: []string{"category"}, values: []driver.Value{"Food"}}, nil
	case strings.Contains(query, "SELECT COALESCE(SUM(amount)"):
		return &factoryRows{columns: []string{"total"}, values: []driver.Value{float64(100)}}, nil
	default:
		return &factoryRows{columns: []string{"category", "total"}, values: []driver.Value{"Food", float64(100)}}, nil
	}
}

type factoryRows struct {
	read    bool
	columns []string
	values  []driver.Value
}

func (r *factoryRows) Columns() []string { return r.columns }
func (*factoryRows) Close() error        { return nil }
func (r *factoryRows) Next(values []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read = true
	copy(values, r.values)
	return nil
}

func TestFactoryRecoversRedisWithoutRestart(t *testing.T) {
	server := miniredis.RunT(t)
	address := server.Addr()
	server.Close()
	t.Setenv("REDIS_ADDR", address)
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	state := &factoryDBState{}
	connection := sql.OpenDB(factoryConnector{state})
	t.Cleanup(func() { connection.Close() })
	application, closeFn, err := openWithDatabase(t.Context(), func(ctx context.Context) (*sql.DB, error) {
		return connection, connection.PingContext(ctx)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeFn)
	if budgets, err := application.ListBudgets(t.Context()); err != nil || len(budgets) != 1 {
		t.Fatal(budgets, err)
	}
	if err := server.StartAddr(address); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if budgets, err := application.ListBudgets(t.Context()); err != nil || len(budgets) != 1 {
			t.Fatal(budgets, err)
		}
	}
	if state.queries.Load() != 2 {
		t.Fatal("application failed to start using recovered Redis", state.queries.Load())
	}
	stats := application.CacheStats()
	if stats.Hits != 1 || stats.Misses != 2 || stats.ReadErrors != 1 {
		t.Fatal(stats)
	}
}
