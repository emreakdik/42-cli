package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func newEvalCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "eval",
		Aliases: []string{"e", "evaluation", "evaluations"},
		Short:   i18n.T("cmd.eval.short"),
		Example: strings.Join([]string{
			"intra eval list # List upcoming peer evaluations",
			"intra eval list --history # List past evaluations with marks and comments",
			"intra eval clone # Clone an upcoming peer repository",
		}, "\n"),
	}

	cmd.AddCommand(
		newEvalListCmd(opts),
		newEvalCloneCmd(opts),
	)
	return cmd
}

func newEvalListCmd(opts *rootOptions) *cobra.Command {
	var history bool
	var limit int

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List upcoming or past peer evaluations",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runEvalList(cmd.Context(), opts, history, limit, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&history, "history", "H", false, "Show past completed evaluations instead of upcoming ones")
	cmd.Flags().IntVar(&limit, "limit", 20, "Maximum number of past evaluations to fetch (1-100)")
	return cmd
}

func newEvalCloneCmd(opts *rootOptions) *cobra.Command {
	var printURL bool

	cmd := &cobra.Command{
		Use:   "clone [eval] [dir]",
		Short: "Clone the Vogsphere repository for an upcoming evaluation",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			targetDir := ""
			if len(args) >= 1 {
				query = args[0]
			}
			if len(args) == 2 {
				targetDir = args[1]
			}
			return runEvalClone(cmd.Context(), opts, query, targetDir, printURL, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&printURL, "print-url", "p", false, "Print the repository URL without cloning")
	return cmd
}

func runEvalList(parentCtx context.Context, opts *rootOptions, history bool, limit int, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	var me *api.User
	var evals []api.ScaleTeam
	var meErr, evalErr error
	inParallel(
		func() { me, meErr = client.GetIdentity(ctx) },
		func() {
			if history {
				evals, evalErr = client.GetMyPastEvaluations(ctx, limit)
			} else {
				evals, evalErr = client.GetMyUpcomingEvaluations(ctx)
			}
		},
	)
	if err := cmp.Or(meErr, evalErr); err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, evals)
	}

	width := detectTerminalWidth(out)
	fmt.Fprintln(out, renderEvalList(evals, me.Login, history, width, time.Now()))
	return nil
}

func runEvalClone(parentCtx context.Context, opts *rootOptions, query, targetDir string, printURL bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 2*time.Minute)
	defer cancel()

	if err := validateCloneDir(targetDir); err != nil {
		return err
	}

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	var me *api.User
	var evals []api.ScaleTeam
	var meErr, evalErr error
	inParallel(
		func() { me, meErr = client.GetIdentity(ctx) },
		func() { evals, evalErr = client.GetMyUpcomingEvaluations(ctx) },
	)
	if err := cmp.Or(meErr, evalErr); err != nil {
		return err
	}

	var selected *api.ScaleTeam
	if strings.TrimSpace(query) == "" {
		if !isInteractiveTTY() {
			return &UserError{
				Message: "An evaluation ID or project name is required when not running interactively.",
				Hint:    "Run 'intra eval list' to see upcoming evaluations and pass the ID or project name.",
			}
		}
		if len(evals) == 0 {
			return &UserError{
				Message: "You have no upcoming evaluations right now.",
				Hint:    "Run 'intra eval list --history' to see past evaluations.",
			}
		}
		items := make([]PickerItem, 0, len(evals))
		for _, st := range evals {
			roleLabel, peerLabel, _ := formatEvalRoleAndPeer(st, me.Login, 80)
			if peerLabel == "" {
				peerLabel = "hidden"
			}
			badge := "repo hidden"
			if st.Team != nil && strings.TrimSpace(st.Team.RepoURL) != "" {
				badge = "repo ready"
			}
			items = append(items, PickerItem{
				Title:    st.DisplayTitle(),
				Subtitle: fmt.Sprintf("%s · %s · %s", st.BeginAt.Local().Format("Mon 15:04"), roleLabel, peerLabel),
				Badge:    badge,
				Value:    strconv.Itoa(st.ID),
			})
		}
		chosen, pErr := runPicker("Select an evaluation to clone", items)
		if pErr != nil {
			if errors.Is(pErr, ErrPickerCanceled) {
				return nil
			}
			return pErr
		}
		query = chosen.Value
	}

	selected, err = matchEvaluation(evals, query)
	if err != nil {
		return err
	}

	if selected.Team == nil || strings.TrimSpace(selected.Team.RepoURL) == "" {
		return &UserError{
			Message: fmt.Sprintf("The repository for %s is not revealed yet.", selected.DisplayTitle()),
			Detail:  fmt.Sprintf("Scheduled for %s (%s)", selected.BeginAt.Local().Format("Mon 02 Jan 15:04"), formatRelativeEvalTime(selected.BeginAt, time.Now())),
			Hint:    "42 Intra reveals the team repository shortly before the evaluation begins.",
		}
	}

	repoURL := strings.TrimSpace(selected.Team.RepoURL)
	if err := validateRepoURL(repoURL); err != nil {
		return err
	}

	if printURL {
		fmt.Fprintln(out, repoURL)
		return nil
	}

	args := []string{"clone", "--", repoURL}
	if targetDir != "" {
		args = append(args, targetDir)
	}

	fmt.Fprintf(out, "Cloning %s for evaluation...\n", selected.DisplayTitle())
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return &UserError{
			Message: fmt.Sprintf("Failed to clone repository for %s.", selected.DisplayTitle()),
			Hint:    "Check that git is installed and your 42 Intra SSH key is configured.",
			Cause:   err,
		}
	}
	return nil
}

