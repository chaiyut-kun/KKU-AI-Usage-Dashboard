// Package collector extracts usage telemetry from API responses.
// It handles two response types:
//   - Regular JSON (non-streaming): read body, unmarshal, restore body.
//   - SSE streams (text/event-stream): wrap body in SSEInterceptor which
//     scans "data: {...}" lines for the final chunk containing usage data
//     while forwarding every byte to the client unchanged.
package collector

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"ai-usage-dashboard/internal/model"
)

// partialResp captures only the telemetry fields we need from an API response.
// Handles both OpenAI format (prompt_tokens/completion_tokens/total_tokens)
// and Anthropic format (input_tokens/output_tokens).
type partialResp struct {
	Provider string      `json:"provider"` // KKU-specific: human-readable model name
	Model    interface{} `json:"model"`    // numeric ID or string

	Usage struct {
		// OpenAI format
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
		// Anthropic format
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`

	ModelQuota struct {
		DailyQuota  int `json:"daily_quota_tokens"`
		DailyUsed   int `json:"daily_usage_tokens"`
		DailyRemain int `json:"daily_remaining_tokens"`
	} `json:"model_quota"`
}

// ExtractFromBody parses a complete non-streaming JSON response body.
// Returns the provider name, usage, and quota. Does not modify body.
func ExtractFromBody(body []byte) (providerName string, u model.Usage, q model.Quota, err error) {
	var pr partialResp
	if err = json.Unmarshal(body, &pr); err != nil {
		return
	}
	providerName = modelName(pr)
	u, q = normalize(pr)
	return
}

// modelName returns the best available model/provider label.
func modelName(pr partialResp) string {
	if pr.Provider != "" {
		return pr.Provider
	}
	if pr.Model != nil {
		return fmt.Sprintf("%v", pr.Model)
	}
	return "unknown"
}

// normalize converts partialResp fields into model.Usage and model.Quota.
// Handles both OpenAI and Anthropic token field names.
func normalize(pr partialResp) (model.Usage, model.Quota) {
	u := model.Usage{
		PromptTokens:     pr.Usage.PromptTokens + pr.Usage.InputTokens,
		CompletionTokens: pr.Usage.CompletionTokens + pr.Usage.OutputTokens,
		TotalTokens:      pr.Usage.TotalTokens,
	}
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}

	q := model.Quota{
		DailyQuota:  pr.ModelQuota.DailyQuota,
		DailyUsed:   pr.ModelQuota.DailyUsed,
		DailyRemain: pr.ModelQuota.DailyRemain,
	}
	return u, q
}

// SSEInterceptor wraps an SSE response body.
// It forwards every byte to callers (the HTTP client) unchanged via Read(),
// while simultaneously scanning "data: {...}" lines for the final chunk
// that contains non-null usage data.
//
// Usage: replace resp.Body with NewSSEInterceptor(resp.Body, callback).
// The callback is invoked at most once with the extracted telemetry.
type SSEInterceptor struct {
	src     io.ReadCloser
	tail    []byte // buffered unprocessed bytes from previous Read calls
	OnUsage func(providerName string, u model.Usage, q model.Quota)
	done    bool // true after usage has been found; stops scanning
}

// NewSSEInterceptor creates an SSEInterceptor wrapping src.
// onUsage is called (at most once) when a chunk with non-null usage is found.
func NewSSEInterceptor(src io.ReadCloser, onUsage func(string, model.Usage, model.Quota)) *SSEInterceptor {
	return &SSEInterceptor{src: src, OnUsage: onUsage}
}

// Read implements io.Reader. Forwards bytes from upstream and scans for usage.
func (s *SSEInterceptor) Read(p []byte) (int, error) {
	n, err := s.src.Read(p)
	if n > 0 && !s.done {
		s.tail = append(s.tail, p[:n]...)
		s.scan()
	}
	return n, err
}

// scan processes complete SSE lines from s.tail, looking for usage data.
func (s *SSEInterceptor) scan() {
	for {
		idx := bytes.IndexByte(s.tail, '\n')
		if idx < 0 {
			// No complete line yet — cap buffer to avoid unbounded growth
			// (only the last 8 KB matters; usage is always at the end)
			if len(s.tail) > 8192 {
				s.tail = s.tail[len(s.tail)-8192:]
			}
			return
		}

		line := bytes.TrimRight(s.tail[:idx], "\r")
		s.tail = s.tail[idx+1:]

		// SSE data lines start with "data: "
		if !bytes.HasPrefix(line, []byte("data: ")) {
			continue
		}
		data := line[6:]
		if bytes.Equal(data, []byte("[DONE]")) {
			continue
		}

		// Quick check: skip chunks without usage or with null usage
		if !bytes.Contains(data, []byte(`"usage":`)) ||
			bytes.Contains(data, []byte(`"usage":null`)) {
			continue
		}

		var pr partialResp
		if json.Unmarshal(data, &pr) != nil {
			continue
		}

		u, q := normalize(pr)
		if u.TotalTokens > 0 || q.DailyUsed > 0 {
			if s.OnUsage != nil {
				s.OnUsage(modelName(pr), u, q)
			}
			s.done = true
			return
		}
	}
}

// Close closes the underlying source.
func (s *SSEInterceptor) Close() error {
	return s.src.Close()
}
