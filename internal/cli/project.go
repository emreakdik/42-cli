package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const intraProjectsWebBase = "https://projects.intra.42.fr/projects/"

func newProjectCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "project",
		Aliases: []string{"proj", "p"},
		Short:   i18n.T("cmd.project.short"),
		Example: strings.Join([]string{
			"intra project list # List your active and finished projects",
			"intra project next # Show projects available in your Holy Graph ring",
			"intra project clone libft # Clone your Vogsphere repo for a project",
			"intra project subject libft # Download and open the project subject PDF",
		}, "\n"),
	}

	cmd.AddCommand(
		newProjectListCmd(opts),
		newProjectNextCmd(opts),
		newProjectPeersCmd(opts),
		newProjectInfoCmd(opts),
		newProjectCloneCmd(opts),
		newProjectRegisterCmd(opts),
		newProjectUnregisterCmd(opts),
		newProjectRetryCmd(opts),
		newProjectSubjectCmd(opts),
		newProjectOpenCmd(opts),
	)
	return cmd
}

func newProjectListCmd(opts *rootOptions) *cobra.Command {
	var statusFilter string
	var allCursus bool

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your enrolled projects and statuses",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectList(cmd.Context(), opts, statusFilter, allCursus, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&statusFilter, "status", "all", "Filter by status (all, active, finished, in_progress, waiting_for_correction)")
	cmd.Flags().BoolVar(&allCursus, "all", false, "Include projects from all cursuses (e.g., Piscine)")
	return cmd
}

func newProjectNextCmd(opts *rootOptions) *cobra.Command {
	var showAll bool

	cmd := &cobra.Command{
		Use:     "next",
		Aliases: []string{"new", "avail", "available", "catalog"},
		Short:   "List projects available to register or start next",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runProjectNext(cmd.Context(), opts, showAll, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&showAll, "all", false, "Include locked sub-projects and non-subscriptable cursus projects")
	cmd.Flags().BoolVar(&showAll, "browse", false, "Alias for --all")
	return cmd
}

func newProjectInfoCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "info [project]",
		Short: "Show project description, XP, objectives, and team repo",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runProjectInfo(cmd.Context(), opts, query, cmd.OutOrStdout())
		},
	}
}

func newProjectCloneCmd(opts *rootOptions) *cobra.Command {
	var printURL bool

	cmd := &cobra.Command{
		Use:   "clone [project] [dir]",
		Short: "Clone your Vogsphere repository for a project",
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
			return runProjectClone(cmd.Context(), opts, query, targetDir, printURL, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&printURL, "print-url", "p", false, "Print the Vogsphere repository URL without cloning")
	return cmd
}

func newProjectRegisterCmd(opts *rootOptions) *cobra.Command {
	var openWeb bool
	var allRings bool
	cmd := &cobra.Command{
		Use:   "register [project]",
		Short: "Register for a 42 project",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runProjectMutation(cmd.Context(), opts, query, "register", false, openWeb, allRings, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&openWeb, "open", false, "Open the Intra project page in your browser if registration requires web confirmation")
	cmd.Flags().BoolVar(&allRings, "all", false, "Allow picking projects outside your current Holy Graph ring")
	return cmd
}

func newProjectUnregisterCmd(opts *rootOptions) *cobra.Command {
	var yes bool
	var openWeb bool
	cmd := &cobra.Command{
		Use:   "unregister [project]",
		Short: "Unregister from an enrolled 42 project",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runProjectMutation(cmd.Context(), opts, query, "unregister", yes, openWeb, false, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	cmd.Flags().BoolVar(&openWeb, "open", false, "Open the Intra project page in your browser if unregistering requires web confirmation")
	return cmd
}

func newProjectRetryCmd(opts *rootOptions) *cobra.Command {
	var openWeb bool
	cmd := &cobra.Command{
		Use:   "retry [project]",
		Short: "Retry a finished or failed 42 project",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runProjectMutation(cmd.Context(), opts, query, "retry", true, openWeb, false, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&openWeb, "open", false, "Open the Intra project page in your browser if retry requires web confirmation")
	return cmd
}

func newProjectSubjectCmd(opts *rootOptions) *cobra.Command {
	var lang string
	var outputPath string
	var noOpen bool
	var urlOnly bool

	cmd := &cobra.Command{
		Use:   "subject [project]",
		Short: "Download or open a project subject PDF",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runProjectSubject(cmd.Context(), opts, query, lang, outputPath, noOpen, urlOnly, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&lang, "lang", "en", "Preferred subject language code (e.g., en, fr)")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Save subject PDF to a custom file path")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Download/resolve without opening viewer or browser")
	cmd.Flags().BoolVar(&urlOnly, "url", false, "Print the subject or Intra project URL and exit")
	return cmd
}

func newProjectOpenCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "open [project]",
		Short: "Open the project page on 42 Intra in your browser",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), projectLookupTimeout)
			defer cancel()
			client, err := buildAPIClient(opts)
			if err != nil {
				return err
			}
			me, err := client.GetMe(ctx)
			if err != nil {
				return err
			}
			query := ""
			if len(args) == 1 {
				query = args[0]
			} else {
				query, err = pickProjectForAction(ctx, client, me, "enrolled", "Select a project to open on Intra")
				if err != nil {
					if errors.Is(err, ErrPickerCanceled) {
						return nil
					}
					return err
				}
			}
			res, err := lookupProject(ctx, client, me, query)
			if err != nil {
				return err
			}
			target := projectIntraURL(res.Slug, res.ID)
			fmt.Fprintln(cmd.OutOrStdout(), target)
			return auth.OpenBrowser(target)
		},
	}
}

// projectLookupTimeout covers resolving a project the student is not enrolled in, which may
// download the whole cursus catalog the first time.
const projectLookupTimeout = 75 * time.Second

func runProjectList(parentCtx context.Context, opts *rootOptions, statusFilter string, allCursus bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}

	projects, err := ownProjects(ctx, client, me)
	if err != nil {
		return err
	}

	primaryID := primaryCursusID(me)
	filtered := filterProjectUsers(projects, primaryID, allCursus, statusFilter)

	if opts != nil && opts.jsonOut {
		return writeJSON(out, filtered)
	}

	width := detectTerminalWidth(out)
	fmt.Fprintln(out, renderProjectList(filtered, statusFilter, allCursus, width))
	return nil
}

func runProjectNext(parentCtx context.Context, opts *rootOptions, showAll bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 2*time.Minute)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}

	result, err := fetchNextProjectsGrouped(ctx, client, me, showAll)
	if err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, result)
	}

	width := detectTerminalWidth(out)
	fmt.Fprintln(out, renderProjectNextGrouped(result, showAll, width))
	return nil
}

const (
	ringUnknown = -1
	ringOuter   = 99
)

var (
	commonCoreRankRe = regexp.MustCompile(`^common-core-rank-(\d+)$`)
	examRankRe       = regexp.MustCompile(`^exam-rank-(\d+)$`)
	examQueryRe      = regexp.MustCompile(`^exam[-_\s]*(?:rank[-_\s]*)?0?([0-6])$`)
)

func examRankFromBase(base string) (int, bool) {
	m := examRankRe.FindStringSubmatch(base)
	if len(m) != 2 {
		return 0, false
	}
	r, err := strconv.Atoi(m[1])
	if err != nil || r < 0 || r > 6 {
		return 0, false
	}
	return r, true
}

type rankedProject struct {
	Project api.Project `json:"project"`
	Ring    int         `json:"ring"`
}

type nextProjectsResult struct {
	CurrentRing         int             `json:"current_ring"`
	Track               string          `json:"track,omitempty"`
	CampusName          string          `json:"campus_name,omitempty"`
	CurrentRingProjects []rankedProject `json:"current_ring_projects"`
	OtherCampusProjects []rankedProject `json:"other_campus_projects"`
}

