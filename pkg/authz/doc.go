// Package authz provides authorization and policy engine implementations
// for the MCP server framework.
//
// # Policy Engine Interface
//
// The core [PolicyEngine] interface evaluates authorization requests and
// returns Allow, Deny, or Abstain decisions. Multiple engines can be chained
// via [ChainEngine] with deny-by-default semantics.
//
// # Built-in Engines
//
//   - [RBACEngine] — Role-Based Access Control with role-to-tool permission mapping
//   - [ABACEngine] — Attribute-Based Access Control with context-aware conditions
//   - [ChainEngine] — Chains multiple engines; first non-Abstain decision wins
//   - [AllowAll] / [DenyAll] — Simple policy engines for testing and defaults
//
// # Authorizer
//
// [Authorizer] provides a callable authorization check that integrates with
// MCP handlers without coupling to HTTP middleware.
//
// # Context-Aware Conditions (ABAC)
//
// ABAC rules support conditions based on: role, action, resource, claim, IP (CIDR),
// time window, tenant, auth method, and arbitrary request attributes.
package authz
