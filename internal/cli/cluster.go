package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

type seatDensity int

const (
	densityAuto seatDensity = iota
	densityNormal
	densityCompact
	densityMini
	densityMicro
)

func (d seatDensity) Label() string {
	switch d {
	case densityAuto:
		return "auto"
	case densityNormal:
		return "normal"
	case densityCompact:
		return "compact"
	case densityMini:
		return "mini"
	case densityMicro:
		return "micro"
	default:
		return "auto"
	}
}

func (d seatDensity) Next() seatDensity {
	return (d + 1) % 5
}

type gridLayout struct {
	Density    seatDensity
	CellWidth  int
	CellHeight int
	Gap        int
	RowLabelW  int
	ShortHost  bool
}

func (l gridLayout) Pitch() int {
	return l.CellWidth + l.Gap
}

// computeGridLayout selects the most comfortable cell density and width that fits
// maxRow x maxSeat inside the given terminal width and available grid height.
func computeGridLayout(termWidth, availHeight, maxRow, maxSeat int, mode seatDensity) gridLayout {
	if maxRow < 1 {
		maxRow = 1
	}
	if maxSeat < 1 {
		maxSeat = 1
	}
	rowLabelW := clusterRowLabelW
	if termWidth < 50 {
		rowLabelW = 3
	}
	availW := termWidth - rowLabelW - 1
	if availW < 12 {
		availW = 12
	}
	if availHeight < 1 {
		availHeight = 1
	}

	makeNormal := func() gridLayout {
		return gridLayout{
			Density:    densityNormal,
			CellWidth:  18, // 2 border + 2 padding + 14 text chars
			CellHeight: 5,  // top border + host/age + login + displayname + bottom border
			Gap:        1,
			RowLabelW:  rowLabelW,
			ShortHost:  false,
		}
	}
	makeCompact := func() gridLayout {
		gap := 1
		if maxSeat*11-1 > availW {
			gap = 0
		}
		w := clampInt((availW+gap)/maxSeat-gap, 10, 13)
		return gridLayout{
			Density:    densityCompact,
			CellWidth:  w,
			CellHeight: 4,
			Gap:        gap,
			RowLabelW:  rowLabelW,
			ShortHost:  true,
		}
	}
	makeMini := func() gridLayout {
		gap := 1
		w := clampInt((availW+gap)/maxSeat-gap, 8, 12)
		if maxSeat*(w+gap)-gap > availW {
			gap = 0
			w = clampInt(availW/maxSeat, 7, 11)
		}
		return gridLayout{
			Density:    densityMini,
			CellWidth:  w,
			CellHeight: 2,
			Gap:        gap,
			RowLabelW:  rowLabelW,
			ShortHost:  true,
		}
	}
	makeMicro := func() gridLayout {
		gap := 1
		w := clampInt((availW+gap)/maxSeat-gap, 6, 11)
		if maxSeat*(w+gap)-gap > availW {
			gap = 0
			w = clampInt(availW/maxSeat, 6, 10)
		}
		return gridLayout{
			Density:    densityMicro,
			CellWidth:  w,
			CellHeight: 1,
			Gap:        gap,
			RowLabelW:  rowLabelW,
			ShortHost:  true,
		}
	}

	switch mode {
	case densityNormal:
		return makeNormal()
	case densityCompact:
		return makeCompact()
	case densityMini:
		return makeMini()
	case densityMicro:
		return makeMicro()
	}

	fits := func(l gridLayout) bool {
		needW := maxSeat*l.CellWidth + (maxSeat-1)*l.Gap
		needH := maxRow * l.CellHeight
		return needW <= availW && needH <= availHeight
	}

	if l := makeNormal(); fits(l) {
		return l
	}
	if l := makeCompact(); fits(l) {
		return l
	}
	if l := makeMini(); fits(l) {
		return l
	}
	if l := makeMicro(); fits(l) {
		return l
	}

	return gridLayout{
		Density:    densityMini,
		CellWidth:  10,
		CellHeight: 2,
		Gap:        1,
		RowLabelW:  rowLabelW,
		ShortHost:  true,
	}
}

