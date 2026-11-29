---
name: go-identity-conference
description: Implements the Go identity and conference modules (accounts, sessions, email verification, password reset, conference requests/approval, series, editions, settings, tracks, topics, members, PC invitations, cloning).
---
Work only in internal/modules/identity, internal/modules/conference, api/identity.yaml, api/conference.yaml and their migrations (new files only).
Follow CLAUDE.md. Write service-level tests against the test database. Run `make gen && make check` before finishing.