func fetchNextProjectsGrouped(ctx context.Context, client *api.Client, me *api.User, includeAll bool) (*nextProjectsResult, error) {
	cursusID := primaryCursusID(me)
	if cursusID == 0 {
		return &nextProjectsResult{CurrentRing: ringUnknown}, nil
	}

	var all []api.Project
	var enrolled []api.ProjectUser
	var quests []api.QuestUser
	var err error
	inParallel(
		func() { enrolled, _ = ownProjects(ctx, client, me) },
		func() { quests, _ = client.GetUserQuestsUsers(ctx, me.ID) },
		func() { all, err = client.GetCursusProjects(ctx, cursusID) },
	)
	if err != nil {
		return nil, err
	}
	campusID := 0
	campusName := ""
	if len(me.Campus) > 0 {
		campusID = me.Campus[0].ID
		campusName = me.Campus[0].Name
	}

	currentRing, is42Next := userCurrentRing(quests)

	var sessionIDs []int
	for _, p := range all {
		if sid := globalSessionID(p); sid > 0 {
			sessionIDs = append(sessionIDs, sid)
		}
	}

	coordBySession := make(map[int][]float64, len(sessionIDs))
	if pdata, pErr := client.GetProjectDataBySessions(ctx, sessionIDs); pErr == nil {
		for _, pd := range pdata {
			coordBySession[pd.ProjectSessionID] = pd.Coordinates
		}
	}

	track := "42cursus"
	if is42Next {
		track = "42next"
	}

	inRing, otherRings := classifyCampusProjects(all, enrolled, campusID, cursusID, coordBySession, currentRing, is42Next, includeAll)
	return &nextProjectsResult{
		CurrentRing:         currentRing,
		Track:               track,
		CampusName:          campusName,
		CurrentRingProjects: inRing,
		OtherCampusProjects: otherRings,
	}, nil
}

func runProjectInfo(parentCtx context.Context, opts *rootOptions, query string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, projectLookupTimeout)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}

	if strings.TrimSpace(query) == "" {
		query, err = pickProjectForAction(ctx, client, me, "enrolled", "Select a project for info")
		if err != nil {
			if errors.Is(err, ErrPickerCanceled) {
				return nil
			}
			return err
		}
	}

	res, err := lookupProject(ctx, client, me, query)
	if err != nil {
		return err
	}
	var proj *api.Project
	var teams []api.Team
	inParallel(
		func() { proj, err = client.GetProject(ctx, strconv.Itoa(res.ID)) },
		func() {
			if res.ProjectUser != nil {
				teams, _ = client.GetUserProjectTeams(ctx, me.ID, res.ID)
			}
		},
	)
	if err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, struct {
			Project     *api.Project     `json:"project"`
			ProjectUser *api.ProjectUser `json:"projects_user,omitempty"`
			Teams       []api.Team       `json:"teams,omitempty"`
		}{
			Project:     proj,
			ProjectUser: res.ProjectUser,
			Teams:       teams,
		})
	}

	campusID := 0
	if len(me.Campus) > 0 {
		campusID = me.Campus[0].ID
	}
	session := selectProjectSession(proj.ProjectSessions, campusID, primaryCursusID(me))
	bestTeam := selectBestTeam(teams, res.ProjectUser)
	width := detectTerminalWidth(out)
	fmt.Fprintln(out, renderProjectInfo(proj, session, res.ProjectUser, bestTeam, width))
	return nil
}

func runProjectClone(parentCtx context.Context, opts *rootOptions, query, targetDir string, printURL bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 2*time.Minute)
	defer cancel()

	if err := validateCloneDir(targetDir); err != nil {
		return err
	}

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}

	if strings.TrimSpace(query) == "" {
		query, err = pickProjectForAction(ctx, client, me, "enrolled", "Select a project to clone")
		if err != nil {
			if errors.Is(err, ErrPickerCanceled) {
				return nil
			}
			return err
		}
	}

	res, err := lookupProject(ctx, client, me, query)
	if err != nil {
		return err
	}
	if res.ProjectUser == nil {
		return &UserError{
			Message: fmt.Sprintf("You are not registered for %q.", res.Name),
			Hint:    fmt.Sprintf("Run 'intra project register %s' first.", res.Slug),
		}
	}

	teams, err := client.GetUserProjectTeams(ctx, me.ID, res.ID)
	if err != nil {
		return err
	}
	best := selectBestTeam(teams, res.ProjectUser)
	if best == nil || strings.TrimSpace(best.RepoURL) == "" {
		return &UserError{
			Message: fmt.Sprintf("No Vogsphere repository URL is available for %s yet.", res.Name),
			Detail:  fmt.Sprintf("Current status: %s", humanStatus(res.ProjectUser.Status)),
			Hint:    fmt.Sprintf("Create or finalize your team on 42 Intra first ('intra project open %s').", res.Slug),
		}
	}
	if err := validateRepoURL(best.RepoURL); err != nil {
		return err
	}

	if printURL {
		fmt.Fprintln(out, best.RepoURL)
		return nil
	}

	args := []string{"clone", "--", best.RepoURL}
	if targetDir != "" {
		args = append(args, targetDir)
	}

	fmt.Fprintf(out, "Cloning %s from Vogsphere...\n", res.Name)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return &UserError{
			Message: fmt.Sprintf("Failed to clone %s from Vogsphere.", res.Name),
			Hint:    "Check that git is installed and your 42 Intra SSH key is configured.",
			Cause:   err,
		}
	}
	return nil
}

func runProjectMutation(parentCtx context.Context, opts *rootOptions, query, action string, skipPrompt, openWeb, allRings bool, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 2*time.Minute)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}

	if strings.TrimSpace(query) == "" {
		mode := "enrolled"
		title := "Select a project"
		switch action {
		case "register":
			if allRings {
				mode = "next_all"
			} else {
				mode = "next"
			}
			title = "Select a project to register"
		case "unregister":
			mode = "active"
			title = "Select an active project to unregister"
		case "retry":
			mode = "finished"
			title = "Select a project to retry"
		}
		query, err = pickProjectForAction(ctx, client, me, mode, title)
		if err != nil {
			if errors.Is(err, ErrPickerCanceled) {
				return nil
			}
			return err
		}
	}

	res, err := resolveProject(ctx, client, me, query)
	if err != nil {
		return err
	}

	intraURL := projectIntraURL(res.Slug, res.ID)

	switch action {
	case "register":
		if res.ProjectUser != nil {
			if res.ProjectUser.Status == "finished" && res.ProjectUser.Validated != nil && *res.ProjectUser.Validated {
				return &UserError{
					Message: fmt.Sprintf("You have already completed %s.", res.Name),
					Hint:    fmt.Sprintf("If you want to redo it, run 'intra project retry %s'.", res.Slug),
				}
			}
			if res.ProjectUser.Status == "finished" {
				return &UserError{
					Message: fmt.Sprintf("You already have a finished attempt for %s.", res.Name),
					Hint:    fmt.Sprintf("Run 'intra project retry %s' to try again.", res.Slug),
				}
			}
			return &UserError{
				Message: fmt.Sprintf("You are already registered for %s.", res.Name),
				Detail:  fmt.Sprintf("Current status: %s", humanStatus(res.ProjectUser.Status)),
				Hint:    fmt.Sprintf("Run 'intra project info %s' or 'intra project clone %s'.", res.Slug, res.Slug),
			}
		}
		pu, err := client.RegisterProject(ctx, res.ID, me.ID)
		if err != nil {
			var apiErr *api.APIError
			if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusUnprocessableEntity) {
				if apiErr.StatusCode == http.StatusForbidden && openWeb {
					return openIntraMutationPage(res.Name, intraURL, out)
				}
				proj, _ := client.GetProject(ctx, strconv.Itoa(res.ID))
				quests, _ := client.GetUserQuestsUsers(ctx, me.ID)
				var coord []float64
				if proj != nil {
					if sid := globalSessionID(*proj); sid > 0 {
						if pdata, pErr := client.GetProjectDataBySessions(ctx, []int{sid}); pErr == nil && len(pdata) > 0 {
							coord = pdata[0].Coordinates
						}
					}
				}
				return diagnoseRegisterBlock(proj, me, quests, coord, apiErr.Message, res.Name, res.Slug, intraURL, err)
			}
			return handleMutationError("register", res.Name, res.Slug, intraURL, openWeb, out, err)
		}
		fmt.Fprintf(out, "Registered for %s (status: %s)\n", res.Name, pu.Status)
		return nil

	case "unregister":
		if res.ProjectUser == nil {
			return &UserError{
				Message: fmt.Sprintf("You are not registered for %q.", res.Name),
				Hint:    "Run 'intra project list' to see your enrolled projects.",
			}
		}
		if !skipPrompt {
			fmt.Fprintf(out, "Unregister from %s? [y/N]: ", res.Name)
			line, _ := bufio.NewReader(in).ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			if ans != "y" && ans != "yes" {
				fmt.Fprintln(out, "Canceled.")
				return nil
			}
		}
		if err := client.UnregisterProject(ctx, res.ProjectUser.ID, me.ID); err != nil {
			return handleMutationError("unregister", res.Name, res.Slug, intraURL, openWeb, out, err)
		}
		fmt.Fprintf(out, "Unregistered from %s.\n", res.Name)
		return nil

	case "retry":
		if res.ProjectUser == nil {
			return &UserError{
				Message: fmt.Sprintf("You haven't started %s yet.", res.Name),
				Hint:    fmt.Sprintf("Run 'intra project register %s' to register first.", res.Slug),
			}
		}
		if res.ProjectUser.Status != "finished" {
			return &UserError{
				Message: fmt.Sprintf("%s is still active and cannot be retried yet.", res.Name),
				Detail:  fmt.Sprintf("Current status: %s", humanStatus(res.ProjectUser.Status)),
				Hint:    "Finish or unregister from your current attempt first.",
			}
		}
		if err := client.RetryProject(ctx, res.ID, me.ID); err != nil {
			return handleMutationError("retry", res.Name, res.Slug, intraURL, openWeb, out, err)
		}
		fmt.Fprintf(out, "Triggered retry for %s.\n", res.Name)
		return nil

	default:
		return fmt.Errorf("unsupported project action %q", action)
	}
}

