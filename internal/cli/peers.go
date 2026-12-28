package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/tui"
)

type peerFlags struct {
	soloOnly   bool
	onlineOnly bool
	plain      bool
	noTUI      bool
}

// peerCandidate represents a student in the same campus looking for teammates on a project.
type peerCandidate struct {
	Login       string    `json:"login"`
	DisplayName string    `json:"displayname,omitempty"`
	Status      string    `json:"status"`
	Host        string    `json:"host,omitempty"`
	TeamName    string    `json:"team_name,omitempty"`
	TeamMembers int       `json:"team_members,omitempty"`
	MaxPeople   int       `json:"max_people,omitempty"`
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
}

func newPeersCmd(opts *rootOptions) *cobra.Command {
	flags := &peerFlags{}
	cmd := &cobra.Command{
		Use:     "peers [project]",
		Aliases: []string{"peer-finder", "pf", "teammates"},
		Short:   i18n.T("cmd.peers.short"),
		Long:    i18n.T("cmd.peers.long"),
		Example: strings.Join([]string{
			"intra peers # " + i18n.T("peers.ex.auto"),
			"intra peers minishell # " + i18n.T("peers.ex.project"),
			"intra peers minishell --online # " + i18n.T("peers.ex.online"),
			"intra peers minishell --solo-only # " + i18n.T("peers.ex.solo"),
		}, "\n"),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = strings.TrimSpace(args[0])
			}
			return runPeers(cmd.Context(), opts, query, flags, cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVar(&flags.soloOnly, "solo-only", false, i18n.T("peers.flag.solo_only"))
	cmd.Flags().BoolVar(&flags.onlineOnly, "online", false, i18n.T("peers.flag.online"))
	cmd.Flags().BoolVar(&flags.plain, "plain", false, i18n.T("peers.flag.plain"))
	cmd.Flags().BoolVar(&flags.noTUI, "no-tui", false, i18n.T("peers.flag.no_tui"))
	return cmd
}

func newProjectPeersCmd(opts *rootOptions) *cobra.Command {
	cmd := newPeersCmd(opts)
	cmd.Aliases = []string{"teammates", "pf"}
	return cmd
}

func runPeers(parentCtx context.Context, opts *rootOptions, query string, flags *peerFlags, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 30*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}

	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}
	campusID, campusName, err := primaryCampus(me)
	if err != nil {
		return err
	}

	projID, projName, projSlug, isSolo, maxPeople, err := resolvePeerProject(ctx, client, me, campusID, query)
	if err != nil {
		return err
	}
	if isSolo {
		return &UserError{
			Message: i18n.T("peers.err.solo_project", projName),
			Hint:    i18n.T("peers.err.solo_project_hint"),
		}
	}

	statuses := []string{"searching_a_group", "creating_group"}
	if flags != nil && flags.soloOnly {
		statuses = []string{"searching_a_group"}
	}

	var entries []api.ProjectUserEntry
	var locs []api.Location
	inParallel(
		func() { entries, err = client.GetProjectUsersByCampus(ctx, projID, campusID, statuses) },
		func() { locs, _ = client.GetCampusActiveLocations(ctx, campusID) },
	)
	if err != nil {
		return err
	}

	// Cross-reference live campus locations so students currently at a desk are badged & sorted first.
	activeHosts := make(map[string]string)
	for _, loc := range locs {
		login := strings.ToLower(strings.TrimSpace(loc.User.Login))
		host := strings.TrimSpace(loc.Host)
		if dot := strings.IndexByte(host, '.'); dot > 0 {
			host = host[:dot]
		}
		if login != "" && host != "" {
			activeHosts[login] = host
		}
	}

	soloOnly := flags != nil && flags.soloOnly
	onlineOnly := flags != nil && flags.onlineOnly
	candidates := buildPeerCandidates(entries, activeHosts, me.Login, maxPeople, soloOnly, onlineOnly)

	if opts != nil && opts.jsonOut {
		payload := struct {
			ProjectID   int             `json:"project_id"`
			ProjectName string          `json:"project_name"`
			ProjectSlug string          `json:"project_slug,omitempty"`
			CampusID    int             `json:"campus_id"`
			CampusName  string          `json:"campus_name"`
			MaxPeople   int             `json:"max_people,omitempty"`
			Candidates  []peerCandidate `json:"candidates"`
		}{
			ProjectID:   projID,
			ProjectName: projName,
			ProjectSlug: projSlug,
			CampusID:    campusID,
			CampusName:  campusName,
			MaxPeople:   maxPeople,
			Candidates:  candidates,
		}
		return writeJSON(out, payload)
	}

	staticMode := (flags != nil && (flags.plain || flags.noTUI)) || !isInteractiveTTY() || len(candidates) == 0
	if staticMode {
		width := detectTerminalWidth(out)
		fmt.Fprintln(out, renderPeerList(candidates, projName, campusName, maxPeople, false, onlineOnly, soloOnly, width, time.Now()))
		return nil
	}

	chatLogin, chatRoom, err := runPeersTUI(parentCtx, client, projName, campusName, maxPeople, candidates, out)
	if err != nil || (chatLogin == "" && !chatRoom) {
		return err
	}
	start := tui.ChatStart{Login: chatLogin}
	if chatRoom {
		start.Project = projSlug
	}
	return runChat(parentCtx, opts, start)
}

