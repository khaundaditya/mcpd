package config

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// envVarPattern matches ${VAR} and ${VAR:-default} in config values.
var envVarPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-((?:[^}\\]|\\.)*))?}`)

// Load reads a YAML or JSON config file, applies environment variable
// substitution, merges with defaults, and validates.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	return parse(data, path)
}

// LoadBytes parses config from raw bytes (YAML or JSON), applies
// environment variable substitution, merges with defaults, and validates.
func LoadBytes(data []byte) (*Config, error) {
	return parse(data, "<bytes>")
}

// parse handles the core config parsing pipeline:
// 1. Substitute env vars in the raw text
// 2. Start with defaults
// 3. Unmarshal on top (YAML/JSON)
// 4. Validate
func parse(data []byte, source string) (*Config, error) {
	// Step 1: Expand environment variable references in the raw text
	expanded := expandEnvVars(string(data))

	// Step 2: Start with production defaults
	cfg := Default()

	// Step 3: Detect format and unmarshal on top of defaults.
	// Try JSON first (since valid JSON is also valid YAML, but YAML
	// may not be valid JSON).
	trimmed := strings.TrimSpace(expanded)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		if err := json.Unmarshal([]byte(expanded), cfg); err != nil {
			return nil, fmt.Errorf("config: parse JSON from %s: %w", source, err)
		}
	} else {
		if err := yaml.Unmarshal([]byte(expanded), cfg); err != nil {
			return nil, fmt.Errorf("config: parse YAML from %s: %w", source, err)
		}
	}

	// Step 4: Validate
	if err := Validate(cfg); err != nil {
		return nil, fmt.Errorf("config: validate %s: %w", source, err)
	}

	return cfg, nil
}

// expandEnvVars replaces ${VAR} and ${VAR:-default} patterns with
// environment variable values or the specified defaults.
//
// Examples:
//
//	${PORT}           → os.Getenv("PORT")
//	${PORT:-8080}     → os.Getenv("PORT") or "8080"
//	${DB_PASS:-}      → os.Getenv("DB_PASS") or ""
func expandEnvVars(s string) string {
	return envVarPattern.ReplaceAllStringFunc(s, func(match string) string {
		sub := envVarPattern.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		name := sub[1]
		val, ok := os.LookupEnv(name)
		if ok {
			return val
		}
		// Use default value if provided
		if len(sub) >= 3 {
			return strings.ReplaceAll(sub[2], `\}`, "}")
		}
		return ""
	})
}

// ExpandEnvVars is exported for testing.
var ExpandEnvVars = expandEnvVars
