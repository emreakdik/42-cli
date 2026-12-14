// Package tui implements the full-screen Bubble Tea ASCII dashboard for 42-cli.
package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// LogtimeMetrics aggregates recent campus attendance statistics.
type LogtimeMetrics struct {
	Last7Days         time.Duration
	Last30Days        time.Duration
	CurrentStreakDays int
	ActiveDays        int
}

// ParseIntraDuration parses 42's "HH:MM:SS.ffffff" daily location stats strings.
func ParseIntraDuration(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if idx := strings.IndexByte(raw, '.'); idx >= 0 {
		raw = raw[:idx]
	}
	parts := strings.Split(raw, ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	s, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || h < 0 || m < 0 || s < 0 {
		return 0, false
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(s)*time.Second, true
}

// ComputeLogtimeMetrics calculates 7-day, 30-day, active-day, and streak stats up to now.
func ComputeLogtimeMetrics(stats map[string]string, now time.Time) LogtimeMetrics {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	cutoff7 := today.AddDate(0, 0, -6)
	cutoff30 := today.AddDate(0, 0, -29)

	byDate := make(map[string]time.Duration, len(stats))
	var metrics LogtimeMetrics

	for dateStr, raw := range stats {
		d, ok := ParseIntraDuration(raw)
		if !ok || d <= 0 {
			continue
		}
		day, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(dateStr), loc)
		if err != nil {
			continue
		}
		byDate[day.Format("2006-01-02")] += d
		metrics.ActiveDays++
		if !day.Before(cutoff7) && !day.After(today) {
			metrics.Last7Days += d
		}
		if !day.Before(cutoff30) && !day.After(today) {
			metrics.Last30Days += d
		}
	}

	// Streak counts consecutive active days ending today, or ending yesterday if today hasn't started yet.
	cur := today
	if byDate[cur.Format("2006-01-02")] <= 0 {
		cur = today.AddDate(0, 0, -1)
	}
	for i := 0; i < 366; i++ {
		if byDate[cur.Format("2006-01-02")] <= 0 {
			break
		}
		metrics.CurrentStreakDays++
		cur = cur.AddDate(0, 0, -1)
	}

	return metrics
}

// RenderLogtimeHeatmap renders an adaptive-color Unicode contribution grid capped to width.
func RenderLogtimeHeatmap(stats map[string]string, now time.Time, width int) []string {
	if width < 28 {
		width = 28
	}
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	// Left margin "Mon " is 4 columns; each week uses 2 columns ("░ ").
	weeks := (width - 4) / 2
	if weeks > 24 {
		weeks = 24
	}
	if weeks < 10 && width >= 24 {
		if avail := (width - 4) / 2; avail > 0 {
			weeks = avail
		}
	}
	if weeks < 1 {
		weeks = 1
	}

	// Find Monday of current week, then step back (weeks-1) weeks.
	weekdayMon0 := (int(today.Weekday()) + 6) % 7 // Mon=0 .. Sun=6
	currentWeekMon := today.AddDate(0, 0, -weekdayMon0)
	startMon := currentWeekMon.AddDate(0, 0, -(weeks-1)*7)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	lvl1Style := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9BE9A8", Dark: "#0E4429"})
	lvl2Style := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#40C463", Dark: "#006D32"})
	lvl3Style := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#30A14E", Dark: "#26A641"})
	lvl4Style := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#216E39", Dark: "#39D353"})

	// Build month header across weeks*2 columns.
	gridCols := weeks * 2
	monthRunes := make([]rune, gridCols)
	for i := range monthRunes {
		monthRunes[i] = ' '
	}
	prevMonth := time.Month(0)
	lastLabelEnd := -1
	for w := 0; w < weeks; w++ {
		weekDate := startMon.AddDate(0, 0, w*7)
		m := weekDate.Month()
		if m != prevMonth {
			col := w * 2
			label := weekDate.Format("Jan")
			if col >= lastLabelEnd && col+len(label) <= gridCols {
				for idx, r := range label {
					monthRunes[col+idx] = r
				}
				lastLabelEnd = col + len(label) + 1
			}
			prevMonth = m
		}
	}

	var lines []string
	lines = append(lines, truncateStyledLine("    "+mutedStyle.Render(string(monthRunes)), width))

	rowLabels := []string{"Mon ", "    ", "Wed ", "    ", "Fri ", "    ", "    "}
	for dow := 0; dow < 7; dow++ {
		var row strings.Builder
		row.WriteString(mutedStyle.Render(rowLabels[dow]))
		for w := 0; w < weeks; w++ {
			cellDate := startMon.AddDate(0, 0, w*7+dow)
			if cellDate.After(today) {
				row.WriteString("  ")
				continue
			}
			d, _ := ParseIntraDuration(stats[cellDate.Format("2006-01-02")])
			ch, st := heatmapCell(d, mutedStyle, lvl1Style, lvl2Style, lvl3Style, lvl4Style)
			row.WriteString(st.Render(ch))
			if w < weeks-1 {
				row.WriteByte(' ')
			}
		}
		lines = append(lines, truncateStyledLine(row.String(), width))
	}

	metrics := ComputeLogtimeMetrics(stats, now)
	summary := fmt.Sprintf("7d: %s · 30d: %s · Streak: %dd",
		formatDurationHM(metrics.Last7Days),
		formatDurationHM(metrics.Last30Days),
		metrics.CurrentStreakDays,
	)
	legend := " " +
		mutedStyle.Render("·") + " " +
		lvl1Style.Render("░") + " " +
		lvl2Style.Render("▒") + " " +
		lvl3Style.Render("▓") + " " +
		lvl4Style.Render("█")

	legendCols := 10
	summaryRunes := utf8.RuneCountInString(summary)
	if summaryRunes+3+legendCols <= width {
		lines = append(lines, truncateStyledLine(mutedStyle.Render(summary+" ·")+legend, width))
	} else {
		lines = append(lines, truncateStyledLine(mutedStyle.Render(summary), width))
	}

	return lines
}

func heatmapCell(d time.Duration, lvl0, lvl1, lvl2, lvl3, lvl4 lipgloss.Style) (string, lipgloss.Style) {
	switch {
	case d <= 0:
		return "·", lvl0
	case d < 2*time.Hour:
		return "░", lvl1
	case d < 5*time.Hour:
		return "▒", lvl2
	case d < 8*time.Hour:
		return "▓", lvl3
	default:
		return "█", lvl4
	}
}

func formatDurationHM(d time.Duration) string {
	if d <= 0 {
		return "0m"
	}
	mins := int(d.Minutes())
	h := mins / 60
	m := mins % 60
	if h == 0 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

func truncateStyledLine(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(maxWidth).Render(s)
}
