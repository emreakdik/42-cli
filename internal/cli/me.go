package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/emreakdik/42-cli/internal/api"
)

const (
	defaultProfileWidth = 72
	minProfileWidth     = 42
	maxProfileWidth     = 88
)

func newMeCmd(opts *rootOptions) *cobra.Command {
	var noAvatar bool
	cmd := &cobra.Command{
		Use:   "me",
		Short: "Show your 42 Intra profile summary",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProfile(cmd.Context(), opts, "", noAvatar, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&noAvatar, "no-avatar", false, "Hide ASCII profile avatar")
	return cmd
}

func newUserCmd(opts *rootOptions) *cobra.Command {
	var noAvatar bool
	cmd := &cobra.Command{
		Use:   "user <login>",
		Short: "Show a 42 student profile summary by login",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProfile(cmd.Context(), opts, args[0], noAvatar, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&noAvatar, "no-avatar", false, "Hide ASCII profile avatar")
	cmd.AddCommand(newUserSearchCmd(opts))
	return cmd
}

func runProfile(parentCtx context.Context, opts *rootOptions, login string, noAvatar bool, out io.Writer) error {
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

	var evals []api.ScaleTeam
	showEvals := login == ""
	if showEvals {
		evals, _ = client.GetMyUpcomingEvaluations(ctx)
	}

	if opts != nil && opts.jsonOut {
		payload := struct {
			User                *api.User         `json:"user"`
			Coalitions          []api.Coalition   `json:"coalitions,omitempty"`
			LocationStats       map[string]string `json:"location_stats,omitempty"`
			UpcomingEvaluations []api.ScaleTeam   `json:"upcoming_evaluations,omitempty"`
		}{
			User:                user,
			Coalitions:          coalitions,
			LocationStats:       locStats,
			UpcomingEvaluations: evals,
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(payload)
	}

	width := detectTerminalWidth(out)
	avatarStr := ""
	if !noAvatar && width >= 56 {
		if avatarURL := user.Image.PreferredAvatarURL(); avatarURL != "" {
			if img, imgErr := loadUserAvatar(ctx, nil, user.Login, avatarURL, opts != nil && opts.noCache); imgErr == nil {
				avatarStr = renderHalfBlockAvatar(img, avatarCols, avatarRows)
			}
		}
	}

	fmt.Fprintln(out, renderProfileCard(user, coalitions, locStats, evals, avatarStr, showEvals, width, time.Now()))
	return nil
}

func detectTerminalWidth(out io.Writer) int {
	if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
			return clampInt(w-2, minProfileWidth, maxProfileWidth)
		}
	}
	if cols := strings.TrimSpace(os.Getenv("COLUMNS")); cols != "" {
		if w, err := strconv.Atoi(cols); err == nil && w > 0 {
			return clampInt(w-2, minProfileWidth, maxProfileWidth)
		}
	}
	return defaultProfileWidth
}

func renderProfileCard(
	user *api.User,
	coalitions []api.Coalition,
	locStats map[string]string,
	evals []api.ScaleTeam,
	avatarStr string,
	showEvals bool,
	width int,
	now time.Time,
) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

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

	innerWidth := width - 6 // 2 border + 4 horizontal padding
	textWidth := innerWidth
	showAvatar := avatarStr != "" && width >= 56
	if showAvatar {
		textWidth = innerWidth - (avatarCols + 2)
		if textWidth < 24 {
			showAvatar = false
			textWidth = innerWidth
		}
	}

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
			Render(truncateRunes(coalitionName, maxInt(8, textWidth-4)))
	}

	loginSuffix := " @" + user.Login
	maxNameWidth := textWidth - utf8.RuneCountInString(loginSuffix)
	if maxNameWidth < 6 {
		maxNameWidth = 6
	}
	leftTitle := boldValueStyle.Render(truncateRunes(name, maxNameWidth)) + " " + mutedStyle.Render("@"+user.Login)

	var bannerLines []string
	if rightBadge != "" && lipgloss.Width(leftTitle)+2+lipgloss.Width(rightBadge) <= textWidth {
		gap := textWidth - lipgloss.Width(leftTitle) - lipgloss.Width(rightBadge)
		bannerLines = append(bannerLines, leftTitle+strings.Repeat(" ", gap)+rightBadge)
	} else {
		bannerLines = append(bannerLines, leftTitle)
		if rightBadge != "" {
			bannerLines = append(bannerLines, rightBadge)
		}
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
	if len(subParts) > 0 {
		bannerLines = append(bannerLines, mutedStyle.Render(truncateRunes(strings.Join(subParts, " · "), textWidth)))
	}

	bannerContent := strings.Join(bannerLines, "\n")
	if showAvatar {
		rightBlock := lipgloss.NewStyle().Width(textWidth).Render(bannerContent)
		bannerContent = lipgloss.JoinHorizontal(lipgloss.Center, avatarStr, "  ", rightBlock)
	}

	bannerBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Padding(1, 2).
		Width(width - 2).
		Render(bannerContent)

	var sections []string
	sections = append(sections, bannerBox)

	// 2. OVERVIEW section (2-column grid on >=60 cols, 1-column stack on narrow terminals).
	hostVal := mutedStyle.Render("○ Offline")
	if user.Location != nil && strings.TrimSpace(*user.Location) != "" {
		hostVal = okStyle.Render("● " + strings.TrimSpace(*user.Location))
	}
	walletVal := boldValueStyle.Render(fmt.Sprintf("%d ₳", user.Wallet))
	evalVal := boldValueStyle.Render(fmt.Sprintf("%d", user.CorrectionPoint))

	var overviewRows []string
	if width >= 60 {
		col1Width := width / 2
		row1 := padStyledRight(renderKV("Host", hostVal, mutedStyle, 11), col1Width) +
			renderKV("Wallet", walletVal, mutedStyle, 14)
		overviewRows = append(overviewRows, row1)

		row2Left := renderKV("Eval Pts", evalVal, mutedStyle, 11)
		if len(locStats) > 0 {
			total30d := sumRecentLogtime(locStats, now, 30)
			row2Right := renderKV("Logtime (30d)", boldValueStyle.Render(formatDurationHM(total30d)), mutedStyle, 14)
			overviewRows = append(overviewRows, padStyledRight(row2Left, col1Width)+row2Right)
		} else {
			overviewRows = append(overviewRows, row2Left)
		}
	} else {
		overviewRows = append(overviewRows,
			renderKV("Host", hostVal, mutedStyle, 14),
			renderKV("Wallet", walletVal, mutedStyle, 14),
			renderKV("Eval Pts", evalVal, mutedStyle, 14),
		)
		if len(locStats) > 0 {
			total30d := sumRecentLogtime(locStats, now, 30)
			overviewRows = append(overviewRows, renderKV("Logtime (30d)", boldValueStyle.Render(formatDurationHM(total30d)), mutedStyle, 14))
		}
	}

	if cu != nil && cu.Blackholed != nil {
		days := int(math.Ceil(cu.Blackholed.Sub(now).Hours() / 24))
		bhStr := fmt.Sprintf("%s (%d days left)", cu.Blackholed.Format("2006-01-02"), days)
		bhStr = truncateRunes(bhStr, width-16)
		bhStyled := valueStyle.Render(bhStr)
		if days <= 30 {
			bhStyled = warnStyle.Render(bhStr)
		}
		labelW := 11
		if width < 60 {
			labelW = 14
		}
		overviewRows = append(overviewRows, renderKV("Milestone", bhStyled, mutedStyle, labelW))
	}

	sections = append(sections,
		"",
		sectionHeader("OVERVIEW", boldValueStyle, mutedStyle, width),
		strings.Join(overviewRows, "\n"),
	)

	// 3. LEVEL section (always fits on a single line).
	if cu != nil {
		curFloor := int(math.Floor(cu.Level))
		pct := levelPercent(cu.Level)
		suffix := fmt.Sprintf("%d%%  (Level %d → %d)", pct, curFloor, curFloor+1)
		if width < 52 {
			suffix = fmt.Sprintf("%d%% (L%d→%d)", pct, curFloor, curFloor+1)
		}
		barWidth := clampInt(width-4-utf8.RuneCountInString(suffix), 10, 40)
		bar, _ := renderProgressBar(cu.Level, barWidth, accentStyle, mutedStyle)
		levelHeader := sectionHeader(fmt.Sprintf("LEVEL  %.2f", cu.Level), boldValueStyle, mutedStyle, width)
		levelLine := fmt.Sprintf("  %s  %s", bar, styledLevelSuffix(pct, curFloor, width, boldValueStyle, mutedStyle))
		sections = append(sections, "", levelHeader, levelLine)
	}

	// 4. UPCOMING EVALUATIONS section (for `intra me`).
	if showEvals {
		sections = append(sections, renderEvaluationsSection(evals, user.Login, width, valueStyle, boldValueStyle, mutedStyle, okStyle, accentStyle))
	}

	// 5. ACTIVE PROJECTS section.
	activeProjects := filterActiveProjects(user.ProjectsUsers)
	if len(activeProjects) > 0 {
		nameWidth := clampInt(width-28, 12, 34)
		var rows []string
		for _, pu := range activeProjects {
			statusText := truncateRunes(humanStatus(pu.Status), maxInt(8, width-6-nameWidth))
			nameCol := valueStyle.Render(truncatePad(pu.Project.Name, nameWidth))
			rows = append(rows, fmt.Sprintf("  %s %s  %s", warnStyle.Render("●"), nameCol, warnStyle.Render(statusText)))
		}
		sections = append(sections,
			"",
			sectionHeader(fmt.Sprintf("ACTIVE PROJECTS (%d)", len(activeProjects)), boldValueStyle, mutedStyle, width),
			strings.Join(rows, "\n"),
		)
	}

	// 6. RECENT COMPLETED section.
	completed := recentCompletedProjects(user.ProjectsUsers, 3)
	if len(completed) > 0 {
		showDate := width >= 56
		overhead := 13
		if showDate {
			overhead = 25
		}
		nameWidth := clampInt(width-overhead, 12, 34)
		var rows []string
		for _, pu := range completed {
			icon := okStyle.Render("✓")
			if pu.Validated != nil && !*pu.Validated {
				icon = warnStyle.Render("✗")
			}
			markStr := "   —   "
			if pu.FinalMark != nil {
				markStr = fmt.Sprintf("%3d/100", *pu.FinalMark)
			}
			dateStr := ""
			if showDate && pu.MarkedAt != nil {
				dateStr = "  " + mutedStyle.Render(pu.MarkedAt.Format("2006-01-02"))
			}
			rows = append(rows, fmt.Sprintf("  %s %s  %s%s",
				icon,
				valueStyle.Render(truncatePad(pu.Project.Name, nameWidth)),
				boldValueStyle.Render(markStr),
				dateStr,
			))
		}
		sections = append(sections,
			"",
			sectionHeader("RECENT COMPLETED", boldValueStyle, mutedStyle, width),
			strings.Join(rows, "\n"),
		)
	}

	// 7. TOP SKILLS section (one skill per line with responsive bar).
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
		barWidth := clampInt(width/4, 8, 20)
		nameWidth := clampInt(width-(barWidth+11), 12, 30)
		var rows []string
		for _, sk := range skills {
			bar := renderSkillBar(sk.Level, scaleMax, barWidth, accentStyle, mutedStyle)
			rows = append(rows, fmt.Sprintf("  %s  %s  %s",
				valueStyle.Render(truncatePad(sk.Name, nameWidth)),
				bar,
				boldValueStyle.Render(fmt.Sprintf("%5.2f", sk.Level)),
			))
		}
		sections = append(sections,
			"",
			sectionHeader("TOP SKILLS", boldValueStyle, mutedStyle, width),
			strings.Join(rows, "\n"),
		)
	}

	return strings.Join(sections, "\n")
}

