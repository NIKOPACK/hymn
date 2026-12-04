package sqlast

import "strings"

var defaultSensitiveColumnPatterns = []string{
	"phone",
	"mobile",
	"id_card",
	"ssn",
	"password",
	"password_hash",
	"token",
	"secret",
	"api_key",
}

// MaskRows deterministically masks sensitive columns in query results without mutating the input rows slice.
func MaskRows(columns []string, rows [][]any, extraMasked []string) ([]string, [][]any, []string) {
	patterns := make([]string, 0, len(defaultSensitiveColumnPatterns)+len(extraMasked))
	patterns = append(patterns, defaultSensitiveColumnPatterns...)
	for _, col := range extraMasked {
		trimmed := strings.ToLower(strings.TrimSpace(col))
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}

	maskedIdx := make([]bool, len(columns))
	var maskedNames []string
	for i, col := range columns {
		lower := strings.ToLower(strings.TrimSpace(col))
		for _, p := range patterns {
			if lower == p || strings.Contains(lower, p) {
				maskedIdx[i] = true
				maskedNames = append(maskedNames, col)
				break
			}
		}
	}

	outRows := make([][]any, len(rows))
	for rIdx, row := range rows {
		copied := make([]any, len(row))
		for cIdx, val := range row {
			if cIdx < len(maskedIdx) && maskedIdx[cIdx] && val != nil {
				copied[cIdx] = "***"
			} else {
				copied[cIdx] = val
			}
		}
		outRows[rIdx] = copied
	}

	outCols := make([]string, len(columns))
	copy(outCols, columns)
	return outCols, outRows, maskedNames
}