func resolvePeerProject(ctx context.Context, client *api.Client, me *api.User, campusID int, query string) (id int, name, slug string, isSolo bool, maxPeople int, err error) {
	cursusID := primaryCursusID(me)
	fetchMeta := func(pid int, fallbackName, fallbackSlug string) (string, string, bool, int) {
		n, s := fallbackName, fallbackSlug
		proj, pErr := client.GetProject(ctx, strconv.Itoa(pid))
		if pErr != nil || proj == nil {
			return n, s, false, 0
		}
		if n == "" {
			n = proj.Name
		}
		if s == "" {
			s = proj.Slug
		}
		solo, maxP := projectTeamLimits(proj, campusID, cursusID)
		return n, s, solo, maxP
	}

	q := strings.TrimSpace(query)
	if q != "" {
		if pu := matchUserProject(me.ProjectsUsers, q); pu != nil {
			n, s, solo, maxP := fetchMeta(pu.Project.ID, pu.Project.Name, pu.Project.Slug)
			return pu.Project.ID, n, s, solo, maxP, nil
		}
		proj, pErr := client.GetProject(ctx, q)
		if pErr != nil {
			var apiErr *api.APIError
			if errors.As(pErr, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
				return 0, "", "", false, 0, &UserError{
					Message: fmt.Sprintf("Project %q was not found on 42 Intra.", q),
					Hint:    "Use the project slug (e.g. 'intra peers minishell') or run 'intra project list'.",
					Cause:   pErr,
				}
			}
			return 0, "", "", false, 0, pErr
		}
		solo, maxP := projectTeamLimits(proj, campusID, cursusID)
		return proj.ID, proj.Name, proj.Slug, solo, maxP, nil
	}

	type groupProjOption struct {
		pu        api.ProjectUser
		maxPeople int
	}

	var searching []groupProjOption
	var active []groupProjOption
	for _, pu := range me.ProjectsUsers {
		if pu.Project.ID <= 0 {
			continue
		}
		if pu.Status != "searching_a_group" && pu.Status != "creating_group" && pu.Status != "in_progress" {
			continue
		}
		_, _, solo, maxP := fetchMeta(pu.Project.ID, pu.Project.Name, pu.Project.Slug)
		if isSoloProject(solo, maxP) {
			continue
		}
		opt := groupProjOption{pu: pu, maxPeople: maxP}
		switch pu.Status {
		case "searching_a_group", "creating_group":
			searching = append(searching, opt)
		case "in_progress":
			active = append(active, opt)
		}
	}

	pool := searching
	if len(pool) == 0 {
		pool = active
	}
	if len(pool) == 0 {
		return 0, "", "", false, 0, &UserError{
			Message: i18n.T("peers.err.no_project"),
			Hint:    i18n.T("peers.err.no_project_hint"),
		}
	}
	if len(pool) == 1 {
		opt := pool[0]
		return opt.pu.Project.ID, opt.pu.Project.Name, opt.pu.Project.Slug, false, opt.maxPeople, nil
	}

	if !isInteractiveTTY() {
		var slugs []string
		for _, opt := range pool {
			if opt.pu.Project.Slug != "" {
				slugs = append(slugs, opt.pu.Project.Slug)
			} else {
				slugs = append(slugs, opt.pu.Project.Name)
			}
		}
		return 0, "", "", false, 0, &UserError{
			Message: "Multiple active group projects found; please specify one.",
			Hint:    "Run 'intra peers <project>' with one of: " + strings.Join(slugs, ", "),
		}
	}

	items := make([]PickerItem, 0, len(pool))
	for _, opt := range pool {
		items = append(items, PickerItem{
			Title:    opt.pu.Project.Name,
			Subtitle: opt.pu.Project.Slug,
			Badge:    opt.pu.Status,
			Value:    strconv.Itoa(opt.pu.Project.ID),
		})
	}
	chosen, pErr := runPicker(i18n.T("peers.picker_title"), items)
	if pErr != nil {
		return 0, "", "", false, 0, pErr
	}
	for _, opt := range pool {
		if strconv.Itoa(opt.pu.Project.ID) == chosen.Value {
			return opt.pu.Project.ID, opt.pu.Project.Name, opt.pu.Project.Slug, false, opt.maxPeople, nil
		}
	}
	return 0, "", "", false, 0, errors.New("selected project not found")
}

