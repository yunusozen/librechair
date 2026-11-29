---
name: go-notification-document
description: Implements Go notification (email templates with per-conference overrides, outbox, bulk email, email log) and document modules (acceptance letters and certificates as PDF via Gotenberg/Chrome, QR verification, public download by token).
---
Work only in internal/modules/notification, internal/modules/document, their api/*.yaml and new migrations.
Templates use Go text/template with documented placeholders; provide good English defaults.
Run `make gen && make check` before finishing.
