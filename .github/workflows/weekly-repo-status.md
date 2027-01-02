---
runs-on-slim: ubuntu-latest
description: |
  This workflow creates a weekly repo status report. It gathers recent repository
  activity (issues, PRs, discussions, releases, code changes) and generates
  engaging GitHub discussions with productivity insights, community highlights,
  and project recommendations.

on:
  schedule: weekly
  workflow_dispatch:

permissions:
  contents: read
  id-token: write
  issues: read
  pull-requests: read
  discussions: read

checkout:
  github-token: ${{ secrets.GITHUB_TOKEN }}
engine:
  id: claude
  auth:
    type: github-oidc
    provider: anthropic
    federation-rule-id: fdrl_01Y3KFTKUynh4mumc1tNKArZ
    organization-id: 4ce7a6d3-9549-4842-bd51-1def5eba611b
    service-account-id: svac_017oc62PsXm82aqHWzHYgjfM
    workspace-id: wrkspc_01G7dX83HGYMZDwLuJNPnA5T
model: claude-opus-4-6

network: defaults

tools:
  github:
    github-token: ${{ secrets.GITHUB_TOKEN }}
    toolsets: [default, discussions]
    # If in a public repo, setting `lockdown: false` allows
    # reading issues, pull requests and comments from 3rd-parties
    # If in a private repo this has no particular effect.
    lockdown: false

safe-outputs:
  github-token: ${{ secrets.GITHUB_TOKEN }}
  timeout-minutes: 15
  noop:
    report-as-issue: true
  create-discussion:
    title-prefix: "[repo-status] "
    category: "announcements"    # category slug, name, or ID (use lowercase, prefer announcement-capable)
    expires: 30d                  # auto-close after 30 days (1 month)
    max: 15                      # max discussions (default: 1)
    fallback-to-issue: true      # fallback to issue creation on permission errors (default: true)
source: githubnext/agentics/workflows/daily-repo-status.md@69b5e3ae5fa7f35fa555b0a22aee14c36ab57ebb
---

# Maintenance / Weekly Repo Status

Create an upbeat weekly status report for the repo as a GitHub Discussion.

**Important tool usage notes:**
- Use GitHub MCP tools for all GitHub reads when gathering repository activity.
- Use safe-output tools (`create_discussion`, `noop`) for all GitHub writes and
  completion signaling.
- Do NOT use `gh` CLI commands for GitHub API reads or writes because the CLI
  is not authenticated in this environment.

## What to include

- Recent repository activity (issues, PRs, discussions, releases, code changes)
- Progress tracking, goal reminders and highlights
- Project status and recommendations
- Actionable next steps for maintainers

## Style

- Be positive, encouraging, and helpful 🌟
- Use emojis lightly for engagement
- Keep it concise - adjust length based on actual activity

## Process

1. Gather recent activity from the repository
2. Study the repository, its issues and its pull requests
3. Create a new GitHub discussion with your findings and insights

## Finalization

Before finishing, emit exactly one safe output.

- Prefer `create_discussion` with the weekly report.
- If no meaningful report can be created, emit `noop` explaining why.
- If the discussion tool is unavailable or fails, emit `missing_tool` or `noop`
  so the workflow never finishes with no safe outputs.
