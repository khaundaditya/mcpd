// Package tenant provides multi-tenancy support for mcpd.
//
// It provides:
//   - Tenant identification from authentication claims and/or HTTP headers
//   - Context propagation (WithTenantID / TenantFromContext)
//   - Tenant-aware tool/resource/prompt registry isolation (overlay model)
//   - Middleware for automatic tenant extraction and injection
//
// Tenant identification strategies:
//   - "claim": extract from Identity.Claims[claimKey] (default: "tenant")
//   - "header": extract from HTTP header (default: "X-Tenant-Id")
//   - "both": try claim first, fall back to header
//
// Registry isolation modes:
//   - "shared": all tenants see all tools (default, backward-compatible)
//   - "isolated": tenants only see tools explicitly assigned to them
//   - "overlay": tenants see global tools plus their tenant-specific tools
package tenant