func isSoloProject(solo bool, maxPeople int) bool {
	return solo || maxPeople == 1
}

func matchUserProject(projects []api.ProjectUser, query string) *api.ProjectUser {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	// Exact ID, slug, or name match first.
	for i := range projects {
		p := projects[i].Project
		if strconv.Itoa(p.ID) == q || strings.EqualFold(p.Slug, q) || strings.EqualFold(p.Name, q) {
			return &projects[i]
		}
	}
	// Suffix / substring match (e.g. "minishell" matches "42cursus-minishell").
	for i := range projects {
		p := projects[i].Project
		if strings.Contains(strings.ToLower(p.Slug), q) || strings.Contains(strings.ToLower(p.Name), q) {
			return &projects[i]
		}
	}
	return nil
}

func projectTeamLimits(proj *api.Project, campusID, cursusID int) (solo bool, maxPeople int) {
	if proj == nil || len(proj.ProjectSessions) == 0 {
		return false, 0
	}
	bestScore := -1
	var best api.ProjectSession
	for _, s := range proj.ProjectSessions {
		score := 0
		if s.CampusID != nil && *s.CampusID == campusID {
			score += 4
		} else if s.CampusID == nil {
			score += 1
		}
		if s.CursusID != nil && *s.CursusID == cursusID {
			score += 2
		} else if s.CursusID == nil {
			score += 1
		}
		if score > bestScore {
			bestScore = score
			best = s
		}
	}
	if best.MaxPeople != nil && *best.MaxPeople > 0 {
		maxPeople = *best.MaxPeople
	}
	return best.Solo, maxPeople
}

func buildPeerCandidates(
	entries []api.ProjectUserEntry,
	activeHosts map[string]string,
	myLogin string,
	maxPeople int,
	soloOnly, onlineOnly bool,
) []peerCandidate {
	meLower := strings.ToLower(strings.TrimSpace(myLogin))
	byLogin := make(map[string]peerCandidate)

	for _, e := range entries {
		login := strings.TrimSpace(e.User.Login)
		if login == "" {
			continue
		}
		loginLower := strings.ToLower(login)
		if meLower != "" && loginLower == meLower {
			continue
		}
		if e.User.Active != nil && !*e.User.Active {
			continue
		}
		if e.Validated != nil && *e.Validated {
			continue
		}

		status := strings.TrimSpace(e.Status)
		if status != "searching_a_group" && status != "creating_group" {
			continue
		}
		if soloOnly && status != "searching_a_group" {
			continue
		}

		var teamName string
		var teamMembers int
		if status == "creating_group" {
			openTeam := findOpenTeam(e.Teams, e.CurrentTeamID)
			if openTeam != nil {
				if openTeam.Locked || openTeam.Closed {
					continue
				}
				teamName = openTeam.Name
				teamMembers = len(openTeam.Users)
				if maxPeople > 0 && teamMembers >= maxPeople {
					continue
				}
			}
		}

		host := ""
		if h, ok := activeHosts[loginLower]; ok {
			host = h
		} else if e.User.Location != nil {
			h := strings.TrimSpace(*e.User.Location)
			if dot := strings.IndexByte(h, '.'); dot > 0 {
				h = h[:dot]
			}
			host = h
		}
		if onlineOnly && host == "" {
			continue
		}

		cand := peerCandidate{
			Login:       login,
			DisplayName: strings.TrimSpace(e.User.DisplayName),
			Status:      status,
			Host:        host,
			TeamName:    teamName,
			TeamMembers: teamMembers,
			MaxPeople:   maxPeople,
			UpdatedAt:   e.UpdatedAt,
		}
		if prev, exists := byLogin[loginLower]; !exists || cand.UpdatedAt.After(prev.UpdatedAt) {
			byLogin[loginLower] = cand
		}
	}

	out := make([]peerCandidate, 0, len(byLogin))
	for _, c := range byLogin {
		out = append(out, c)
	}

	sort.Slice(out, func(i, j int) bool {
		// 1. Students currently seated in the cluster come first.
		onlineI := out[i].Host != ""
		onlineJ := out[j].Host != ""
		if onlineI != onlineJ {
			return onlineI
		}
		// 2. Solo students searching for a group come before already-creating teams.
		searchI := out[i].Status == "searching_a_group"
		searchJ := out[j].Status == "searching_a_group"
		if searchI != searchJ {
			return searchI
		}
		// 3. Most recently updated first.
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return strings.ToLower(out[i].Login) < strings.ToLower(out[j].Login)
	})

	return out
}

