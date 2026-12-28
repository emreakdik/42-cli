package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func newSearchCmd(opts *rootOptions) *cobra.Command {
	var campusOnly bool
	var listOnly bool

	cmd := &cobra.Command{
		Use:     "search <query>",
		Aliases: []string{"find"},
		Short:   i18n.T("cmd.search.short"),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUserSearch(cmd.Context(), opts, args[0], campusOnly, listOnly, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&campusOnly, "campus", "c", false, "Limit search to your primary campus")
	cmd.Flags().BoolVarP(&listOnly, "list", "l", false, "Print results as a static list instead of interactive picker")
	return cmd
}

func newUserSearchCmd(opts *rootOptions) *cobra.Command {
	cmd := newSearchCmd(opts)
	cmd.Use = "search <query>"
	cmd.Aliases = nil
	return cmd
}

func runUserSearch(parentCtx context.Context, opts *rootOptions, query string, campusOnly, listOnly bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 20*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}

	campusID := 0
	if campusOnly {
		me, err := client.GetIdentity(ctx)
		if err != nil {
			return err
		}
		if len(me.Campus) > 0 {
			campusID = me.Campus[0].ID
		}
	}

	users, err := client.SearchUsers(ctx, query, campusID)
	if err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, users)
	}

	if len(users) == 0 {
		fmt.Fprintf(out, "No users found matching %q.\n", query)
		return nil
	}

	if listOnly || !isInteractiveTTY() {
		fmt.Fprintln(out, renderUserSearchList(users, query, detectTerminalWidth(out)))
		return nil
	}

	items := make([]PickerItem, 0, len(users))
	for _, u := range users {
		name := u.DisplayName
		if name == "" {
			name = u.UsualFullName
		}
		badge := "offline"
		if u.Location != nil && strings.TrimSpace(*u.Location) != "" {
			badge = "● " + strings.TrimSpace(*u.Location)
		}
		items = append(items, PickerItem{
			Title:    fmt.Sprintf("@%s  %s", u.Login, name),
			Subtitle: u.Login,
			Badge:    badge,
			Value:    u.Login,
		})
	}

	chosen, err := runPicker(fmt.Sprintf("Search results for %q", query), items)
	if err != nil {
		if errors.Is(err, ErrPickerCanceled) {
			return nil
		}
		return err
	}

	return runProfile(parentCtx, opts, chosen.Value, out)
}

func renderUserSearchList(users []api.User, query string, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	var lines []string
	lines = append(lines, sectionHeader(fmt.Sprintf("USERS MATCHING %q (%d)", query, len(users)), boldStyle, mutedStyle, width))
	if len(users) == 0 {
		lines = append(lines, mutedStyle.Render("  No matching users."))
		return strings.Join(lines, "\n")
	}

	loginW := 14
	hostW := 10
	nameW := clampInt(width-4-loginW-2-hostW-2, 12, 38)

	for _, u := range users {
		name := u.DisplayName
		if name == "" {
			name = u.UsualFullName
		}
		if name == "" {
			name = u.Login
		}

		hostStr := mutedStyle.Render(truncatePad("offline", hostW))
		icon := mutedStyle.Render("○")
		if u.Location != nil && strings.TrimSpace(*u.Location) != "" {
			icon = okStyle.Render("●")
			hostStr = okStyle.Render(truncatePad(strings.TrimSpace(*u.Location), hostW))
		}

		lines = append(lines, fmt.Sprintf("  %s %s  %s  %s",
			icon,
			boldStyle.Render(truncatePad(u.Login, loginW)),
			valueStyle.Render(truncatePad(name, nameW)),
			hostStr,
		))
	}
	return strings.Join(lines, "\n")
}
