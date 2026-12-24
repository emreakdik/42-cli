package tui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func (m DashboardModel) renderTabBar(width int) string {
	boldStyle := lipgloss.NewStyle().Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	badgeStyle := lipgloss.NewStyle().Bold(true).
		Foreground(lipgloss.Color("#FFFFFF")).
		Background(lipgloss.Color("#0969DA")).
		Padding(0, 1)

	titles := []string{
		i18n.T("tui.tab.profile"),
		i18n.T("tui.tab.projects"),
		i18n.T("tui.tab.evals"),
		i18n.T("tui.tab.events"),
		i18n.T("tui.tab.cluster"),
	}
	if width < 82 {
		titles = []string{
			i18n.T("tui.tab.short.profile"),
			i18n.T("tui.tab.short.projects"),
			i18n.T("tui.tab.short.evals"),
			i18n.T("tui.tab.short.events"),
			i18n.T("tui.tab.short.cluster"),
		}
	}

	var tabs []string
	for i, t := range titles {
		if i == m.activeTab {
			tabs = append(tabs, accentStyle.Render("["+t+"]"))
		} else {
			tabs = append(tabs, mutedStyle.Render(" "+t+" "))
		}
	}

	right := ""
	if m.activeTabLoading() {
		right = mutedStyle.Render(i18n.T("tui.loading"))
	} else if m.me != nil && width >= 88 {
		right = mutedStyle.Render("@" + m.me.Login)
	}

	left := badgeStyle.Render("42") + " " + strings.Join(tabs, " ")
	if width < 52 {
		left = boldStyle.Render("42") + " " + strings.Join(tabs, "")
	}

	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 || right == "" {
		return truncateStyledLine(left, width)
	}
	return truncateStyledLine(left+strings.Repeat(" ", gap)+right, width)
}

// activeTabLoading reports whether the visible tab still waits for data; background loads of
// other tabs are not shown.
func (m DashboardModel) activeTabLoading() bool {
	if m.loadingProfile || m.eventBusy {
		return true
	}
	switch m.activeTab {
	case tabProfile:
		return m.loadingStats || m.loadingEvals || m.partsPending
	case tabEvalsSlots:
		return m.loadingEvalsSlots
	case tabEvents:
		return m.loadingEvents
	case tabCluster:
		return m.loadingCluster
	}
	return false
}

type tuiKeyHint struct {
	Key   string
	Label string
}

func renderTUIKeyBar(hints []tuiKeyHint, width int) string {
	keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	labelStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#9CA3AF"})
	sepStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#484F58"})
	sep := sepStyle.Render(" · ")
	sepW := lipgloss.Width(sep)

	formatItem := func(h tuiKeyHint) string {
		return keyStyle.Render(h.Key) + " " + labelStyle.Render(h.Label)
	}

	if len(hints) == 0 {
		return ""
	}

	// Keep the last hint (quit/esc) pinned if we need to trim middle hints on narrow screens.
	last := formatItem(hints[len(hints)-1])
	lastW := lipgloss.Width(last)

	var kept []string
	usedW := 0
	for i := 0; i < len(hints)-1; i++ {
		part := formatItem(hints[i])
		partW := lipgloss.Width(part)
		needed := partW
		if len(kept) > 0 {
			needed += sepW
		}
		if usedW+needed+sepW+lastW > width {
			break
		}
		kept = append(kept, part)
		usedW += needed
	}
	kept = append(kept, last)
	return truncateStyledLine(strings.Join(kept, sep), width)
}

