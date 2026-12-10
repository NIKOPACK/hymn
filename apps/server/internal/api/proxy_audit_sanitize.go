package api

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/hymn-dev/hymn/apps/server/internal/replay"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sqlast"
)

var (
	auditSecretKVRegex = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api_key|apikey|authorization|credential)\s*([:=])\s*([^\s,;'"&]+|'[^']*'|"[^"]*")`)
	auditBearerRegex   = regexp.MustCompile(`(?i)\b(Bearer|Basic|Token)\s+[A-Za-z0-9._~+/=-]{4,}`)
)

var sshSensitiveValueFlags = map[string]struct{}{
	"-h": {}, "--header": {},
	"-u": {}, "--user": {},
	"-p": {}, "--password": {}, "--passwd": {},
	"--token": {}, "--api-key": {}, "--apikey": {},
	"--secret": {}, "--key": {}, "--auth": {},
	"-d": {}, "--data": {}, "--data-raw": {}, "--data-binary": {},
	"-f": {}, "--form": {},
	"-b": {}, "--cookie": {},
	"-e": {}, "--env": {},
}

func sanitizeSQLForAudit(rawSQL string) string {
	trimmed := strings.TrimSpace(rawSQL)
	if trimmed == "" {
		return ""
	}
	tokens, err := sqlast.Lex(trimmed)
	if err != nil || len(tokens) <= 1 {
		return "[REDACTED_INVALID_SQL]"
	}
	toks := tokens[:len(tokens)-1]
	var b strings.Builder
	prevUpper := ""
	for i, t := range toks {
		part := t.Raw
		switch t.Kind {
		case sqlast.TokString:
			part = "?"
		case sqlast.TokNumber:
			if prevUpper != "LIMIT" && prevUpper != "OFFSET" {
				part = "?"
			}
		}
		if i > 0 {
			prev := toks[i-1]
			noSpace := (t.Kind == sqlast.TokComma || t.Kind == sqlast.TokSemicolon || t.Kind == sqlast.TokRParen) ||
				(prev.Kind == sqlast.TokLParen) ||
				(t.Kind == sqlast.TokOperator && t.Raw == ".") ||
				(prev.Kind == sqlast.TokOperator && prev.Raw == ".")
			if !noSpace {
				b.WriteByte(' ')
			}
		}
		b.WriteString(part)
		if t.Kind == sqlast.TokWord {
			prevUpper = t.Upper
		} else {
			prevUpper = ""
		}
	}
	return b.String()
}

func sanitizeURLForAudit(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		base := strings.SplitN(trimmed, "?", 2)[0]
		base = strings.SplitN(base, "#", 2)[0]
		if schemeIdx := strings.Index(base, "://"); schemeIdx >= 0 {
			rest := base[schemeIdx+3:]
			slashIdx := strings.IndexByte(rest, '/')
			authority := rest
			pathPart := ""
			if slashIdx >= 0 {
				authority = rest[:slashIdx]
				pathPart = rest[slashIdx:]
			}
			if atIdx := strings.LastIndexByte(authority, '@'); atIdx >= 0 {
				base = base[:schemeIdx+3] + "[REDACTED]@" + authority[atIdx+1:] + pathPart
			}
		}
		return sanitizeAuditError(base)
	}
	parsed.User = nil
	parsed.Fragment = ""
	rawQuery := parsed.RawQuery
	parsed.RawQuery = ""
	base := parsed.String()
	if rawQuery == "" {
		return base
	}
	qVals, qErr := url.ParseQuery(rawQuery)
	if qErr != nil || len(qVals) == 0 {
		return base + "?[REDACTED]"
	}
	keys := make([]string, 0, len(qVals))
	for k := range qVals {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, url.QueryEscape(k)+"=[REDACTED]")
	}
	return base + "?" + strings.Join(parts, "&")
}

func sanitizeHTTPForAudit(method, relPath, resolvedURL string) (string, string) {
	normMethod := strings.ToUpper(strings.TrimSpace(method))
	cleanPath := sanitizeURLForAudit(relPath)
	cleanResolved := sanitizeURLForAudit(resolvedURL)
	if normMethod == "" {
		return cleanPath, cleanResolved
	}
	return normMethod + " " + cleanPath, cleanResolved
}

func sanitizeSSHForAudit(rawCmd string, tokens []string) string {
	if len(tokens) == 0 {
		fields := strings.Fields(strings.TrimSpace(rawCmd))
		if len(fields) == 0 {
			return ""
		}
		head := fields[0]
		if eq := strings.IndexByte(head, '='); eq > 0 {
			head = head[:eq+1] + "[REDACTED]"
		}
		if len(fields) > 1 {
			return head + " [REDACTED]"
		}
		return head
	}

	out := make([]string, 0, len(tokens))
	redactNext := false
	for i, tok := range tokens {
		if i == 0 {
			out = append(out, tok)
			continue
		}
		if redactNext {
			out = append(out, "[REDACTED]")
			redactNext = false
			continue
		}
		lower := strings.ToLower(tok)
		if strings.Contains(tok, "://") {
			out = append(out, sanitizeURLForAudit(tok))
			continue
		}
		if eq := strings.IndexByte(tok, '='); eq > 0 {
			out = append(out, tok[:eq+1]+"[REDACTED]")
			continue
		}
		if _, isSensitiveFlag := sshSensitiveValueFlags[lower]; isSensitiveFlag {
			out = append(out, tok)
			redactNext = true
			continue
		}
		// Redact attached short-flag secret values such as mysql -pSecret, curl -uuser:pass, curl -H"Authorization: ...", curl -d'...'.
		if len(tok) > 2 && tok[0] == '-' && tok[1] != '-' {
			shortPrefix := strings.ToLower(tok[:2])
			if _, isSensitiveFlag := sshSensitiveValueFlags[shortPrefix]; isSensitiveFlag {
				out = append(out, tok[:2]+"[REDACTED]")
				continue
			}
		}
		if strings.Contains(tok, "@") {
			out = append(out, "[REDACTED]")
			continue
		}
		out = append(out, tok)
	}
	return sanitizeAuditError(strings.Join(out, " "))
}

func sanitizeAuditError(errMsg string) string {
	trimmed := strings.TrimSpace(errMsg)
	if trimmed == "" {
		return ""
	}
	scrubbed := auditBearerRegex.ReplaceAllString(trimmed, "$1 [REDACTED]")
	scrubbed = auditSecretKVRegex.ReplaceAllString(scrubbed, "$1$2[REDACTED]")
	return replay.ScrubLogText(scrubbed)
}
