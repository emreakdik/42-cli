package cli

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/version"
)

const (
	groupCampus   = "campus"
	groupProfile  = "profile"
	groupProjects = "projects"
	groupSystem   = "system"
)

// installStyledHelp configures Cobra's help output on root (and all subcommands)
// to render clean, grouped, lipgloss-styled sections with examples and breathing room.
func installStyledHelp(root *cobra.Command) {
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		fmt.Fprint(cmd.OutOrStdout(), renderStyledHelp(cmd))
	})
}

func renderStyledHelp(cmd *cobra.Command) string {
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	sectionStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	cmdStyle := lipgloss.NewStyle().Bold(true)
	flagStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})

	var b strings.Builder

	// 1. Header
	if !cmd.HasParent() {
		ver := version.Version
		if ver != "" && !strings.HasPrefix(ver, "v") && ver != "dev" {
			ver = "v" + ver
		}
		b.WriteString(accentStyle.Render(cmd.Name()) + "  " + cmdStyle.Render(cmd.Short) + "  " + mutedStyle.Render("("+ver+")") + "\n")
		if desc := strings.TrimSpace(cmd.Long); desc != "" && desc != cmd.Short {
			b.WriteString(mutedStyle.Render(desc) + "\n")
		}
	} else {
		header := accentStyle.Render(cmd.CommandPath())
		if short := strings.TrimSpace(cmd.Short); short != "" {
			header += "  " + mutedStyle.Render("—") + "  " + cmdStyle.Render(short)
		}
		b.WriteString(header + "\n")
		if long := strings.TrimSpace(cmd.Long); long != "" && long != cmd.Short {
			b.WriteString(mutedStyle.Render(long) + "\n")
		}
	}

	// 2. Usage
	b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.usage")) + "\n")
	if cmd.Runnable() {
		b.WriteString("  " + cmd.UseLine() + "\n")
	}
	if cmd.HasAvailableSubCommands() {
		b.WriteString("  " + cmd.CommandPath() + " <command> [flags]\n")
	}

	// 3. Aliases
	if len(cmd.Aliases) > 0 {
		b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.aliases")) + "\n")
		allNames := append([]string{cmd.Name()}, cmd.Aliases...)
		b.WriteString("  " + mutedStyle.Render(strings.Join(allNames, ", ")) + "\n")
	}

	// 4. Commands (grouped or flat)
	if cmd.HasAvailableSubCommands() {
		groups := cmd.Groups()
		if len(groups) > 0 {
			maxNameW := maxSubcommandNameWidth(cmd.Commands())
			for _, g := range groups {
				var members []*cobra.Command
				for _, sub := range cmd.Commands() {
					if sub.IsAvailableCommand() && sub.GroupID == g.ID {
						members = append(members, sub)
					}
				}
				if len(members) == 0 {
					continue
				}
				b.WriteString("\n" + sectionStyle.Render(g.Title) + "\n")
				writeCommandRows(&b, members, maxNameW, cmdStyle, mutedStyle)
			}

			var ungrouped []*cobra.Command
			for _, sub := range cmd.Commands() {
				if (sub.IsAvailableCommand() || sub.Name() == "help") && sub.GroupID == "" {
					ungrouped = append(ungrouped, sub)
				}
			}
			if len(ungrouped) > 0 {
				b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.commands")) + "\n")
				writeCommandRows(&b, ungrouped, maxNameW, cmdStyle, mutedStyle)
			}
		} else {
			var members []*cobra.Command
			for _, sub := range cmd.Commands() {
				if sub.IsAvailableCommand() {
					members = append(members, sub)
				}
			}
			if len(members) > 0 {
				maxNameW := maxSubcommandNameWidth(members)
				b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.commands")) + "\n")
				writeCommandRows(&b, members, maxNameW, cmdStyle, mutedStyle)
			}
		}
	}

	// 5. Examples
	if ex := strings.TrimSpace(cmd.Example); ex != "" {
		b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.examples")) + "\n")
		for _, line := range strings.Split(ex, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if idx := strings.Index(trimmed, " # "); idx >= 0 {
				cmdPart := strings.TrimRight(trimmed[:idx], " ")
				commentPart := trimmed[idx+1:]
				pad := maxInt(32-len(cmdPart), 2)
				b.WriteString("  " + cmdStyle.Render(cmdPart) + strings.Repeat(" ", pad) + mutedStyle.Render(commentPart) + "\n")
			} else {
				b.WriteString("  " + cmdStyle.Render(trimmed) + "\n")
			}
		}
	}

	// 6. Local Flags
	if cmd.HasAvailableLocalFlags() {
		b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.flags")) + "\n")
		writeFlagRows(&b, cmd.LocalFlags(), flagStyle, mutedStyle)
	}

	// 7. Global (Inherited) Flags
	if cmd.HasAvailableInheritedFlags() {
		b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.gflags")) + "\n")
		writeFlagRows(&b, cmd.InheritedFlags(), flagStyle, mutedStyle)
	}

	// 8. Footer hint
	if cmd.HasAvailableSubCommands() {
		b.WriteString("\n" + sectionStyle.Render(i18n.T("help.section.more")) + "\n")
		b.WriteString("  " + mutedStyle.Render(i18n.T("help.footer.hint", cmd.CommandPath())) + "\n")
	}

	b.WriteString("\n")
	return b.String()
}

