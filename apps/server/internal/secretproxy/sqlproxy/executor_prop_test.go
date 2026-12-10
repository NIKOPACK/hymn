package sqlproxy

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

type fakeAttrRow struct {
	relID   uint32
	attNum  int16
	attName string
	scanErr error
}

type fakeAttrScanner struct {
	rows   []fakeAttrRow
	idx    int
	iter   error
	closed bool
}

func (f *fakeAttrScanner) Next() bool {
	if f.idx >= len(f.rows) {
		return false
	}
	f.idx++
	return true
}

func (f *fakeAttrScanner) Scan(dest ...any) error {
	row := f.rows[f.idx-1]
	if row.scanErr != nil {
		return row.scanErr
	}
	*(dest[0].(*uint32)) = row.relID
	*(dest[1].(*int16)) = row.attNum
	*(dest[2].(*string)) = row.attName
	return nil
}

func (f *fakeAttrScanner) Err() error {
	return f.iter
}

func (f *fakeAttrScanner) Close() {
	f.closed = true
}

func TestPropertySQLProxySanitizePGErrorPreservesOnlySQLSTATE(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0x5c110007
	rng := rand.New(rand.NewPCG(seed, seed^0x5a5a))
	codes := []string{"23505", "42P01", "22012", "42501", "", "   ", " 08006 "}

	for trial := range 100 {
		code := codes[rng.IntN(len(codes))]
		secretVal := fmt.Sprintf("row-secret-%d-%d", trial, rng.IntN(99999))
		pgErr := &pgconn.PgError{
			Code:           code,
			Message:        "constraint violation on " + secretVal,
			Detail:         "Key (email)=(" + secretVal + ") already exists.",
			Hint:           "secret hint " + secretVal,
			ConstraintName: "uq_" + secretVal,
			ColumnName:     "col_" + secretVal,
		}
		var err error = pgErr
		if rng.IntN(2) == 1 {
			err = fmt.Errorf("wrapped query failure: %w", pgErr)
		}

		wantCode := strings.TrimSpace(code)
		if wantCode == "" {
			wantCode = "UNKNOWN"
		}
		want := "target database rejected query (SQLSTATE " + wantCode + ")"
		got := sanitizePGError(err)
		if got != want {
			t.Fatalf("trial=%d: sanitizePGError() = %q, want %q", trial, got, want)
		}
		if strings.Contains(got, secretVal) {
			t.Fatalf("trial=%d: sanitizePGError() leaked sensitive row detail in %q", trial, got)
		}
	}
}

func TestPropertySQLProxyColumnMetadataErrorsFailClosed(t *testing.T) {
	t.Parallel()

	const seed uint64 = 0x5c110008
	rng := rand.New(rand.NewPCG(seed, seed^0x3c3c))

	for trial := range 100 {
		rowCount := 1 + rng.IntN(8)
		rows := make([]fakeAttrRow, rowCount)
		for i := range rows {
			rows[i] = fakeAttrRow{
				relID:   uint32(1000 + i),
				attNum:  int16(i + 1),
				attName: "col_" + strconv.Itoa(i),
			}
		}

		injectScanErr := rng.IntN(3) == 0
		injectIterErr := !injectScanErr && rng.IntN(2) == 0
		if injectScanErr {
			badIdx := rng.IntN(rowCount)
			rows[badIdx].scanErr = errors.New("corrupt tuple datum")
		}
		var iterErr error
		if injectIterErr {
			iterErr = errors.New("pg_attribute stream truncated")
		}

		scanner := &fakeAttrScanner{rows: rows, iter: iterErr}
		got, err := collectSourceColumnMetadata(scanner)
		if !scanner.closed {
			t.Fatalf("trial=%d: expected scanner.Close() to always be called", trial)
		}
		if injectScanErr || injectIterErr {
			if !errors.Is(err, ErrSourceUnavailable) {
				t.Fatalf("trial=%d (scanErr=%v iterErr=%v): got err=%v, want ErrSourceUnavailable", trial, injectScanErr, injectIterErr, err)
			}
			if got != nil {
				t.Fatalf("trial=%d: expected nil metadata map on error, got %v", trial, got)
			}
		} else {
			if err != nil {
				t.Fatalf("trial=%d: unexpected error = %v", trial, err)
			}
			if len(got) != rowCount {
				t.Fatalf("trial=%d: len(got)=%d, want %d", trial, len(got), rowCount)
			}
			for _, r := range rows {
				ref := colRef{tableOID: r.relID, attNum: uint16(r.attNum)}
				if got[ref] != r.attName {
					t.Fatalf("trial=%d: got[%+v]=%q, want %q", trial, ref, got[ref], r.attName)
				}
			}
		}
	}
}
