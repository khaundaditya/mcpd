package authz

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// Rule is a single ABAC policy rule evaluated against request attributes.
type Rule struct {
	// Name identifies this rule for logging/debugging.
	Name string

	// Effect is the decision when this rule matches: Allow or Deny.
	Effect Decision

	// Conditions are all evaluated; all must be true for the rule to match (AND logic).
	Conditions []Condition

	// Priority controls evaluation order. Lower = higher priority.
	// Rules with the same priority are evaluated in definition order.
	Priority int
}

// ConditionType represents the type of ABAC condition.
type ConditionType string

const (
	// CondRole checks if the identity has a specific role.
	CondRole ConditionType = "role"

	// CondAction checks if the action matches.
	CondAction ConditionType = "action"

	// CondResource checks if the resource matches (supports glob).
	CondResource ConditionType = "resource"

	// CondClaim checks an arbitrary identity claim.
	CondClaim ConditionType = "claim"

	// CondIP checks the client IP against a CIDR range.
	CondIP ConditionType = "ip"

	// CondTime checks if the request time falls within a time window.
	CondTime ConditionType = "time"

	// CondTenant checks the identity's tenant claim.
	CondTenant ConditionType = "tenant"

	// CondAuthMethod checks the authentication method.
	CondAuthMethod ConditionType = "auth_method"

	// CondAttribute checks a request-scoped attribute.
	CondAttribute ConditionType = "attribute"
)

// Operator represents the comparison operator for a condition.
type Operator string

const (
	OpEquals      Operator = "eq"
	OpNotEquals   Operator = "neq"
	OpContains    Operator = "contains"
	OpNotContains Operator = "not_contains"
	OpIn          Operator = "in"
	OpNotIn       Operator = "not_in"
	OpMatches     Operator = "matches" // glob/prefix match
)

// Condition is a single attribute check within a rule.
type Condition struct {
	// Type is the condition type (what attribute to check).
	Type ConditionType

	// Key is used for claim/attribute conditions to specify which claim/attribute.
	Key string

	// Operator is the comparison operator.
	Operator Operator

	// Value is the expected value (string, or comma-separated for "in" operator).
	Value string

	// Values is used for multi-value operators (in, not_in).
	Values []string
}

// ABACEngine implements Attribute-Based Access Control.
//
// Rules are evaluated in priority order (lower priority number = evaluated first).
// The first matching rule determines the outcome. If no rule matches, Abstain is returned
// to allow chaining with other engines (or deny-by-default at the chain level).
type ABACEngine struct {
	mu    sync.RWMutex
	rules []Rule
}

// NewABACEngine creates an ABAC engine with the given rules.
func NewABACEngine(rules []Rule) *ABACEngine {
	sorted := make([]Rule, len(rules))
	copy(sorted, rules)
	sortRules(sorted)
	return &ABACEngine{rules: sorted}
}

// Name returns "abac".
func (e *ABACEngine) Name() string { return "abac" }

// Evaluate checks the request against all rules in priority order.
func (e *ABACEngine) Evaluate(_ context.Context, req *Request) (*Result, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	for _, rule := range e.rules {
		if matchesAllConditions(rule.Conditions, req) {
			return &Result{
				Decision:      rule.Effect,
				Reason:        fmt.Sprintf("rule %q matched", rule.Name),
				MatchedPolicy: fmt.Sprintf("abac:%s", rule.Name),
			}, nil
		}
	}

	return &Result{
		Decision: Abstain,
		Reason:   "no ABAC rule matched",
	}, nil
}

// SetRules replaces the current rule set (for hot-reload).
func (e *ABACEngine) SetRules(rules []Rule) {
	sorted := make([]Rule, len(rules))
	copy(sorted, rules)
	sortRules(sorted)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.rules = sorted
}

// matchesAllConditions returns true if all conditions match the request.
func matchesAllConditions(conditions []Condition, req *Request) bool {
	for _, cond := range conditions {
		if !evaluateCondition(cond, req) {
			return false
		}
	}
	return true
}

// evaluateCondition evaluates a single condition against the request.
func evaluateCondition(cond Condition, req *Request) bool {
	switch cond.Type {
	case CondRole:
		return evalRole(cond, req)
	case CondAction:
		return evalAction(cond, req)
	case CondResource:
		return evalResource(cond, req)
	case CondClaim:
		return evalClaim(cond, req)
	case CondIP:
		return evalIP(cond, req)
	case CondTime:
		return evalTime(cond, req)
	case CondTenant:
		return evalTenant(cond, req)
	case CondAuthMethod:
		return evalAuthMethod(cond, req)
	case CondAttribute:
		return evalAttribute(cond, req)
	default:
		return false // unknown condition type → no match
	}
}

func evalRole(cond Condition, req *Request) bool {
	if req.Identity == nil {
		return false
	}
	roles := req.Identity.ClaimStrings("roles")
	switch cond.Operator {
	case OpEquals, OpContains, "":
		for _, r := range roles {
			if r == cond.Value {
				return true
			}
		}
		return false
	case OpNotEquals, OpNotContains:
		for _, r := range roles {
			if r == cond.Value {
				return false
			}
		}
		return true
	case OpIn:
		vals := resolveValues(cond)
		for _, r := range roles {
			for _, v := range vals {
				if r == v {
					return true
				}
			}
		}
		return false
	}
	return false
}

