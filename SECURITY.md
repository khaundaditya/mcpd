# Security Policy

## Supported Versions

| Version | Supported          |
|---------|--------------------|
| latest  | :white_check_mark: |

As a pre-1.0 project, only the latest release receives security fixes.

After v1.0, we will support the latest minor release and the previous minor release with security patches.

## Reporting a Vulnerability

**Do NOT open a public GitHub issue for security vulnerabilities.**

### How to Report

1. **GitHub Security Advisories (preferred):** Use [GitHub's private vulnerability reporting](https://github.com/mcp-framework/mcpd/security/advisories/new)
2. **Email:** Send details to **security@mcp-framework.dev**

### What to Include

- Description of the vulnerability
- Steps to reproduce
- Affected versions
- Potential impact
- Any suggested fix (optional)

### Response Timeline

| Stage | SLA |
|-------|-----|
| Acknowledgment | 48 hours |
| Initial assessment | 5 business days |
| Fix development | 30 days (critical), 90 days (others) |
| Public disclosure | After fix is released |

### Process

1. We acknowledge receipt within 48 hours
2. We assess severity using CVSS v3.1
3. We develop and test a fix privately
4. We coordinate disclosure timing with the reporter
5. We release the fix and publish a security advisory
6. We request a CVE if applicable

### Recognition

We appreciate responsible disclosure and will credit reporters in our security advisories (unless you prefer to remain anonymous).

## Security Best Practices for Users

- Always run the latest version
- Use TLS for all network transports
- Enable authentication and authorization
- Follow the [Security Hardening Guide](docs/security.md)
- Regularly update dependencies
- Monitor the [GitHub Security Advisories](https://github.com/mcp-framework/mcpd/security/advisories) feed
