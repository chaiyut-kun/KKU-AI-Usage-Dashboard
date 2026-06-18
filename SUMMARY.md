# Project Summary — KKU AI Usage Dashboard

## Goal

Build a **Telemetry Reverse Proxy** (Go) that sits between an AI client (e.g. OpenCode) and the **KKU IntelSphere API**, transparently intercepting every request/response to collect `usage` and `model_quota` telemetry — then display that data in a **TUI Dashboard** (Bubble Tea).

> **Non-goal:** Must NOT break streaming responses. OpenCode relies heavily on SSE/streaming.

---

## KKU IntelSphere API (Upstream Target)

| Property | Value |
|---|---|
| Base URL | `https://gen.ai.kku.ac.th/api/v1` |
| Auth | Bearer token (`Authorization: Bearer <key>`) or `x-api-key` header |
| Compatibility | OpenAI SDK & Anthropic SDK — drop-in by changing `baseURL` |

### Key Endpoints

| Endpoint | Purpose |
|---|---|
| `GET /models` | List available models (returns `id`, `owned_by`) |
| `POST /chat/completions` | OpenAI-compatible chat (supports streaming SSE) |
| `POST /messages` | Anthropic-compatible messages API |

### Response Fields to Capture

Every response carries `usage` and `model_quota`:

```json
"usage": {
  "prompt_tokens": 42,
  "completion_tokens": 128,
  "total_tokens": 170
},
"model_quota": {
  "daily_quota_tokens": 100000,
  "daily_usage_tokens": 170,
  "daily_remaining_tokens": 99830
}
```

Quota resets daily automatically.

---

## Architecture Overview

```
┌──────────────┐
│   OpenCode   │  (base_url=localhost:8080)
└──────┬───────┘
       │
       ▼
┌──────────────────────────────┐
│   AI Usage Proxy  :8080      │
│   ─ Router                   │
│   ─ ReverseProxy             │
│   ─ Usage Extractor          │
│   ─ Event Bus (channel)      │
│   ─ Metrics Store (SQLite)   │
└──────┬───────────────────────┘
       │
       ▼
┌──────────────────────────┐
│  KKU IntelSphere API     │
│  gen.ai.kku.ac.th        │
└──────────────────────────┘

┌──────────────────────────┐
│  TUI Dashboard (read-only│
│  Bubble Tea, ~250–500ms  │
└──────────────────────────┘
```

---

## Implementation Plan

### Phase 1 — Core Proxy

**Request Lifecycle:**
```
Incoming Request → Assign ID → Forward → Receive Response
  → Extract Usage → Save to DB → Return Response to client
```

#### Component 1 — Reverse Proxy (`internal/proxy/`)
- Uses `net/http/httputil.ReverseProxy`
- Hooks: `Rewrite` (rewrite URL, inject API key) and `ModifyResponse`
- Must pass streaming response unchanged

#### Component 2 — Usage Extractor (`internal/collector/`)
- Extracts **only** `usage` and `model_quota` JSON fields
- Structs:
  ```go
  type Usage struct {
      PromptTokens     int
      CompletionTokens int
      TotalTokens      int
  }
  type Quota struct {
      DailyQuota  int
      DailyUsed   int
      DailyRemain int
  }
  ```

#### Component 3 — Event Bus (`internal/metrics/`)
- In-process Go channel pipeline:
  `proxy → channel → collector → storage`
- Event struct:
  ```go
  type Event struct {
      Time    time.Time
      Model   string
      Usage   Usage
      Quota   Quota
      Latency time.Duration
  }
  ```

#### Component 4 — Storage (`internal/storage/`)
- SQLite at `~/.local/share/intelsphere/usage.db`
- Schema:
  ```sql
  CREATE TABLE usage (
      id          INTEGER PRIMARY KEY,
      ts          DATETIME,
      model       TEXT,
      prompt      INT,
      completion  INT,
      total       INT,
      remain      INT,
      latency_ms  INT
  );
  CREATE INDEX idx_model ON usage(model);
  ```

#### Component 5 — TUI Reader (`internal/model/`)
- Read-only; never touches proxy
- Refresh rate: 250–500 ms
- Widgets:
  - Quota Bar
  - Model Usage
  - Timeline
  - Request Count
  - Latency

---

### Phase 2 — Stream-Safe Telemetry

- **Never** buffer the full body with `io.ReadAll` — this breaks streaming
- Use `io.TeeReader` to observe bytes as they flow to the client
- Inspect the stream via pipe, not by reading-all-then-forwarding

---

## Project Structure

```
cmd/
└── proxy/          ← main entrypoints

internal/
├── proxy/          ← ReverseProxy wrapper
├── metrics/        ← Event Bus
├── collector/      ← Usage Extractor
├── storage/        ← SQLite persistence
└── model/          ← Shared data models
```

---

## CLI Commands

| Command | Action |
|---|---|
| `usage-proxy serve` | Start the reverse proxy on `:8080` |
| `usage-proxy tui` | Open the TUI dashboard |
| `usage-proxy stats` | Print stats to stdout |

---

## Config (`config.yaml`)

```yaml
listen: ":8080"

upstream:
  base_url: https://gen.ai.kku.ac.th/api/v1

capture:
  usage: true
  quota: true
  latency: true

storage:
  sqlite:
    path: ~/.local/share/usage.db
```

---

## Key Constraints

- ✅ Transparent to the client — OpenCode sees no difference
- ✅ Streaming-safe — use `TeeReader`/pipe, never buffer full response
- ✅ Read-only TUI — no side effects on proxy
- ✅ Minimal dependencies — stdlib + `httputil.ReverseProxy` + SQLite + Bubble Tea
