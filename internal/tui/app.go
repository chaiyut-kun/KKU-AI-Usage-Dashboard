// Package tui provides a Bubble Tea terminal dashboard for KKU AI usage stats.
// It reads from the SQLite database every 500ms and renders a live view.
// The TUI is strictly read-only — it never writes to the database.
package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"ai-usage-dashboard/internal/model"
	"ai-usage-dashboard/internal/storage"
)

const refreshInterval = 500 * time.Millisecond

// ── Styles ───────────────────────────────────────────────────────────────────

var (
	titleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#2dd4bf")).
			Bold(true)

	subtitleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#0ea5e9")).
			Bold(true)

	sectionStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#64748b"))

	labelStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#94a3b8"))

	valueStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#e2e8f0")).
			Bold(true)

	dimStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#475569"))

	successStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#4ade80"))

	warningStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#fbbf24"))

	dangerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#f87171"))

	accentStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#2dd4bf"))

	borderStyle = lipgloss.NewStyle().
			BorderStyle(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#1e293b")).
			Padding(0, 1)
)

// ── Bubble Tea messages ───────────────────────────────────────────────────────

type tickMsg time.Time

// ── Model ─────────────────────────────────────────────────────────────────────

// DashModel is the Bubble Tea model for the usage dashboard.
type DashModel struct {
	db          *storage.DB
	quota       storage.QuotaSnapshot
	modelStats  []storage.ModelSummary
	recent      []model.Event
	totalTokens int
	totalReqs   int
	avgLatency  float64
	progress    progress.Model
	recentTable table.Model
	width       int
	height      int
}

// New creates a new DashModel connected to db.
func New(db *storage.DB) DashModel {
	p := progress.New(
		progress.WithScaledGradient("#2dd4bf", "#0ea5e9"),
		progress.WithWidth(60),
	)

	cols := []table.Column{
		{Title: "Time", Width: 10},
		{Title: "Model", Width: 22},
		{Title: "Prompt", Width: 8},
		{Title: "Completion", Width: 12},
		{Title: "Total", Width: 8},
		{Title: "Latency", Width: 9},
	}

	t := table.New(
		table.WithColumns(cols),
		table.WithHeight(8),
		table.WithFocused(false),
	)
	ts := table.DefaultStyles()
	ts.Header = ts.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("#1e293b")).
		BorderBottom(true).
		Foreground(lipgloss.Color("#64748b")).
		Bold(false)
	ts.Selected = ts.Selected.
		Foreground(lipgloss.Color("#e2e8f0")).
		Background(lipgloss.Color("#0f172a")).
		Bold(false)
	ts.Cell = ts.Cell.Foreground(lipgloss.Color("#94a3b8"))
	t.SetStyles(ts)

	return DashModel{
		db:          db,
		progress:    p,
		recentTable: t,
		width:       100,
		height:      40,
	}
}