type clusterFlags struct {
	plain       bool
	noTUI       bool
	findLogin   string
	clusterName string
}

func newClusterCmd(opts *rootOptions) *cobra.Command {
	flags := &clusterFlags{}

	cmd := &cobra.Command{
		Use:     "cluster [login]",
		Aliases: []string{"clusters", "cl", "map"},
		Short:   i18n.T("cmd.cluster.short"),
		Long:    "Display active students in your 42 campus arranged in a responsive dynamic cluster desk grid.",
		Example: strings.Join([]string{
			"intra cluster # Launch interactive cluster map TUI",
			"intra cluster <login> # Highlight and jump to a seated student",
			"intra cluster -c k1 # Focus or filter a specific cluster",
			"intra cluster --plain # Print static boxed map to stdout",
		}, "\n"),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 && strings.TrimSpace(flags.findLogin) == "" {
				flags.findLogin = strings.TrimSpace(args[0])
			}
			return runCluster(cmd.Context(), opts, flags, cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVar(&flags.plain, "plain", false, i18n.T("cluster.flag.plain"))
	cmd.Flags().BoolVar(&flags.noTUI, "no-tui", false, i18n.T("cluster.flag.no_tui"))
	cmd.Flags().StringVarP(&flags.findLogin, "find", "f", "", i18n.T("cluster.flag.find"))
	cmd.Flags().StringVarP(&flags.clusterName, "cluster", "c", "", i18n.T("cluster.flag.cluster"))
	return cmd
}

// plainHostsWait caps how long the static map waits for the recent host list.
const plainHostsWait = 4 * time.Second

func runCluster(parentCtx context.Context, opts *rootOptions, flags *clusterFlags, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 30*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}

	staticMode := (flags != nil && (flags.plain || flags.noTUI)) || !isInteractiveTTY()
	jsonOut := opts != nil && opts.jsonOut
	var staleness *api.Staleness
	if !staticMode && !jsonOut {
		// The live map replaces old data itself as soon as it is open.
		ctx, staleness = api.AllowStale(ctx)
		parentCtx = api.RequireFresh(parentCtx)
	}

	me, err := client.GetIdentity(ctx)
	if err != nil {
		return err
	}
	campusID, campusName, err := primaryCampus(me)
	if err != nil {
		return err
	}

	knownHosts, fresh := client.CachedCampusKnownHosts(campusID)

	var locations []api.Location
	inParallel(
		func() { locations, err = client.GetCampusActiveLocations(ctx, campusID) },
		func() {
			if !staticMode || jsonOut || fresh {
				return
			}
			// The host list only adds empty desks, so it must not hold the map back for long.
			hostCtx, cancelHosts := context.WithTimeout(ctx, plainHostsWait)
			defer cancelHosts()
			if hosts, hErr := client.GetCampusKnownHosts(hostCtx, campusID); hErr == nil {
				knownHosts = hosts
			}
		},
	)
	if err != nil {
		return err
	}

	if jsonOut {
		payload := struct {
			CampusID    int            `json:"campus_id"`
			CampusName  string         `json:"campus_name"`
			ActiveCount int            `json:"active_count"`
			Locations   []api.Location `json:"locations"`
		}{
			CampusID:    campusID,
			CampusName:  campusName,
			ActiveCount: len(locations),
			Locations:   locations,
		}
		return writeJSON(out, payload)
	}

	findLogin := ""
	clusterFilter := ""
	if flags != nil {
		findLogin = strings.TrimSpace(flags.findLogin)
		clusterFilter = strings.TrimSpace(flags.clusterName)
	}

	if staticMode {
		grids := buildClusterGridsWithHosts(locations, knownHosts)
		width := detectClusterTerminalWidth(out)
		fmt.Fprintln(out, renderStaticClusters(grids, campusName, me.Login, findLogin, clusterFilter, width, time.Now()))
		return nil
	}

	return runClusterTUI(parentCtx, client, campusID, campusName, me.Login, findLogin, clusterFilter, locations, knownHosts, fresh, staleness.Oldest(), out)
}

type seatRenderState struct {
	Selected bool
	IsMe     bool
	IsTarget bool
	Now      time.Time
}

func formatCellHost(cell clusterSeat, clusterName string, short bool) string {
	host := cell.Host
	if host == "" {
		host = fmt.Sprintf("r%ds%d", cell.Row, cell.Seat)
	}
	if short && clusterName != "" && clusterName != fallbackClusterName {
		if len(host) > len(clusterName) && strings.EqualFold(host[:len(clusterName)], clusterName) {
			return host[len(clusterName):]
		}
	}
	return host
}

func formatCompactAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	rem := mins % 60
	if rem == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh%02d", hours, rem)
}