func (m DashboardModel) renderFooterKeyBar(width int) string {
	if m.searching {
		return renderTUIKeyBar([]tuiKeyHint{
			{"Enter", i18n.T("tui.key.apply")},
			{"Esc", i18n.T("tui.key.clear")},
		}, width)
	}

	var hints []tuiKeyHint
	switch m.activeTab {
	case tabProjects:
		hints = []tuiKeyHint{
			{"Tab", i18n.T("tui.key.tabs")},
			{"↑↓", i18n.T("tui.key.select")},
			{"/", i18n.T("tui.key.search")},
			{"f", i18n.T("tui.key.filter")},
			{"o", i18n.T("tui.key.open")},
			{"r", i18n.T("tui.key.refresh")},
			{"?", i18n.T("tui.key.help")},
			{"q", i18n.T("tui.key.quit")},
		}
	case tabEvalsSlots:
		hints = []tuiKeyHint{
			{"Tab", i18n.T("tui.key.tabs")},
			{"↑↓", i18n.T("tui.key.scroll")},
			{"h", i18n.T("tui.key.history")},
			{"r", i18n.T("tui.key.refresh")},
			{"?", i18n.T("tui.key.help")},
			{"q", i18n.T("tui.key.quit")},
		}
	case tabEvents:
		hints = []tuiKeyHint{
			{"Tab", i18n.T("tui.key.tabs")},
			{"↑↓", i18n.T("tui.key.select")},
			{"Enter", i18n.T("tui.key.join_leave")},
			{"/", i18n.T("tui.key.search")},
			{"o", i18n.T("tui.key.open")},
			{"r", i18n.T("tui.key.refresh")},
			{"q", i18n.T("tui.key.quit")},
		}
	case tabCluster:
		hints = []tuiKeyHint{
			{"Tab", i18n.T("tui.key.tabs")},
			{"↑↓←→", i18n.T("tui.key.move")},
			{"PgUp/Dn", i18n.T("tui.key.cluster")},
			{"z", i18n.T("tui.key.zoom")},
			{"o", i18n.T("tui.key.open")},
			{"r", i18n.T("tui.key.refresh")},
			{"?", i18n.T("tui.key.help")},
			{"q", i18n.T("tui.key.quit")},
		}
	default:
		hints = []tuiKeyHint{
			{"Tab", i18n.T("tui.key.tabs")},
			{"o", i18n.T("tui.key.open")},
			{"r", i18n.T("tui.key.refresh")},
			{"?", i18n.T("tui.key.help")},
			{"q", i18n.T("tui.key.quit")},
		}
	}
	return renderTUIKeyBar(hints, width)
}

func (m DashboardModel) footerHints() string {
	if m.searching {
		return i18n.T("tui.footer.search")
	}
	switch m.activeTab {
	case tabProjects:
		return i18n.T("tui.footer.projects")
	case tabEvalsSlots:
		return i18n.T("tui.footer.evals")
	case tabEvents:
		return i18n.T("tui.footer.events")
	case tabCluster:
		return i18n.T("tui.footer.cluster")
	default:
		return i18n.T("tui.footer.default")
	}
}

