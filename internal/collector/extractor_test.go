package collector_test

import (
	"io"
	"strings"
	"testing"

	"ai-usage-dashboard/internal/collector"
	"ai-usage-dashboard/internal/model"
)

func TestExtractFromBody_OpenAI(t *testing.T) {
	body := []byte(`{
		"id": "genai-018f5c",
		"object": "chat.completion",
		"model": 1,
		"provider": "claude-sonnet-4",
		"choices": [{"index":0,"message":{"role":"assistant","content":"hi"}}],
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
	}`)

	name, u, q, err := collector.ExtractFromBody(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if name != "claude-sonnet-4" {
		t.Errorf("model name: got %q, want %q", name, "claude-sonnet-4")
	}
	if u.PromptTokens != 42 || u.CompletionTokens != 128 || u.TotalTokens != 170 {
		t.Errorf("usage: got %+v", u)
	}
	if q.DailyQuota != 100000 || q.DailyUsed != 170 || q.DailyRemain != 99830 {
		t.Errorf("quota: got %+v", q)
	}
}

func TestExtractFromBody_Anthropic(t *testing.T) {
	body := []byte(`{
		"id": "msg_018f5c",
		"type": "message",
		"role": "assistant",
		"usage": {
			"input_tokens": 38,
			"output_tokens": 256
		},
		"model_quota": {
			"daily_quota_tokens": 100000,
			"daily_usage_tokens": 294,
			"daily_remaining_tokens": 99706
		}
	}`)

	_, u, q, err := collector.ExtractFromBody(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if u.PromptTokens != 38 || u.CompletionTokens != 256 || u.TotalTokens != 294 {
		t.Errorf("anthropic usage: got %+v", u)
	}
	if q.DailyUsed != 294 {
		t.Errorf("quota used: got %d, want 294", q.DailyUsed)
	}
}

func TestSSEInterceptor_ExtractsUsage(t *testing.T) {
	// Simulate an SSE stream with usage in the final chunk
	sseData := strings.Join([]string{
		`data: {"id":"1","choices":[{"delta":{"content":"hel"}}],"usage":null}`,
		`data: {"id":"1","choices":[{"delta":{"content":"lo"}}],"usage":null}`,
		`data: {"id":"1","choices":[{"delta":{"content":""}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15},"model_quota":{"daily_quota_tokens":100000,"daily_usage_tokens":15,"daily_remaining_tokens":99985}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	var gotUsage model.Usage
	var gotQuota model.Quota
	var gotName string

	rc := io.NopCloser(strings.NewReader(sseData))
	interceptor := collector.NewSSEInterceptor(rc, func(name string, u model.Usage, q model.Quota) {
		gotName = name
		gotUsage = u
		gotQuota = q
	})

	// Read all bytes (simulate proxy forwarding)
	io.ReadAll(interceptor)
	interceptor.Close()

	if gotUsage.TotalTokens != 15 {
		t.Errorf("SSE total tokens: got %d, want 15", gotUsage.TotalTokens)
	}
	if gotQuota.DailyRemain != 99985 {
		t.Errorf("SSE daily remain: got %d, want 99985", gotQuota.DailyRemain)
	}
	_ = gotName
}
