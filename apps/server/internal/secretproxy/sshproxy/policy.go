// Package sshproxy implements strict SSH command tokenization, policy validation, and verified-host-key execution.
package sshproxy

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

var (
	// ErrInvalidCommand indicates an empty or syntactically malformed SSH command.
	ErrInvalidCommand = errors.New("sshproxy: invalid command")
	// ErrPolicyBlocked indicates a command violates metacharacter or destructive-command policy.
	ErrPolicyBlocked = errors.New("sshproxy: command blocked by policy")
)

// CommandVerdict describes the parsed command classification and safety outcome.
type CommandVerdict struct {
	Tokens       []string
	ActionClass  string // "read" | "write"
	Normalized   string
	ShellCommand string
}

var forbiddenMetachars = []string{
	";", "&&", "||", "|", "`", "$(", "${", "$", "\\", ">>", ">", "<", "\n", "\r", "\x00", "&",
}

var readOnlySingleCommands = map[string]struct{}{
	"ls":     {},
	"cat":    {},
	"head":   {},
	"tail":   {},
	"grep":   {},
	"ps":     {},
	"df":     {},
	"free":   {},
	"ss":     {},
	"uptime": {},
	"whoami": {},
}

var blockedShellAndExecWrappers = map[string]struct{}{
	"sh":    {},
	"bash":  {},
	"zsh":   {},
	"dash":  {},
	"ash":   {},
	"ksh":   {},
	"csh":   {},
	"tcsh":  {},
	"fish":  {},
	"su":    {},
	"xargs": {},
	"eval":  {},
	"exec":  {},
}

var privilegeEnvWrappers = map[string]struct{}{
	"sudo":    {},
	"doas":    {},
	"env":     {},
	"nohup":   {},
	"timeout": {},
	"nice":    {},
	"ionice":  {},
	"chrt":    {},
}

// ValidateCommand tokenizes rawCmd, forbids shell chaining/redirection/subshells, blocks destructive commands, and classifies read vs write.
func ValidateCommand(rawCmd string, isOwner bool) (CommandVerdict, error) {
	trimmed := strings.TrimSpace(rawCmd)
	if trimmed == "" {
		return CommandVerdict{}, fmt.Errorf("%w: command is required", ErrInvalidCommand)
	}

	for _, meta := range forbiddenMetachars {
		if strings.Contains(trimmed, meta) {
			return CommandVerdict{}, fmt.Errorf("%w: shell metacharacter %q is forbidden", ErrPolicyBlocked, meta)
		}
	}

	tokens, err := tokenizeCommand(trimmed)
	if err != nil {
		return CommandVerdict{}, err
	}
	if len(tokens) == 0 {
		return CommandVerdict{}, fmt.Errorf("%w: command is required", ErrInvalidCommand)
	}
	for _, tok := range tokens {
		for _, meta := range forbiddenMetachars {
			if strings.Contains(tok, meta) {
				return CommandVerdict{}, fmt.Errorf("%w: shell metacharacter %q is forbidden", ErrPolicyBlocked, meta)
			}
		}
	}

	if reason, cat := checkCommandAndWrappers(tokens); reason != "" {
		if cat == destructiveUniversal || !isOwner {
			return CommandVerdict{}, fmt.Errorf("%w: %s", ErrPolicyBlocked, reason)
		}
	}

	actionClass := "write"
	if isReadOnlyDiagnostic(tokens) {
		actionClass = "read"
	}

	return CommandVerdict{
		Tokens:       tokens,
		ActionClass:  actionClass,
		Normalized:   strings.Join(tokens, " "),
		ShellCommand: ShellQuoteArgs(tokens),
	}, nil
}