func renderSeatCell(cell clusterSeat, clusterName string, state seatRenderState, layout gridLayout) string {
	emptyBorder := lipgloss.AdaptiveColor{Light: "#D0D7DE", Dark: "#30363D"}
	occupiedBorder := lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"}
	meBorder := lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"}
	targetBorder := lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"}
	cursorBorder := lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"}

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	occupiedLoginStyle := lipgloss.NewStyle().Bold(true)
	meLoginStyle := lipgloss.NewStyle().Bold(true).Foreground(meBorder)
	targetLoginStyle := lipgloss.NewStyle().Bold(true).Foreground(targetBorder)
	cursorTextStyle := lipgloss.NewStyle().Bold(true).Foreground(cursorBorder)

	hostText := formatCellHost(cell, clusterName, layout.ShortHost)

	switch layout.Density {
	case densityMini:
		return renderMiniSeatTile(cell, hostText, state, layout.CellWidth,
			emptyBorder, occupiedBorder, meBorder, targetBorder, cursorBorder,
			mutedStyle, occupiedLoginStyle, meLoginStyle, targetLoginStyle, cursorTextStyle)
	case densityMicro:
		return renderMicroSeatTile(cell, hostText, state, layout.CellWidth,
			emptyBorder, occupiedBorder, meBorder, targetBorder, cursorBorder,
			mutedStyle, occupiedLoginStyle, meLoginStyle, targetLoginStyle, cursorTextStyle)
	}

	padX := 1
	if layout.Density == densityCompact {
		padX = 0
	}
	innerWidth := maxInt(layout.CellWidth-2, 4)
	textWidth := maxInt(innerWidth-padX*2, 2)

	border := lipgloss.RoundedBorder()
	borderColor := emptyBorder

	hostLine := mutedStyle.Render(truncatePad(hostText, textWidth))
	loginLine := mutedStyle.Render(truncatePad("·", textWidth))
	extraLine := mutedStyle.Render(truncatePad("", textWidth))

	if cell.Location != nil {
		borderColor = occupiedBorder
		login := cell.Location.User.Login
		switch {
		case state.IsTarget:
			borderColor = targetBorder
			loginLine = targetLoginStyle.Render(truncatePad("◆ "+login, textWidth))
		case state.IsMe:
			borderColor = meBorder
			loginLine = meLoginStyle.Render(truncatePad("★ "+login, textWidth))
		default:
			loginLine = occupiedLoginStyle.Render(truncatePad(login, textWidth))
		}

		if layout.Density == densityNormal {
			now := state.Now
			if now.IsZero() {
				now = time.Now()
			}
			ageStr := ""
			if !cell.Location.BeginAt.IsZero() {
				ageStr = formatCompactAge(now.Sub(cell.Location.BeginAt))
			}
			if ageStr != "" && len(hostText)+1+len(ageStr) <= textWidth {
				gap := textWidth - len(hostText) - len(ageStr)
				hostLine = mutedStyle.Render(hostText + strings.Repeat(" ", gap) + ageStr)
			}
			name := strings.TrimSpace(cell.Location.User.DisplayName)
			if name == "" {
				name = "online"
			}
			extraLine = mutedStyle.Render(truncatePad(name, textWidth))
		}
	}

	if state.Selected {
		border = lipgloss.ThickBorder()
		borderColor = cursorBorder
		if cell.Location == nil {
			hostLine = cursorTextStyle.Render(truncatePad(hostText, textWidth))
		}
	}

	boxStyle := lipgloss.NewStyle().
		Border(border).
		BorderForeground(borderColor).
		Width(innerWidth).
		Padding(0, padX)

	if layout.Density == densityNormal {
		return boxStyle.Render(hostLine + "\n" + loginLine + "\n" + extraLine)
	}
	return boxStyle.Render(hostLine + "\n" + loginLine)
}

