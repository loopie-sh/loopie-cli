package sqlguard

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/loopie/cli/pkg/exitcode"
)

// AllowedStatements lists permitted read-only and metadata query prefixes.
var AllowedStatements = []string{
	"SELECT",
	"WITH",
	"SHOW",
	"DESCRIBE",
	"DESC",
	"EXPLAIN",
	"EXISTS",
}

// DisallowedKeywords lists high-risk mutating keywords blocked by the client guardrail.
var DisallowedKeywords = []string{
	"DROP",
	"ALTER",
	"TRUNCATE",
	"INSERT",
	"CREATE",
	"RENAME",
	"OPTIMIZE",
	"SYSTEM",
	"KILL",
	"ATTACH",
	"DETACH",
	"GRANT",
	"REVOKE",
	"DELETE",
	"UPDATE",
	"SET",
	"USE",
	"REPLACE",
	"EXCHANGE",
	"BACKUP",
	"RESTORE",
	"OUTFILE",
}

var disallowedKeywordSet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(DisallowedKeywords))
	for _, k := range DisallowedKeywords {
		m[k] = struct{}{}
	}
	return m
}()

var restrictedSchemas = map[string]struct{}{
	"system":             {},
	"information_schema": {},
}

var restrictedTableFunctions = map[string]struct{}{
	"url":                     {},
	"urlcluster":              {},
	"s3":                      {},
	"s3cluster":               {},
	"file":                    {},
	"filecluster":             {},
	"hdfs":                    {},
	"hdfscluster":             {},
	"executable":              {},
	"executablepool":          {},
	"jdbc":                    {},
	"odbc":                    {},
	"sqlite":                  {},
	"mongodb":                 {},
	"redis":                   {},
	"remote":                  {},
	"remotesecure":            {},
	"cluster":                 {},
	"clusterallreplicas":      {},
	"gcs":                     {},
	"azureblobstorage":        {},
	"azureblobstoragecluster": {},
	"iceberg":                 {},
	"deltalake":               {},
	"hudi":                    {},
	"hive":                    {},
	"input":                   {},
	"dictionary":              {},
	"mysql":                   {},
	"postgresql":              {},
}

type sqlTokenKind int

const (
	tokWord sqlTokenKind = iota
	tokQuotedIdent
	tokString
	tokNumber
	tokLParen
	tokRParen
	tokDot
	tokSemicolon
	tokPunct
)

type sqlToken struct {
	kind sqlTokenKind
	val  string
}

func isWordStart(r rune) bool {
	return unicode.IsLetter(r) || r == '_'
}

func isWordPart(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
}

