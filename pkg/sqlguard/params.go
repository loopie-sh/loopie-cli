package sqlguard

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseParamFlags parses CLI key=value parameter flags.
func ParseParamFlags(raw []string) (map[string]string, error) {
	params := make(map[string]string)
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		parts := strings.SplitN(p, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid parameter format '%s', expected key=value", p)
		}
		k := strings.TrimSpace(parts[0])
		v := strings.TrimSpace(parts[1])
		if k == "" {
			return nil, fmt.Errorf("empty parameter key in '%s'", p)
		}
		params[k] = v
	}
	return params, nil
}

func isSafeNumericLiteral(val string) bool {
	if val == "" {
		return false
	}
	unsigned := val
	if unsigned[0] == '+' || unsigned[0] == '-' {
		unsigned = unsigned[1:]
	}
	if unsigned == "" || unsigned[0] < '0' || unsigned[0] > '9' {
		return false
	}
	// Keep multi-digit leading-zero strings like "00123" or "01" as strings, while allowing "0", "0.5", "-0.5".
	if len(unsigned) > 1 && unsigned[0] == '0' && unsigned[1] >= '0' && unsigned[1] <= '9' {
		return false
	}
	// Reject underscores, hex floats, and NaN/Inf literals.
	if strings.ContainsAny(val, "_xXpP") {
		return false
	}
	f, err := strconv.ParseFloat(val, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return false
	}
	return true
}

// EscapeSQLLiteral safely escapes a value with type awareness.
func EscapeSQLLiteral(val string) string {
	val = strings.TrimSpace(val)

	// 1. Strict decimal numbers (prevent NaN/Inf/leading-zero codes from being emitted unquoted).
	if isSafeNumericLiteral(val) {
		return val
	}

	// 2. Booleans
	if strings.EqualFold(val, "true") {
		return "1"
	}
	if strings.EqualFold(val, "false") {
		return "0"
	}

	// 3. Strings (escape backslashes, NUL bytes, and single quotes, then wrap in single quotes).
	escaped := strings.ReplaceAll(val, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\x00", "\\0")
	escaped = strings.ReplaceAll(escaped, "'", "''")
	return fmt.Sprintf("'%s'", escaped)
}

func isParamIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isParamIdentStr(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isParamIdentByte(s[i]) {
			return false
		}
	}
	return true
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

// BindParameters replaces SQL parameter placeholders in a single lexical pass.
// Skips single/double/backtick quotes, -- and # line comments, /* */ block comments, and ::Type casts;
// writes literals directly to strings.Builder to avoid double-substitution injection and regex $ expansion.
func BindParameters(sql string, params map[string]string) (string, error) {
	if len(params) == 0 {
		return sql, nil
	}

	escaped := make(map[string]string, len(params))
	for k, v := range params {
		escaped[k] = EscapeSQLLiteral(v)
	}

	var sb strings.Builder
	sb.Grow(len(sql))

	n := len(sql)
	i := 0
	for i < n {
		ch := sql[i]

		// 1. Single-quoted string '...' (supports '' and \' escapes)
		if ch == '\'' {
			start := i
			i++
			for i < n {
				if sql[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sql[i] == '\'' {
					if i+1 < n && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			sb.WriteString(sql[start:i])
			continue
		}

		// 2. Double-quoted identifier/string "..."
		if ch == '"' {
			start := i
			i++
			for i < n {
				if sql[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sql[i] == '"' {
					if i+1 < n && sql[i+1] == '"' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			sb.WriteString(sql[start:i])
			continue
		}

		// 3. Backtick-quoted identifier `...`
		if ch == '`' {
			start := i
			i++
			for i < n {
				if sql[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if sql[i] == '`' {
					if i+1 < n && sql[i+1] == '`' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			sb.WriteString(sql[start:i])
			continue
		}

		// 4. Line comment -- ...
		if ch == '-' && i+1 < n && sql[i+1] == '-' {
			start := i
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
			sb.WriteString(sql[start:i])
			continue
		}

		// 5. ClickHouse line comment # ...
		if ch == '#' {
			start := i
			i++
			for i < n && sql[i] != '\n' {
				i++
			}
			sb.WriteString(sql[start:i])
			continue
		}

		// 6. Block comment /* ... */
		if ch == '/' && i+1 < n && sql[i+1] == '*' {
			start := i
			i += 2
			for i < n {
				if sql[i] == '*' && i+1 < n && sql[i+1] == '/' {
					i += 2
					break
				}
				i++
			}
			sb.WriteString(sql[start:i])
			continue
		}

		// 7. {{ key }} double-brace placeholder
		if ch == '{' && i+1 < n && sql[i+1] == '{' {
			j := i + 2
			for j < n && isASCIIWhitespace(sql[j]) {
				j++
			}
			keyStart := j
			for j < n && !isASCIIWhitespace(sql[j]) && sql[j] != '}' {
				j++
			}
			key := sql[keyStart:j]
			for j < n && isASCIIWhitespace(sql[j]) {
				j++
			}
			if key != "" && j+1 < n && sql[j] == '}' && sql[j+1] == '}' {
				if lit, ok := escaped[key]; ok {
					sb.WriteString(lit)
					i = j + 2
					continue
				}
			}
			sb.WriteString("{{")
			i += 2
			continue
		}

		// 8. {key} or {key:Type} brace placeholder
		if ch == '{' {
			j := i + 1
			for j < n && sql[j] != '}' && sql[j] != '{' && sql[j] != '\n' {
				j++
			}
			if j < n && sql[j] == '}' {
				inner := sql[i+1 : j]
				var key string
				valid := false
				if colonIdx := strings.IndexByte(inner, ':'); colonIdx >= 0 {
					key = inner[:colonIdx]
					typePart := inner[colonIdx+1:]
					valid = key != "" && isParamIdentStr(typePart)
				} else {
					key = inner
					valid = key != ""
				}
				if valid {
					if lit, ok := escaped[key]; ok {
						sb.WriteString(lit)
						i = j + 1
						continue
					}
				}
			}
			sb.WriteByte('{')
			i++
			continue
		}

		// 9. ::Type cast and :key colon placeholder
		if ch == ':' {
			if i+1 < n && sql[i+1] == ':' {
				sb.WriteString("::")
				i += 2
				continue
			}
			if (i == 0 || !isParamIdentByte(sql[i-1])) && i+1 < n && isParamIdentByte(sql[i+1]) {
				j := i + 1
				for j < n && isParamIdentByte(sql[j]) {
					j++
				}
				key := sql[i+1 : j]
				if lit, ok := escaped[key]; ok {
					sb.WriteString(lit)
					i = j
					continue
				}
				sb.WriteString(sql[i:j])
				i = j
				continue
			}
			sb.WriteByte(':')
			i++
			continue
		}

		sb.WriteByte(ch)
		i++
	}

	return sb.String(), nil
}