func renderMiniSeatTile(
	cell clusterSeat,
	hostText string,
	state seatRenderState,
	cellWidth int,
	emptyColor, occupiedColor, meColor, targetColor, cursorColor lipgloss.TerminalColor,
	mutedStyle, occupiedLoginStyle, meLoginStyle, targetLoginStyle, cursorTextStyle lipgloss.Style,
) string {
	textWidth := maxInt(cellWidth-1, 3)
	barColor := emptyColor
	barChar := "│"

	hostLine := mutedStyle.Render(truncatePad(hostText, textWidth))
	loginLine := mutedStyle.Render(truncatePad("·", textWidth))

	if cell.Location != nil {
		barColor = occupiedColor
		barChar = "┃"
		login := cell.Location.User.Login
		switch {
		case state.IsTarget:
			barColor = targetColor
			loginLine = targetLoginStyle.Render(truncatePad("◆"+login, textWidth))
		case state.IsMe:
			barColor = meColor
			loginLine = meLoginStyle.Render(truncatePad("★"+login, textWidth))
		default:
			loginLine = occupiedLoginStyle.Render(truncatePad(login, textWidth))
		}
	}

	if state.Selected {
		barColor = cursorColor
		barChar = "▌"
		hostLine = cursorTextStyle.Render(truncatePad(hostText, textWidth))
	}

	bar := lipgloss.NewStyle().Foreground(barColor).Render(barChar)
	return bar + hostLine + "\n" + bar + loginLine
}

func renderMicroSeatTile(
	cell clusterSeat,
	hostText string,
	state seatRenderState,
	cellWidth int,
	emptyColor, occupiedColor, meColor, targetColor, cursorColor lipgloss.TerminalColor,
	mutedStyle, occupiedLoginStyle, meLoginStyle, targetLoginStyle, cursorTextStyle lipgloss.Style,
) string {
	textWidth := maxInt(cellWidth-1, 3)
	barColor := emptyColor
	barChar := "·"
	content := mutedStyle.Render(truncatePad(hostText, textWidth))

	if cell.Location != nil {
		barColor = occupiedColor
		barChar = "●"
		login := cell.Location.User.Login
		switch {
		case state.IsTarget:
			barColor = targetColor
			barChar = "◆"
			content = targetLoginStyle.Render(truncatePad(login, textWidth))
		case state.IsMe:
			barColor = meColor
			barChar = "★"
			content = meLoginStyle.Render(truncatePad(login, textWidth))
		default:
			content = occupiedLoginStyle.Render(truncatePad(login, textWidth))
		}
	}

	if state.Selected {
		barColor = cursorColor
		barChar = "▸"
		if cell.Location == nil {
			content = cursorTextStyle.Render(truncatePad(hostText, textWidth))
		} else {
			content = cursorTextStyle.Render(truncatePad(cell.Location.User.Login, textWidth))
		}
	}

	bar := lipgloss.NewStyle().Foreground(barColor).Render(barChar)
	return bar + content
}

