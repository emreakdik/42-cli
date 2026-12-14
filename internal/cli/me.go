package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
)

const profileWidth = 72

func newMeCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "me",
		Short: "Show your 42 Intra profile summary",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProfile(cmd.Context(), opts, "", cmd.OutOrStdout())
		},
	}
}

func newUserCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "user <login>",
		Short: "Show a 42 student profile summary by login",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfile(cmd.Context(), opts, args[0], cmd.OutOrStdout())
		},
	}
}

func runProfile(parentCtx context.Context, opts *rootOptions, login string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}

	var user *api.User
	if login == "" {
		user, err = client.GetMe(ctx)
	} else {
		user, err = client.GetUser(ctx, login)
	}
	if err != nil {
		return err
	}

	coalitions, _ := client.GetUserCoalitions(ctx, user.ID)
	locStats, _ := client.GetUserLocationStats(ctx, user.ID)

	if opts != nil && opts.jsonOut {
		payload := struct {
			User          *api.User         `json:"user"`
			Coalitions    []api.Coalition   `json:"coalitions,omitempty"`
			LocationStats map[string]string `json:"location_stats,omitempty"`
		}{
			User:          user,
			Coalitions:    coalitions,
			LocationStats: locStats,
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	fmt.Fprintln(out, renderProfileCard(user, coalitions, locStats, time.Now()))
	return nil
}

func renderProfileCard(user *api.User, coalitions []api.Coalition, locStats map[string]string, now time.Time) string {
	var accent lipgloss.TerminalColor = lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"}
	coalitionName := ""
	coalitionHex := ""
	if len(coalitions) > 0 {
		coalitionName = coalitions[0].Name
		if isValidHexColor(coalitions[0].Color) {
			coalitionHex = coalitions[0].Color
			accent = lipgloss.Color(coalitionHex)
		}
	}

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	accentStyle := lipgloss.NewStyle().Foreground(accent)
	valueStyle := lipgloss.NewStyle()
	boldValueStyle := lipgloss.NewStyle().Bold(true)

	// 1. Header Banner Box (identity only).
	name := user.DisplayName
	if name == "" {
		name = user.UsualFullName
	}
	if name == "" {
		name = user.Login
	}

	leftTitle := boldValueStyle.Render(name) + " " + mutedStyle.Render("@"+user.Login)
	rightBadge := ""
	if coalitionName != "" {
		badgeFg := lipgloss.Color("#FFFFFF")
		if coalitionHex != "" {
			badgeFg = contrastingTextColor(coalitionHex)
		}
		rightBadge = lipgloss.NewStyle().
			Bold(true).
			Foreground(badgeFg).
			Background(accent).
			Padding(0, 1).
			Render(coalitionName)
	}

	innerWidth := profileWidth - 6 // 2 border + 4 horizontal padding
	gap := innerWidth - lipgloss.Width(leftTitle) - lipgloss.Width(rightBadge)
	if gap < 2 {
		gap = 2
	}
	titleRow := leftTitle
	if rightBadge != "" {
		titleRow = leftTitle + strings.Repeat(" ", gap) + rightBadge
	}

	cu := primaryCursus(user.CursusUsers)
	var subParts []string
	if cu != nil {
		if cu.Cursus.Name != "" {
			subParts = append(subParts, cu.Cursus.Name)
		}
		if cu.Grade != nil && strings.TrimSpace(*cu.Grade) != "" {
			subParts = append(subParts, *cu.Grade)
		}
	}
	if len(user.Campus) > 0 && user.Campus[0].Name != "" {
		subParts = append(subParts, user.Campus[0].Name)
	}
	if pool := strings.TrimSpace(user.PoolMonth + " " + user.PoolYear); pool != "" {
		subParts = append(subParts, "Pool "+pool)
	}

	bannerLines := []string{titleRow}
	if len(subParts) > 0 {
		bannerLines = append(bannerLines, mutedStyle.Render(strings.Join(subParts, " · ")))
	}

	bannerBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Padding(1, 2).
		Width(profileWidth - 2).
		Render(strings.Join(bannerLines, "\n"))

	var sections []string
	sections = append(sections, bannerBox)

	// 2. OVERVIEW section (aligned 2-column grid).
	hostVal := mutedStyle.Render("○ Offline")
	if user.Location != nil && strings.TrimSpace(*user.Location) != "" {
		hostVal = okStyle.Render("● " + strings.TrimSpace(*user.Location))
	}

	walletVal := boldValueStyle.Render(fmt.Sprintf("%d ₳", user.Wallet))
	evalVal := boldValueStyle.Render(fmt.Sprintf("%d", user.CorrectionPoint))

	col1Width := 34
	row1Left := renderKV("Host", hostVal, mutedStyle, 11)
	row1 := padStyledRight(row1Left, col1Width) + renderKV("Wallet", walletVal, mutedStyle, 14)

	var overviewRows []string
	overviewRows = append(overviewRows, row1)

	row2Left := renderKV("Eval Pts", evalVal, mutedStyle, 11)
	if len(locStats) > 0 {
		total30d := sumRecentLogtime(locStats, now, 30)
		row2Right := renderKV("Logtime (30d)", boldValueStyle.Render(formatDurationHM(total30d)), mutedStyle, 14)
		overviewRows = append(overviewRows, padStyledRight(row2Left, col1Width)+row2Right)
	} else {
		overviewRows = append(overviewRows, row2Left)
	}

	if cu != nil && cu.Blackholed != nil {
		days := int(math.Ceil(cu.Blackholed.Sub(now).Hours() / 24))
		bhStr := fmt.Sprintf("%s (%d days left)", cu.Blackholed.Format("2006-01-02"), days)
		bhStyled := valueStyle.Render(bhStr)
		if days <= 30 {
			bhStyled = warnStyle.Render(bhStr)
		}
		overviewRows = append(overviewRows, renderKV("Milestone", bhStyled, mutedStyle, 11))
	}

	sections = append(sections,
		"",
		sectionHeader("OVERVIEW", boldValueStyle, mutedStyle, profileWidth),
		strings.Join(overviewRows, "\n"),
	)

	// 3. LEVEL section.
	if cu != nil {
		curFloor := int(math.Floor(cu.Level))
		bar, pct := renderProgressBar(cu.Level, 36, accentStyle, mutedStyle)
		levelHeader := sectionHeader(fmt.Sprintf("LEVEL  %.2f", cu.Level), boldValueStyle, mutedStyle, profileWidth)
		levelLine := fmt.Sprintf("  %s  %s  %s",
			bar,
			boldValueStyle.Render(fmt.Sprintf("%d%%", pct)),
			mutedStyle.Render(fmt.Sprintf("(Level %d → %d)", curFloor, curFloor+1)),
		)
		sections = append(sections, "", levelHeader, levelLine)
	}

	// 4. ACTIVE PROJECTS section.
	activeProjects := filterActiveProjects(user.ProjectsUsers)
	if len(activeProjects) > 0 {
		var rows []string
		for _, pu := range activeProjects {
			nameCol := valueStyle.Render(truncatePad(pu.Project.Name, 34))
			statusCol := warnStyle.Render(humanStatus(pu.Status))
			rows = append(rows, fmt.Sprintf("  %s %s  %s", warnStyle.Render("●"), nameCol, statusCol))
		}
		sections = append(sections,
			"",
			sectionHeader(fmt.Sprintf("ACTIVE PROJECTS (%d)", len(activeProjects)), boldValueStyle, mutedStyle, profileWidth),
			strings.Join(rows, "\n"),
		)
	}

	// 5. RECENT COMPLETED section.
	completed := recentCompletedProjects(user.ProjectsUsers, 3)
	if len(completed) > 0 {
		var rows []string
		for _, pu := range completed {
			icon := okStyle.Render("✓")
			if pu.Validated != nil && !*pu.Validated {
				icon = warnStyle.Render("✗")
			}
			markStr := "—"
			if pu.FinalMark != nil {
				markStr = fmt.Sprintf("%3d/100", *pu.FinalMark)
			}
			dateStr := ""
			if pu.MarkedAt != nil {
				dateStr = "  " + mutedStyle.Render(pu.MarkedAt.Format("2006-01-02"))
			}
			rows = append(rows, fmt.Sprintf("  %s %s  %s%s",
				icon,
				valueStyle.Render(truncatePad(pu.Project.Name, 34)),
				boldValueStyle.Render(markStr),
				dateStr,
			))
		}
		sections = append(sections,
			"",
			sectionHeader("RECENT COMPLETED", boldValueStyle, mutedStyle, profileWidth),
			strings.Join(rows, "\n"),
		)
	}

	// 6. TOP SKILLS section (one skill per line with bar).
	if cu != nil && len(cu.Skills) > 0 {
		skills := append([]api.Skill(nil), cu.Skills...)
		sort.Slice(skills, func(i, j int) bool { return skills[i].Level > skills[j].Level })
		if len(skills) > 4 {
			skills = skills[:4]
		}
		scaleMax := 5.0
		if skills[0].Level > scaleMax {
			scaleMax = skills[0].Level
		}
		var rows []string
		for _, sk := range skills {
			bar := renderSkillBar(sk.Level, scaleMax, 18, accentStyle, mutedStyle)
			rows = append(rows, fmt.Sprintf("  %s  %s  %s",
				valueStyle.Render(truncatePad(sk.Name, 30)),
				bar,
				boldValueStyle.Render(fmt.Sprintf("%5.2f", sk.Level)),
			))
		}
		sections = append(sections,
			"",
			sectionHeader("TOP SKILLS", boldValueStyle, mutedStyle, profileWidth),
			strings.Join(rows, "\n"),
		)
	}

	return strings.Join(sections, "\n")
}

func sectionHeader(title string, titleStyle, ruleStyle lipgloss.Style, totalWidth int) string {
	styledTitle := titleStyle.Render(title)
	rem := totalWidth - lipgloss.Width(styledTitle) - 1
	if rem < 4 {
		rem = 4
	}
	return styledTitle + " " + ruleStyle.Render(strings.Repeat("─", rem))
}

func renderKV(label, styledVal string, labelStyle lipgloss.Style, labelWidth int) string {
	paddedLabel := truncatePad(label+":", labelWidth)
	return "  " + labelStyle.Render(paddedLabel) + " " + styledVal
}

func padStyledRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s + "  "
	}
	return s + strings.Repeat(" ", width-w)
}