// tokenizeSQL performs a lightweight lexical scan over SQL:
// skips whitespace and comments (--, #, /* */), recognizes single/double/backtick quotes,
// and returns an error on unclosed quotes or block comments.
func tokenizeSQL(sql string) ([]sqlToken, error) {
	var tokens []sqlToken
	n := len(sql)
	i := 0

	for i < n {
		ch := sql[i]

		// 1. Whitespace
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\v' || ch == '\f' {
			i++
			continue
		}

		// 2. Line comment -- ...
		if ch == '-' && i+1 < n && sql[i+1] == '-' {
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			continue
		}

		// 3. ClickHouse line comment # ...
		if ch == '#' {
			i++
			for i < n && sql[i] != '\n' {
				i++
			}
			continue
		}

		// 4. Block comment /* ... */
		if ch == '/' && i+1 < n && sql[i+1] == '*' {
			i += 2
			closed := false
			for i < n {
				if sql[i] == '*' && i+1 < n && sql[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, exitcode.NewInvalidArgs("Unclosed block comment '/*' in SQL query.")
			}
			continue
		}

		// 5. Single-quoted string literal '...'
		if ch == '\'' {
			start := i
			i++
			closed := false
			for i < n {
				if sql[i] == '\\' {
					if i+1 < n {
						i += 2
						continue
					}
					break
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
				return nil, exitcode.NewInvalidArgs("Unclosed single-quoted string literal in SQL query.")
			}
			tokens = append(tokens, sqlToken{kind: tokString, val: sql[start:i]})
			continue
		}

		// 6. Double-quoted or backtick-quoted identifier "..." / `...`
		if ch == '"' || ch == '`' {
			quote := ch
			i++
			var ident strings.Builder
			closed := false
			for i < n {
				if sql[i] == '\\' {
					if i+1 < n {
						ident.WriteByte(sql[i+1])
						i += 2
						continue
					}
					break
				}
				if sql[i] == quote {
					if i+1 < n && sql[i+1] == quote {
						ident.WriteByte(quote)
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				ident.WriteByte(sql[i])
				i++
			}
			if !closed {
				return nil, exitcode.NewInvalidArgs(fmt.Sprintf("Unclosed %c-quoted identifier in SQL query.", quote))
			}
			tokens = append(tokens, sqlToken{kind: tokQuotedIdent, val: ident.String()})
			continue
		}

		// 7. Single-character structural tokens
		switch ch {
		case '(':
			tokens = append(tokens, sqlToken{kind: tokLParen, val: "("})
			i++
			continue
		case ')':
			tokens = append(tokens, sqlToken{kind: tokRParen, val: ")"})
			i++
			continue
		case '.':
			tokens = append(tokens, sqlToken{kind: tokDot, val: "."})
			i++
			continue
		case ';':
			tokens = append(tokens, sqlToken{kind: tokSemicolon, val: ";"})
			i++
			continue
		}

		// 8. Numeric literal
		if ch >= '0' && ch <= '9' {
			start := i
			i++
			for i < n && ((sql[i] >= '0' && sql[i] <= '9') || sql[i] == '.' || sql[i] == 'e' || sql[i] == 'E' || sql[i] == 'x' || sql[i] == 'X' || (sql[i] >= 'a' && sql[i] <= 'f') || (sql[i] >= 'A' && sql[i] <= 'F')) {
				i++
			}
			tokens = append(tokens, sqlToken{kind: tokNumber, val: sql[start:i]})
			continue
		}

		// 9. Identifier / keyword
		r, size := utf8.DecodeRuneInString(sql[i:])
		if isWordStart(r) {
			start := i
			i += size
			for i < n {
				rNext, szNext := utf8.DecodeRuneInString(sql[i:])
				if !isWordPart(rNext) {
					break
				}
				i += szNext
			}
			tokens = append(tokens, sqlToken{kind: tokWord, val: sql[start:i]})
			continue
		}

		// 10. Other punctuation / operators
		tokens = append(tokens, sqlToken{kind: tokPunct, val: sql[i : i+size]})
		i += size
	}

	return tokens, nil
}

func checkMultiStatementTokens(tokens []sqlToken) error {
	for idx, tok := range tokens {
		if tok.kind == tokSemicolon && idx < len(tokens)-1 {
			return exitcode.NewInvalidArgs(
				"Multiple SQL statements detected (found unescaped semicolon ';'). Loopie CLI enforces single-statement execution for safety.",
				"https://loopie.one/docs/query/security",
			)
		}
	}
	return nil
}

// ValidateSQL runs client-side lexical guardrails (read-only enforcement, single-statement check, and restricted schema/function blocking).
func ValidateSQL(rawSQL string) error {
	trimmed := strings.TrimSpace(rawSQL)
	if trimmed == "" {
		return exitcode.NewInvalidArgs("SQL query cannot be empty.")
	}

	tokens, err := tokenizeSQL(trimmed)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return exitcode.NewInvalidArgs("SQL query contains only comments or empty tokens.")
	}

	if err := checkMultiStatementTokens(tokens); err != nil {
		return err
	}

	// Allow parenthesized read-only queries, e.g. (SELECT ...) UNION ALL (SELECT ...).
	firstIdx := 0
	for firstIdx < len(tokens) && tokens[firstIdx].kind == tokLParen {
		firstIdx++
	}
	if firstIdx >= len(tokens) {
		return exitcode.NewInvalidArgs("SQL query contains no executable statement.")
	}

	firstTok := tokens[firstIdx]
	if firstTok.kind != tokWord {
		return exitcode.NewInvalidArgs(
			fmt.Sprintf("Forbidden query statement starting with '%s'. Loopie CLI only permits read-only analytical queries (%s).",
				firstTok.val, strings.Join(AllowedStatements, ", ")),
			"https://loopie.one/docs/query/security",
		)
	}

	firstUpper := strings.ToUpper(firstTok.val)
	allowed := false
	for _, prefix := range AllowedStatements {
		if firstUpper == prefix {
			allowed = true
			break
		}
	}

	if !allowed {
		return exitcode.NewInvalidArgs(
			fmt.Sprintf("Forbidden query statement: '%s'. Loopie CLI only permits read-only analytical queries (%s).",
				firstUpper, strings.Join(AllowedStatements, ", ")),
			"https://loopie.one/docs/query/security",
		)
	}

	// Deep lexical check: mutating verbs, restricted system schemas (including quoted), and external table functions.
	for i, tok := range tokens {
		if tok.kind == tokWord {
			upperVal := strings.ToUpper(tok.val)
			if _, blocked := disallowedKeywordSet[upperVal]; blocked {
				return exitcode.NewInvalidArgs(
					fmt.Sprintf("Dangerous DDL/DML operation '%s' blocked by Loopie client guardrail.", upperVal),
					"https://loopie.one/docs/query/security",
				)
			}
		}

		if tok.kind == tokWord || tok.kind == tokQuotedIdent {
			lowerVal := strings.ToLower(tok.val)
			if _, isRestrictedSchema := restrictedSchemas[lowerVal]; isRestrictedSchema {
				return exitcode.NewInvalidArgs(
					fmt.Sprintf("Access to restricted system schema '%s' is blocked by Loopie client guardrail.", lowerVal),
					"https://loopie.one/docs/query/security",
				)
			}
			if _, isRestrictedFn := restrictedTableFunctions[lowerVal]; isRestrictedFn {
				if i+1 < len(tokens) && tokens[i+1].kind == tokLParen {
					return exitcode.NewInvalidArgs(
						fmt.Sprintf("External table function '%s(...)' is blocked by Loopie client guardrail.", lowerVal),
						"https://loopie.one/docs/query/security",
					)
				}
			}
		}
	}

	return nil
}

// BuildClickHouseSettings builds ClickHouse safety guardrail settings.
func BuildClickHouseSettings(timeoutSec int, maxRows int64, readOnly bool) map[string]string {
	settings := make(map[string]string)
	if readOnly {
		settings["readonly"] = "1"
	}
	if timeoutSec > 0 {
		settings["max_execution_time"] = fmt.Sprintf("%d", timeoutSec)
	}
	if maxRows > 0 {
		settings["max_rows_to_read"] = fmt.Sprintf("%d", maxRows)
	}
	// Result-set overflow circuit breaker.
	settings["max_result_rows"] = "100000"
	settings["result_overflow_mode"] = "break"
	return settings
}
