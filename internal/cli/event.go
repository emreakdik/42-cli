package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func newEventCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "event",
		Aliases: []string{"ev", "events"},
		Short:   i18n.T("cmd.event.short"),
		Example: strings.Join([]string{
			"intra event list # List upcoming campus events",
			"intra event list --mine # Show only events you registered for",
			"intra event register # Pick and register for an upcoming event",
		}, "\n"),
	}

	cmd.AddCommand(
		newEventListCmd(opts),
		newEventInfoCmd(opts),
		newEventRegisterCmd(opts),
		newEventUnregisterCmd(opts),
	)
	return cmd
}

func newEventListCmd(opts *rootOptions) *cobra.Command {
	var mine bool
	var showAll bool

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List campus events",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runEventList(cmd.Context(), opts, mine, showAll, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&mine, "mine", false, "Show only events you are registered for")
	cmd.Flags().BoolVar(&showAll, "all", false, "Include past events")
	return cmd
}

func newEventInfoCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "info [event]",
		Short: "Show full details for a campus event",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runEventInfo(cmd.Context(), opts, query, cmd.OutOrStdout())
		},
	}
}

func newEventRegisterCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "register [event]",
		Short: "Register for an upcoming campus event",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runEventRegister(cmd.Context(), opts, query, cmd.OutOrStdout())
		},
	}
}

func newEventUnregisterCmd(opts *rootOptions) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "unregister [event]",
		Short: "Cancel your registration for an upcoming campus event",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runEventUnregister(cmd.Context(), opts, query, yes, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	return cmd
}

func primaryCampus(me *api.User) (id int, name string, err error) {
	if me == nil || len(me.Campus) == 0 || me.Campus[0].ID <= 0 {
		return 0, "", &UserError{
			Message: "No primary campus is associated with your 42 Intra profile.",
			Hint:    "Check your campus assignment on https://profile.intra.42.fr.",
		}
	}
	return me.Campus[0].ID, me.Campus[0].Name, nil
}

// fetchEventsAndRegistrations loads campus events and the user's registrations in parallel.
// Registrations are optional and left empty on failure.
func fetchEventsAndRegistrations(ctx context.Context, client *api.Client, userID, campusID int, futureOnly bool) ([]api.Event, []api.EventUser, error) {
	var events []api.Event
	var regs []api.EventUser
	var err error
	inParallel(
		func() { events, err = client.GetCampusEvents(ctx, campusID, futureOnly) },
		func() { regs, _ = client.GetUserEventsUsers(ctx, userID) },
	)
	return events, regs, err
}

func runEventList(parentCtx context.Context, opts *rootOptions, mine, showAll bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetIdentity(ctx)
	if err != nil {
		return err
	}
	campusID, campusName, err := primaryCampus(me)
	if err != nil {
		return err
	}

	events, regList, err := fetchEventsAndRegistrations(ctx, client, me.ID, campusID, !showAll)
	if err != nil {
		return err
	}
	regMap := buildEventUserMap(regList)

	filtered := filterCampusEvents(events, primaryCursusID(me), regMap, mine)

	if opts != nil && opts.jsonOut {
		return writeJSON(out, filtered)
	}

	width := detectTerminalWidth(out)
	fmt.Fprintln(out, renderEventList(filtered, regMap, campusName, mine, showAll, width))
	return nil
}

