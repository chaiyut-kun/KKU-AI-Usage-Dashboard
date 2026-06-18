// usage-proxy: telemetry reverse proxy for KKU IntelSphere AI API.
//
// Commands:
//
//	serve   Start the proxy on :8080 (or configured port)
//	tui     Open the live usage dashboard
//	stats   Print today's stats as JSON
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"ai-usage-dashboard/internal/config"
	"ai-usage-dashboard/internal/metrics"
	"ai-usage-dashboard/internal/proxy"
	"ai-usage-dashboard/internal/storage"
	"ai-usage-dashboard/internal/tui"
)

var cfgFile string

func main() {
	log.SetFlags(log.Ltime | log.Lshortfile)

	root := &cobra.Command{
		Use:   "usage-proxy",
		Short: "KKU AI API telemetry reverse proxy + usage dashboard",
		Long: `usage-proxy sits between your AI client and KKU IntelSphere API.
It transparently proxies all traffic while collecting token usage,
quota, and latency metrics into a local SQLite database.`,
	}
	root.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: ./config.yaml)")

	root.AddCommand(cmdServe(), cmdTUI(), cmdStats())

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

func loadConfig() (*config.Config, error) {
	return config.Load(cfgFile)
}

// ── serve ─────────────────────────────────────────────────────────────────────

func cmdServe() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Start the telemetry reverse proxy",
		Long: `Start the proxy on the configured listen address.
Point your AI client's base_url to http://localhost:8080 (or the configured port).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fmt.Errorf("config: %w", err)
			}

			db, err := storage.Open(cfg.Storage.SQLite.Path)
			if err != nil {
				return fmt.Errorf("open db: %w", err)
			}
			defer db.Close()

			bus := metrics.NewBus()

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			go bus.Run(ctx, db)

			p, err := proxy.New(cfg, bus)
			if err != nil {
				return fmt.Errorf("create proxy: %w", err)
			}

			srv := &http.Server{
				Addr:    cfg.Listen,
				Handler: p,
			}

			// Graceful shutdown on SIGINT / SIGTERM
			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
			go func() {
				sig := <-sigCh
				log.Printf("received %s, shutting down...", sig)
				cancel()
				if err := srv.Shutdown(context.Background()); err != nil {
					log.Printf("shutdown error: %v", err)
				}
			}()

			apiKey := cfg.Upstream.APIKey
			if apiKey != "" {
				apiKey = apiKey[:min(8, len(apiKey))] + "..."
			} else {
				apiKey = "(forwarding client key)"
			}

			fmt.Printf("\n")
			fmt.Printf("  ✦ usage-proxy\n")
			fmt.Printf("  ─────────────────────────────────────────\n")
			fmt.Printf("  Listening : %s\n", cfg.Listen)
			fmt.Printf("  Upstream  : %s\n", cfg.Upstream.BaseURL)
			fmt.Printf("  API Key   : %s\n", apiKey)
			fmt.Printf("  Database  : %s\n", cfg.Storage.SQLite.Path)
			fmt.Printf("  ─────────────────────────────────────────\n")
			fmt.Printf("  Set base_url=http://localhost%s in your client.\n", cfg.Listen)
			fmt.Printf("  Run 'usage-proxy tui' in another terminal to see the dashboard.\n\n")

			if err := srv.ListenAndServe(); err != http.ErrServerClosed {
				return err
			}
			return nil
		},
	}
}

// ── tui ───────────────────────────────────────────────────────────────────────

func cmdTUI() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Open the interactive live usage dashboard",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fmt.Errorf("config: %w", err)
			}

			db, err := storage.Open(cfg.Storage.SQLite.Path)
			if err != nil {
				return fmt.Errorf("open db: %w", err)
			}
			defer db.Close()

			return tui.Run(db)
		},
	}
}

// ── stats ─────────────────────────────────────────────────────────────────────

func cmdStats() *cobra.Command {
	return &cobra.Command{
		Use:   "stats",
		Short: "Print today's usage stats as JSON",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fmt.Errorf("config: %w", err)
			}

			db, err := storage.Open(cfg.Storage.SQLite.Path)
			if err != nil {
				return fmt.Errorf("open db: %w", err)
			}
			defer db.Close()

			totalTok, totalReqs, avgLat, err := db.TodayStats()
			if err != nil {
				return err
			}

			quota, _ := db.LatestQuota()
			models, _ := db.SummaryByModel()
			recent, _ := db.RecentEvents(5)

			out := map[string]any{
				"total_tokens":   totalTok,
				"total_requests": totalReqs,
				"avg_latency_ms": avgLat,
				"quota":          quota,
				"models":         models,
				"recent":         recent,
			}

			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(out)
		},
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