func (m DashboardModel) renderProfileTab(width, bodyHeight int) []string {
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valStyle := lipgloss.NewStyle()

	if m.me == nil {
		if m.loadingProfile {
			return []string{"", "  " + mutedStyle.Render(i18n.T("tui.msg.loading_profile"))}
		}
		return []string{"", "  " + mutedStyle.Render("Profile unavailable. Press 'r' to retry.")}
	}

	u := m.me
	cu := primaryCursus(u.CursusUsers)
	now := m.now()

	var lines []string

	// Header banner with ASCII 42 emblem
	name := u.DisplayName
	if name == "" {
		name = u.UsualFullName
	}
	if name == "" {
		name = u.Login
	}

	coalBadge := ""
	if len(m.coalitions) > 0 && strings.TrimSpace(m.coalitions[0].Name) != "" {
		c := m.coalitions[0]
		if isValidHexColor(c.Color) {
			coalBadge = lipgloss.NewStyle().
				Bold(true).
				Foreground(contrastingTextColor(c.Color)).
				Background(lipgloss.Color(c.Color)).
				Padding(0, 1).
				Render(c.Name)
		} else {
			coalBadge = accentStyle.Render("[" + c.Name + "]")
		}
	}

	campusStr := "-"
	if len(u.Campus) > 0 {
		campusStr = u.Campus[0].Name
	}
	cursusParts := []string{}
	if cu != nil && cu.Cursus.Name != "" {
		cursusParts = append(cursusParts, cu.Cursus.Name)
	}
	if cu != nil && cu.Grade != nil && *cu.Grade != "" {
		cursusParts = append(cursusParts, *cu.Grade)
	}
	cursusParts = append(cursusParts, campusStr)

	titleLine := "  " + boldStyle.Render(truncateRunes(name, width-18)) + "  " + mutedStyle.Render("@"+u.Login)
	if coalBadge != "" {
		titleLine += "  " + coalBadge
	}
	lines = append(lines, "  "+accentStyle.Render("██╗  ██╗██████╗ ")+titleLine[2:])
	lines = append(lines, "  "+accentStyle.Render("███████║╚════██╗")+"  "+mutedStyle.Render(truncateRunes(strings.Join(cursusParts, " · "), maxInt(width-22, 16))))

	locStr := mutedStyle.Render("○ " + i18n.T("tui.label.offline"))
	if u.Location != nil && strings.TrimSpace(*u.Location) != "" {
		locStr = okStyle.Render("● " + strings.TrimSpace(*u.Location))
	}
	metrics := ComputeLogtimeMetrics(m.locStats, now)
	statsPending := (m.loadingStats || m.partsPending) && m.locStats == nil
	last30 := formatDurationHM(metrics.Last30Days)
	if statsPending {
		last30 = "…"
	}
	statsRow := fmt.Sprintf("  %s   %s: %s   %s: %s   30d: %s",
		locStr,
		i18n.T("tui.label.wallet"),
		boldStyle.Render(fmt.Sprintf("%d ₳", u.Wallet)),
		i18n.T("tui.label.eval_pts"),
		boldStyle.Render(strconv.Itoa(u.CorrectionPoint)),
		boldStyle.Render(last30),
	)
	lines = append(lines, statsRow)

	// Single-line LEVEL bar
	if cu != nil {
		lines = append(lines, "")
		lines = append(lines, sectionHeader(i18n.T("tui.sec.level", cu.Level), boldStyle, mutedStyle, width))
		pct := int(math.Round((cu.Level - math.Floor(cu.Level)) * 100))
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		curFloor := int(math.Floor(cu.Level))
		suffixPlain := fmt.Sprintf(" %3d%% (Level %d → %d)", pct, curFloor, curFloor+1)
		barW := clampInt(width-4-len(suffixPlain), 10, 44)
		filled := int(math.Round(float64(pct) / 100.0 * float64(barW)))
		bar := accentStyle.Render(strings.Repeat("━", filled)) + mutedStyle.Render(strings.Repeat("─", barW-filled))
		lines = append(lines, "  "+bar+boldStyle.Render(fmt.Sprintf(" %3d%%", pct))+mutedStyle.Render(fmt.Sprintf(" (Level %d → %d)", curFloor, curFloor+1)))
	}

	// Logtime heatmap
	lines = append(lines, "")
	lines = append(lines, sectionHeader(i18n.T("tui.sec.heatmap"), boldStyle, mutedStyle, width))
	if statsPending {
		lines = append(lines, "  "+mutedStyle.Render(i18n.T("tui.loading")))
	} else {
		lines = append(lines, RenderLogtimeHeatmap(m.locStats, now, width)...)
	}

	// Upcoming evaluations preview if vertical room remains
	if bodyHeight-len(lines) >= 4 {
		lines = append(lines, "")
		lines = append(lines, sectionHeader(i18n.T("tui.sec.upcoming_evals", len(m.upcomingEvals)), boldStyle, mutedStyle, width))
		if (m.loadingEvals || m.partsPending) && len(m.upcomingEvals) == 0 {
			lines = append(lines, "  "+mutedStyle.Render(i18n.T("tui.loading")))
		} else if len(m.upcomingEvals) == 0 {
			lines = append(lines, mutedStyle.Render("  No upcoming evaluations."))
		} else {
			limit := minInt(len(m.upcomingEvals), maxInt(1, bodyHeight-len(lines)))
			if limit > 3 {
				limit = 3
			}
			for i := 0; i < limit; i++ {
				st := m.upcomingEvals[i]
				role, peer, isEval := formatEvalRoleAndPeer(st, u.Login)
				rStyle := accentStyle
				if isEval {
					rStyle = warnStyle
				}
				meta := role
				if peer != "" {
					meta += " · " + peer
				}
				lines = append(lines, fmt.Sprintf("  %s  %s  %s",
					mutedStyle.Render(st.BeginAt.Local().Format("Mon 15:04")),
					valStyle.Render(truncatePad(st.DisplayTitle(), maxInt(width-36, 12))),
					rStyle.Render(meta),
				))
			}
		}
	}

	// Top skills if still room
	if cu != nil && len(cu.Skills) > 0 && bodyHeight-len(lines) >= 4 {
		skills := make([]api.Skill, len(cu.Skills))
		copy(skills, cu.Skills)
		sort.Slice(skills, func(i, j int) bool { return skills[i].Level > skills[j].Level })
		lines = append(lines, "")
		lines = append(lines, sectionHeader(i18n.T("tui.sec.top_skills"), boldStyle, mutedStyle, width))
		maxShow := minInt(len(skills), bodyHeight-len(lines))
		if maxShow > 4 {
			maxShow = 4
		}
		for i := 0; i < maxShow; i++ {
			sk := skills[i]
			lines = append(lines, fmt.Sprintf("  %s  %s",
				valStyle.Render(truncatePad(sk.Name, clampInt(width-16, 14, 34))),
				accentStyle.Render(fmt.Sprintf("%.2f", sk.Level)),
			))
		}
	}

	return lines
}