func runEventInfo(parentCtx context.Context, opts *rootOptions, query string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	me, err := client.GetIdentity(ctx)
	if err != nil {
		return err
	}
	campusID, _, err := primaryCampus(me)
	if err != nil {
		return err
	}

	events, regList, err := fetchEventsAndRegistrations(ctx, client, me.ID, campusID, true)
	if err != nil {
		return err
	}
	cursusEvents := filterCampusEvents(events, primaryCursusID(me), nil, false)
	regMap := buildEventUserMap(regList)

	if strings.TrimSpace(query) == "" {
		if !isInteractiveTTY() {
			return &UserError{
				Message: "An event ID or name is required when not running interactively.",
				Hint:    "Run 'intra event list' to see upcoming events.",
			}
		}
		if len(cursusEvents) == 0 {
			return &UserError{
				Message: "There are no upcoming events at your campus right now.",
				Hint:    "Run 'intra event list --all' to check past events.",
			}
		}
		chosen, pErr := pickEventFromSlice("Select an event for details", cursusEvents, regMap)
		if pErr != nil {
			if errors.Is(pErr, ErrPickerCanceled) {
				return nil
			}
			return pErr
		}
		query = strconv.Itoa(chosen.ID)
	}

	ev, err := matchEvent(cursusEvents, query)
	if err != nil {
		// Also search past events when a specific query didn't match upcoming ones.
		if allEvents, aErr := client.GetCampusEvents(ctx, campusID, false); aErr == nil {
			if pastMatch, mErr := matchEvent(allEvents, query); mErr == nil {
				ev = pastMatch
				err = nil
			}
		}
	}
	if err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, ev)
	}

	_, registered := regMap[ev.ID]
	width := detectTerminalWidth(out)
	fmt.Fprintln(out, renderEventInfo(ev, registered, width))
	return nil
}

func runEventRegister(parentCtx context.Context, opts *rootOptions, query string, out io.Writer) error {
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
	campusID, _, err := primaryCampus(me)
	if err != nil {
		return err
	}

	events, regList, err := fetchEventsAndRegistrations(ctx, client, me.ID, campusID, true)
	if err != nil {
		return err
	}
	cursusEvents := filterCampusEvents(events, primaryCursusID(me), nil, false)
	regMap := buildEventUserMap(regList)

	if strings.TrimSpace(query) == "" {
		if !isInteractiveTTY() {
			return &UserError{
				Message: "An event ID or name is required when not running interactively.",
				Hint:    "Run 'intra event list' to see upcoming events.",
			}
		}
		var openEvents []api.Event
		for _, e := range cursusEvents {
			if _, ok := regMap[e.ID]; ok {
				continue
			}
			if e.IsFull() {
				continue
			}
			openEvents = append(openEvents, e)
		}
		if len(openEvents) == 0 {
			return &UserError{
				Message: "No upcoming events are open for registration at your campus.",
				Hint:    "Run 'intra event list' to see all campus events.",
			}
		}
		chosen, pErr := pickEventFromSlice("Select an event to register", openEvents, regMap)
		if pErr != nil {
			if errors.Is(pErr, ErrPickerCanceled) {
				return nil
			}
			return pErr
		}
		query = strconv.Itoa(chosen.ID)
	}

	ev, err := matchEvent(cursusEvents, query)
	if err != nil {
		return err
	}

	if _, already := regMap[ev.ID]; already {
		return &UserError{
			Message: fmt.Sprintf("You are already registered for %s.", ev.Name),
			Hint:    fmt.Sprintf("Run 'intra event unregister %d' if you want to cancel your spot.", ev.ID),
		}
	}
	if !ev.EndAt.IsZero() && ev.EndAt.Before(time.Now()) {
		return &UserError{
			Message: fmt.Sprintf("%s has already ended.", ev.Name),
			Hint:    "Run 'intra event list' to see upcoming campus events.",
		}
	}
	if ev.IsFull() {
		return &UserError{
			Message: fmt.Sprintf("%s is already full (%d/%d).", ev.Name, ev.NbrSubscribers, *ev.MaxPeople),
			Hint:    "Check Intra later in case another student cancels their spot.",
		}
	}

	if _, err := client.RegisterEvent(ctx, ev.ID, me.ID, campusID); err != nil {
		var apiErr *api.APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusUnprocessableEntity) {
			detail := cleanAPIMessage(apiErr.Message)
			if strings.EqualFold(detail, "You are not authorized to access this page") {
				detail = ""
			}
			return &UserError{
				Message: fmt.Sprintf("Could not register for %s right now.", ev.Name),
				Detail:  detail,
				Hint:    "The event may be full, restricted to another cursus, or past its registration deadline.",
				Cause:   err,
			}
		}
		return err
	}

	fmt.Fprintf(out, "Registered for %s (%s).\n", ev.Name, ev.BeginAt.Local().Format("Mon 02 Jan 15:04"))
	return nil
}

