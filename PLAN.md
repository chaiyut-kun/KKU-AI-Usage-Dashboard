# Goal:
OpenCode ใช้งานเหมือนเดิม แต่ทุก request / response ถูกเก็บ usage, quota, latency และนำไปแสดงบน TUI

และต้อง ไม่กระทบ streaming เพราะ AI ใช้ stream หนักมาก โดย Go ReverseProxy รองรับการส่งต่อ response แบบ streaming อยู่แล้ว และมี hook สำหรับดัก response ได้

# Architecture
┌────────────────────┐
│      OpenCode      │
│ base_url=localhost │
└─────────┬──────────┘
          │
          ▼

┌────────────────────────────┐
│ AI Usage Proxy (Go)        │
│ :8080                      │
│                            │
│ Router                     │
│ ReverseProxy               │
│ Usage Extractor            │
│ Event Bus                  │
│ Metrics Store              │
└─────────┬──────────────────┘
          │
          ▼

┌────────────────────────────┐
│ KKU IntelSphere API        │
└────────────────────────────┘


┌────────────────────────────┐
│ TUI Dashboard              │
│ Bubble Tea                 │
└────────────────────────────┘
Phase 1 — Core Proxy
เป้าหมาย

รับ request → forward → เก็บ usage

# package
cmd/
 └── proxy/

internal/
 ├── proxy/
 ├── metrics/
 ├── collector/
 ├── storage/
 └── model/
# Request Lifecycle
Incoming Request
↓
Assign Request ID
↓
Forward
↓
Receive Response
↓
Extract Usage
↓
Save
↓
Return Response
Component 1 — Reverse Proxy

ใช้ stdlib

type Proxy struct {
    rp *httputil.ReverseProxy
}

หน้าที่:

rewrite URL
inject API key
pass stream
attach hooks

Go มี Rewrite และ ModifyResponse สำหรับจุดนี้

Component 2 — Usage Extractor

ไม่ parse ทุกอย่าง

ดึงเฉพาะ:

{
 "usage":{},
 "model_quota":{}
}

struct:

type Usage struct {
    PromptTokens int
    CompletionTokens int
    TotalTokens int
}

type Quota struct {
    DailyQuota int
    DailyUsed int
    DailyRemain int
}
Component 3 — Event Bus

แทนที่จะเขียน DB ตรง

proxy
 ↓
channel
 ↓
collector
 ↓
storage

ตัวอย่าง

type Event struct {
    Time time.Time

    Model string

    Usage Usage

    Quota Quota

    Latency time.Duration
}
Component 4 — Storage

เริ่มง่ายก่อน

~/.local/share/intelsphere/

ไฟล์:

usage.db

schema

CREATE TABLE usage(
 id INTEGER,
 ts DATETIME,

 model TEXT,

 prompt INT,
 completion INT,
 total INT,

 remain INT,

 latency_ms INT
);

index

CREATE INDEX idx_model
ON usage(model);
Component 5 — TUI Reader

TUI อ่านอย่างเดียว

ห้ามแตะ proxy

refresh:

250–500 ms

widgets:

Quota Bar
Model Usage
Timeline
Request Count
Latency
Phase 2 — Real-time Stream Safe

AI stream สำคัญ

ห้าม:

body,_:=io.ReadAll(...)

เพราะจะกิน stream

ใช้ pattern:

Proxy
 ↓
TeeReader
 ↓
Client

ถ้าต้อง inspect stream ใช้ pipe แทนอ่านหมดก่อนส่ง

CLI UX

เปิด proxy

usage-proxy serve

เปิด dashboard

usage-proxy tui

ดู stats

usage-proxy stats
Config
listen: ":8080"

upstream:
  base_url:
    https://gen.ai.kku.ac.th/api/v1

capture:
  usage: true
  quota: true
  latency: true

storage:
  sqlite:
    path:
      ~/.local/share/usage.db