func truncatePad(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) > width {
		if width > 1 {
			return string(runes[:width-1]) + "…"
		}
		return string(runes[:width])
	}
	return s + strings.Repeat(" ", width-utf8.RuneCountInString(s))
}

func isValidHexColor(hex string) bool {
	if len(hex) != 7 || hex[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(hex[1:], 16, 32)
	return err == nil
}

func contrastingTextColor(hex string) lipgloss.Color {
	if !isValidHexColor(hex) {
		return lipgloss.Color("#FFFFFF")
	}
	r, _ := strconv.ParseUint(hex[1:3], 16, 8)
	g, _ := strconv.ParseUint(hex[3:5], 16, 8)
	b, _ := strconv.ParseUint(hex[5:7], 16, 8)
	lum := 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)
	if lum > 150 {
		return lipgloss.Color("#111111")
	}
	return lipgloss.Color("#FFFFFF")
}

func humanStatus(status string) string {
	switch status {
	case "in_progress":
		return "in progress"
	case "waiting_for_correction":
		return "waiting for correction"
	case "creating_group":
		return "creating group"
	case "searching_a_group":
		return "searching a group"
	default:
		return strings.ReplaceAll(status, "_", " ")
	}
}

func primaryCursus(cursus []api.CursusUser) *api.CursusUser {
	if len(cursus) == 0 {
		return nil
	}
	for i := range cursus {
		if cursus[i].Cursus.Slug == "42cursus" || cursus[i].CursusID == 21 {
			return &cursus[i]
		}
	}
	best := &cursus[0]
	for i := 1; i < len(cursus); i++ {
		if cursus[i].Level > best.Level {
			best = &cursus[i]
		}
	}
	return best
}