func runEventUnregister(parentCtx context.Context, opts *rootOptions, query string, skipPrompt bool, in io.Reader, out io.Writer) error {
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
	campusID, _, err := primaryCampus(me)
	if err != nil {
		return err
	}

	regList, err := client.GetUserEventsUsers(ctx, me.ID)
	if err != nil {
		return err
	}

	now := time.Now()
	var upcomingRegs []api.EventUser
	for _, eu := range regList {
		if eu.Event.EndAt.IsZero() || eu.Event.EndAt.After(now) {
			upcomingRegs = append(upcomingRegs, eu)
		}
	}

	if len(upcomingRegs) == 0 {
		return &UserError{
			Message: "You are not registered for any upcoming events.",
			Hint:    "Run 'intra event list' to browse campus events.",
		}
	}

	var target api.EventUser
	if strings.TrimSpace(query) == "" {
		if !isInteractiveTTY() {
			return &UserError{
				Message: "An event ID or name is required when not running interactively.",
				Hint:    "Run 'intra event list --mine' to see your registered events.",
			}
		}
		items := make([]PickerItem, 0, len(upcomingRegs))
		for _, eu := range upcomingRegs {
			name := eu.Event.Name
			if name == "" {
				name = fmt.Sprintf("Event #%d", eu.EventID)
			}
			sub := eu.Event.BeginAt.Local().Format("Mon 02 Jan 15:04")
			if eu.Event.Location != "" {
				sub += " · " + eu.Event.Location
			}
			items = append(items, PickerItem{
				Title:    name,
				Subtitle: sub,
				Badge:    eu.Event.Kind,
				Value:    strconv.Itoa(eu.ID),
			})
		}
		chosen, pErr := runPicker("Select an event to unregister from", items)
		if pErr != nil {
			if errors.Is(pErr, ErrPickerCanceled) {
				return nil
			}
			return pErr
		}
		euID, _ := strconv.Atoi(chosen.Value)
		for _, eu := range upcomingRegs {
			if eu.ID == euID {
				target = eu
				break
			}
		}
	} else {
		matched, mErr := matchEventUser(upcomingRegs, query)
		if mErr != nil {
			return mErr
		}
		target = matched
	}

	evName := target.Event.Name
	if evName == "" {
		evName = fmt.Sprintf("Event #%d", target.EventID)
	}

	if !skipPrompt {
		fmt.Fprintf(out, "Unregister from %s? [y/N]: ", evName)
		line, _ := bufio.NewReader(in).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(out, "Canceled.")
			return nil
		}
	}

	if err := client.UnregisterEvent(ctx, target.ID, me.ID, campusID); err != nil {
		return err
	}

	fmt.Fprintf(out, "Unregistered from %s.\n", evName)
	return nil
}

func buildEventUserMap(list []api.EventUser) map[int]api.EventUser {
	m := make(map[int]api.EventUser, len(list))
	for _, eu := range list {
		eid := eu.EventID
		if eid == 0 {
			eid = eu.Event.ID
		}
		if eid > 0 {
			m[eid] = eu
		}
	}
	return m
}

