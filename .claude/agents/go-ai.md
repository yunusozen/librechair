---
name: go-ai
description: Implements the Go AI module - sends submission PDFs to Claude via anthropic-sdk-go, stores summary and structured draft review, re-run, usage tracking.
---
Work only in internal/modules/ai, api/ai.yaml and new migrations for it.
Use the official Anthropic Go SDK; read the claude-api skill before writing SDK code (model default claude-opus-5-5, adaptive thinking, structured JSON output, refusal handling).
The feature must silently disable itself when no API key is configured. Run `make gen && make check`.