func findOpenTeam(teams []api.Team, currentTeamID *int) *api.Team {
	if currentTeamID != nil && *currentTeamID > 0 {
		for i := range teams {
			if teams[i].ID == *currentTeamID {
				return &teams[i]
			}
		}
	}
	for i := len(teams) - 1; i >= 0; i-- {
		if !teams[i].Closed {
			return &teams[i]
		}
	}
	return nil
}

func renderPeerList(
	candidates []peerCandidate,
	projectName, campusName string,
	maxPeople int,
	isSolo, onlineOnly, soloOnly bool,
	width int,
	now time.Time,
) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})

	onlineCount := 0
	searchingCount := 0
	openTeamCount := 0
	for _, c := range candidates {
		if c.Host != "" {
			onlineCount++
		}
		if c.Status == "searching_a_group" {
			searchingCount++
		} else {
			openTeamCount++
		}
	}

	var lines []string
	title := fmt.Sprintf("%s  %s",
		accentStyle.Render("PEER FINDER"),
		boldStyle.Render(projectName)+" "+mutedStyle.Render("("+campusName+")"),
	)
	lines = append(lines, title)

	var summaryParts []string
	summaryParts = append(summaryParts, fmt.Sprintf("%d %s", len(candidates), i18n.T("peers.summary.candidates")))
	if onlineCount > 0 {
		summaryParts = append(summaryParts, okStyle.Render(fmt.Sprintf("%d %s", onlineCount, i18n.T("peers.summary.online"))))
	}
	if searchingCount > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("%d %s", searchingCount, i18n.T("peers.summary.searching")))
	}
	if openTeamCount > 0 {
		summaryParts = append(summaryParts, fmt.Sprintf("%d %s", openTeamCount, i18n.T("peers.summary.open_teams")))
	}
	if maxPeople > 1 {
		summaryParts = append(summaryParts, fmt.Sprintf("max %d", maxPeople))
	}
	lines = append(lines, mutedStyle.Render(strings.Join(summaryParts, " · ")))

	if isSolo {
		lines = append(lines, warnStyle.Render(i18n.T("peers.warn.solo_project", projectName)))
	}
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))

	if len(candidates) == 0 {
		msg := i18n.T("peers.empty.default", projectName, campusName)
		if onlineOnly {
			msg = i18n.T("peers.empty.online", projectName, campusName)
		} else if soloOnly {
			msg = i18n.T("peers.empty.solo", projectName, campusName)
		}
		lines = append(lines, "", mutedStyle.Render(msg))
		return strings.Join(lines, "\n")
	}

	for _, c := range candidates {
		var locBadge string
		if c.Host != "" {
			locBadge = okStyle.Render(truncatePad("● "+c.Host, 12))
		} else {
			locBadge = mutedStyle.Render(truncatePad("○ "+i18n.T("tui.label.offline"), 12))
		}

		loginPart := boldStyle.Render(truncatePad("@"+c.Login, 14))

		var statusBadge string
		if c.Status == "searching_a_group" {
			statusBadge = accentStyle.Render("● " + i18n.T("peers.status.searching"))
		} else {
			label := i18n.T("peers.status.open_team")
			if c.TeamMembers > 0 && c.MaxPeople > 0 {
				label = fmt.Sprintf("%s (%d/%d)", label, c.TeamMembers, c.MaxPeople)
			} else if c.TeamMembers > 0 {
				label = fmt.Sprintf("%s (%d)", label, c.TeamMembers)
			}
			statusBadge = warnStyle.Render("◐ " + label)
		}

		agePart := ""
		if !c.UpdatedAt.IsZero() {
			agePart = mutedStyle.Render(formatRelativeAge(now.Sub(c.UpdatedAt)))
		}

		row := locBadge + " " + loginPart + " " + statusBadge
		if c.DisplayName != "" && width >= 68 {
			row += "  " + mutedStyle.Render(truncateRunes(c.DisplayName, maxInt(width-54, 12)))
		}
		if agePart != "" {
			gap := maxInt(width-lipgloss.Width(row)-lipgloss.Width(agePart), 2)
			if lipgloss.Width(row)+gap+lipgloss.Width(agePart) <= width {
				row += strings.Repeat(" ", gap) + agePart
			}
		}
		lines = append(lines, truncateStyledLine(row, width))
	}

	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	lines = append(lines, mutedStyle.Render(i18n.T("peers.tip")))
	return strings.Join(lines, "\n")
}

func formatRelativeAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%dm", maxInt(mins, 1))
	}
	hours := mins / 60
	if hours < 24 {
		return fmt.Sprintf("%dh", hours)
	}
	days := hours / 24
	return fmt.Sprintf("%dd", days)
}