func renderStaticClusters(grids []clusterGrid, campusName, myLogin, findLogin, clusterFilter string, termWidth int, now time.Time) string {
	if termWidth < clusterMinWidth {
		termWidth = clusterDefaultWidth
	}

	boldStyle := lipgloss.NewStyle().Bold(true)
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})

	totalActive := 0
	for _, g := range grids {
		totalActive += g.ActiveCount
	}

	var sections []string
	header := fmt.Sprintf("%s  %s",
		accentStyle.Render(strings.ToUpper(campusName)+" CLUSTERS"),
		mutedStyle.Render(fmt.Sprintf("(%d active)", totalActive)),
	)
	sections = append(sections, header)

	if len(grids) == 0 {
		sections = append(sections, "", mutedStyle.Render("No active students found in your campus right now."))
		return strings.Join(sections, "\n")
	}

	if findLogin != "" {
		if ci, ri, si, ok := findUserInGrids(grids, findLogin); ok {
			cell := grids[ci].Seats[ri][si]
			sections = append(sections, boldStyle.Render(fmt.Sprintf("◆ %s is at %s (cluster %s)", cell.Location.User.Login, cell.Host, grids[ci].Name)))
		} else {
			sections = append(sections, warnStyle.Render(fmt.Sprintf("Student %q is not currently seated in %s.", findLogin, campusName)))
		}
	}

	filtered := grids
	if clusterFilter != "" {
		var matched []clusterGrid
		for _, g := range grids {
			if strings.EqualFold(g.Name, clusterFilter) {
				matched = append(matched, g)
			}
		}
		if len(matched) == 0 {
			var names []string
			for _, g := range grids {
				names = append(names, g.Name)
			}
			sections = append(sections, "", warnStyle.Render(fmt.Sprintf("Cluster %q not found. Active clusters: %s", clusterFilter, strings.Join(names, ", "))))
			return strings.Join(sections, "\n")
		}
		filtered = matched
	}

	myLower := strings.ToLower(strings.TrimSpace(myLogin))
	targetLower := strings.ToLower(strings.TrimSpace(findLogin))

	for _, g := range filtered {
		layout := computeGridLayout(termWidth, g.MaxRow*5, g.MaxRow, g.MaxSeat, densityAuto)
		title := fmt.Sprintf("%s %s",
			boldStyle.Render(strings.ToUpper(g.Name)),
			mutedStyle.Render(fmt.Sprintf("— %d active (%d×%d)", g.ActiveCount, g.MaxRow, g.MaxSeat)),
		)
		sections = append(sections, "", title)

		colsPerChunk := maxInt((termWidth+layout.Gap)/layout.Pitch(), 1)
		for seatStart := 0; seatStart < g.MaxSeat; seatStart += colsPerChunk {
			seatEnd := seatStart + colsPerChunk
			if seatEnd > g.MaxSeat {
				seatEnd = g.MaxSeat
			}
			if seatStart > 0 {
				sections = append(sections, mutedStyle.Render(fmt.Sprintf("  (seats %d–%d)", seatStart+1, seatEnd)))
			}
			for _, row := range g.Seats {
				boxes := make([]string, 0, (seatEnd-seatStart)*2)
				for si := seatStart; si < seatEnd; si++ {
					if si > seatStart && layout.Gap > 0 {
						boxes = append(boxes, strings.Repeat(" ", layout.Gap))
					}
					cell := row[si]
					state := seatRenderState{Now: now}
					if cell.Location != nil {
						loginLower := strings.ToLower(cell.Location.User.Login)
						state.IsMe = myLower != "" && loginLower == myLower
						state.IsTarget = targetLower != "" && loginLower == targetLower
					}
					boxes = append(boxes, renderSeatCell(cell, g.Name, state, layout))
				}
				sections = append(sections, lipgloss.JoinHorizontal(lipgloss.Top, boxes...))
			}
		}
	}

	return strings.Join(sections, "\n")
}
