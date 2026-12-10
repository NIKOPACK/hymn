// Package sqlproxy executes AST-validated SQL queries against PostgreSQL targets without exposing credentials.
package sqlproxy

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrSourceUnavailable indicates the target SQL database could not be reached or queried.
var ErrSourceUnavailable = errors.New("sqlproxy: target database unavailable")

// QueryRequest describes a single bounded SQL execution against a managed resource.
type QueryRequest struct {
	Host            string
	Port            int32
	Username        string
	Database        string
	EncryptedSecret string
	SQL             string
	MaxRows         int
	Timeout         time.Duration
	ReadOnly        bool
}

// QueryResult holds the raw column headers, resolved source table column names, and cell values returned by the database.
type QueryResult struct {
	Columns       []string
	SourceColumns []string
	Rows          [][]any
}

// Executor abstracts SQL execution so handlers can be tested without a live target DB.
type Executor interface {
	Query(ctx context.Context, req QueryRequest) (QueryResult, error)
}

// PgxExecutor executes queries via pgx/v5 using sealed secrets opened strictly at dial time.
type PgxExecutor struct {
	sealer crypto.Sealer
}

// NewPgxExecutor constructs a PgxExecutor with the provided AES-256-GCM sealer.
func NewPgxExecutor(sealer crypto.Sealer) *PgxExecutor {
	return &PgxExecutor{sealer: sealer}
}

// Query unseals the target credential at dial time, runs the query with a bounded timeout, and sanitizes errors.
func (e *PgxExecutor) Query(ctx context.Context, req QueryRequest) (QueryResult, error) {
	if strings.TrimSpace(req.Host) == "" && !strings.HasPrefix(strings.TrimSpace(req.EncryptedSecret), "v1:") {
		return QueryResult{}, fmt.Errorf("%w: target host is not configured", ErrSourceUnavailable)
	}

	var secret string
	if req.EncryptedSecret != "" {
		if e.sealer == nil {
			return QueryResult{}, fmt.Errorf("%w: master key sealer unavailable", ErrSourceUnavailable)
		}
		opened, err := e.sealer.Open(req.EncryptedSecret)
		if err != nil {
			return QueryResult{}, fmt.Errorf("%w: failed to unseal target credential", ErrSourceUnavailable)
		}
		secret = opened
	}

	cfg, err := buildConnConfig(req, secret)
	if err != nil {
		return QueryResult{}, fmt.Errorf("%w: invalid target connection settings", ErrSourceUnavailable)
	}
	if req.ReadOnly {
		if cfg.RuntimeParams == nil {
			cfg.RuntimeParams = make(map[string]string)
		}
		cfg.RuntimeParams["default_transaction_read_only"] = "on"
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	queryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := pgx.ConnectConfig(queryCtx, cfg)
	if err != nil {
		return QueryResult{}, fmt.Errorf("%w: database connection failed", ErrSourceUnavailable)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = conn.Close(closeCtx)
	}()

	var (
		rows pgx.Rows
		tx   pgx.Tx
	)
	if req.ReadOnly {
		tx, err = conn.BeginTx(queryCtx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			return QueryResult{}, fmt.Errorf("%w: failed to begin read-only transaction: %s", ErrSourceUnavailable, sanitizePGError(err))
		}
		defer func() {
			rbCtx, rbCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer rbCancel()
			_ = tx.Rollback(rbCtx)
		}()
		rows, err = tx.Query(queryCtx, req.SQL)
	} else {
		rows, err = conn.Query(queryCtx, req.SQL)
	}
	if err != nil {
		return QueryResult{}, fmt.Errorf("%w: query execution failed: %s", ErrSourceUnavailable, sanitizePGError(err))
	}

	descs := rows.FieldDescriptions()
	columns := make([]string, len(descs))
	refs := make([]colRef, len(descs))
	oidSet := make(map[uint32]struct{})
	for i, d := range descs {
		columns[i] = d.Name
		if d.TableOID > 0 && d.TableAttributeNumber > 0 {
			refs[i] = colRef{tableOID: d.TableOID, attNum: d.TableAttributeNumber}
			oidSet[d.TableOID] = struct{}{}
		}
	}

	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = 200
	}

	outRows := make([][]any, 0)
	for rows.Next() {
		if len(outRows) >= maxRows {
			break
		}
		vals, valErr := rows.Values()
		if valErr != nil {
			rows.Close()
			return QueryResult{}, fmt.Errorf("%w: failed to scan row values", ErrSourceUnavailable)
		}
		normalized := make([]any, len(vals))
		for i, v := range vals {
			normalized[i] = normalizeCellValue(v)
		}
		outRows = append(outRows, normalized)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return QueryResult{}, fmt.Errorf("%w: row iteration failed: %s", ErrSourceUnavailable, sanitizePGError(err))
	}
	rows.Close()

	sourceColumns := make([]string, len(columns))
	if len(oidSet) > 0 {
		oids := make([]uint32, 0, len(oidSet))
		for oid := range oidSet {
			oids = append(oids, oid)
		}
		const attrSQL = `SELECT attrelid::oid, attnum::int2, attname::text FROM pg_attribute WHERE attrelid = ANY($1::oid[]) AND attnum > 0`
		var attrRows pgx.Rows
		var attrErr error
		if tx != nil {
			attrRows, attrErr = tx.Query(queryCtx, attrSQL, oids)
		} else {
			attrRows, attrErr = conn.Query(queryCtx, attrSQL, oids)
		}
		if attrErr != nil {
			return QueryResult{}, fmt.Errorf("%w: failed to resolve source column metadata: %s", ErrSourceUnavailable, sanitizePGError(attrErr))
		}
		attrNames, metaErr := collectSourceColumnMetadata(attrRows)
		if metaErr != nil {
			return QueryResult{}, metaErr
		}
		for i, ref := range refs {
			if ref.tableOID > 0 && ref.attNum > 0 {
				if name, ok := attrNames[ref]; ok {
					sourceColumns[i] = name
				}
			}
		}
	}

	return QueryResult{
		Columns:       columns,
		SourceColumns: sourceColumns,
		Rows:          outRows,
	}, nil
}