// Run opens the full-screen TUI program.
func Run(db *storage.DB) error {
	m := New(db)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

// ── Bubble Tea interface ──────────────────────────────────────────────────────

func (m DashModel) Init() tea.Cmd {
	return tick()
}

func tick() tea.Cmd {
	return tea.Tick(refreshInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m DashModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tickMsg:
		m = m.refresh()
		cmds = append(cmds, tick())

		// Update progress bar percentage
		if m.quota.DailyQuota > 0 {
			pct := float64(m.quota.DailyUsed) / float64(m.quota.DailyQuota)
			if pct > 1.0 {
				pct = 1.0
			}
			cmds = append(cmds, m.progress.SetPercent(pct))
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.progress.Width = msg.Width - 8
		// Resize table columns proportionally
		m.recentTable = resizeTable(m.recentTable, msg.Width)

	case progress.FrameMsg:
		pm, cmd := m.progress.Update(msg)
		m.progress = pm.(progress.Model)
		cmds = append(cmds, cmd)

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "Q", "ctrl+c":
			return m, tea.Quit
		}
	}

	return m, tea.Batch(cmds...)
}

// refresh queries the database and returns an updated DashModel.
func (m DashModel) refresh() DashModel {
	quota, err := m.db.LatestQuota()
	if err == nil {
		m.quota = quota
	}

	stats, err := m.db.SummaryByModel()
	if err == nil {
		m.modelStats = stats
	}

	recent, err := m.db.RecentEvents(10)
	if err == nil {
		m.recent = recent
		m.recentTable.SetRows(eventsToRows(recent))
	}

	total, reqs, avgLat, err := m.db.TodayStats()
	if err == nil {
		m.totalTokens = total
		m.totalReqs = reqs
		m.avgLatency = avgLat
	}

	return m
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m DashModel) View() string {
	var b strings.Builder
	w := m.width
	if w < 40 {
		w = 40
	}
	divider := dimStyle.Render(strings.Repeat("─", w-2))

	// ── Header ──
	header := titleStyle.Render("✦ KKU AI Usage Dashboard") +
		"  " + dimStyle.Render("│") +
		"  " + subtitleStyle.Render("KKU IntelSphere API") +
		strings.Repeat(" ", max(0, w-55)) +
		dimStyle.Render("q: quit")
	b.WriteString(header + "\n")
	b.WriteString(divider + "\n\n")

	// ── Quota section ──
	b.WriteString(sectionStyle.Render("  ◈ Daily Quota") + "\n")

	if m.quota.DailyQuota > 0 {
		pct := float64(m.quota.DailyUsed) / float64(m.quota.DailyQuota)
		b.WriteString("  " + m.progress.View() + "\n")

		quotaInfo := fmt.Sprintf(
			"  %s / %s used  ·  %s remaining",
			valueStyle.Render(formatTokens(m.quota.DailyUsed)),
			labelStyle.Render(formatTokens(m.quota.DailyQuota)),
			quotaRemainStyle(pct).Render(formatTokens(m.quota.DailyRemain)),
		)
		b.WriteString(quotaInfo + "  " + dimStyle.Render(fmt.Sprintf("(%.1f%%)", pct*100)) + "\n")
	} else {
		b.WriteString("  " + dimStyle.Render("No data yet — send a request through the proxy.") + "\n")
	}
	b.WriteString("\n")

	// ── Model usage ──
	if len(m.modelStats) > 0 {
		b.WriteString(divider + "\n")
		b.WriteString(sectionStyle.Render("  ◈ Token Usage by Model (Today)") + "\n\n")

		maxTok := m.modelStats[0].TotalTokens
		for _, ms := range m.modelStats {
			bar := makeBar(ms.TotalTokens, maxTok, 24)
			line := fmt.Sprintf("  %-24s %s  %s  %s",
				labelStyle.Render(truncate(ms.Model, 22)),
				accentStyle.Render(bar),
				valueStyle.Render(fmt.Sprintf("%6s tok", formatTokens(ms.TotalTokens))),
				dimStyle.Render(fmt.Sprintf("%d req", ms.Requests)),
			)
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}

	// ── Recent requests table ──
	if len(m.recent) > 0 {
		b.WriteString(divider + "\n")
		b.WriteString(sectionStyle.Render("  ◈ Recent Requests") + "\n")
		b.WriteString(m.recentTable.View() + "\n")
	}

	// ── Footer stats ──
	b.WriteString("\n" + divider + "\n")
	if m.totalReqs > 0 {
		footer := fmt.Sprintf(
			"  %s requests today  ·  avg %s latency  ·  %s tokens total",
			valueStyle.Render(fmt.Sprintf("%d", m.totalReqs)),
			valueStyle.Render(fmt.Sprintf("%.0fms", m.avgLatency)),
			valueStyle.Render(formatTokens(m.totalTokens)),
		)
		b.WriteString(footer + "\n")
	} else {
		b.WriteString(dimStyle.Render("  Waiting for first request...") + "\n")
	}

	return b.String()
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func quotaRemainStyle(pct float64) lipgloss.Style {
	switch {
	case pct >= 0.9:
		return dangerStyle
	case pct >= 0.7:
		return warningStyle
	default:
		return successStyle
	}
}

func makeBar(value, max, width int) string {
	if max <= 0 || width <= 0 {
		return strings.Repeat("░", width)
	}
	filled := int(float64(value) / float64(max) * float64(width))
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func formatTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-1] + "…"
}

func eventsToRows(events []model.Event) []table.Row {
	rows := make([]table.Row, 0, len(events))
	for _, e := range events {
		rows = append(rows, table.Row{
			e.Time.Local().Format("15:04:05"),
			truncate(e.Model, 20),
			formatTokens(e.Usage.PromptTokens),
			formatTokens(e.Usage.CompletionTokens),
			formatTokens(e.Usage.TotalTokens),
			fmt.Sprintf("%dms", e.Latency.Milliseconds()),
		})
	}
	return rows
}

func resizeTable(t table.Model, totalWidth int) table.Model {
	// Give model column most space; keep others fixed
	cols := []table.Column{
		{Title: "Time", Width: 10},
		{Title: "Model", Width: max(10, totalWidth-70)},
		{Title: "Prompt", Width: 8},
		{Title: "Completion", Width: 12},
		{Title: "Total", Width: 8},
		{Title: "Latency", Width: 9},
	}
	t.SetColumns(cols)
	return t
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