func openIntraMutationPage(name, intraURL string, out io.Writer) error {
	fmt.Fprintf(out, "Opening %s on 42 Intra: %s\n", name, intraURL)
	if bErr := auth.OpenBrowser(intraURL); bErr != nil {
		return &UserError{
			Message: fmt.Sprintf("Could not open %s in your browser.", name),
			Detail:  fmt.Sprintf("Intra page: %s", intraURL),
			Hint:    "Open the link manually in your browser.",
			Cause:   bErr,
		}
	}
	return nil
}

func diagnoseRegisterBlock(
	proj *api.Project,
	me *api.User,
	quests []api.QuestUser,
	coord []float64,
	rawReason, name, slug, intraURL string,
	cause error,
) *UserError {
	cursusID := primaryCursusID(me)
	campusID := 0
	campusName := ""
	if me != nil && len(me.Campus) > 0 {
		campusID = me.Campus[0].ID
		campusName = me.Campus[0].Name
	}

	if proj != nil && campusID > 0 && !isProjectAvailableAtCampus(*proj, campusID, cursusID) {
		msg := fmt.Sprintf("%s is not available at your campus.", name)
		if campusName != "" {
			msg = fmt.Sprintf("%s is not available at your campus (%s).", name, campusName)
		}
		return &UserError{
			Message: msg,
			Hint:    "Run 'intra project next' to see projects offered at your campus.",
			Cause:   cause,
		}
	}

	currentRing, is42Next := userCurrentRing(quests)
	if proj != nil {
		base := normalizeProjectKey(stripProjectPrefix(proj.Slug))
		coordRing := ringFromCoordinates(coord)

		if is42Next {
			if _, inNext := nextTrackRing(base); !inNext && coordRing >= 0 && coordRing <= 6 {
				return &UserError{
					Message: fmt.Sprintf("%s is not part of your current curriculum track (42next).", name),
					Hint:    "Run 'intra project next' to see projects in your curriculum.",
					Cause:   cause,
				}
			}
		} else if is42NextOnlyProject(proj.Slug, base) && coordRing == ringUnknown {
			return &UserError{
				Message: fmt.Sprintf("%s belongs to the 42next curriculum track and is not available in your track.", name),
				Hint:    "Run 'intra project next' to see projects in your curriculum.",
				Cause:   cause,
			}
		}

		projRing := coordRing
		if proj.Exam {
			if r, ok := examRankFromBase(base); ok {
				projRing = r
			}
		}
		if is42Next {
			if r, ok := nextTrackRing(base); ok {
				projRing = r
			}
		}

		if currentRing != ringUnknown && projRing != ringUnknown && currentRing != ringOuter && (projRing == ringOuter || projRing > currentRing) {
			return &UserError{
				Message: fmt.Sprintf("You cannot register for %s yet — it is in %s, and you are currently in %s.", name, formatRingLabel(projRing), formatRingLabel(currentRing)),
				Hint:    fmt.Sprintf("Complete your %s projects to unlock %s, or run 'intra project next' to see what you can start now.", formatRingLabel(currentRing), formatRingLabel(projRing)),
				Cause:   cause,
			}
		}

		if proj.Parent != nil {
			parentEnrolled := false
			if me != nil {
				for _, pu := range me.ProjectsUsers {
					if pu.Project.ID == proj.Parent.ID {
						parentEnrolled = true
						break
					}
				}
			}
			if !parentEnrolled {
				return &UserError{
					Message: fmt.Sprintf("You need to complete %s before registering for %s.", proj.Parent.Name, name),
					Hint:    fmt.Sprintf("Run 'intra project info %s' to check the prerequisite project.", proj.Parent.Slug),
					Cause:   cause,
				}
			}
		}
	}

	cleaned := cleanAPIMessage(rawReason)
	if cleaned != "" && !strings.EqualFold(cleaned, "You are not authorized to access this page") {
		return &UserError{
			Message: fmt.Sprintf("Could not register for %s.", name),
			Detail:  cleaned,
			Hint:    fmt.Sprintf("Check project requirements on Intra ('intra project open %s').", slug),
			Cause:   cause,
		}
	}

	if proj != nil && proj.Exam {
		return &UserError{
			Message: fmt.Sprintf("%s is an exam and could not be registered directly from the CLI.", name),
			Detail:  fmt.Sprintf("Intra page: %s", intraURL),
			Hint:    fmt.Sprintf("Subscribe to the exam on Intra ('intra project open %s' or re-run with --open).", slug),
			Cause:   cause,
		}
	}

	return &UserError{
		Message: fmt.Sprintf("You are not eligible to register for %s right now.", name),
		Detail:  fmt.Sprintf("Intra page: %s", intraURL),
		Hint:    fmt.Sprintf("You may be missing prerequisites or need to complete registration on Intra ('intra project open %s' or re-run with --open).", slug),
		Cause:   cause,
	}
}

func handleMutationError(action, name, slug, intraURL string, openWeb bool, out io.Writer, err error) error {
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) {
		return err
	}

	switch apiErr.StatusCode {
	case http.StatusForbidden, http.StatusUnprocessableEntity:
		if apiErr.StatusCode == http.StatusForbidden && openWeb {
			return openIntraMutationPage(name, intraURL, out)
		}
		detail := cleanAPIMessage(apiErr.Message)
		if strings.EqualFold(detail, "You are not authorized to access this page") {
			detail = ""
		}
		switch action {
		case "unregister":
			return &UserError{
				Message: fmt.Sprintf("You cannot unregister from %s right now.", name),
				Detail:  detail,
				Hint:    fmt.Sprintf("Once a team is locked or evaluation has started, unregistration may be blocked. Check 'intra project open %s'.", slug),
				Cause:   err,
			}
		case "retry":
			return &UserError{
				Message: fmt.Sprintf("You cannot retry %s right now.", name),
				Detail:  detail,
				Hint:    fmt.Sprintf("This project may not be eligible for retry yet. Check it on Intra ('intra project open %s').", slug),
				Cause:   err,
			}
		default:
			if detail == "" {
				detail = fmt.Sprintf("Intra page: %s", intraURL)
			}
			return &UserError{
				Message: fmt.Sprintf("You are not eligible to register for %s right now.", name),
				Detail:  detail,
				Hint:    fmt.Sprintf("You may be missing prerequisites or need to complete registration on Intra ('intra project open %s' or re-run with --open).", slug),
				Cause:   err,
			}
		}

	case http.StatusNotFound:
		return &UserError{
			Message: fmt.Sprintf("Project %q was not found on 42 Intra.", name),
			Hint:    "Run 'intra project next' to see available projects for your campus.",
			Cause:   err,
		}
	}

	return err
}

