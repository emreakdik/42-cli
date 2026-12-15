package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func newLangCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "lang [en|tr|fr|es|pt]",
		Aliases: []string{"language"},
		Short:   i18n.T("cmd.lang.short"),
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := config.NewDefaultStore()
			if err != nil {
				return err
			}
			var code string
			if len(args) > 0 {
				code = args[0]
			}
			return runLang(store, code, isInteractiveTTY(), cmd.OutOrStdout())
		},
	}
}

func runLang(store *config.Store, code string, interactive bool, out io.Writer) error {
	if strings.TrimSpace(code) == "" {
		if !interactive {
			cur := i18n.Current()
			var codes []string
			for _, l := range i18n.Supported() {
				codes = append(codes, fmt.Sprintf("%s (%s)", l.Code, l.Name))
			}
			fmt.Fprintln(out, i18n.T("lang.current", cur, i18n.NameFor(cur)))
			fmt.Fprintln(out, i18n.T("lang.available", strings.Join(codes, ", ")))
			return nil
		}

		items := make([]PickerItem, 0, len(i18n.Supported()))
		cur := i18n.Current()
		for _, l := range i18n.Supported() {
			badge := l.Code
			if l.Code == cur {
				badge = l.Code + " *"
			}
			items = append(items, PickerItem{
				Title: l.Name,
				Badge: badge,
				Value: l.Code,
			})
		}
		chosen, err := runPicker(i18n.T("lang.picker_title"), items)
		if err != nil {
			if errors.Is(err, ErrPickerCanceled) {
				return nil
			}
			return err
		}
		code = chosen.Value
	}

	if !i18n.IsValid(code) {
		return &UserError{
			Message: i18n.T("lang.err_unsupported", code),
			Hint:    i18n.T("lang.err_unsupported_hint"),
		}
	}

	norm := i18n.Normalize(code)
	cfg, err := store.LoadConfig()
	if err != nil {
		if !errors.Is(err, config.ErrNotFound) {
			return err
		}
		d := config.DefaultConfig()
		cfg = &d
	}
	cfg.Language = norm
	cfg.Normalize()
	if err := store.SaveConfig(cfg); err != nil {
		return fmt.Errorf("save language config: %w", err)
	}

	i18n.Set(norm)
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("lang.updated", norm, i18n.NameFor(norm)))
	return nil
}
