---
name: Bug report
about: Something is broken or behaves unexpectedly
title: ''
labels: bug
assignees: ''
---

<!-- Security issue? Do NOT file it here — see SECURITY.md for private reporting. -->

## What happened

A clear description of the bug.

## Steps to reproduce

1. Go to '…'
2. Click '…'
3. See error

## Expected behavior

What you expected instead.

## Context

- **Where**: studio UI / embed iframe / API directly
- **API error code** (if any, from the response `error.code`): e.g. `sql.forbidden`
- **Data source engine** (if relevant): MySQL / MariaDB / PostgreSQL / SQLite — and version
- **Connection mode** (if relevant): direct / SSH tunnel

## Environment

- mad-dash version/commit:
- Installation: one container / `compose.prod.yml` / Helm / from the source
- Node version (if frontend/dev related):
- Browser (if UI related):
- Deployment: local dev / Docker / other

## Logs & screenshots

Backend log excerpt (`storage/logs/laravel.log`), browser console output, or
screenshots. Please redact credentials, tokens and private data.