func (m DashboardModel) filteredProjects() []api.ProjectUser {
	if m.me == nil {
		return nil
	}
	primaryID := 0
	if cu := primaryCursus(m.me.CursusUsers); cu != nil {
		primaryID = cu.CursusID
		if primaryID == 0 {
			primaryID = cu.Cursus.ID
		}
	}

	q := strings.ToLower(strings.TrimSpace(m.searchQuery))
	var out []api.ProjectUser
	for _, pu := range m.me.ProjectsUsers {
		if primaryID > 0 && len(pu.CursusIDs) > 0 && !containsInt(pu.CursusIDs, primaryID) {
			continue
		}
		switch m.projFilter {
		case projFilterActive:
			if pu.Status == "finished" {
				continue
			}
		case projFilterFinished:
			if pu.Status != "finished" {
				continue
			}
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(pu.Project.Name), q) && !strings.Contains(strings.ToLower(pu.Project.Slug), q) {
				continue
			}
		}
		out = append(out, pu)
	}

	sort.SliceStable(out, func(i, j int) bool {
		ai := out[i].Status != "finished"
		aj := out[j].Status != "finished"
		if ai != aj {
			return ai
		}
		var ti, tj time.Time
		if out[i].MarkedAt != nil {
			ti = *out[i].MarkedAt
		}
		if out[j].MarkedAt != nil {
			tj = *out[j].MarkedAt
		}
		return ti.After(tj)
	})
	return out
}