func filterCampusEvents(events []api.Event, cursusID int, regMap map[int]api.EventUser, mineOnly bool) []api.Event {
	var out []api.Event
	for _, e := range events {
		if len(e.CursusIDs) > 0 && cursusID > 0 && !containsInt(e.CursusIDs, cursusID) {
			continue
		}
		if mineOnly {
			if _, ok := regMap[e.ID]; !ok {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

func matchEvent(events []api.Event, query string) (*api.Event, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, &UserError{
			Message: "An event ID or name is required.",
			Hint:    "Run 'intra event list' to browse campus events.",
		}
	}
	if len(events) == 0 {
		return nil, &UserError{
			Message: "No matching events found at your campus.",
			Hint:    "Run 'intra event list --all' to check all campus events.",
		}
	}

	if id, err := strconv.Atoi(q); err == nil && id > 0 {
		for i := range events {
			if events[i].ID == id {
				return &events[i], nil
			}
		}
		return nil, &UserError{
			Message: fmt.Sprintf("Could not find event #%d.", id),
			Hint:    "Run 'intra event list' to see available events.",
		}
	}

	lowerQ := strings.ToLower(q)
	bestIdx := -1
	bestScore := 0
	for i := range events {
		lowerName := strings.ToLower(events[i].Name)
		score := 0
		if lowerName == lowerQ {
			score = 100
		} else if strings.Contains(lowerName, lowerQ) {
			score = 50
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}

	if bestIdx >= 0 {
		return &events[bestIdx], nil
	}
	return nil, &UserError{
		Message: fmt.Sprintf("Could not find an event matching %q.", q),
		Hint:    "Run 'intra event list' to see upcoming events.",
	}
}

func matchEventUser(regs []api.EventUser, query string) (api.EventUser, error) {
	q := strings.TrimSpace(query)
	if id, err := strconv.Atoi(q); err == nil && id > 0 {
		for _, eu := range regs {
			if eu.EventID == id || eu.Event.ID == id || eu.ID == id {
				return eu, nil
			}
		}
	}
	lowerQ := strings.ToLower(q)
	for _, eu := range regs {
		if strings.EqualFold(eu.Event.Name, q) {
			return eu, nil
		}
	}
	for _, eu := range regs {
		if strings.Contains(strings.ToLower(eu.Event.Name), lowerQ) {
			return eu, nil
		}
	}
	return api.EventUser{}, &UserError{
		Message: fmt.Sprintf("You are not registered for an upcoming event matching %q.", q),
		Hint:    "Run 'intra event list --mine' to see your registered events.",
	}
}

func pickEventFromSlice(title string, events []api.Event, regMap map[int]api.EventUser) (api.Event, error) {
	items := make([]PickerItem, 0, len(events))
	for _, ev := range events {
		sub := ev.BeginAt.Local().Format("Mon 02 Jan 15:04")
		if ev.Location != "" {
			sub += " · " + ev.Location
		}
		badge := formatEventSeats(ev)
		if _, ok := regMap[ev.ID]; ok {
			badge = "✓ registered"
		} else if ev.IsFull() {
			badge = "full"
		}
		items = append(items, PickerItem{
			Title:    ev.Name,
			Subtitle: sub,
			Badge:    badge,
			Value:    strconv.Itoa(ev.ID),
		})
	}
	chosen, err := runPicker(title, items)
	if err != nil {
		return api.Event{}, err
	}
	id, _ := strconv.Atoi(chosen.Value)
	for _, ev := range events {
		if ev.ID == id {
			return ev, nil
		}
	}
	return api.Event{}, errors.New("selected event disappeared")
}

func formatEventSeats(ev api.Event) string {
	if ev.MaxPeople != nil && *ev.MaxPeople > 0 {
		return fmt.Sprintf("%d/%d", ev.NbrSubscribers, *ev.MaxPeople)
	}
	return fmt.Sprintf("%d going", ev.NbrSubscribers)
}

func renderEventList(events []api.Event, regMap map[int]api.EventUser, campusName string, mine, showAll bool, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	headerTitle := fmt.Sprintf("EVENTS · %s (%d)", strings.ToUpper(campusName), len(events))
	if campusName == "" {
		headerTitle = fmt.Sprintf("CAMPUS EVENTS (%d)", len(events))
	}
	if mine {
		headerTitle = fmt.Sprintf("MY EVENTS (%d)", len(events))
	} else if showAll {
		headerTitle = fmt.Sprintf("ALL CAMPUS EVENTS (%d)", len(events))
	}

	var lines []string
	lines = append(lines, sectionHeader(headerTitle, boldStyle, mutedStyle, width))
	if len(events) == 0 {
		msg := "  No upcoming events scheduled."
		if mine {
			msg = "  You are not registered for any events."
		}
		lines = append(lines, mutedStyle.Render(msg))
		return strings.Join(lines, "\n")
	}

	dateW := 12
	dateFmt := "02 Jan 15:04"
	if width < 54 {
		dateW = 11
		dateFmt = "01-02 15:04"
	}

	for _, ev := range events {
		statusPlain := formatEventSeats(ev)
		statusStyle := mutedStyle
		if _, reg := regMap[ev.ID]; reg {
			statusPlain = "✓ registered"
			statusStyle = okStyle
		} else if ev.IsFull() {
			statusPlain = "full (" + statusPlain + ")"
			statusStyle = errStyle
		}

		statusW := 12
		if width < 54 {
			statusW = 10
			if _, reg := regMap[ev.ID]; reg {
				statusPlain = "✓ reg"
			} else if ev.IsFull() {
				statusPlain = "full"
			}
		}

		kindW := 0
		if width >= 68 && strings.TrimSpace(ev.Kind) != "" {
			kindW = 9
		}

		fixed := 2 + dateW + 2 + statusW + 2
		if kindW > 0 {
			fixed += kindW + 2
		}
		nameW := maxInt(width-fixed, 12)

		row := "  " +
			mutedStyle.Render(truncatePad(ev.BeginAt.Local().Format(dateFmt), dateW)) + "  " +
			valueStyle.Render(truncatePad(ev.Name, nameW))
		if kindW > 0 {
			row += "  " + accentStyle.Render(truncatePad(ev.Kind, kindW))
		}
		row += "  " + statusStyle.Render(truncatePad(statusPlain, statusW))
		lines = append(lines, row)

		if loc := strings.TrimSpace(ev.Location); loc != "" {
			lines = append(lines, "    "+mutedStyle.Render(truncateRunes(fmt.Sprintf("#%d · %s", ev.ID, loc), width-4)))
		}
	}

	return strings.Join(lines, "\n")
}

func renderEventInfo(ev *api.Event, registered bool, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	var lines []string
	lines = append(lines, sectionHeader(strings.ToUpper(truncateRunes(ev.Name, width-8)), boldStyle, mutedStyle, width))

	const labelW = 12
	lines = append(lines, renderKV("ID", accentStyle.Render(strconv.Itoa(ev.ID)), mutedStyle, labelW))
	if ev.Kind != "" {
		lines = append(lines, renderKV("Kind", valueStyle.Render(ev.Kind), mutedStyle, labelW))
	}
	when := ev.BeginAt.Local().Format("Mon 02 Jan 15:04")
	if !ev.EndAt.IsZero() {
		if ev.BeginAt.Local().Format("2006-01-02") == ev.EndAt.Local().Format("2006-01-02") {
			when += " - " + ev.EndAt.Local().Format("15:04")
		} else {
			when += " → " + ev.EndAt.Local().Format("Mon 02 Jan 15:04")
		}
	}
	lines = append(lines, renderKV("When", valueStyle.Render(truncateRunes(when, width-labelW-2)), mutedStyle, labelW))
	if loc := strings.TrimSpace(ev.Location); loc != "" {
		lines = append(lines, renderKV("Location", valueStyle.Render(truncateRunes(loc, width-labelW-2)), mutedStyle, labelW))
	}

	seats := formatEventSeats(*ev)
	seatStyle := valueStyle
	if ev.IsFull() {
		seats += " (full)"
		seatStyle = errStyle
	}
	lines = append(lines, renderKV("Seats", seatStyle.Render(seats), mutedStyle, labelW))

	regStr := warnStyle.Render("not registered")
	if registered {
		regStr = okStyle.Render("✓ registered")
	}
	lines = append(lines, renderKV("Status", regStr, mutedStyle, labelW))

	if desc := strings.TrimSpace(ev.Description); desc != "" {
		lines = append(lines, "")
		lines = append(lines, sectionHeader("DESCRIPTION", boldStyle, mutedStyle, width))
		for _, wline := range wrapText(desc, width-2) {
			lines = append(lines, "  "+valueStyle.Render(wline))
		}
	}

	return strings.Join(lines, "\n")
}
