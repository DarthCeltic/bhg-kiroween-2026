package privatepersonal

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"
)

func TestInspectEngineClassifiesDatabaseErrorsAtEveryProbeStage(t *testing.T) {
	queries := []string{
		"PRAGMA cipher_version",
		"SELECT sqlite_version()",
		"PRAGMA compile_options",
		"SELECT count(*) FROM sqlite_master",
	}
	tests := []struct {
		name      string
		code      int
		wantError error
	}{
		{name: "not a database is locked", code: 26, wantError: ErrLocked},
		{name: "corrupt database is corrupt", code: 11, wantError: ErrCorruptStore},
	}
	for _, stage := range queries {
		for _, tt := range tests {
			t.Run(stage+"/"+tt.name, func(t *testing.T) {
				_, err := inspectEngineWithProbe(t, engineProbeConnector{failQuery: stage, failCode: tt.code})
				if !errors.Is(err, tt.wantError) {
					t.Errorf("inspectEngine(failure at %q, code %d) error = %v, want %v", stage, tt.code, err, tt.wantError)
				}
			})
		}
	}
}

func TestInspectEngineKeepsQualificationMismatchesDistinct(t *testing.T) {
	tests := []struct {
		name      string
		connector engineProbeConnector
	}{
		{name: "SQLCipher version mismatch", connector: engineProbeConnector{cipherVersion: "4.19.0 community"}},
		{name: "SQLite version mismatch", connector: engineProbeConnector{sqliteVersion: "3.54.0"}},
		{name: "required temp-store option absent", connector: engineProbeConnector{compileOptions: []string{"TEMP_STORE=2"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := inspectEngineWithProbe(t, tt.connector)
			if !errors.Is(err, ErrEngineUnqualified) {
				t.Errorf("inspectEngine(%s) error = %v, want ErrEngineUnqualified", tt.name, err)
			}
			if errors.Is(err, ErrLocked) || errors.Is(err, ErrCorruptStore) {
				t.Errorf("inspectEngine(%s) error = %v, must not be classified as a locked or corrupt store", tt.name, err)
			}
		})
	}
}

func TestInspectEngineAcceptsSQLiteTempStorePragmaSpelling(t *testing.T) {
	for _, option := range []string{RequiredTempStorePragma, RequiredTempStoreOption} {
		t.Run(option, func(t *testing.T) {
			info, err := inspectEngineWithProbe(t, engineProbeConnector{compileOptions: []string{option}})
			if err != nil || !info.TempStoreMemory {
				t.Fatalf("inspectEngine(compile option %q) = %+v, error %v; want qualified memory temp-store option", option, info, err)
			}
		})
	}
}

func inspectEngineWithProbe(t *testing.T, connector engineProbeConnector) (engineInfo, error) {
	t.Helper()
	db := sql.OpenDB(connector)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close engine probe database: %v", err)
		}
	})
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("reserve engine probe connection: %v", err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close engine probe connection: %v", err)
		}
	})
	return inspectEngine(context.Background(), conn)
}

type engineProbeConnector struct {
	failQuery      string
	failCode       int
	cipherVersion  string
	sqliteVersion  string
	compileOptions []string
}

func (connector engineProbeConnector) Connect(context.Context) (driver.Conn, error) {
	return &engineProbeConn{connector: connector}, nil
}

func (engineProbeConnector) Driver() driver.Driver { return engineProbeDriver{} }

type engineProbeDriver struct{}

func (engineProbeDriver) Open(string) (driver.Conn, error) { return &engineProbeConn{}, nil }

type engineProbeConn struct {
	connector engineProbeConnector
}

func (*engineProbeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("engine probe does not prepare statements")
}

func (*engineProbeConn) Close() error { return nil }

func (*engineProbeConn) Begin() (driver.Tx, error) {
	return nil, errors.New("engine probe does not begin transactions")
}

func (conn *engineProbeConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if query == conn.connector.failQuery {
		return nil, testSQLiteError{code: conn.connector.failCode}
	}
	switch query {
	case "PRAGMA cipher_version":
		version := conn.connector.cipherVersion
		if version == "" {
			version = RequiredSQLCipherVersion + " community"
		}
		return newEngineProbeRows("cipher_version", version), nil
	case "SELECT sqlite_version()":
		version := conn.connector.sqliteVersion
		if version == "" {
			version = RequiredSQLiteVersion
		}
		return newEngineProbeRows("sqlite_version", version), nil
	case "PRAGMA compile_options":
		options := conn.connector.compileOptions
		if options == nil {
			options = []string{RequiredTempStorePragma}
		}
		rows := &engineProbeRows{columns: []string{"compile_options"}}
		for _, option := range options {
			rows.records = append(rows.records, []driver.Value{option})
		}
		return rows, nil
	case "SELECT count(*) FROM sqlite_master":
		return newEngineProbeRows("count", int64(1)), nil
	default:
		return nil, errors.New("unexpected engine probe query")
	}
}

type engineProbeRows struct {
	columns []string
	records [][]driver.Value
	index   int
}

func newEngineProbeRows(column string, value driver.Value) *engineProbeRows {
	return &engineProbeRows{columns: []string{column}, records: [][]driver.Value{{value}}}
}

func (rows *engineProbeRows) Columns() []string { return rows.columns }

func (*engineProbeRows) Close() error { return nil }

func (rows *engineProbeRows) Next(destination []driver.Value) error {
	if rows.index >= len(rows.records) {
		return io.EOF
	}
	copy(destination, rows.records[rows.index])
	rows.index++
	return nil
}