func matchEvaluation(evals []api.ScaleTeam, query string) (*api.ScaleTeam, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, &UserError{
			Message: "An evaluation ID, project name, or peer login is required.",
			Hint:    "Run 'intra eval list' to see your upcoming evaluations.",
		}
	}
	if len(evals) == 0 {
		return nil, &UserError{
			Message: "You have no upcoming evaluations right now.",
			Hint:    "Run 'intra eval list --history' to see past evaluations.",
		}
	}

	if id, err := strconv.Atoi(q); err == nil && id > 0 {
		for i := range evals {
			if evals[i].ID == id {
				return &evals[i], nil
			}
		}
		return nil, &UserError{
			Message: fmt.Sprintf("No upcoming evaluation found with ID %d.", id),
			Hint:    "Run 'intra eval list' to see your upcoming evaluations.",
		}
	}

	normQ := normalizeProjectKey(q)
	bestIdx := -1
	bestScore := 0

	for i := range evals {
		st := evals[i]
		score := 0
		title := st.DisplayTitle()
		normTitle := normalizeProjectKey(title)
		if strings.EqualFold(title, q) || normTitle == normQ {
			score = 100
		} else if strings.EqualFold(st.CorrectorLogin(), q) {
			score = 80
		} else {
			for _, peer := range st.CorrectedLogins() {
				if strings.EqualFold(peer, q) {
					score = 80
					break
				}
			}
		}
		if score == 0 && (strings.Contains(normTitle, normQ) || (st.Team != nil && strings.Contains(strings.ToLower(st.Team.Name), strings.ToLower(q)))) {
			score = 40
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		return &evals[bestIdx], nil
	}
	return nil, &UserError{
		Message: fmt.Sprintf("Could not find an upcoming evaluation matching %q.", q),
		Hint:    "Run 'intra eval list' to check your scheduled evaluations.",
	}
}