func (m DashboardModel) renderProjectsTab(width, bodyHeight int) []string {
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valStyle := lipgloss.NewStyle()

	if m.me == nil {
		return []string{"", "  " + mutedStyle.Render("Loading projects...")}
	}

	filterName := "All"
	switch m.projFilter {
	case projFilterActive:
		filterName = "Active"
	case projFilterFinished:
		filterName = "Finished"
	}

	projects := m.filteredProjects()
	topBar := fmt.Sprintf("PROJECTS (%d) · Filter: %s", len(projects), filterName)
	if m.searching {
		topBar += fmt.Sprintf(" · Search: %s_", m.searchQuery)
	} else if m.searchQuery != "" {
		topBar += fmt.Sprintf(" · Query: %q", m.searchQuery)
	}

	var headerLines []string
	headerLines = append(headerLines, sectionHeader(truncateRunes(topBar, width), boldStyle, mutedStyle, width))

	if len(projects) == 0 {
		headerLines = append(headerLines, mutedStyle.Render("  No matching projects."))
		return headerLines
	}

	cursor := clampInt(m.projCursor, 0, len(projects)-1)
	selected := projects[cursor]

	// Side-by-side layout on wide terminals, stacked layout on narrower terminals.
	if width >= 96 {
		leftW := width*55/100 - 2
		rightW := width - leftW - 3
		listRows := maxInt(3, bodyHeight-len(headerLines))

		offset := computeScrollOffset(cursor, m.projOffset, listRows, len(projects))
		end := minInt(len(projects), offset+listRows)

		var leftCol []string
		for i := offset; i < end; i++ {
			leftCol = append(leftCol, renderProjectRow(projects[i], i == cursor, leftW, accentStyle, okStyle, errStyle, warnStyle, boldStyle, valStyle, mutedStyle))
		}
		for len(leftCol) < listRows {
			leftCol = append(leftCol, "")
		}

		rightCol := renderProjectDetailLines(selected, rightW, boldStyle, accentStyle, okStyle, errStyle, warnStyle, mutedStyle, valStyle)
		sep := mutedStyle.Render("│")

		var lines []string
		lines = append(lines, headerLines...)
		for i := 0; i < listRows; i++ {
			lStr := padStyledRight(leftCol[i], leftW)
			rStr := ""
			if i < len(rightCol) {
				rStr = rightCol[i]
			}
			lines = append(lines, lStr+" "+sep+" "+truncateStyledLine(rStr, rightW))
		}
		return lines
	}

	// Stacked layout
	detailLines := renderProjectDetailLines(selected, width, boldStyle, accentStyle, okStyle, errStyle, warnStyle, mutedStyle, valStyle)
	listRows := maxInt(3, bodyHeight-len(headerLines)-len(detailLines)-1)
	offset := computeScrollOffset(cursor, m.projOffset, listRows, len(projects))
	end := minInt(len(projects), offset+listRows)

	var lines []string
	lines = append(lines, headerLines...)
	for i := offset; i < end; i++ {
		lines = append(lines, renderProjectRow(projects[i], i == cursor, width, accentStyle, okStyle, errStyle, warnStyle, boldStyle, valStyle, mutedStyle))
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	lines = append(lines, detailLines...)
	return lines
}

func renderProjectRow(
	pu api.ProjectUser,
	selected bool,
	width int,
	accentStyle, okStyle, errStyle, warnStyle, boldStyle, valStyle, mutedStyle lipgloss.Style,
) string {
	pointer := "  "
	if selected {
		pointer = accentStyle.Render("❯ ")
	}

	icon := warnStyle.Render("●")
	right := humanStatus(pu.Status)
	rightStyle := warnStyle
	if pu.Status == "finished" {
		if pu.Validated != nil && !*pu.Validated {
			icon = errStyle.Render("✗")
			rightStyle = errStyle
		} else {
			icon = okStyle.Render("✓")
			rightStyle = okStyle
		}
		if pu.FinalMark != nil {
			right = fmt.Sprintf("%d/100", *pu.FinalMark)
		}
	}

	rightW := clampInt(len(right), 6, 22)
	nameW := maxInt(width-6-rightW-2, 10)
	nameStyle := valStyle
	if selected {
		nameStyle = boldStyle
	}
	return fmt.Sprintf("%s%s %s  %s",
		pointer,
		icon,
		nameStyle.Render(truncatePad(pu.Project.Name, nameW)),
		rightStyle.Render(truncatePad(right, rightW)),
	)
}

func renderProjectDetailLines(
	pu api.ProjectUser,
	width int,
	boldStyle, accentStyle, okStyle, errStyle, warnStyle, mutedStyle, valStyle lipgloss.Style,
) []string {
	var lines []string
	lines = append(lines, boldStyle.Render(truncateRunes(pu.Project.Name, width)))
	if pu.Project.Slug != "" {
		lines = append(lines, mutedStyle.Render("Slug: ")+valStyle.Render(truncateRunes(pu.Project.Slug, maxInt(width-6, 10))))
	}
	statusStyle := warnStyle
	if pu.Status == "finished" {
		if pu.Validated != nil && !*pu.Validated {
			statusStyle = errStyle
		} else {
			statusStyle = okStyle
		}
	}
	lines = append(lines, mutedStyle.Render("Status: ")+statusStyle.Render(humanStatus(pu.Status)))
	if pu.FinalMark != nil {
		lines = append(lines, mutedStyle.Render("Final Mark: ")+boldStyle.Render(fmt.Sprintf("%d/100", *pu.FinalMark)))
	}
	if pu.MarkedAt != nil {
		lines = append(lines, mutedStyle.Render("Evaluated: ")+valStyle.Render(pu.MarkedAt.Local().Format("2006-01-02")))
	}
	lines = append(lines, mutedStyle.Render("Retry Count: ")+valStyle.Render(strconv.Itoa(pu.Occurrence)))
	lines = append(lines, accentStyle.Render(truncateRunes("o: open on Intra", width)))
	return lines
}

func (m DashboardModel) renderEvalsSlotsTab(width, bodyHeight int) []string {
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valStyle := lipgloss.NewStyle()

	selfLogin := ""
	if m.me != nil {
		selfLogin = m.me.Login
	}
	now := m.now()

	var allLines []string
	if m.evalHistory {
		allLines = append(allLines, sectionHeader(i18n.T("tui.sec.eval_history", len(m.pastEvals)), boldStyle, mutedStyle, width))
		if len(m.pastEvals) == 0 {
			allLines = append(allLines, mutedStyle.Render("  No past evaluations found."))
		} else {
			for _, st := range m.pastEvals {
				markStr := "-"
				mStyle := mutedStyle
				if st.FinalMark != nil {
					markStr = fmt.Sprintf("%3d/100", *st.FinalMark)
					mStyle = okStyle
					if *st.FinalMark < 50 || (st.Flag != nil && !st.Flag.Positive) {
						mStyle = errStyle
					}
				}
				role, peer, _ := formatEvalRoleAndPeer(st, selfLogin)
				meta := role
				if peer != "" {
					meta += " · " + peer
				}
				allLines = append(allLines, fmt.Sprintf("  %s  %s  %s  %s",
					mutedStyle.Render(st.BeginAt.Local().Format("02 Jan 15:04")),
					valStyle.Render(truncatePad(st.DisplayTitle(), maxInt(width-40, 12))),
					mStyle.Render(markStr),
					mutedStyle.Render(meta),
				))
			}
		}
	} else {
		allLines = append(allLines, sectionHeader(i18n.T("tui.sec.eval_upcoming", len(m.upcomingEvals)), boldStyle, mutedStyle, width))
		if m.loadingEvalsSlots && len(m.upcomingEvals) == 0 {
			allLines = append(allLines, mutedStyle.Render("  Loading evaluations..."))
		} else if len(m.upcomingEvals) == 0 {
			allLines = append(allLines, mutedStyle.Render("  No upcoming evaluations scheduled."))
		} else {
			for _, st := range m.upcomingEvals {
				role, peer, isEval := formatEvalRoleAndPeer(st, selfLogin)
				rStyle := accentStyle
				if isEval {
					rStyle = warnStyle
				}
				meta := role
				if peer != "" {
					meta += " · " + peer
				}
				rel := formatRelativeTime(st.BeginAt, now)
				repoBadge := ""
				if st.Team != nil && strings.TrimSpace(st.Team.RepoURL) != "" {
					repoBadge = "  " + okStyle.Render("[repo ready]")
				}
				allLines = append(allLines, fmt.Sprintf("  %s  %s  %s  %s%s",
					mutedStyle.Render(st.BeginAt.Local().Format("Mon 15:04")),
					valStyle.Render(truncatePad(st.DisplayTitle(), maxInt(width-48, 10))),
					rStyle.Render(meta),
					mutedStyle.Render(rel),
					repoBadge,
				))
			}
		}
	}

	allLines = append(allLines, "")
	blocks := mergeSlotBlocks(m.slots)
	allLines = append(allLines, sectionHeader(i18n.T("tui.sec.your_slots", len(blocks)), boldStyle, mutedStyle, width))
	if m.loadingEvalsSlots && !m.evalsSlotsLoaded {
		allLines = append(allLines, mutedStyle.Render("  Loading slots..."))
	} else if len(blocks) == 0 {
		allLines = append(allLines, mutedStyle.Render("  No upcoming evaluation slots. Run 'intra slot' to open/close slots."))
	} else {
		for _, b := range blocks {
			stLabel := "free"
			stStyle := okStyle
			if b.Booked {
				stLabel = "booked"
				stStyle = warnStyle
			}
			allLines = append(allLines, fmt.Sprintf("  %s  %s  %s  %s",
				mutedStyle.Render(truncatePad(b.BeginAt.Local().Format("Mon 02 Jan"), 10)),
				valStyle.Render(b.BeginAt.Local().Format("15:04")+" - "+b.EndAt.Local().Format("15:04")),
				boldStyle.Render(truncatePad(formatDurationHM(b.EndAt.Sub(b.BeginAt)), 6)),
				stStyle.Render(stLabel),
			))
		}
		allLines = append(allLines, "")
		allLines = append(allLines, mutedStyle.Render("  Tip: Run 'intra slot' in terminal to open/close slots quickly."))
	}

	scroll := m.evalScroll
	if scroll > len(allLines)-bodyHeight {
		scroll = maxInt(0, len(allLines)-bodyHeight)
	}
	if scroll < 0 {
		scroll = 0
	}
	end := minInt(len(allLines), scroll+bodyHeight)
	return allLines[scroll:end]
}

func (m DashboardModel) filteredEvents() []api.Event {
	cursusID := 0
	if m.me != nil {
		if cu := primaryCursus(m.me.CursusUsers); cu != nil {
			cursusID = cu.CursusID
			if cursusID == 0 {
				cursusID = cu.Cursus.ID
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(m.searchQuery))
	var out []api.Event
	for _, ev := range m.events {
		if len(ev.CursusIDs) > 0 && cursusID > 0 && !containsInt(ev.CursusIDs, cursusID) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(ev.Name), q) && !strings.Contains(strings.ToLower(ev.Kind), q) {
			continue
		}
		out = append(out, ev)
	}
	return out
}

func (m DashboardModel) renderEventsTab(width, bodyHeight int) []string {
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valStyle := lipgloss.NewStyle()

	campusName := ""
	if m.me != nil && len(m.me.Campus) > 0 {
		campusName = m.me.Campus[0].Name
	}

	events := m.filteredEvents()
	headerTitle := fmt.Sprintf("EVENTS · %s (%d)", strings.ToUpper(campusName), len(events))
	if campusName == "" {
		headerTitle = fmt.Sprintf("CAMPUS EVENTS (%d)", len(events))
	}
	if m.searching {
		headerTitle += fmt.Sprintf(" · Search: %s_", m.searchQuery)
	} else if m.searchQuery != "" {
		headerTitle += fmt.Sprintf(" · Query: %q", m.searchQuery)
	}

	var lines []string
	lines = append(lines, sectionHeader(truncateRunes(headerTitle, width), boldStyle, mutedStyle, width))

	if m.loadingEvents && !m.eventsLoaded {
		lines = append(lines, mutedStyle.Render("  Loading campus events..."))
		return lines
	}
	if len(events) == 0 {
		lines = append(lines, mutedStyle.Render("  No matching upcoming campus events."))
		return lines
	}

	cursor := clampInt(m.eventCursor, 0, len(events)-1)
	selected := events[cursor]

	// Reserve lines for detail pane at bottom
	detailLines := renderEventDetailPane(selected, m.regMap, width, boldStyle, accentStyle, okStyle, errStyle, mutedStyle, valStyle)
	listRows := maxInt(3, bodyHeight-len(lines)-len(detailLines)-1)
	offset := computeScrollOffset(cursor, m.eventOffset, listRows, len(events))
	end := minInt(len(events), offset+listRows)

	for i := offset; i < end; i++ {
		ev := events[i]
		pointer := "  "
		nameStyle := valStyle
		if i == cursor {
			pointer = accentStyle.Render("❯ ")
			nameStyle = boldStyle
		}
		badgePlain := fmt.Sprintf("%d", ev.NbrSubscribers)
		if ev.MaxPeople != nil && *ev.MaxPeople > 0 {
			badgePlain = fmt.Sprintf("%d/%d", ev.NbrSubscribers, *ev.MaxPeople)
		}
		bStyle := mutedStyle
		if _, reg := m.regMap[ev.ID]; reg {
			badgePlain = "✓ registered"
			bStyle = okStyle
		} else if ev.IsFull() {
			badgePlain = "full"
			bStyle = errStyle
		}

		badgeW := 12
		dateW := 12
		nameW := maxInt(width-4-dateW-2-badgeW-2, 10)
		lines = append(lines, fmt.Sprintf("%s%s  %s  %s",
			pointer,
			mutedStyle.Render(truncatePad(ev.BeginAt.Local().Format("02 Jan 15:04"), dateW)),
			nameStyle.Render(truncatePad(ev.Name, nameW)),
			bStyle.Render(truncatePad(badgePlain, badgeW)),
		))
	}

	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	lines = append(lines, detailLines...)
	return lines
}

func renderEventDetailPane(
	ev api.Event,
	regMap map[int]api.EventUser,
	width int,
	boldStyle, accentStyle, okStyle, errStyle, mutedStyle, valStyle lipgloss.Style,
) []string {
	var lines []string
	lines = append(lines, boldStyle.Render(truncateRunes(ev.Name, width)))

	metaParts := []string{ev.BeginAt.Local().Format("Mon 02 Jan 15:04")}
	if ev.Location != "" {
		metaParts = append(metaParts, ev.Location)
	}
	if ev.Kind != "" {
		metaParts = append(metaParts, ev.Kind)
	}
	lines = append(lines, mutedStyle.Render(truncateRunes(strings.Join(metaParts, " · "), width)))

	if _, reg := regMap[ev.ID]; reg {
		lines = append(lines, okStyle.Render("✓ Registered")+"  "+mutedStyle.Render("·  Enter/Space: unregister  ·  o: open"))
	} else if ev.IsFull() {
		lines = append(lines, errStyle.Render("Event is full")+"  "+mutedStyle.Render("·  o: open on Intra"))
	} else {
		lines = append(lines, accentStyle.Render("Enter/Space: register")+"  "+mutedStyle.Render("·  o: open on Intra"))
	}

	if desc := strings.TrimSpace(ev.Description); desc != "" {
		wrapped := wrapText(desc, maxInt(width-2, 20))
		if len(wrapped) > 2 {
			wrapped = wrapped[:2]
		}
		for _, wline := range wrapped {
			lines = append(lines, "  "+mutedStyle.Render(wline))
		}
	}
	return lines
}

func (m DashboardModel) renderHelpOverlay(width, bodyHeight int) []string {
	boldStyle := lipgloss.NewStyle().Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})

	var lines []string
	lines = append(lines, sectionHeader(i18n.T("tui.sec.shortcuts"), boldStyle, mutedStyle, width))
	lines = append(lines, "")
	shortcuts := [][2]string{
		{"1 - 5 / Tab", i18n.T("tui.help.tabs")},
		{"↑ ↓ ← → / h j k l", i18n.T("tui.help.move")},
		{"PgUp/Dn / [ ] / z / m", i18n.T("tui.help.cluster_keys")},
		{"/", i18n.T("tui.help.search")},
		{"f", i18n.T("tui.help.filter")},
		{"h", i18n.T("tui.help.history")},
		{"Enter / Space", i18n.T("tui.help.event_toggle")},
		{"o", i18n.T("tui.help.open")},
		{"r", i18n.T("tui.help.refresh")},
		{"?", i18n.T("tui.help.toggle")},
		{"q / Ctrl+C", i18n.T("tui.help.quit")},
	}
	for _, sc := range shortcuts {
		lines = append(lines, fmt.Sprintf("  %s  %s",
			accentStyle.Render(truncatePad(sc[0], 22)),
			truncateRunes(sc[1], maxInt(width-26, 12)),
		))
	}
	lines = append(lines, "")
	lines = append(lines, mutedStyle.Render("  CLI Tip: Run 'intra slot' to open/close evaluation slots visually."))
	if len(lines) > bodyHeight {
		return lines[:bodyHeight]
	}
	return lines
}

