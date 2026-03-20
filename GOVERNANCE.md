# Governance

This document describes the governance model for the mcpd project.

---

## Principles

1. **Openness** — All discussions, decisions, and roadmap plans happen in public
2. **Merit-based** — Influence is earned through consistent, quality contributions
3. **Consensus-seeking** — We prefer consensus; voting is the last resort

---

## Roles

### Contributor

Anyone who has had a PR merged into the project.

**Responsibilities:**
- Follow the [Code of Conduct](CODE_OF_CONDUCT.md)
- Sign off commits (DCO)

### Reviewer

Consistent contributors invited to review PRs.

**Requirements:**
- 5+ merged PRs demonstrating quality
- Understanding of project architecture
- Nominated by a Maintainer

**Responsibilities:**
- Review PRs in their area of expertise
- Provide constructive, timely feedback
- Help triage issues

### Maintainer

Write access to the repository. Can merge PRs and cut releases.

**Requirements:**
- 3+ months of active reviewing
- Deep understanding of the codebase
- Demonstrated good judgment in reviews
- Nominated by existing Maintainer, approved by Lead

**Responsibilities:**
- Merge PRs (with at least 1 other approval)
- Triage and label issues
- Participate in release process
- Uphold code quality and security standards

### Lead

Project direction, conflict resolution, community health.

**Responsibilities:**
- Set project direction and roadmap
- Resolve disputes when consensus cannot be reached
- Manage maintainer nominations
- Ensure project health and sustainability

---

## Decision Making

### Day-to-Day

- Maintainers make routine decisions (merging PRs, issue triage)
- Decisions are made by lazy consensus: if no objection within 72 hours, the proposal proceeds

### Significant Changes

For architectural decisions, new major features, or breaking changes:

1. Open a [Proposal issue](https://github.com/mcp-framework/mcpd/issues/new?template=proposal.md)
2. Discussion period: minimum 1 week
3. Maintainers seek consensus
4. If consensus cannot be reached, Lead makes the final call

### Voting

When necessary (rare):
- Each Maintainer gets 1 vote
- Simple majority wins
- Lead breaks ties

---

## Current Team

| Role | Name | GitHub |
|------|------|--------|
| Lead | TBD | TBD |

*Team roster will be updated as the project grows.*

---

## Changes to Governance

Changes to this document require a Proposal issue with a 2-week discussion period and approval from the Lead.