func maxSubcommandNameWidth(cmds []*cobra.Command) int {
	maxW := 12
	for _, c := range cmds {
		if !c.IsAvailableCommand() && c.Name() != "help" {
			continue
		}
		if n := len(c.Name()); n > maxW {
			maxW = n
		}
	}
	return maxW + 3
}

func writeCommandRows(b *strings.Builder, cmds []*cobra.Command, colWidth int, cmdStyle, mutedStyle lipgloss.Style) {
	for _, c := range cmds {
		name := c.Name()
		pad := maxInt(colWidth-len(name), 2)
		desc := c.Short
		if name == "completion" {
			desc = i18n.T("cmd.completion.short")
		}
		if len(c.Aliases) > 0 {
			desc += " " + mutedStyle.Render("("+strings.Join(c.Aliases, ", ")+")")
		}
		b.WriteString("  " + cmdStyle.Render(name) + strings.Repeat(" ", pad) + desc + "\n")
	}
}

type flagRow struct {
	spec  string
	usage string
}

func writeFlagRows(b *strings.Builder, fs *pflag.FlagSet, flagStyle, mutedStyle lipgloss.Style) {
	var rows []flagRow
	maxSpecW := 14

	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden {
			return
		}
		spec := formatFlagSpec(f)
		if len(spec) > maxSpecW {
			maxSpecW = len(spec)
		}
		usage := f.Usage
		switch f.Name {
		case "help":
			usage = i18n.T("help.flag.help")
		case "version":
			usage = i18n.T("help.flag.version")
		}
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" && f.DefValue != "[]" {
			usage += " " + mutedStyle.Render(fmt.Sprintf("(default %q)", f.DefValue))
		}
		rows = append(rows, flagRow{spec: spec, usage: usage})
	})

	colW := maxSpecW + 3
	for _, r := range rows {
		pad := maxInt(colW-len(r.spec), 2)
		b.WriteString("  " + flagStyle.Render(r.spec) + strings.Repeat(" ", pad) + r.usage + "\n")
	}
}

func formatFlagSpec(f *pflag.Flag) string {
	var b strings.Builder
	if f.Shorthand != "" && f.ShorthandDeprecated == "" {
		b.WriteString("-" + f.Shorthand + ", ")
	} else {
		b.WriteString("    ")
	}
	b.WriteString("--" + f.Name)
	valType := f.Value.Type()
	if valType != "bool" {
		b.WriteString(" <" + valType + ">")
	}
	return b.String()
}