// --- Self-contained UI & formatting helpers ---

type slotBlock struct {
	BeginAt time.Time
	EndAt   time.Time
	Booked  bool
	Count   int
}

func mergeSlotBlocks(slots []api.Slot) []slotBlock {
	if len(slots) == 0 {
		return nil
	}
	sorted := make([]api.Slot, len(slots))
	copy(sorted, slots)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].BeginAt.Before(sorted[j].BeginAt)
	})

	var out []slotBlock
	for _, s := range sorted {
		booked := s.IsBooked()
		if len(out) > 0 && out[len(out)-1].EndAt.Equal(s.BeginAt) && out[len(out)-1].Booked == booked {
			out[len(out)-1].EndAt = s.EndAt
			out[len(out)-1].Count++
			continue
		}
		out = append(out, slotBlock{
			BeginAt: s.BeginAt,
			EndAt:   s.EndAt,
			Booked:  booked,
			Count:   1,
		})
	}
	return out
}

func primaryCursus(list []api.CursusUser) *api.CursusUser {
	if len(list) == 0 {
		return nil
	}
	for i := range list {
		if list[i].Cursus.Slug == "42cursus" || list[i].CursusID == 21 {
			return &list[i]
		}
	}
	return &list[len(list)-1]
}

func formatEvalRoleAndPeer(st api.ScaleTeam, selfLogin string) (roleLabel, peerLabel string, isEvaluator bool) {
	corrector := st.CorrectorLogin()
	correcteds := st.CorrectedLogins()

	if selfLogin != "" && strings.EqualFold(corrector, selfLogin) {
		if len(correcteds) == 1 && correcteds[0] == "invisible" {
			return "evaluating", "hidden", true
		}
		return "evaluating", strings.Join(correcteds, ", "), true
	}
	if corrector == "invisible" {
		return "evaluated", "hidden", false
	}
	return "evaluated", corrector, false
}