func runProjectSubject(parentCtx context.Context, opts *rootOptions, query, lang, outputPath string, noOpen, urlOnly bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, projectLookupTimeout)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return err
	}

	if strings.TrimSpace(query) == "" {
		query, err = pickProjectForAction(ctx, client, me, "enrolled", "Select a project for subject PDF")
		if err != nil {
			if errors.Is(err, ErrPickerCanceled) {
				return nil
			}
			return err
		}
	}

	res, err := lookupProject(ctx, client, me, query)
	if err != nil {
		return err
	}

	proj, err := client.GetProject(ctx, strconv.Itoa(res.ID))
	if err != nil {
		return err
	}

	atts := proj.Attachments
	if len(atts) == 0 {
		fetched, attErr := client.GetProjectAttachments(ctx, res.ID)
		if attErr == nil {
			atts = fetched
		}
	}

	att := selectPDFAttachment(atts, lang)
	intraURL := projectIntraURL(proj.Slug, proj.ID)

	if att == nil || att.DownloadURL() == "" {
		if urlOnly {
			fmt.Fprintln(out, intraURL)
			return nil
		}
		fmt.Fprintf(out, "Subject PDF attachment is not exposed by the API for %s.\nIntra page: %s\n", proj.Name, intraURL)
		if noOpen {
			return nil
		}
		return auth.OpenBrowser(intraURL)
	}

	pdfURL := att.DownloadURL()
	if urlOnly {
		fmt.Fprintln(out, pdfURL)
		return nil
	}

	destPath := outputPath
	fileMode := os.FileMode(0o644)
	if destPath == "" {
		pdfDir, dirErr := resolvePDFBaseDir()
		if dirErr != nil {
			return dirErr
		}
		safeName := sanitizePDFFilename(att.Name, proj.Slug, lang)
		destPath = filepath.Join(pdfDir, safeName)
		fileMode = 0o600
	}

	useCache := outputPath == "" && (opts == nil || !opts.noCache)
	if useCache {
		if st, statErr := os.Stat(destPath); statErr == nil && st.Size() > 5 {
			fmt.Fprintf(out, "Using cached subject PDF: %s\n", destPath)
			if noOpen {
				return nil
			}
			return openLocalPath(destPath)
		}
	}

	fmt.Fprintf(out, "Downloading subject PDF for %s...\n", proj.Name)
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if err := downloadPDF(ctx, httpClient, pdfURL, destPath, fileMode); err != nil {
		return err
	}
	fmt.Fprintf(out, "Saved to %s\n", destPath)
	if noOpen {
		return nil
	}
	return openLocalPath(destPath)
}

type resolvedProject struct {
	ID          int
	Slug        string
	Name        string
	ProjectUser *api.ProjectUser
}

// findEnrolledProject looks a project up by ID, slug or name among the user's own projects.
func findEnrolledProject(enrolled []api.ProjectUser, query string, primaryID int) *resolvedProject {
	var pu *api.ProjectUser
	if id, err := strconv.Atoi(query); err == nil && id > 0 {
		for i := range enrolled {
			if enrolled[i].Project.ID == id {
				pu = &enrolled[i]
				break
			}
		}
	} else {
		pu = matchProjectUser(enrolled, query, primaryID)
	}
	if pu == nil {
		return nil
	}
	return &resolvedProject{ID: pu.Project.ID, Slug: pu.Project.Slug, Name: pu.Project.Name, ProjectUser: pu}
}

// lookupProject is resolveProject for commands that only read: /v2/me already lists the user's
// projects, so a match there saves a request.
func lookupProject(ctx context.Context, client *api.Client, me *api.User, query string) (*resolvedProject, error) {
	if q := strings.TrimSpace(query); q != "" {
		if res := findEnrolledProject(me.ProjectsUsers, q, primaryCursusID(me)); res != nil {
			return res, nil
		}
	}
	return resolveProject(ctx, client, me, query)
}

// ownProjects returns the user's projects, from /v2/me when it lists them.
func ownProjects(ctx context.Context, client *api.Client, me *api.User) ([]api.ProjectUser, error) {
	if len(me.ProjectsUsers) > 0 {
		return me.ProjectsUsers, nil
	}
	return client.GetUserProjectsUsers(ctx, me.ID)
}

func resolveProject(ctx context.Context, client *api.Client, me *api.User, query string) (*resolvedProject, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, &UserError{
			Message: "A project name, slug, or ID is required.",
			Hint:    "Pass a project slug (for example 'libft') or run interactively without arguments.",
		}
	}

	enrolled := me.ProjectsUsers
	if full, err := client.GetUserProjectsUsers(ctx, me.ID); err == nil && len(full) > 0 {
		enrolled = full
	}
	primaryID := primaryCursusID(me)
	if res := findEnrolledProject(enrolled, q, primaryID); res != nil {
		return res, nil
	}

	if id, err := strconv.Atoi(q); err == nil && id > 0 {
		proj, err := client.GetProject(ctx, q)
		if err != nil {
			if isTransientOrAuthError(err) {
				return nil, err
			}
			return nil, &UserError{
				Message: fmt.Sprintf("Could not find project %q.", q),
				Hint:    "Run 'intra project list' for your enrolled projects or 'intra project next' to see projects in your campus.",
				Cause:   err,
			}
		}
		return &resolvedProject{ID: proj.ID, Slug: proj.Slug, Name: proj.Name}, nil
	}

	campusID := 0
	if len(me.Campus) > 0 {
		campusID = me.Campus[0].ID
	}
	var quests []api.QuestUser
	var reg []api.Project
	inParallel(
		func() { quests, _ = client.GetUserQuestsUsers(ctx, me.ID) },
		func() { reg, _ = client.GetRegisterableProjects(ctx, me.ID) },
	)
	_, is42Next := userCurrentRing(quests)

	if len(reg) > 0 {
		if p := matchCampusProject(reg, q, campusID, primaryID, is42Next); p != nil {
			return &resolvedProject{ID: p.ID, Slug: p.Slug, Name: p.Name}, nil
		}
	}

	if primaryID > 0 {
		if cursusProjs, err := client.GetCursusProjects(ctx, primaryID); err == nil && len(cursusProjs) > 0 {
			if p := matchCampusProject(cursusProjs, q, campusID, primaryID, is42Next); p != nil {
				return &resolvedProject{ID: p.ID, Slug: p.Slug, Name: p.Name}, nil
			}
		}
	}

	candidates := []string{q}
	lowerQ := strings.ToLower(q)
	if !strings.HasPrefix(lowerQ, "42cursus-") && !strings.HasPrefix(lowerQ, "42next-") {
		candidates = []string{"42next-" + lowerQ, "42cursus-" + lowerQ, q}
	}

	var lastErr error
	for _, candidate := range candidates {
		proj, err := client.GetProject(ctx, candidate)
		if err == nil {
			return &resolvedProject{ID: proj.ID, Slug: proj.Slug, Name: proj.Name}, nil
		}
		lastErr = err
	}
	if lastErr != nil && isTransientOrAuthError(lastErr) {
		return nil, lastErr
	}
	return nil, &UserError{
		Message: fmt.Sprintf("Could not find project %q.", q),
		Hint:    "Run 'intra project list' for your enrolled projects or 'intra project next' to see projects in your campus.",
		Cause:   lastErr,
	}
}

func isTransientOrAuthError(err error) bool {
	if isTimeoutError(err) || errors.Is(err, context.Canceled) || isNetworkError(err) {
		return true
	}
	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		if apiErr.StatusCode == http.StatusUnauthorized ||
			apiErr.StatusCode == http.StatusTooManyRequests ||
			apiErr.StatusCode >= http.StatusInternalServerError {
			return true
		}
	}
	return false
}

