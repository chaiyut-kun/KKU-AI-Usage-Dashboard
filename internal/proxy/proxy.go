// Package proxy implements a transparent reverse proxy that intercepts
// AI API traffic to collect usage telemetry without affecting the client.
package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"ai-usage-dashboard/internal/collector"
	"ai-usage-dashboard/internal/config"
	"ai-usage-dashboard/internal/metrics"
	"ai-usage-dashboard/internal/model"
)

type contextKey string

const (
	ctxKeyStart contextKey = "start"
	ctxKeyModel contextKey = "req_model"
)

// Proxy is an http.Handler that forwards requests to the upstream KKU API
// and publishes usage telemetry events for each response.
type Proxy struct {
	rp  *httputil.ReverseProxy
	cfg *config.Config
	bus *metrics.Bus
}

// New creates a Proxy from cfg, publishing captured events to bus.
func New(cfg *config.Config, bus *metrics.Bus) (*Proxy, error) {
	upstream, err := url.Parse(cfg.Upstream.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid upstream URL %q: %w", cfg.Upstream.BaseURL, err)
	}

	p := &Proxy{cfg: cfg, bus: bus}

	p.rp = &httputil.ReverseProxy{
		// Rewrite rewrites the outbound request URL and injects the API key.
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.Out.Host = upstream.Host

			if cfg.Upstream.APIKey != "" {
				// Inject key — overrides whatever the client sent
				r.Out.Header.Set("Authorization", "Bearer "+cfg.Upstream.APIKey)
				r.Out.Header.Del("x-api-key")
			}
		},
		ModifyResponse: p.modifyResponse,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("proxy: upstream error: %v", err)
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}

	return p, nil
}

// ServeHTTP implements http.Handler.
// It tags the request context with start time and request model before proxying.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reqModel := extractRequestModel(r) // reads + restores request body

	ctx := context.WithValue(r.Context(), ctxKeyStart, time.Now())
	ctx = context.WithValue(ctx, ctxKeyModel, reqModel)

	p.rp.ServeHTTP(w, r.WithContext(ctx))
}

// modifyResponse is called by ReverseProxy after receiving the upstream response
// headers but before sending any body bytes to the client.
func (p *Proxy) modifyResponse(resp *http.Response) error {
	start, _ := resp.Request.Context().Value(ctxKeyStart).(time.Time)
	reqModel, _ := resp.Request.Context().Value(ctxKeyModel).(string)
	latency := time.Since(start)

	ct := resp.Header.Get("Content-Type")

	// ── Streaming SSE response ───────────────────────────────────────────────
	// NEVER buffer the body — wrap it in an interceptor that scans bytes as
	// they flow to the client. This is the only safe approach for streaming.
	if strings.Contains(ct, "text/event-stream") {
		resp.Body = collector.NewSSEInterceptor(resp.Body, func(provider string, u model.Usage, q model.Quota) {
			p.publish(provider, reqModel, u, q, latency)
		})
		return nil
	}

	// ── Non-streaming JSON response ──────────────────────────────────────────
	if resp.StatusCode != http.StatusOK || !strings.Contains(ct, "application/json") {
		return nil // not an AI completion response, skip extraction
	}

	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	// Always restore body so the client still receives the response
	resp.Body = io.NopCloser(bytes.NewReader(body))

	if err != nil {
		return nil // don't fail the request on read error
	}

	provider, u, q, err := collector.ExtractFromBody(body)
	if err != nil {
		return nil // malformed JSON — still forward response unchanged
	}

	if u.TotalTokens > 0 || q.DailyUsed > 0 {
		p.publish(provider, reqModel, u, q, latency)
	}

	return nil
}

// publish resolves the best model name and sends an event to the bus.
func (p *Proxy) publish(provider, reqModel string, u model.Usage, q model.Quota, latency time.Duration) {
	name := provider
	if name == "" || name == "unknown" {
		name = reqModel
	}
	p.bus.Publish(model.Event{
		Time:    time.Now(),
		Model:   name,
		Usage:   u,
		Quota:   q,
		Latency: latency,
	})
}

// ── Request model extraction ─────────────────────────────────────────────────

type reqBodyModel struct {
	Model interface{} `json:"model"`
}

// extractRequestModel reads the "model" field from the request body JSON
// and immediately restores the body for forwarding. Safe because request
// bodies (chat prompts) are small; streaming concern is response-only.
func extractRequestModel(r *http.Request) string {
	if r.Body == nil || !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		return "unknown"
	}

	body, err := io.ReadAll(r.Body)
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(body)) // restore for proxy to forward

	if err != nil || len(body) == 0 {
		return "unknown"
	}

	var rb reqBodyModel
	if err := json.Unmarshal(body, &rb); err != nil || rb.Model == nil {
		return "unknown"
	}
	return fmt.Sprintf("%v", rb.Model)
}
