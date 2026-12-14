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

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
)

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
	accentColor := lipgloss.Color("#00BABC")
	coalitionName := ""
	if len(coalitions) > 0 {
		coalitionName = coalitions[0].Name
		if strings.HasPrefix(coalitions[0].Color, "#") && len(coalitions[0].Color) == 7 {
			accentColor = lipgloss.Color(coalitions[0].Color)
		}
	}

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accentColor).
		Padding(1, 2)

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	labelStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("244"))
	valueStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("214"))

	name := user.DisplayName
	if name == "" {
		name = user.UsualFullName
	}
	if name == "" {
		name = user.Login
	}

	header := titleStyle.Render(fmt.Sprintf("%s (@%s)", name, user.Login))
	if coalitionName != "" {
		header += "  " + lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("15")).
			Background(accentColor).
			Padding(0, 1).
			Render(coalitionName)
	}

	campusName := "Unknown"
	if len(user.Campus) > 0 {
		campusName = user.Campus[0].Name
	}

	loc := "Unavailable"
	locStyled := labelStyle.Render(loc)
	if user.Location != nil && strings.TrimSpace(*user.Location) != "" {
		loc = *user.Location
		locStyled = okStyle.Render(loc)
	}

	var lines []string
	lines = append(lines, header, "")
	lines = append(lines, fmt.Sprintf("%s %s    %s %s",
		labelStyle.Render("Campus:"), valueStyle.Render(campusName),
		labelStyle.Render("Host:"), locStyled,
	))
	lines = append(lines, fmt.Sprintf("%s %s   %s %s   %s %s",
		labelStyle.Render("Wallet:"), valueStyle.Render(fmt.Sprintf("%d ₳", user.Wallet)),
		labelStyle.Render("Eval Pts:"), valueStyle.Render(fmt.Sprintf("%d", user.CorrectionPoint)),
		labelStyle.Render("Pool:"), valueStyle.Render(strings.TrimSpace(user.PoolMonth+" "+user.PoolYear)),
	))

	if cu := primaryCursus(user.CursusUsers); cu != nil {
		grade := "Student"
		if cu.Grade != nil && *cu.Grade != "" {
			grade = *cu.Grade
		}
		lines = append(lines, "")
		lines = append(lines, fmt.Sprintf("%s %s (%s)",
			labelStyle.Render("Cursus:"),
			valueStyle.Render(cu.Cursus.Name),
			valueStyle.Render(grade),
		))
		lines = append(lines, fmt.Sprintf("%s %.2f  %s",
			labelStyle.Render("Level: "),
			cu.Level,
			okStyle.Render(renderProgressBar(cu.Level, 24)),
		))
		if cu.Blackholed != nil {
			days := int(math.Ceil(cu.Blackholed.Sub(now).Hours() / 24))
			bhText := fmt.Sprintf("%s (%d days left)", cu.Blackholed.Format("2006-01-02"), days)
			if days <= 30 {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Milestone:"), warnStyle.Render(bhText)))
			} else {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Milestone:"), valueStyle.Render(bhText)))
			}
		}

		if len(cu.Skills) > 0 {
			skills := append([]api.Skill(nil), cu.Skills...)
			sort.Slice(skills, func(i, j int) bool { return skills[i].Level > skills[j].Level })
			if len(skills) > 4 {
				skills = skills[:4]
			}
			var parts []string
			for _, sk := range skills {
				parts = append(parts, fmt.Sprintf("%s %.2f", sk.Name, sk.Level))
			}
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Top Skills:"), valueStyle.Render(strings.Join(parts, " | "))))
		}
	}

	if len(locStats) > 0 {
		total30d := sumRecentLogtime(locStats, now, 30)
		lines = append(lines, fmt.Sprintf("%s %s",
			labelStyle.Render("Logtime (30d):"),
			valueStyle.Render(formatDurationHM(total30d)),
		))
	}

	activeProjects := filterActiveProjects(user.ProjectsUsers)
	if len(activeProjects) > 0 {
		lines = append(lines, "", labelStyle.Render("Active Projects:"))
		for _, pu := range activeProjects {
			lines = append(lines, fmt.Sprintf("  • %-28s %s", pu.Project.Name, warnStyle.Render(pu.Status)))
		}
	}

	return boxStyle.Render(strings.Join(lines, "\n"))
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
		if len(out) == 5 {
			break
		}
	}
	return out
}

func renderProgressBar(level float64, width int) string {
	if width <= 0 {
		return ""
	}
	frac := level - math.Floor(level)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	filled := int(math.Round(frac * float64(width)))
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + fmt.Sprintf("] %d%%", int(math.Round(frac*100)))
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