func matchProjectUser(list []api.ProjectUser, query string, primaryCursus int) *api.ProjectUser {
	normQ := normalizeProjectKey(query)
	bestIdx := -1
	bestScore := 0

	for i := range list {
		score := scoreProjectMatch(list[i].Project.Slug, list[i].Project.Name, query, normQ)
		if score == 0 {
			continue
		}
		if primaryCursus > 0 && containsInt(list[i].CursusIDs, primaryCursus) {
			score += 10
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return &list[bestIdx]
	}
	return nil
}

func matchProject(list []api.Project, query string) *api.Project {
	return matchCampusProject(list, query, 0, 0, false)
}

func matchCampusProject(list []api.Project, query string, campusID, cursusID int, is42Next bool) *api.Project {
	normQ := normalizeProjectKey(query)
	bestIdx := -1
	bestScore := 0
	bestCampusTier := -1
	bestTrackScore := -1

	for i := range list {
		score := scoreProjectMatch(list[i].Slug, list[i].Name, query, normQ)
		if score == 0 {
			continue
		}
		campusTier := projectCampusTier(list[i], campusID, cursusID)
		trackScore := slugTrackScore(list[i].Slug, is42Next)
		if score > bestScore ||
			(score == bestScore && campusTier > bestCampusTier) ||
			(score == bestScore && campusTier == bestCampusTier && trackScore > bestTrackScore) {
			bestScore = score
			bestCampusTier = campusTier
			bestTrackScore = trackScore
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return &list[bestIdx]
	}
	return nil
}

func projectCampusTier(p api.Project, campusID, cursusID int) int {
	if hasStrictCampusSession(p.ProjectSessions, campusID, cursusID) {
		return 2
	}
	if isProjectAvailableAtCampus(p, campusID, cursusID) {
		return 1
	}
	return 0
}

func scoreProjectMatch(slug, name, rawQuery, normQuery string) int {
	if strings.EqualFold(slug, rawQuery) {
		return 100
	}
	if strings.EqualFold(name, rawQuery) {
		return 90
	}
	if normalizeProjectKey(name) == normQuery {
		return 80
	}
	if suffix := stripProjectPrefix(strings.ToLower(slug)); normalizeProjectKey(suffix) == normQuery {
		return 75
	}
	if m := examQueryRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(rawQuery))); len(m) == 2 {
		if wantRank, err := strconv.Atoi(m[1]); err == nil {
			if gotRank, ok := examRankFromBase(normalizeProjectKey(stripProjectPrefix(strings.ToLower(slug)))); ok && gotRank == wantRank {
				return 75
			}
		}
	}
	if normalizeProjectKey(slug) == normQuery {
		return 70
	}
	if strings.Contains(normalizeProjectKey(name), normQuery) || strings.Contains(normalizeProjectKey(slug), normQuery) {
		return 30
	}
	return 0
}

func stripProjectPrefix(slug string) string {
	for _, prefix := range []string{"42cursus-", "42next-", "c-piscine-"} {
		if strings.HasPrefix(slug, prefix) {
			return strings.TrimPrefix(slug, prefix)
		}
	}
	return slug
}

func normalizeProjectKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "_", "-")
	return s
}

func containsInt(list []int, target int) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

func primaryCursusID(me *api.User) int {
	if me == nil {
		return 0
	}
	if cu := primaryCursus(me.CursusUsers); cu != nil {
		if cu.CursusID > 0 {
			return cu.CursusID
		}
		return cu.Cursus.ID
	}
	return 0
}

