package model

import "time"

// Usage holds token consumption data from a single API call.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// Quota holds a daily token quota snapshot returned by the API.
type Quota struct {
	DailyQuota  int
	DailyUsed   int
	DailyRemain int
}

// Event is the telemetry record published for each proxied request.
type Event struct {
	Time    time.Time
	ReqID   string
	Model   string
	Usage   Usage
	Quota   Quota
	Latency time.Duration
}
