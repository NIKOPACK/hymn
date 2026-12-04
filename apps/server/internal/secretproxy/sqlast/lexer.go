// Package sqlast provides a pure-Go PostgreSQL lexer, AST analyzer, LIMIT rewriter, and column masker.
package sqlast

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var (
	// ErrInvalidSQL indicates empty or syntactically malformed SQL.
	ErrInvalidSQL = errors.New("sqlast: invalid SQL")
	// ErrPolicyBlocked indicates SQL violates zero-secret proxy read/safety rules.
	ErrPolicyBlocked = errors.New("sqlast: SQL blocked by proxy policy")
)

// TokenKind classifies lexical tokens emitted by Lex.
type TokenKind int

// Token kinds emitted by the SQL lexer.
const (
	TokEOF TokenKind = iota
	TokWord
	TokQuotedIdent
	TokString
	TokNumber
	TokSemicolon
	TokComma
	TokLParen
	TokRParen
	TokOperator
)

// Token represents a single SQL token with its original byte offsets.
type Token struct {
	Kind  TokenKind
	Raw   string
	Upper string
	Start int
	End   int
}

// Lex tokenizes SQL while skipping line comments and nested block comments and preserving byte spans.
func Lex(sql string) ([]Token, error) {
	var tokens []Token
	n := len(sql)
	i := 0

	for i < n {
		b := sql[i]

		// Whitespace.
		if isASCIIWhitespace(b) {
			i++
			continue
		}

		// Line comment: -- ...
		if b == '-' && i+1 < n && sql[i+1] == '-' {
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			continue
		}

		// Nested block comment: /* ... */
		if b == '/' && i+1 < n && sql[i+1] == '*' {
			depth := 1
			i += 2
			for i < n && depth > 0 {
				if sql[i] == '/' && i+1 < n && sql[i+1] == '*' {
					depth++
					i += 2
					continue
				}
				if sql[i] == '*' && i+1 < n && sql[i+1] == '/' {
					depth--
					i += 2
					continue
				}
				i++
			}
			if depth > 0 {
				return nil, fmt.Errorf("%w: unclosed block comment", ErrInvalidSQL)
			}
			continue
		}

		// Escape string literal: E'...' or e'...'
		if (b == 'E' || b == 'e') && i+1 < n && sql[i+1] == '\'' {
			start := i
			i += 2
			closed := false
			for i < n {
				if sql[i] == '\\' {
					if i+1 >= n {
						return nil, fmt.Errorf("%w: unclosed escape string", ErrInvalidSQL)
					}
					i += 2
					continue
				}
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("%w: unclosed escape string", ErrInvalidSQL)
			}
			raw := sql[start:i]
			tokens = append(tokens, Token{Kind: TokString, Raw: raw, Start: start, End: i})
			continue
		}

		// Standard single-quoted string literal: '...'
		if b == '\'' {
			start := i
			i++
			closed := false
			for i < n {
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("%w: unclosed string literal", ErrInvalidSQL)
			}
			raw := sql[start:i]
			tokens = append(tokens, Token{Kind: TokString, Raw: raw, Start: start, End: i})
			continue
		}

		// Double-quoted identifier: "..."
		if b == '"' {
			start := i
			i++
			closed := false
			for i < n {
				if sql[i] == '"' {
					if i+1 < n && sql[i+1] == '"' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, fmt.Errorf("%w: unclosed quoted identifier", ErrInvalidSQL)
			}
			raw := sql[start:i]
			tokens = append(tokens, Token{Kind: TokQuotedIdent, Raw: raw, Start: start, End: i})
			continue
		}

		// Dollar-quoted string literal: $tag$...$tag$
		if b == '$' {
			if tagEnd, ok := parseDollarTagEnd(sql, i); ok {
				start := i
				tag := sql[i : tagEnd+1]
				i = tagEnd + 1
				closeIdx := strings.Index(sql[i:], tag)
				if closeIdx < 0 {
					return nil, fmt.Errorf("%w: unclosed dollar-quoted string", ErrInvalidSQL)
				}
				i += closeIdx + len(tag)
				raw := sql[start:i]
				tokens = append(tokens, Token{Kind: TokString, Raw: raw, Start: start, End: i})
				continue
			}
		}

		// Single-char delimiters.
		switch b {
		case ';':
			tokens = append(tokens, Token{Kind: TokSemicolon, Raw: ";", Start: i, End: i + 1})
			i++
			continue
		case ',':
			tokens = append(tokens, Token{Kind: TokComma, Raw: ",", Start: i, End: i + 1})
			i++
			continue
		case '(':
			tokens = append(tokens, Token{Kind: TokLParen, Raw: "(", Start: i, End: i + 1})
			i++
			continue
		case ')':
			tokens = append(tokens, Token{Kind: TokRParen, Raw: ")", Start: i, End: i + 1})
			i++
			continue
		}

		// Number literal.
		if isDigit(b) {
			start := i
			for i < n && isDigit(sql[i]) {
				i++
			}
			if i < n && sql[i] == '.' && i+1 < n && isDigit(sql[i+1]) {
				i++
				for i < n && isDigit(sql[i]) {
					i++
				}
			}
			if i < n && (sql[i] == 'e' || sql[i] == 'E') {
				expPos := i + 1
				if expPos < n && (sql[expPos] == '+' || sql[expPos] == '-') {
					expPos++
				}
				if expPos < n && isDigit(sql[expPos]) {
					i = expPos
					for i < n && isDigit(sql[i]) {
						i++
					}
				}
			}
			raw := sql[start:i]
			tokens = append(tokens, Token{Kind: TokNumber, Raw: raw, Start: start, End: i})
			continue
		}

		// Word / keyword / unquoted identifier.
		if isWordStart(b) {
			start := i
			i++
			for i < n && isWordPart(sql[i]) {
				i++
			}
			raw := sql[start:i]
			tokens = append(tokens, Token{
				Kind:  TokWord,
				Raw:   raw,
				Upper: strings.ToUpper(raw),
				Start: start,
				End:   i,
			})
			continue
		}

		// Multi-char operators.
		if i+1 < n {
			two := sql[i : i+2]
			switch two {
			case "::", "<>", "!=", "<=", ">=", "||", "->>", "->":
				tokens = append(tokens, Token{Kind: TokOperator, Raw: two, Start: i, End: i + 2})
				i += 2
				continue
			}
		}

		// Single-char operator or punctuation.
		tokens = append(tokens, Token{Kind: TokOperator, Raw: sql[i : i+1], Start: i, End: i + 1})
		i++
	}

	tokens = append(tokens, Token{Kind: TokEOF, Start: n, End: n})
	return tokens, nil
}

func parseDollarTagEnd(sql string, start int) (int, bool) {
	n := len(sql)
	if start >= n || sql[start] != '$' {
		return 0, false
	}
	i := start + 1
	if i < n && sql[i] == '$' {
		return i, true
	}
	if i >= n || (!isAlpha(sql[i]) && sql[i] != '_') {
		return 0, false
	}
	i++
	for i < n {
		c := sql[i]
		if c == '$' {
			return i, true
		}
		if !isAlpha(c) && !isDigit(c) && c != '_' {
			return 0, false
		}
		i++
	}
	return 0, false
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f' || unicode.IsSpace(rune(b))
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isWordStart(b byte) bool {
	return isAlpha(b) || b == '_'
}

func isWordPart(b byte) bool {
	return isAlpha(b) || isDigit(b) || b == '_' || b == '$'
}