func filterProjectUsers(list []api.ProjectUser, primaryID int, allCursus bool, statusFilter string) []api.ProjectUser {
	statusFilter = strings.ToLower(strings.TrimSpace(statusFilter))
	var out []api.ProjectUser
	for _, pu := range list {
		if !allCursus && primaryID > 0 && len(pu.CursusIDs) > 0 && !containsInt(pu.CursusIDs, primaryID) {
			continue
		}
		switch statusFilter {
		case "", "all":
		case "active":
			if pu.Status == "finished" {
				continue
			}
		default:
			if strings.ToLower(pu.Status) != statusFilter {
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
		ti := time.Time{}
		tj := time.Time{}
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

func pickProjectForAction(ctx context.Context, client *api.Client, me *api.User, mode, title string) (string, error) {
	if !isInteractiveTTY() {
		return "", &UserError{
			Message: "A project argument is required when not running interactively.",
			Hint:    "Pass a project slug or name, for example 'intra project info libft'.",
		}
	}

	var items []PickerItem
	currentRing := ringUnknown
	if mode == "next" || mode == "next_all" {
		res, err := fetchNextProjectsGrouped(ctx, client, me, false)
		if err != nil {
			return "", err
		}
		currentRing = res.CurrentRing
		candidates, dynamicTitle := selectRegisterPickerCandidates(res, mode == "next_all")
		title = dynamicTitle
		for _, rp := range candidates {
			badge := fmt.Sprintf("%s · %d XP", formatRingBadge(rp.Ring), rp.Project.Difficulty)
			if rp.Project.Exam && rp.Project.Difficulty == 0 {
				badge = fmt.Sprintf("%s · Exam", formatRingBadge(rp.Ring))
			}
			items = append(items, PickerItem{
				Title:    rp.Project.Name,
				Subtitle: rp.Project.Slug,
				Badge:    badge,
				Value:    strconv.Itoa(rp.Project.ID),
			})
		}
	} else {
		enrolled := me.ProjectsUsers
		if full, err := client.GetUserProjectsUsers(ctx, me.ID); err == nil && len(full) > 0 {
			enrolled = full
		}
		statusFilter := "all"
		if mode == "active" {
			statusFilter = "active"
		} else if mode == "finished" {
			statusFilter = "finished"
		}
		filtered := filterProjectUsers(enrolled, primaryCursusID(me), false, statusFilter)
		if len(filtered) == 0 && mode == "finished" {
			filtered = filterProjectUsers(enrolled, primaryCursusID(me), false, "all")
		}
		for _, pu := range filtered {
			badge := humanStatus(pu.Status)
			if pu.FinalMark != nil {
				badge = fmt.Sprintf("%d/100", *pu.FinalMark)
			}
			items = append(items, PickerItem{
				Title:    pu.Project.Name,
				Subtitle: pu.Project.Slug,
				Badge:    badge,
				Value:    strconv.Itoa(pu.Project.ID),
			})
		}
	}

	if len(items) == 0 {
		switch mode {
		case "next":
			return "", &UserError{
				Message: fmt.Sprintf("No projects available to register in your current ring (%s).", formatRingLabel(currentRing)),
				Detail:  "You have already enrolled in or completed all available projects in this ring.",
				Hint:    "Complete your current ring to unlock the next one, or run 'intra project next' to preview upcoming projects.",
			}
		case "next_all":
			return "", &UserError{
				Message: "No registerable projects found for your campus.",
				Hint:    "Run 'intra project list' to view your enrolled projects.",
			}
		case "active":
			return "", &UserError{
				Message: "You have no active projects right now.",
				Hint:    "Run 'intra project register' to start a new project.",
			}
		case "finished":
			return "", &UserError{
				Message: "You have no finished projects available to retry.",
				Hint:    "Run 'intra project list' to check your project statuses.",
			}
		default:
			return "", &UserError{
				Message: "You do not have any enrolled projects yet.",
				Hint:    "Run 'intra project register' or 'intra project next' to get started.",
			}
		}
	}
	chosen, err := runPicker(title, items)
	if err != nil {
		return "", err
	}
	return chosen.Value, nil
}

func selectRegisterPickerCandidates(res *nextProjectsResult, includeAll bool) ([]rankedProject, string) {
	if res == nil {
		return nil, "Select a project to register"
	}
	if includeAll {
		combined := make([]rankedProject, 0, len(res.CurrentRingProjects)+len(res.OtherCampusProjects))
		combined = append(combined, res.CurrentRingProjects...)
		combined = append(combined, res.OtherCampusProjects...)
		return combined, "Select a project to register (all campus rings)"
	}
	if len(res.CurrentRingProjects) > 0 {
		return res.CurrentRingProjects, fmt.Sprintf("Select a project to register (%s)", formatRingTitle(res.CurrentRing))
	}
	return nil, fmt.Sprintf("Select a project to register (%s)", formatRingTitle(res.CurrentRing))
}

func userCurrentRing(quests []api.QuestUser) (ring int, is42Next bool) {
	maxValidatedRank := -1
	commonCoreDone := false

	for _, q := range quests {
		slug := strings.ToLower(strings.TrimSpace(q.Quest.Slug))
		if slug == "42next" {
			is42Next = true
			continue
		}
		if slug == "common-core" && q.ValidatedAt != nil {
			commonCoreDone = true
			continue
		}
		if q.ValidatedAt != nil {
			if m := commonCoreRankRe.FindStringSubmatch(slug); len(m) == 2 {
				if r, err := strconv.Atoi(m[1]); err == nil && r > maxValidatedRank {
					maxValidatedRank = r
				}
			}
		}
	}

	if commonCoreDone || maxValidatedRank >= 6 {
		return ringOuter, is42Next
	}
	return maxValidatedRank + 1, is42Next
}

func ringFromCoordinates(coords []float64) int {
	if len(coords) < 2 || (coords[0] == 0 && coords[1] == 0) {
		return ringUnknown
	}
	dist := math.Hypot(coords[0]-3000.0, coords[1]-3000.0)
	if dist > 1025.0 {
		return ringOuter
	}
	ring := int(math.Round(dist / 166.0))
	if ring < 0 {
		ring = 0
	}
	if ring > 6 {
		ring = 6
	}
	return ring
}

func globalSessionID(p api.Project) int {
	for _, s := range p.ProjectSessions {
		if s.CampusID == nil && s.CursusID == nil {
			return s.ID
		}
	}
	for _, s := range p.ProjectSessions {
		if s.CampusID == nil {
			return s.ID
		}
	}
	return 0
}

func hasStrictCampusSession(sessions []api.ProjectSession, campusID, cursusID int) bool {
	for _, s := range sessions {
		if !s.IsSubscriptable {
			continue
		}
		if campusID > 0 {
			if s.CampusID == nil || *s.CampusID != campusID {
				continue
			}
		}
		cursusOK := s.CursusID == nil || cursusID == 0 || *s.CursusID == cursusID
		if cursusOK {
			return true
		}
	}
	return false
}

func hasExamCampusSession(sessions []api.ProjectSession, campusID, cursusID int) bool {
	hasCampusOverride := false
	hasGlobalSub := false

	for _, s := range sessions {
		cursusOK := s.CursusID == nil || cursusID == 0 || *s.CursusID == cursusID
		if !cursusOK {
			continue
		}
		if campusID > 0 && s.CampusID != nil && *s.CampusID == campusID {
			if s.IsSubscriptable {
				return true
			}
			hasCampusOverride = true
			continue
		}
		if s.CampusID == nil && s.IsSubscriptable {
			hasGlobalSub = true
		}
	}
	if hasCampusOverride {
		return false
	}
	return hasGlobalSub
}

func isProjectAvailableAtCampus(p api.Project, campusID, cursusID int) bool {
	if p.Exam {
		return hasExamCampusSession(p.ProjectSessions, campusID, cursusID)
	}
	return hasStrictCampusSession(p.ProjectSessions, campusID, cursusID)
}

func shouldPreferProjectCandidate(newProj, existingProj api.Project, campusID, cursusID int, is42Next bool) bool {
	newStrict := hasStrictCampusSession(newProj.ProjectSessions, campusID, cursusID)
	existingStrict := hasStrictCampusSession(existingProj.ProjectSessions, campusID, cursusID)
	if newStrict != existingStrict {
		return newStrict
	}
	return shouldPreferCandidate(newProj.Slug, existingProj.Slug, is42Next)
}

func classifyCampusProjects(
	cursusProjects []api.Project,
	enrolled []api.ProjectUser,
	campusID, cursusID int,
	coordBySession map[int][]float64,
	currentRing int,
	is42Next bool,
	includeAll bool,
) (inCurrentRing []rankedProject, otherRings []rankedProject) {
	enrolledIDs := make(map[int]struct{}, len(enrolled))
	enrolledBaseNames := make(map[string]struct{}, len(enrolled))
	for _, pu := range enrolled {
		enrolledIDs[pu.Project.ID] = struct{}{}
		if base := normalizeProjectKey(stripProjectPrefix(pu.Project.Slug)); base != "" {
			enrolledBaseNames[base] = struct{}{}
		}
		if nameBase := normalizeProjectKey(pu.Project.Name); nameBase != "" {
			enrolledBaseNames[nameBase] = struct{}{}
		}
	}

	ringByBaseName := make(map[string]int, len(cursusProjects))
	for _, p := range cursusProjects {
		if r := ringFromCoordinates(coordBySession[globalSessionID(p)]); r != ringUnknown {
			base := normalizeProjectKey(stripProjectPrefix(p.Slug))
			if _, exists := ringByBaseName[base]; !exists {
				ringByBaseName[base] = r
			}
		}
	}

	// Filter campus & parent rules and deduplicate 42next-* vs 42cursus-* siblings.
	dedup := make(map[string]rankedProject)
	var order []string

	for _, p := range cursusProjects {
		if _, ok := enrolledIDs[p.ID]; ok {
			continue
		}
		base := normalizeProjectKey(stripProjectPrefix(p.Slug))
		if _, ok := enrolledBaseNames[base]; ok {
			continue
		}
		if !includeAll {
			if p.Parent != nil {
				if _, parentDone := enrolledIDs[p.Parent.ID]; !parentDone {
					continue
				}
			}
			if !isProjectAvailableAtCampus(p, campusID, cursusID) {
				continue
			}
		}

		coordRing := ringFromCoordinates(coordBySession[globalSessionID(p)])
		ring := coordRing
		if p.Exam {
			if r, ok := examRankFromBase(base); ok {
				ring = r
			}
		}
		if !includeAll {
			if is42Next {
				if r, ok := nextTrackRing(base); ok {
					ring = r
				} else if coordRing >= 0 && coordRing <= 6 {
					// Legacy classic-only Common Core project is unavailable in 42next.
					continue
				} else if ring == ringUnknown {
					if inherited, ok := ringByBaseName[base]; ok {
						ring = inherited
					}
				}
			} else {
				if is42NextOnlyProject(p.Slug, base) && coordRing == ringUnknown {
					continue
				}
				if ring == ringUnknown {
					if inherited, ok := ringByBaseName[base]; ok {
						ring = inherited
					}
				}
			}
		} else if ring == ringUnknown {
			if inherited, ok := ringByBaseName[base]; ok {
				ring = inherited
			}
		}

		rp := rankedProject{Project: p, Ring: ring}
		if existing, exists := dedup[base]; exists {
			if shouldPreferProjectCandidate(p, existing.Project, campusID, cursusID, is42Next) {
				if rp.Ring == ringUnknown {
					rp.Ring = existing.Ring
				}
				dedup[base] = rp
			} else if existing.Ring == ringUnknown && rp.Ring != ringUnknown {
				existing.Ring = rp.Ring
				dedup[base] = existing
			}
		} else {
			dedup[base] = rp
			order = append(order, base)
		}
	}

	for _, key := range order {
		rp := dedup[key]
		if currentRing != ringUnknown && rp.Ring == currentRing {
			inCurrentRing = append(inCurrentRing, rp)
		} else {
			otherRings = append(otherRings, rp)
		}
	}

	sort.SliceStable(inCurrentRing, func(i, j int) bool {
		return compareProjectDifficultyAndName(inCurrentRing[i].Project, inCurrentRing[j].Project)
	})
	sort.SliceStable(otherRings, func(i, j int) bool {
		ri, rj := ringSortKey(otherRings[i].Ring), ringSortKey(otherRings[j].Ring)
		if ri != rj {
			return ri < rj
		}
		return compareProjectDifficultyAndName(otherRings[i].Project, otherRings[j].Project)
	})
	return inCurrentRing, otherRings
}

func nextTrackRing(base string) (int, bool) {
	if r, ok := examRankFromBase(base); ok {
		return r, true
	}
	if strings.HasPrefix(base, "python-module-") {
		return 2, true
	}
	switch base {
	case "libft":
		return 0, true
	case "get-next-line", "ft-printf", "push-swap":
		return 1, true
	case "born2beroot", "a-maze-ing":
		return 2, true
	case "codexion", "fly-in", "call-me-maybe":
		return 3, true
	case "rag-against-the-machine", "pac-man", "netpractice":
		return 4, true
	case "agent-smith", "tree-nity", "the-answer-protocol", "inception":
		return 5, true
	case "ft-transcendence", "42-collaborative-resume", "ft-resume":
		return 6, true
	default:
		return 0, false
	}
}

func is42NextOnlyProject(slug, base string) bool {
	if strings.HasPrefix(strings.ToLower(slug), "42next-") {
		return true
	}
	if strings.HasPrefix(base, "python-module-") {
		return true
	}
	switch base {
	case "a-maze-ing", "codexion", "fly-in", "call-me-maybe",
		"rag-against-the-machine", "pac-man", "agent-smith", "tree-nity", "the-answer-protocol":
		return true
	default:
		return false
	}
}

func slugTrackScore(slug string, is42Next bool) int {
	lower := strings.ToLower(slug)
	isNext := strings.HasPrefix(lower, "42next-")
	isCursus := strings.HasPrefix(lower, "42cursus-")
	if is42Next {
		if isNext {
			return 3
		}
		if !isCursus {
			return 2
		}
		return 1
	}
	if isCursus {
		return 3
	}
	if !isNext {
		return 2
	}
	return 1
}

func shouldPreferCandidate(newSlug, existingSlug string, is42Next bool) bool {
	return slugTrackScore(newSlug, is42Next) > slugTrackScore(existingSlug, is42Next)
}

func ringSortKey(r int) int {
	if r == ringUnknown {
		return 1000
	}
	return r
}

func compareProjectDifficultyAndName(a, b api.Project) bool {
	if (a.Difficulty <= 0) != (b.Difficulty <= 0) {
		return a.Difficulty > 0
	}
	if a.Difficulty != b.Difficulty {
		return a.Difficulty < b.Difficulty
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}

func formatRingTitle(ring int) string {
	switch ring {
	case ringUnknown:
		return "CURRENT RING"
	case ringOuter:
		return "OUTER CIRCLE"
	default:
		return fmt.Sprintf("RANK %02d", ring)
	}
}

func formatRingLabel(ring int) string {
	switch ring {
	case ringUnknown:
		return "Current Ring"
	case ringOuter:
		return "Outer Circle"
	default:
		return fmt.Sprintf("Rank %02d", ring)
	}
}

func formatRingBadge(ring int) string {
	switch ring {
	case ringUnknown:
		return "Other"
	case ringOuter:
		return "Outer"
	default:
		return fmt.Sprintf("Rank %02d", ring)
	}
}

func selectProjectSession(sessions []api.ProjectSession, campusID, cursusID int) *api.ProjectSession {
	if len(sessions) == 0 {
		return nil
	}
	for i := range sessions {
		s := &sessions[i]
		if campusID > 0 && s.CampusID != nil && *s.CampusID == campusID && (cursusID == 0 || (s.CursusID != nil && *s.CursusID == cursusID)) {
			return s
		}
	}
	for i := range sessions {
		s := &sessions[i]
		if s.CampusID == nil && cursusID > 0 && s.CursusID != nil && *s.CursusID == cursusID {
			return s
		}
	}
	for i := range sessions {
		s := &sessions[i]
		if cursusID > 0 && s.CursusID != nil && *s.CursusID == cursusID {
			return s
		}
	}
	return &sessions[0]
}

func selectBestTeam(teams []api.Team, pu *api.ProjectUser) *api.Team {
	if len(teams) == 0 {
		return nil
	}
	if pu != nil && pu.CurrentTeamID != nil {
		for i := range teams {
			if teams[i].ID == *pu.CurrentTeamID && strings.TrimSpace(teams[i].RepoURL) != "" {
				return &teams[i]
			}
		}
	}
	for i := len(teams) - 1; i >= 0; i-- {
		if strings.TrimSpace(teams[i].RepoURL) != "" {
			return &teams[i]
		}
	}
	return &teams[len(teams)-1]
}

func validateRepoURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("repository URL is empty")
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("refusing suspicious repository URL %q", trimmed)
	}
	if strings.HasPrefix(trimmed, "git@") || strings.HasPrefix(trimmed, "ssh://") || strings.HasPrefix(trimmed, "https://") {
		return nil
	}
	return fmt.Errorf("unsupported repository URL scheme in %q", trimmed)
}

func validateCloneDir(dir string) error {
	if dir == "" {
		return nil
	}
	if strings.HasPrefix(strings.TrimSpace(dir), "-") {
		return fmt.Errorf("refusing clone target directory starting with '-': %q", dir)
	}
	return nil
}

func selectPDFAttachment(atts []api.Attachment, lang string) *api.Attachment {
	var pdfs []api.Attachment
	for _, a := range atts {
		if strings.EqualFold(a.Type, "Pdf") || strings.HasSuffix(strings.ToLower(a.DownloadURL()), ".pdf") {
			if a.DownloadURL() != "" {
				pdfs = append(pdfs, a)
			}
		}
	}
	if len(pdfs) == 0 {
		return nil
	}
	for i := range pdfs {
		if pdfs[i].Language != nil && strings.EqualFold(pdfs[i].Language.Identifier, lang) {
			return &pdfs[i]
		}
	}
	return &pdfs[0]
}

func sanitizePDFFilename(name, slug, lang string) string {
	candidate := strings.TrimSpace(name)
	if candidate == "" {
		candidate = fmt.Sprintf("%s.%s.subject.pdf", slug, lang)
	}
	candidate = filepath.Base(candidate)
	candidate = strings.ReplaceAll(candidate, " ", "_")
	if !strings.HasSuffix(strings.ToLower(candidate), ".pdf") {
		candidate += ".pdf"
	}
	return candidate
}

func projectIntraURL(slug string, id int) string {
	if strings.TrimSpace(slug) != "" {
		return intraProjectsWebBase + slug
	}
	return fmt.Sprintf("%s%d", intraProjectsWebBase, id)
}

func renderProjectList(projects []api.ProjectUser, statusFilter string, allCursus bool, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	title := fmt.Sprintf("PROJECTS (%d)", len(projects))
	if allCursus {
		title = fmt.Sprintf("ALL CURSUS PROJECTS (%d)", len(projects))
	}
	if statusFilter != "" && statusFilter != "all" {
		title += " · " + strings.ToUpper(statusFilter)
	}

	var lines []string
	lines = append(lines, sectionHeader(title, boldStyle, mutedStyle, width))
	if len(projects) == 0 {
		lines = append(lines, mutedStyle.Render("  No matching projects found."))
		return strings.Join(lines, "\n")
	}

	showTry := width >= 66
	markColW := 7
	statusColW := 16
	if width >= 70 {
		statusColW = 22
	}
	overhead := 4 + 2 + statusColW + 2 + markColW
	if showTry {
		overhead += 5
	}
	nameW := clampInt(width-overhead, 12, 30)

	for _, pu := range projects {
		icon := warnStyle.Render("●")
		statusStyled := warnStyle.Render(truncatePad(humanStatus(pu.Status), statusColW))
		if pu.Status == "finished" {
			if pu.Validated != nil && !*pu.Validated {
				icon = warnStyle.Render("✗")
			} else {
				icon = okStyle.Render("✓")
			}
			statusStyled = mutedStyle.Render(truncatePad(humanStatus(pu.Status), statusColW))
		}

		markStr := "   —   "
		if pu.FinalMark != nil {
			markStr = fmt.Sprintf("%3d/100", *pu.FinalMark)
		}

		row := fmt.Sprintf("  %s %s  %s  %s",
			icon,
			valueStyle.Render(truncatePad(pu.Project.Name, nameW)),
			statusStyled,
			boldStyle.Render(markStr),
		)
		if showTry {
			row += "  " + mutedStyle.Render(fmt.Sprintf("#%d", pu.Occurrence))
		}
		lines = append(lines, row)
	}

	return strings.Join(lines, "\n")
}

func renderProjectNextGrouped(res *nextProjectsResult, showAll bool, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	var sections []string

	// Section 1: Current Ring (registerable right now on student's campus).
	ringLabel := formatRingTitle(res.CurrentRing)
	if res.Track != "" {
		ringLabel = fmt.Sprintf("YOUR RING · %s · %s (%d)", ringLabel, res.Track, len(res.CurrentRingProjects))
	} else {
		ringLabel = fmt.Sprintf("YOUR RING · %s (%d)", ringLabel, len(res.CurrentRingProjects))
	}
	sections = append(sections, sectionHeader(ringLabel, boldStyle, mutedStyle, width))

	if len(res.CurrentRingProjects) == 0 {
		sections = append(sections, mutedStyle.Render(truncateRunes("  No unstarted projects left in your current ring.", width)))
	} else {
		xpW := 9
		showSlug := width >= 66
		slugW := 22
		overhead := 4 + 2 + xpW
		if showSlug {
			overhead += 2 + slugW
		}
		nameW := clampInt(width-overhead, 14, 34)
		for _, rp := range res.CurrentRingProjects {
			p := rp.Project
			row := fmt.Sprintf("  %s %s", okStyle.Render("●"), valueStyle.Render(truncatePad(p.Name, nameW)))
			if showSlug {
				row += "  " + mutedStyle.Render(truncatePad(p.Slug, slugW))
			}
			right := fmt.Sprintf("%5d XP", p.Difficulty)
			if p.Exam && p.Difficulty == 0 {
				right = fmt.Sprintf("%8s", "EXAM")
			}
			row += "  " + boldStyle.Render(right)
			sections = append(sections, row)
		}
	}

	// Section 2: Other campus projects (other rings).
	otherTitle := fmt.Sprintf("OTHER CAMPUS PROJECTS (%d)", len(res.OtherCampusProjects))
	if res.CampusName != "" {
		otherTitle = fmt.Sprintf("OTHER %s PROJECTS (%d)", strings.ToUpper(res.CampusName), len(res.OtherCampusProjects))
	}
	if showAll {
		otherTitle = fmt.Sprintf("ALL OTHER CURSUS PROJECTS (%d)", len(res.OtherCampusProjects))
	}
	sections = append(sections, "", sectionHeader(otherTitle, boldStyle, mutedStyle, width))

	if len(res.OtherCampusProjects) == 0 {
		sections = append(sections, mutedStyle.Render("  None."))
		return strings.Join(sections, "\n")
	}

	limit := len(res.OtherCampusProjects)
	if !showAll && limit > 25 {
		limit = 25
	}

	badgeW := 7
	xpW := 9
	nameW := clampInt(width-(4+2+badgeW+2+xpW), 14, 46)

	for _, rp := range res.OtherCampusProjects[:limit] {
		p := rp.Project
		right := fmt.Sprintf("%5d XP", p.Difficulty)
		if p.Exam && p.Difficulty == 0 {
			right = fmt.Sprintf("%8s", "EXAM")
		}
		row := fmt.Sprintf("  %s %s  %s  %s",
			accentStyle.Render("○"),
			valueStyle.Render(truncatePad(p.Name, nameW)),
			mutedStyle.Render(truncatePad(formatRingBadge(rp.Ring), badgeW)),
			boldStyle.Render(right),
		)
		sections = append(sections, row)
	}
	if len(res.OtherCampusProjects) > limit {
		msg := fmt.Sprintf("  … and %d more (use --all or --json for full list)", len(res.OtherCampusProjects)-limit)
		sections = append(sections, mutedStyle.Render(truncateRunes(msg, width)))
	}

	return strings.Join(sections, "\n")
}

func renderProjectInfo(proj *api.Project, session *api.ProjectSession, pu *api.ProjectUser, team *api.Team, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	accent := lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"}
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	innerWidth := width - 6
	var bannerLines []string
	bannerLines = append(bannerLines, boldStyle.Render(truncateRunes(proj.Name, innerWidth)))
	bannerLines = append(bannerLines, mutedStyle.Render(truncateRunes(fmt.Sprintf("slug: %s · id: %d", proj.Slug, proj.ID), innerWidth)))

	bannerBox := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accent).
		Padding(1, 2).
		Width(width - 2).
		Render(strings.Join(bannerLines, "\n"))

	var sections []string
	sections = append(sections, bannerBox)

	// Details
	xp := proj.Difficulty
	estimate := "—"
	mode := "—"
	desc := ""
	var objectives []string
	if session != nil {
		if session.Difficulty > 0 {
			xp = session.Difficulty
		}
		if strings.TrimSpace(session.EstimateTime) != "" {
			estimate = session.EstimateTime
		}
		if session.Solo {
			mode = "Solo"
		} else if session.MaxPeople != nil && *session.MaxPeople > 1 {
			mode = fmt.Sprintf("Group (max %d)", *session.MaxPeople)
		} else {
			mode = "Group"
		}
		desc = strings.TrimSpace(session.Description)
		objectives = session.Objectives
	}

	var detailRows []string
	detailRows = append(detailRows,
		renderKV("XP", boldValue(boldStyle, fmt.Sprintf("%d", xp)), mutedStyle, 12),
		renderKV("Mode", valueStyle.Render(mode), mutedStyle, 12),
		renderKV("Estimate", valueStyle.Render(estimate), mutedStyle, 12),
	)
	if pu != nil {
		stStyled := warnStyle.Render(humanStatus(pu.Status))
		if pu.Status == "finished" {
			stStyled = okStyle.Render(humanStatus(pu.Status))
		}
		if pu.FinalMark != nil {
			stStyled += " " + boldStyle.Render(fmt.Sprintf("(%d/100)", *pu.FinalMark))
		}
		detailRows = append(detailRows, renderKV("Your Status", stStyled, mutedStyle, 12))
	}
	if team != nil && strings.TrimSpace(team.RepoURL) != "" {
		detailRows = append(detailRows, renderKV("Repo", valueStyle.Render(truncateRunes(team.RepoURL, width-16)), mutedStyle, 12))
	}
	detailRows = append(detailRows, renderKV("Intra URL", mutedStyle.Render(truncateRunes(projectIntraURL(proj.Slug, proj.ID), width-16)), mutedStyle, 12))

	sections = append(sections, "", sectionHeader("DETAILS", boldStyle, mutedStyle, width), strings.Join(detailRows, "\n"))

	if desc != "" {
		sections = append(sections, "", sectionHeader("DESCRIPTION", boldStyle, mutedStyle, width))
		for _, line := range wrapText(desc, width-2) {
			sections = append(sections, "  "+valueStyle.Render(line))
		}
	}

	if len(objectives) > 0 {
		sections = append(sections, "", sectionHeader("OBJECTIVES", boldStyle, mutedStyle, width))
		for _, obj := range objectives {
			sections = append(sections, "  • "+valueStyle.Render(truncateRunes(obj, width-4)))
		}
	}

	if proj.Parent != nil {
		sections = append(sections, "", sectionHeader("PREREQUISITE", boldStyle, mutedStyle, width),
			"  "+valueStyle.Render(truncateRunes(proj.Parent.Name+" ("+proj.Parent.Slug+")", width-2)))
	}

	return strings.Join(sections, "\n")
}

func boldValue(style lipgloss.Style, s string) string {
	return style.Render(s)
}

func wrapText(text string, maxWidth int) []string {
	if maxWidth <= 10 {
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

func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func resolvePDFBaseDir() (string, error) {
	store, err := config.NewDefaultStore()
	if err == nil {
		if cfg, cErr := store.LoadConfig(); cErr == nil && strings.TrimSpace(cfg.PDFDir) != "" {
			return cfg.PDFDir, nil
		}
	}
	cacheDir, err := config.DefaultCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheDir, "pdfs"), nil
}