func renderEvaluationsSection(
	evals []api.ScaleTeam,
	selfLogin string,
	width int,
	valueStyle, boldValueStyle, mutedStyle, okStyle, accentStyle lipgloss.Style,
) string {
	if len(evals) == 0 {
		return "\n" +
			sectionHeader("UPCOMING EVALUATIONS", boldValueStyle, mutedStyle, width) +
			"\n" +
			mutedStyle.Render("  No upcoming evaluations")
	}

	sorted := append([]api.ScaleTeam(nil), evals...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].BeginAt.Before(sorted[j].BeginAt)
	})
	if len(sorted) > 5 {
		sorted = sorted[:5]
	}

	header := sectionHeader(fmt.Sprintf("UPCOMING EVALUATIONS (%d)", len(evals)), boldValueStyle, mutedStyle, width)
	var rows []string
	for _, st := range sorted {
		timeStr := st.BeginAt.Local().Format("02 Jan 15:04")
		roleLabel, peerLabel, isEvaluator := formatEvalRoleAndPeer(st, selfLogin, width)

		metaPlain := roleLabel
		if peerLabel != "" {
			metaPlain += " · " + peerLabel
		}
		maxMeta := maxInt(10, width/3)
		if utf8.RuneCountInString(metaPlain) > maxMeta {
			metaPlain = truncateRunes(metaPlain, maxMeta)
		}

		// Line format: "  " (2) + timeStr (12) + "  " (2) + title + "  " (2) + metaPlain
		titleWidth := width - 2 - utf8.RuneCountInString(timeStr) - 4 - utf8.RuneCountInString(metaPlain)
		if titleWidth < 8 {
			titleWidth = 8
		}
		title := truncatePad(st.DisplayTitle(), titleWidth)

		roleStyle := okStyle
		if isEvaluator {
			roleStyle = accentStyle
		}
		rows = append(rows, fmt.Sprintf("  %s  %s  %s",
			mutedStyle.Render(timeStr),
			valueStyle.Render(title),
			roleStyle.Render(metaPlain),
		))
	}

	return "\n" + header + "\n" + strings.Join(rows, "\n")
}