func evalAction(cond Condition, req *Request) bool {
	actual := string(req.Action)
	return compareString(cond.Operator, actual, cond.Value, resolveValues(cond))
}

func evalResource(cond Condition, req *Request) bool {
	switch cond.Operator {
	case OpMatches, "":
		return matchResource([]string{cond.Value}, req.Resource)
	case OpEquals:
		return req.Resource == cond.Value
	case OpNotEquals:
		return req.Resource != cond.Value
	case OpIn:
		vals := resolveValues(cond)
		for _, v := range vals {
			if req.Resource == v {
				return true
			}
		}
		return false
	}
	return false
}

func evalClaim(cond Condition, req *Request) bool {
	if req.Identity == nil {
		return false
	}
	val := req.Identity.ClaimString(cond.Key)
	return compareString(cond.Operator, val, cond.Value, resolveValues(cond))
}

func evalIP(cond Condition, req *Request) bool {
	if req.ClientIP == "" {
		return false
	}
	// Strip port if present
	host := req.ClientIP
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}

	switch cond.Operator {
	case OpEquals, "":
		// CIDR match
		if strings.Contains(cond.Value, "/") {
			_, cidr, err := net.ParseCIDR(cond.Value)
			if err != nil {
				return false
			}
			return cidr.Contains(ip)
		}
		return host == cond.Value
	case OpNotEquals:
		if strings.Contains(cond.Value, "/") {
			_, cidr, err := net.ParseCIDR(cond.Value)
			if err != nil {
				return true
			}
			return !cidr.Contains(ip)
		}
		return host != cond.Value
	case OpIn:
		vals := resolveValues(cond)
		for _, v := range vals {
			if strings.Contains(v, "/") {
				_, cidr, err := net.ParseCIDR(v)
				if err != nil {
					continue
				}
				if cidr.Contains(ip) {
					return true
				}
			} else if host == v {
				return true
			}
		}
		return false
	}
	return false
}

func evalTime(cond Condition, req *Request) bool {
	t := req.Time
	if t.IsZero() {
		t = time.Now()
	}
	switch cond.Operator {
	case OpEquals, "":
		// Value format: "HH:MM-HH:MM" (time window in UTC)
		return inTimeWindow(t, cond.Value)
	case OpNotEquals:
		return !inTimeWindow(t, cond.Value)
	}
	return false
}

func evalTenant(cond Condition, req *Request) bool {
	if req.Identity == nil {
		return false
	}
	tenant := req.Identity.ClaimString("tenant")
	return compareString(cond.Operator, tenant, cond.Value, resolveValues(cond))
}

func evalAuthMethod(cond Condition, req *Request) bool {
	if req.Identity == nil {
		return false
	}
	return compareString(cond.Operator, req.Identity.AuthMethod, cond.Value, resolveValues(cond))
}

func evalAttribute(cond Condition, req *Request) bool {
	if req.Attributes == nil {
		return false
	}
	val, ok := req.Attributes[cond.Key]
	if !ok {
		return false
	}
	str := fmt.Sprintf("%v", val)
	return compareString(cond.Operator, str, cond.Value, resolveValues(cond))
}

// --- helpers ---

func compareString(op Operator, actual, expected string, values []string) bool {
	switch op {
	case OpEquals, "":
		return actual == expected
	case OpNotEquals:
		return actual != expected
	case OpContains:
		return strings.Contains(actual, expected)
	case OpNotContains:
		return !strings.Contains(actual, expected)
	case OpIn:
		for _, v := range values {
			if actual == v {
				return true
			}
		}
		return false
	case OpNotIn:
		for _, v := range values {
			if actual == v {
				return false
			}
		}
		return true
	case OpMatches:
		return matchResource([]string{expected}, actual)
	}
	return false
}

func resolveValues(cond Condition) []string {
	if len(cond.Values) > 0 {
		return cond.Values
	}
	// Fall back to comma-separated Value
	if cond.Value == "" {
		return nil
	}
	parts := strings.Split(cond.Value, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func inTimeWindow(t time.Time, window string) bool {
	parts := strings.SplitN(window, "-", 2)
	if len(parts) != 2 {
		return false
	}
	start, err1 := time.Parse("15:04", strings.TrimSpace(parts[0]))
	end, err2 := time.Parse("15:04", strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return false
	}
	// Use UTC time-of-day
	utc := t.UTC()
	tod := time.Date(0, 1, 1, utc.Hour(), utc.Minute(), 0, 0, time.UTC)
	startTod := time.Date(0, 1, 1, start.Hour(), start.Minute(), 0, 0, time.UTC)
	endTod := time.Date(0, 1, 1, end.Hour(), end.Minute(), 0, 0, time.UTC)

	if endTod.Before(startTod) {
		// Window crosses midnight (e.g. "22:00-06:00")
		return !tod.Before(startTod) || tod.Before(endTod)
	}
	return !tod.Before(startTod) && tod.Before(endTod)
}

// sortRules sorts rules by priority (lower = first). Stable sort preserves
// definition order for rules with equal priority.
func sortRules(rules []Rule) {
	n := len(rules)
	for i := 1; i < n; i++ {
		for j := i; j > 0 && rules[j].Priority < rules[j-1].Priority; j-- {
			rules[j], rules[j-1] = rules[j-1], rules[j]
		}
	}
}