func buildConnConfig(req QueryRequest, secret string) (*pgx.ConnConfig, error) {
	trimmedSecret := strings.TrimSpace(secret)
	if strings.HasPrefix(trimmedSecret, "postgres://") || strings.HasPrefix(trimmedSecret, "postgresql://") {
		cfg, err := pgx.ParseConfig(trimmedSecret)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Host) != "" {
			cfg.Host = strings.TrimSpace(req.Host)
		}
		if req.Port > 0 {
			cfg.Port = uint16(req.Port)
		}
		if strings.TrimSpace(req.Username) != "" {
			cfg.User = strings.TrimSpace(req.Username)
		}
		if strings.TrimSpace(req.Database) != "" {
			cfg.Database = strings.TrimSpace(req.Database)
		}
		cfg.ConnectTimeout = 5 * time.Second
		return cfg, nil
	}

	host := strings.TrimSpace(req.Host)
	if host == "" {
		return nil, errors.New("host is required")
	}
	port := uint16(5432)
	if req.Port > 0 && req.Port <= 65535 {
		port = uint16(req.Port)
	}
	dbName := strings.TrimSpace(req.Database)
	if dbName == "" {
		dbName = "postgres"
	}
	user := strings.TrimSpace(req.Username)
	if user == "" {
		user = "postgres"
	}

	dsn := fmt.Sprintf("host=%s port=%d user=%s dbname=%s connect_timeout=5",
		quoteConnValue(host),
		port,
		quoteConnValue(user),
		quoteConnValue(dbName),
	)
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.Password = secret
	cfg.ConnectTimeout = 5 * time.Second
	return cfg, nil
}

type colRef struct {
	tableOID uint32
	attNum   uint16
}

type attrRowScanner interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}

func collectSourceColumnMetadata(rows attrRowScanner) (map[colRef]string, error) {
	defer rows.Close()
	attrNames := make(map[colRef]string)
	for rows.Next() {
		var relID uint32
		var attNum int16
		var attName string
		if scanErr := rows.Scan(&relID, &attNum, &attName); scanErr != nil {
			return nil, fmt.Errorf("%w: failed to scan column metadata: %s", ErrSourceUnavailable, sanitizePGError(scanErr))
		}
		if attNum > 0 {
			attrNames[colRef{tableOID: relID, attNum: uint16(attNum)}] = attName
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: failed to inspect column metadata: %s", ErrSourceUnavailable, sanitizePGError(err))
	}
	return attrNames, nil
}

func quoteConnValue(v string) string {
	escaped := strings.ReplaceAll(v, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "'" + escaped + "'"
}

func sanitizePGError(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		code := strings.TrimSpace(pgErr.Code)
		if code == "" {
			code = "UNKNOWN"
		}
		return "target database rejected query (SQLSTATE " + code + ")"
	}
	msg := err.Error()
	if idx := strings.Index(msg, "password="); idx >= 0 {
		msg = msg[:idx] + "password=***"
	}
	return msg
}

func normalizeCellValue(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return x
	case int:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case float32:
		return float64(x)
	case float64:
		return x
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case []byte:
		return "\\x" + hex.EncodeToString(x)
	case [16]byte:
		return fmt.Sprintf("%x-%x-%x-%x-%x", x[0:4], x[4:6], x[6:8], x[8:10], x[10:16])
	case net.IP:
		return x.String()
	case pgtype.Numeric:
		if !x.Valid {
			return nil
		}
		if f, err := x.Float64Value(); err == nil && f.Valid {
			return strconv.FormatFloat(f.Float64, 'f', -1, 64)
		}
		return fmt.Sprint(x.Int)
	default:
		return fmt.Sprint(x)
	}
}