// ShellQuoteArgs POSIX single-quotes every token so the remote SSH shell cannot perform
// word splitting, globbing, variable expansion, or command substitution.
func ShellQuoteArgs(tokens []string) string {
	quoted := make([]string, len(tokens))
	for i, tok := range tokens {
		quoted[i] = "'" + strings.ReplaceAll(tok, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// MatchesAllowedCommands reports whether tokens satisfy at least one configured allowedCommands pattern.
func MatchesAllowedCommands(tokens []string, allowedCommands []string) bool {
	if len(allowedCommands) == 0 {
		return true
	}
	for _, rawPat := range allowedCommands {
		trimmed := strings.TrimSpace(rawPat)
		if trimmed == "" {
			continue
		}
		patTokens, err := tokenizeCommand(trimmed)
		if err != nil || len(patTokens) == 0 {
			continue
		}
		if matchTokenPattern(tokens, patTokens) {
			return true
		}
	}
	return false
}

func matchTokenPattern(tokens, patTokens []string) bool {
	if patTokens[len(patTokens)-1] == "*" {
		prefix := patTokens[:len(patTokens)-1]
		if len(tokens) < len(prefix) {
			return false
		}
		for i, p := range prefix {
			if p != "*" && tokens[i] != p {
				return false
			}
		}
		return true
	}
	if len(tokens) != len(patTokens) {
		return false
	}
	for i, p := range patTokens {
		if p != "*" && tokens[i] != p {
			return false
		}
	}
	return true
}

func checkCommandAndWrappers(tokens []string) (string, destructiveSeverity) {
	inner, wrapperErr := unwrapPrivilegeWrappers(tokens)
	if wrapperErr != "" {
		return wrapperErr, destructiveUniversal
	}

	for _, candidate := range [][]string{tokens, inner} {
		cmd := path.Base(strings.ToLower(candidate[0]))
		if _, isBlocked := blockedShellAndExecWrappers[cmd]; isBlocked {
			return fmt.Sprintf("shell or execution wrapper %q is forbidden", cmd), destructiveUniversal
		}
		if reason, cat := checkDestructive(candidate); reason != "" {
			return reason, cat
		}
	}
	return "", destructiveNone
}

func unwrapPrivilegeWrappers(tokens []string) ([]string, string) {
	cur := slices.Clone(tokens)
	for len(cur) > 0 {
		cmd := path.Base(strings.ToLower(cur[0]))
		if _, isWrapper := privilegeEnvWrappers[cmd]; !isWrapper {
			return cur, ""
		}
		cur = cur[1:]
		switch cmd {
		case "sudo", "doas":
			for len(cur) > 0 {
				arg := cur[0]
				if arg == "--" {
					cur = cur[1:]
					break
				}
				if !strings.HasPrefix(arg, "-") {
					break
				}
				cur = cur[1:]
				if (arg == "-u" || arg == "-g" || arg == "-p" || arg == "-C" || arg == "-h" || arg == "-r" || arg == "-t") && len(cur) > 0 {
					cur = cur[1:]
				}
			}
		case "env":
			for len(cur) > 0 {
				arg := cur[0]
				if arg == "--" {
					cur = cur[1:]
					break
				}
				if strings.HasPrefix(arg, "-") {
					cur = cur[1:]
					if (arg == "-u" || arg == "-C" || arg == "-S") && len(cur) > 0 {
						cur = cur[1:]
					}
					continue
				}
				if strings.Contains(arg, "=") {
					cur = cur[1:]
					continue
				}
				break
			}
		case "timeout":
			for len(cur) > 0 && strings.HasPrefix(cur[0], "-") {
				arg := cur[0]
				cur = cur[1:]
				if (arg == "-k" || arg == "-s") && len(cur) > 0 {
					cur = cur[1:]
				}
			}
			if len(cur) > 0 {
				// Skip duration token.
				cur = cur[1:]
			}
		case "nice", "ionice", "chrt":
			for len(cur) > 0 && strings.HasPrefix(cur[0], "-") {
				arg := cur[0]
				cur = cur[1:]
				if (arg == "-n" || arg == "-c" || arg == "-p") && len(cur) > 0 {
					cur = cur[1:]
				}
			}
		}
		if len(cur) == 0 {
			return nil, fmt.Sprintf("wrapper %q missing target command", cmd)
		}
	}
	return nil, "missing target command"
}

type destructiveSeverity int

const (
	destructiveNone destructiveSeverity = iota
	destructiveNonOwner
	destructiveUniversal
)

func checkDestructive(tokens []string) (string, destructiveSeverity) {
	cmd := path.Base(strings.ToLower(tokens[0]))
	joinedLower := strings.ToLower(strings.Join(tokens, " "))

	for _, tok := range tokens {
		low := strings.ToLower(tok)
		if strings.Contains(low, "authorized_keys") {
			return "modifying or accessing authorized_keys is forbidden", destructiveUniversal
		}
	}

	if strings.HasPrefix(cmd, "mkfs") {
		return "filesystem formatting (mkfs) is forbidden", destructiveUniversal
	}

	if cmd == "rm" {
		hasRecursive := false
		hasNoPreserveRoot := false
		targetsRootOrSystem := false
		for _, arg := range tokens[1:] {
			low := strings.ToLower(arg)
			if low == "--no-preserve-root" {
				hasNoPreserveRoot = true
			}
			if strings.HasPrefix(low, "-") && !strings.HasPrefix(low, "--") {
				if strings.ContainsRune(low, 'r') {
					hasRecursive = true
				}
			}
			if low == "--recursive" {
				hasRecursive = true
			}
			cleaned := path.Clean(arg)
			if cleaned == "/" || cleaned == "/*" || cleaned == "/etc" || cleaned == "/usr" || cleaned == "/bin" || cleaned == "/boot" || cleaned == "/var" || cleaned == "/lib" {
				targetsRootOrSystem = true
			}
		}
		if hasNoPreserveRoot || (hasRecursive && targetsRootOrSystem) {
			return "destructive recursive root/system rm is forbidden", destructiveUniversal
		}
	}

	if cmd == "dd" {
		hasIf := false
		for _, arg := range tokens[1:] {
			low := strings.ToLower(arg)
			if strings.HasPrefix(low, "of=/dev/") {
				return "raw block device write (dd of=/dev/) is forbidden", destructiveUniversal
			}
			if strings.HasPrefix(low, "if=") {
				hasIf = true
			}
		}
		if hasIf {
			return "raw dd if= execution is forbidden", destructiveNonOwner
		}
	}

	if cmd == "chmod" && strings.Contains(joinedLower, "777") {
		for _, arg := range tokens[1:] {
			if path.Clean(arg) == "/" {
				return "chmod 777 / is forbidden", destructiveUniversal
			}
		}
		return "chmod 777 is forbidden", destructiveNonOwner
	}

	switch cmd {
	case "shutdown", "reboot", "halt", "poweroff":
		return fmt.Sprintf("host power command %q is forbidden", cmd), destructiveNonOwner
	case "init":
		if len(tokens) > 1 && (tokens[1] == "0" || tokens[1] == "6") {
			return "host runlevel shutdown/reboot is forbidden", destructiveNonOwner
		}
	}

	return "", destructiveNone
}

func isReadOnlyDiagnostic(tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	cmd := path.Base(strings.ToLower(tokens[0]))
	if _, ok := readOnlySingleCommands[cmd]; ok {
		return true
	}
	if cmd == "systemctl" && len(tokens) >= 2 && strings.ToLower(tokens[1]) == "status" {
		return true
	}
	if cmd == "docker" && len(tokens) >= 2 && strings.ToLower(tokens[1]) == "ps" {
		return true
	}
	return false
}

func tokenizeCommand(raw string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	var quote byte

	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(raw) {
				i++
				cur.WriteByte(raw[i])
				continue
			}
			if c == quote {
				quote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}

		switch c {
		case ' ', '\t':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'', '"':
			quote = c
			inToken = true
		case '\\':
			if i+1 >= len(raw) {
				return nil, fmt.Errorf("%w: trailing escape character", ErrInvalidCommand)
			}
			i++
			cur.WriteByte(raw[i])
			inToken = true
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}

	if quote != 0 {
		return nil, fmt.Errorf("%w: unclosed quote", ErrInvalidCommand)
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}
