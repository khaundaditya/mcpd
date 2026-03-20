package middleware

import (
	"regexp"
	"strings"
)

// Redactor replaces sensitive patterns in strings (for log output).
type Redactor struct {
	patterns []*regexp.Regexp
	replace  string
}

// DefaultRedactPatterns returns regex patterns for common secrets.
var DefaultRedactPatterns = []string{
	`(?i)(password|passwd|pwd)\s*[=:]\s*\S+`,
	`(?i)(token|secret|api[_-]?key)\s*[=:]\s*\S+`,
	`(?i)(authorization)\s*[=:]\s*\S+`,
	`(?i)bearer\s+\S+`,
	`(?i)(access_token|refresh_token)\s*[=:]\s*\S+`,
}

// NewRedactor creates a new Redactor with the given patterns.
func NewRedactor(patterns []string) *Redactor {
	compiled := make([]*regexp.Regexp, 0, len(patterns))
	for _, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			continue // skip invalid patterns
		}
		compiled = append(compiled, re)
	}
	return &Redactor{
		patterns: compiled,
		replace:  "[REDACTED]",
	}
}

// Redact replaces all sensitive patterns in the input string.
func (r *Redactor) Redact(s string) string {
	for _, re := range r.patterns {
		s = re.ReplaceAllString(s, r.replace)
	}
	return s
}

// RedactMap redacts values for known sensitive keys in a map.
// Keys matched (case-insensitive): password, secret, token, key, authorization.
func RedactMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	sensitiveKeys := []string{"password", "secret", "token", "key", "authorization", "api_key", "apikey"}
	result := make(map[string]any, len(m))
	for k, v := range m {
		lower := strings.ToLower(k)
		redacted := false
		for _, sk := range sensitiveKeys {
			if strings.Contains(lower, sk) {
				result[k] = "[REDACTED]"
				redacted = true
				break
			}
		}
		if !redacted {
			result[k] = v
		}
	}
	return result
}