func formatEvalRoleAndPeer(st api.ScaleTeam, selfLogin string, width int) (roleLabel, peerLabel string, isEvaluator bool) {
	corrector := st.CorrectorLogin()
	correcteds := st.CorrectedLogins()

	if selfLogin != "" && strings.EqualFold(corrector, selfLogin) {
		isEvaluator = true
		if width >= 58 {
			roleLabel = "evaluating"
		} else {
			roleLabel = "eval"
		}
		if len(correcteds) > 0 {
			if len(correcteds) == 1 && correcteds[0] == "invisible" {
				peerLabel = "hidden"
			} else {
				peerLabel = strings.Join(correcteds, ", ")
			}
		}
		return roleLabel, peerLabel, true
	}

	if width >= 58 {
		roleLabel = "evaluated"
	} else {
		roleLabel = "def"
	}
	if corrector == "invisible" {
		peerLabel = "hidden"
	} else if corrector != "" {
		peerLabel = corrector
	}
	return roleLabel, peerLabel, false
}

func styledLevelSuffix(pct, curFloor, width int, boldStyle, mutedStyle lipgloss.Style) string {
	if width < 52 {
		return boldStyle.Render(fmt.Sprintf("%d%%", pct)) + " " + mutedStyle.Render(fmt.Sprintf("(L%d→%d)", curFloor, curFloor+1))
	}
	return boldStyle.Render(fmt.Sprintf("%d%%", pct)) + "  " + mutedStyle.Render(fmt.Sprintf("(Level %d → %d)", curFloor, curFloor+1))
}

func levelPercent(level float64) int {
	frac := level - math.Floor(level)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	return int(math.Round(frac * 100))
}

func sectionHeader(title string, titleStyle, ruleStyle lipgloss.Style, totalWidth int) string {
	styledTitle := titleStyle.Render(title)
	rem := totalWidth - lipgloss.Width(styledTitle) - 1
	if rem < 2 {
		rem = 2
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

func truncateRunes(s string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	if width > 1 {
		return string(runes[:width-1]) + "…"
	}
	return string(runes[:width])
}

func truncatePad(s string, width int) string {
	if width <= 0 {
		return ""
	}
	truncated := truncateRunes(s, width)
	pad := width - utf8.RuneCountInString(truncated)
	if pad > 0 {
		return truncated + strings.Repeat(" ", pad)
	}
	return truncated
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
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
	pct := levelPercent(level)
	frac := level - math.Floor(level)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	filled := int(math.Round(frac * float64(width)))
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