func filterActiveProjects(projects []api.ProjectUser) []api.ProjectUser {
	var out []api.ProjectUser
	for _, pu := range projects {
		if pu.Status == "in_progress" || pu.Status == "waiting_for_correction" || pu.Status == "creating_group" || pu.Status == "searching_a_group" {
			out = append(out, pu)
		}
		if len(out) == 6 {
			break
		}
	}
	return out
}

func recentCompletedProjects(projects []api.ProjectUser, limit int) []api.ProjectUser {
	var finished []api.ProjectUser
	for _, pu := range projects {
		if pu.Status == "finished" && pu.FinalMark != nil {
			finished = append(finished, pu)
		}
	}
	sort.SliceStable(finished, func(i, j int) bool {
		ti := time.Time{}
		tj := time.Time{}
		if finished[i].MarkedAt != nil {
			ti = *finished[i].MarkedAt
		}
		if finished[j].MarkedAt != nil {
			tj = *finished[j].MarkedAt
		}
		return ti.After(tj)
	})
	if len(finished) > limit {
		finished = finished[:limit]
	}
	return finished
}

func renderProgressBar(level float64, width int, fillStyle, trackStyle lipgloss.Style) (string, int) {
	if width <= 0 {
		return "", 0
	}
	frac := level - math.Floor(level)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	filled := int(math.Round(frac * float64(width)))
	pct := int(math.Round(frac * 100))
	bar := fillStyle.Render(strings.Repeat("━", filled)) + trackStyle.Render(strings.Repeat("─", width-filled))
	return bar, pct
}

func renderSkillBar(level, scaleMax float64, width int, fillStyle, trackStyle lipgloss.Style) string {
	if width <= 0 || scaleMax <= 0 {
		return ""
	}
	ratio := level / scaleMax
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(math.Round(ratio * float64(width)))
	return fillStyle.Render(strings.Repeat("█", filled)) + trackStyle.Render(strings.Repeat("░", width-filled))
}

func sumRecentLogtime(stats map[string]string, now time.Time, days int) time.Duration {
	cutoff := now.AddDate(0, 0, -days).Format("2006-01-02")
	var total time.Duration
	for day, raw := range stats {
		if day < cutoff {
			continue
		}
		if d, ok := parseIntraDuration(raw); ok {
			total += d
		}
	}
	return total
}

func parseIntraDuration(raw string) (time.Duration, bool) {
	mainPart := strings.SplitN(strings.TrimSpace(raw), ".", 2)[0]
	parts := strings.Split(mainPart, ":")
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

func formatDurationHM(d time.Duration) string {
	totalMinutes := int(d.Minutes())
	hours := totalMinutes / 60
	minutes := totalMinutes % 60
	return fmt.Sprintf("%dh %02dm", hours, minutes)
}