func renderEvalList(evals []api.ScaleTeam, selfLogin string, history bool, width int, now time.Time) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	headerTitle := fmt.Sprintf("UPCOMING EVALUATIONS (%d)", len(evals))
	if history {
		headerTitle = fmt.Sprintf("EVALUATION HISTORY (%d)", len(evals))
	}

	var lines []string
	lines = append(lines, sectionHeader(headerTitle, boldStyle, mutedStyle, width))
	if len(evals) == 0 {
		msg := "  No upcoming evaluations scheduled."
		if history {
			msg = "  No past evaluations found."
		}
		lines = append(lines, mutedStyle.Render(msg))
		return strings.Join(lines, "\n")
	}

	timeFmt := "Mon 15:04"
	timeW := 11
	if history || width < 56 {
		timeFmt = "02 Jan 15:04"
		timeW = 12
	}
	if width < 52 {
		timeFmt = "01-02 15:04"
		timeW = 11
	}

	for _, st := range evals {
		dateStr := st.BeginAt.Local().Format(timeFmt)
		relStr := formatRelativeEvalTime(st.BeginAt, now)
		roleLabel, peerLabel, isEvaluator := formatEvalRoleAndPeer(st, selfLogin, width)

		metaPlain := roleLabel
		if peerLabel != "" {
			metaPlain += " · " + peerLabel
		}

		roleStyle := accentStyle
		if isEvaluator {
			roleStyle = warnStyle
		}

		if history {
			scorePlain := "-"
			scoreStyle := mutedStyle
			if st.FinalMark != nil {
				scorePlain = fmt.Sprintf("%3d/100", *st.FinalMark)
				scoreStyle = okStyle
				if *st.FinalMark < 50 || (st.Flag != nil && !st.Flag.Positive) {
					scoreStyle = errStyle
				}
			}
			flagStr := ""
			if st.Flag != nil && strings.TrimSpace(st.Flag.Name) != "" {
				flagStr = st.Flag.Name
			}

			flagW := 0
			if flagStr != "" && width >= 62 {
				flagW = clampInt(len(flagStr), 2, 16)
			}
			scoreW := 7
			metaW := clampInt(width-4-timeW-scoreW-flagW-18, 10, 22)
			if width < 58 {
				metaW = 0
			}
			usedFixed := 4 + timeW + scoreW + 4
			if flagW > 0 {
				usedFixed += flagW + 2
			}
			if metaW > 0 {
				usedFixed += metaW + 2
			}
			titleW := maxInt(width-usedFixed, 10)
			title := truncatePad(st.DisplayTitle(), titleW)

			row := fmt.Sprintf("  %s  %s  %s",
				mutedStyle.Render(truncatePad(dateStr, timeW)),
				valueStyle.Render(title),
				scoreStyle.Render(truncatePad(scorePlain, scoreW)),
			)
			if flagW > 0 {
				row += "  " + scoreStyle.Render(truncatePad(flagStr, flagW))
			}
			if metaW > 0 {
				row += "  " + roleStyle.Render(truncatePad(metaPlain, metaW))
			}
			lines = append(lines, row)

			if st.Comment != nil {
				cleaned := strings.Join(strings.Fields(strings.TrimSpace(*st.Comment)), " ")
				if cleaned != "" {
					lines = append(lines, "    "+mutedStyle.Render(truncateRunes(cleaned, width-4)))
				}
			}
			continue
		}

		relW := 10
		if width < 54 {
			relW = 0
		}
		metaW := clampInt(width/3, 14, 24)
		usedFixed := 4 + timeW + 2 + metaW + 2
		if relW > 0 {
			usedFixed += relW + 2
		}
		titleW := maxInt(width-usedFixed, 10)

		row := fmt.Sprintf("  %s  %s  %s",
			mutedStyle.Render(truncatePad(dateStr, timeW)),
			valueStyle.Render(truncatePad(st.DisplayTitle(), titleW)),
			roleStyle.Render(truncatePad(metaPlain, metaW)),
		)
		if relW > 0 {
			row += "  " + mutedStyle.Render(truncatePad(relStr, relW))
		}
		lines = append(lines, row)

		if st.Team != nil && strings.TrimSpace(st.Team.RepoURL) != "" {
			lines = append(lines, "    "+okStyle.Render(truncateRunes("repo ready · intra eval clone "+strconv.Itoa(st.ID), width-4)))
		}
	}

	return strings.Join(lines, "\n")
}

func formatRelativeEvalTime(t, now time.Time) string {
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
		hrs := int(abs.Hours())
		mins := int(abs.Minutes()) % 60
		if mins > 0 {
			core = fmt.Sprintf("%dh %dm", hrs, mins)
		} else {
			core = fmt.Sprintf("%dh", hrs)
		}
	default:
		core = fmt.Sprintf("%dd", int(abs.Hours()/24))
	}

	if future {
		return "in " + core
	}
	return core + " ago"
}