func formatRelativeTime(t, now time.Time) string {
	d := t.Sub(now)
	abs := d
	future := true
	if d < 0 {
		abs = -d
		future = false
	}
	var core string
	switch {
	case abs < time.Minute:
		return "now"
	case abs < time.Hour:
		core = fmt.Sprintf("%dm", int(abs.Minutes()))
	case abs < 24*time.Hour:
		core = fmt.Sprintf("%dh", int(abs.Hours()))
	default:
		core = fmt.Sprintf("%dd", int(abs.Hours()/24))
	}
	if future {
		return "in " + core
	}
	return core + " ago"
}

func sectionHeader(title string, titleStyle, ruleStyle lipgloss.Style, totalWidth int) string {
	ruleCount := totalWidth - len([]rune(title)) - 1
	if ruleCount < 3 {
		ruleCount = 3
	}
	return titleStyle.Render(title) + " " + ruleStyle.Render(strings.Repeat("─", ruleCount))
}

func humanStatus(status string) string {
	return strings.ReplaceAll(strings.TrimSpace(status), "_", " ")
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
	luma := (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 255.0
	if luma > 0.6 {
		return lipgloss.Color("#111111")
	}
	return lipgloss.Color("#FFFFFF")
}

func computeScrollOffset(cursor, currentOffset, visRows, total int) int {
	if total <= visRows {
		return 0
	}
	off := currentOffset
	if cursor < off {
		off = cursor
	} else if cursor >= off+visRows {
		off = cursor - visRows + 1
	}
	return clampInt(off, 0, total-visRows)
}

func containsInt(list []int, target int) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func clampInt(v, minV, maxV int) int {
	if maxV < minV {
		return minV
	}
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

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func truncateRunes(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= width {
		return s
	}
	runes := []rune(s)
	if width == 1 {
		return "…"
	}
	return string(runes[:width-1]) + "…"
}

func truncatePad(s string, width int) string {
	t := truncateRunes(s, width)
	pad := width - utf8.RuneCountInString(t)
	if pad > 0 {
		return t + strings.Repeat(" ", pad)
	}
	return t
}

func padStyledRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return truncateStyledLine(s, width)
}

func wrapText(text string, maxWidth int) []string {
	if maxWidth < 10 {
		maxWidth = 10
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(w) <= maxWidth {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}
