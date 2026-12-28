package cli

import (
	"bufio"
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
)

func newSlotCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "slot",
		Aliases: []string{"slots"},
		Short:   i18n.T("cmd.slot.short"),
		Example: strings.Join([]string{
			"intra slot # Launch interactive 7-day Visual Slot Scheduler",
			"intra slot open 14:00-16:00 # Open evaluation slots for a time window",
			"intra slot open +1h 2h # Open 2h starting 1h from now",
			"intra slot close --all -y # Close all unbooked upcoming slots",
		}, "\n"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if isInteractiveTTY() {
				ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
				defer cancel()
				client, err := buildAPIClient(opts)
				if err != nil {
					return err
				}
				me, err := client.GetIdentity(ctx)
				if err != nil {
					return err
				}
				return runSlotScheduler(ctx, client, me, false, cmd.OutOrStdout())
			}
			return runSlotList(cmd.Context(), opts, false, cmd.OutOrStdout())
		},
	}

	cmd.AddCommand(
		newSlotListCmd(opts),
		newSlotAvailableCmd(opts),
		newSlotOpenCmd(opts),
		newSlotCloseCmd(opts),
	)
	return cmd
}

func newSlotListCmd(opts *rootOptions) *cobra.Command {
	var raw bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your upcoming evaluation availability slots",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSlotList(cmd.Context(), opts, raw, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&raw, "raw", false, "Show individual 15-minute slots instead of merged blocks")
	return cmd
}

func newSlotAvailableCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "available [project]",
		Aliases: []string{"avail"},
		Short:   "Check open evaluation slots for a project",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) == 1 {
				query = args[0]
			}
			return runSlotAvailable(cmd.Context(), opts, query, cmd.OutOrStdout())
		},
	}
}

func newSlotOpenCmd(opts *rootOptions) *cobra.Command {
	var fromStr string
	var toStr string
	var durStr string

	cmd := &cobra.Command{
		Use:     "open [time-spec...]",
		Aliases: []string{"create", "add", "new"},
		Short:   "Open evaluation slots (interactive scheduler or e.g. '14:00-16:00', '+1h 2h')",
		Args:    cobra.MaximumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSlotOpen(cmd.Context(), opts, args, fromStr, toStr, durStr, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&fromStr, "from", "", "Start time (e.g., 14:00, 'tomorrow 15:30', '2026-12-16 14:00')")
	cmd.Flags().StringVar(&toStr, "to", "", "End time (e.g., 16:00)")
	cmd.Flags().StringVarP(&durStr, "duration", "d", "", "Slot window duration (e.g., 1h, 90m; defaults to 1h)")
	return cmd
}

func newSlotCloseCmd(opts *rootOptions) *cobra.Command {
	var yes bool
	var all bool
	cmd := &cobra.Command{
		Use:     "close [id-or-range...]",
		Aliases: []string{"delete", "rm", "del"},
		Short:   "Close free evaluation slots (interactive, by time range, ID, or --all)",
		Args:    cobra.MaximumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSlotClose(cmd.Context(), opts, args, yes, all, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	cmd.Flags().BoolVar(&all, "all", false, "Close all unbooked future evaluation slots")
	return cmd
}

type slotBlock struct {
	BeginAt     time.Time
	EndAt       time.Time
	Booked      bool
	SlotIDs     []int
	ScaleTeamID int
}

func (b slotBlock) Duration() time.Duration {
	return b.EndAt.Sub(b.BeginAt)
}

func mergeSlots(slots []api.Slot) []slotBlock {
	if len(slots) == 0 {
		return nil
	}
	sorted := make([]api.Slot, len(slots))
	copy(sorted, slots)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].BeginAt.Equal(sorted[j].BeginAt) {
			return sorted[i].BeginAt.Before(sorted[j].BeginAt)
		}
		return sorted[i].ID < sorted[j].ID
	})

	var blocks []slotBlock
	for _, s := range sorted {
		booked := s.IsBooked()
		stID := s.ScaleTeamID()
		if len(blocks) > 0 {
			last := &blocks[len(blocks)-1]
			if last.EndAt.Equal(s.BeginAt) && last.Booked == booked && last.ScaleTeamID == stID {
				last.EndAt = s.EndAt
				last.SlotIDs = append(last.SlotIDs, s.ID)
				continue
			}
		}
		blocks = append(blocks, slotBlock{
			BeginAt:     s.BeginAt,
			EndAt:       s.EndAt,
			Booked:      booked,
			SlotIDs:     []int{s.ID},
			ScaleTeamID: stID,
		})
	}
	return blocks
}

func runSlotList(parentCtx context.Context, opts *rootOptions, raw bool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	slots, err := client.GetMySlots(ctx)
	if err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, slots)
	}

	width := detectTerminalWidth(out)
	if raw {
		fmt.Fprintln(out, renderRawSlots(slots, width))
		return nil
	}
	fmt.Fprintln(out, renderSlotBlocks("YOUR EVALUATION SLOTS", mergeSlots(slots), true, width))
	return nil
}

func runSlotAvailable(parentCtx context.Context, opts *rootOptions, query string, out io.Writer) error {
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
		query, err = pickProjectForAction(ctx, client, me, "active", "Select an active project to check slots")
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
	slots, err := client.GetProjectSlots(ctx, res.ID)
	if err != nil {
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, slots)
	}

	var openSlots []api.Slot
	for _, s := range slots {
		if !s.IsBooked() {
			openSlots = append(openSlots, s)
		}
	}

	width := detectTerminalWidth(out)
	title := fmt.Sprintf("OPEN SLOTS · %s", strings.ToUpper(res.Name))
	fmt.Fprintln(out, renderSlotBlocks(title, mergeSlots(openSlots), false, width))
	return nil
}

func runSlotOpen(parentCtx context.Context, opts *rootOptions, args []string, fromStr, toStr, durStr string, out io.Writer) error {
	hasFlags := strings.TrimSpace(fromStr) != "" || strings.TrimSpace(toStr) != "" || strings.TrimSpace(durStr) != ""
	if len(args) == 0 && !hasFlags {
		if isInteractiveTTY() {
			ctx, cancel := context.WithTimeout(parentCtx, 5*time.Minute)
			defer cancel()
			client, err := buildAPIClient(opts)
			if err != nil {
				return err
			}
			me, err := client.GetIdentity(ctx)
			if err != nil {
				return err
			}
			return runSlotScheduler(ctx, client, me, false, out)
		}
		return &UserError{
			Message: "Specify a time range or run interactively.",
			Hint:    "Examples: 'intra slot open 14:00-16:00' or 'intra slot open +1h 2h'",
		}
	}

	begin, end, err := parseSlotArgs(args, fromStr, toStr, durStr, time.Now())
	if err != nil {
		return err
	}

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

	created, err := client.CreateSlots(ctx, me.ID, begin, end)
	if err != nil {
		var apiErr *api.APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnprocessableEntity || apiErr.StatusCode == http.StatusForbidden) {
			detail := cleanAPIMessage(apiErr.Message)
			return &UserError{
				Message: "Could not open the requested evaluation slots.",
				Detail:  detail,
				Hint:    "42 Intra requires new slots to start at least 1 hour from now, align to 15-minute marks, and not overlap existing slots.",
				Cause:   err,
			}
		}
		return err
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, created)
	}

	slotCount := len(created)
	if slotCount == 0 {
		slotCount = int(end.Sub(begin) / slotStep)
	}
	fmt.Fprintf(out, "Opened %d evaluation slot(s): %s  %s - %s (%s)\n",
		slotCount,
		begin.Local().Format("Mon 02 Jan"),
		begin.Local().Format("15:04"),
		end.Local().Format("15:04"),
		formatSlotDuration(end.Sub(begin)),
	)
	return nil
}

func runSlotClose(parentCtx context.Context, opts *rootOptions, args []string, skipPrompt, closeAll bool, in io.Reader, out io.Writer) error {
	if closeAll && len(args) > 0 {
		return &UserError{
			Message: "Use either --all or specific slot arguments, not both.",
			Hint:    "Run 'intra slot close --all' or 'intra slot close 14:00-16:00'.",
		}
	}

	if len(args) == 0 && !closeAll {
		if !isInteractiveTTY() {
			return &UserError{
				Message: "Specify a slot ID, time range, or --all when not running interactively.",
				Hint:    "Examples: 'intra slot close 14:00-16:00', 'intra slot close --all', or 'intra slot close 12345'.",
			}
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Minute)
		defer cancel()
		client, err := buildAPIClient(opts)
		if err != nil {
			return err
		}
		me, err := client.GetIdentity(ctx)
		if err != nil {
			return err
		}
		return runSlotScheduler(ctx, client, me, true, out)
	}

	ctx, cancel := context.WithTimeout(parentCtx, 45*time.Second)
	defer cancel()

	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	slots, err := client.GetMySlots(ctx)
	if err != nil {
		return err
	}

	var targetIDs []int
	var label string

	if closeAll {
		for _, s := range slots {
			if !s.IsBooked() {
				targetIDs = append(targetIDs, s.ID)
			}
		}
		if len(targetIDs) == 0 {
			return &UserError{
				Message: "You have no free evaluation slots to close.",
				Hint:    "Run 'intra slot open 14:00-16:00' or 'intra slot' to add availability.",
			}
		}
		label = fmt.Sprintf("all %d free evaluation slot(s)", len(targetIDs))
	} else if len(args) == 1 {
		if slotID, convErr := strconv.Atoi(strings.TrimSpace(args[0])); convErr == nil {
			if slotID <= 0 {
				return &UserError{
					Message: fmt.Sprintf("Invalid slot ID %q.", args[0]),
					Hint:    "Pass a positive numeric slot ID from 'intra slot list --raw'.",
				}
			}
			for _, s := range slots {
				if s.ID == slotID && s.IsBooked() {
					return &UserError{
						Message: fmt.Sprintf("Slot #%d is already booked for an evaluation and cannot be closed.", slotID),
						Hint:    "Only unbooked (free) slots can be closed.",
					}
				}
			}
			targetIDs = []int{slotID}
			label = fmt.Sprintf("slot #%d", slotID)
		}
	}

	if len(targetIDs) == 0 {
		begin, end, pErr := parseSlotArgsWithOptions(args, "", "", "", time.Now(), true)
		if pErr != nil {
			return pErr
		}
		for _, s := range slots {
			if s.IsBooked() {
				continue
			}
			if s.BeginAt.Before(end) && s.EndAt.After(begin) {
				targetIDs = append(targetIDs, s.ID)
			}
		}
		if len(targetIDs) == 0 {
			return &UserError{
				Message: fmt.Sprintf("No free evaluation slots found between %s and %s.", begin.Local().Format("Mon 15:04"), end.Local().Format("15:04")),
				Hint:    "Run 'intra slot list' to see your open slots, or 'intra slot close' interactively.",
			}
		}
		label = fmt.Sprintf("%s %s - %s (%d slots)",
			begin.Local().Format("Mon 02 Jan"),
			begin.Local().Format("15:04"),
			end.Local().Format("15:04"),
			len(targetIDs),
		)
	}

	if !skipPrompt {
		fmt.Fprintf(out, "Close %s? [y/N]: ", label)
		line, _ := bufio.NewReader(in).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(out, "Canceled.")
			return nil
		}
	}

	closed := 0
	for _, id := range targetIDs {
		if err := client.DeleteSlot(ctx, id); err != nil {
			return &UserError{
				Message: fmt.Sprintf("Failed while closing slot #%d (closed %d of %d).", id, closed, len(targetIDs)),
				Hint:    "Run 'intra slot list' to see your remaining slots.",
				Cause:   err,
			}
		}
		closed++
	}

	fmt.Fprintf(out, "Closed %d slot(s) (%s).\n", closed, label)
	return nil
}

func parseSlotArgs(args []string, fromFlag, toFlag, durFlag string, now time.Time) (time.Time, time.Time, error) {
	return parseSlotArgsWithOptions(args, fromFlag, toFlag, durFlag, now, false)
}

func parseSlotArgsWithOptions(args []string, fromFlag, toFlag, durFlag string, now time.Time, allowPast bool) (time.Time, time.Time, error) {
	hasFlags := strings.TrimSpace(fromFlag) != "" || strings.TrimSpace(toFlag) != "" || strings.TrimSpace(durFlag) != ""
	if hasFlags {
		if len(args) > 0 {
			return time.Time{}, time.Time{}, &UserError{
				Message: "Use either positional time arguments or --from/--to/--duration flags, not both.",
				Hint:    "Examples: 'intra slot open 14:00-16:00'  or  'intra slot open --from 14:00 --duration 2h'",
			}
		}
		return parseSlotTimeRangeWithOptions(fromFlag, toFlag, durFlag, now, allowPast)
	}

	var fromStr, toStr, durStr string
	switch len(args) {
	case 0:
		return parseSlotTimeRangeWithOptions("", "", "", now, allowPast)
	case 1:
		a := strings.TrimSpace(args[0])
		if isTimeRangeToken(a) {
			fromStr, toStr = splitTimeRangeToken(a)
		} else {
			fromStr = a
			durStr = "1h"
		}
	case 2:
		a := strings.TrimSpace(args[0])
		b := strings.TrimSpace(args[1])
		if isDateKeywordOrDate(a) {
			if isTimeRangeToken(b) {
				left, right := splitTimeRangeToken(b)
				fromStr = a + " " + left
				toStr = right
			} else {
				fromStr = a + " " + b
				durStr = "1h"
			}
		} else {
			fromStr = a
			if _, err := time.ParseDuration(b); err == nil {
				durStr = b
			} else {
				toStr = b
			}
		}
	case 3:
		a := strings.TrimSpace(args[0])
		b := strings.TrimSpace(args[1])
		c := strings.TrimSpace(args[2])
		fromStr = a + " " + b
		if _, err := time.ParseDuration(c); err == nil {
			durStr = c
		} else {
			toStr = c
		}
	default:
		return time.Time{}, time.Time{}, &UserError{
			Message: "Too many time arguments.",
			Hint:    "Examples: 'intra slot open 14:00-16:00', 'intra slot open tomorrow 15:00 2h'",
		}
	}

	return parseSlotTimeRangeWithOptions(fromStr, toStr, durStr, now, allowPast)
}

func isTimeRangeToken(s string) bool {
	return strings.Count(s, "-") == 1 && !strings.HasPrefix(s, "-") && strings.Contains(s, ":")
}

func splitTimeRangeToken(s string) (string, string) {
	left, right, _ := strings.Cut(s, "-")
	return strings.TrimSpace(left), strings.TrimSpace(right)
}

func isDateKeywordOrDate(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	if lower == "today" || lower == "tomorrow" || lower == "tom" {
		return true
	}
	_, err := time.Parse("2006-01-02", lower)
	return err == nil
}

func parseSlotTimeRange(fromStr, toStr, durStr string, now time.Time) (time.Time, time.Time, error) {
	return parseSlotTimeRangeWithOptions(fromStr, toStr, durStr, now, false)
}

func parseSlotTimeRangeWithOptions(fromStr, toStr, durStr string, now time.Time, allowPast bool) (time.Time, time.Time, error) {
	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)
	durStr = strings.TrimSpace(durStr)

	if fromStr == "" {
		return time.Time{}, time.Time{}, &UserError{
			Message: "Start time (--from) is required.",
			Hint:    "Examples: 'intra slot open 14:00-16:00'  or  'intra slot open --from 14:00 --duration 2h'",
		}
	}
	if toStr != "" && durStr != "" {
		return time.Time{}, time.Time{}, &UserError{
			Message: "Use either --to or --duration, not both at the same time.",
			Hint:    "Example: intra slot open --from 14:00 --to 16:00  or  --from 14:00 --duration 2h",
		}
	}

	begin, fromExplicitDate, err := parseFlexibleLocalTime(fromStr, now, time.Time{})
	if err != nil {
		return time.Time{}, time.Time{}, &UserError{
			Message: fmt.Sprintf("Could not understand start time %q.", fromStr),
			Hint:    "Try formats like '14:00', '+1h', 'now', 'tomorrow 15:30', or '2026-12-16 14:00'.",
			Cause:   err,
		}
	}

	if !allowPast && !fromExplicitDate && begin.Before(now) {
		begin = begin.AddDate(0, 0, 1)
	}

	var end time.Time
	var toExplicitDate bool
	if toStr != "" {
		end, toExplicitDate, err = parseFlexibleLocalTime(toStr, now, begin)
		if err != nil {
			return time.Time{}, time.Time{}, &UserError{
				Message: fmt.Sprintf("Could not understand end time %q.", toStr),
				Hint:    "Try formats like '16:00', 'tomorrow 17:30', or '2026-12-16 16:00'.",
				Cause:   err,
			}
		}
	} else {
		if durStr == "" {
			durStr = "1h"
		}
		dur, dErr := time.ParseDuration(durStr)
		if dErr != nil {
			return time.Time{}, time.Time{}, &UserError{
				Message: fmt.Sprintf("Could not understand duration %q.", durStr),
				Hint:    "Use Go duration syntax such as '30m', '1h', or '2h30m'.",
				Cause:   dErr,
			}
		}
		end = begin.Add(dur)
	}

	if allowPast && !fromExplicitDate && end.Before(now) {
		begin = begin.AddDate(0, 0, 1)
		if !toExplicitDate {
			end = end.AddDate(0, 0, 1)
		}
	}

	if !end.After(begin) {
		return time.Time{}, time.Time{}, &UserError{
			Message: "End time must be after start time.",
			Detail:  fmt.Sprintf("Start: %s, End: %s", begin.Format("2006-01-02 15:04"), end.Format("2006-01-02 15:04")),
			Hint:    "Check your start and end times (or use a duration like '14:00 2h').",
		}
	}
	if !isQuarterHourAligned(begin) || !isQuarterHourAligned(end) {
		return time.Time{}, time.Time{}, &UserError{
			Message: "Evaluation slots must align to 15-minute boundaries (:00, :15, :30, :45).",
			Detail:  fmt.Sprintf("Received %s - %s", begin.Format("15:04"), end.Format("15:04")),
			Hint:    "Adjust times to multiples of 15 minutes (e.g. 14:00, 14:15, 14:30).",
		}
	}

	dur := end.Sub(begin)
	if dur < 15*time.Minute || dur > 24*time.Hour {
		return time.Time{}, time.Time{}, &UserError{
			Message: "Slot duration must be between 15 minutes and 24 hours.",
			Detail:  fmt.Sprintf("Requested duration: %s", dur),
			Hint:    "Split multi-day availability into separate 'intra slot open' commands.",
		}
	}
	if !allowPast && begin.Before(now) {
		return time.Time{}, time.Time{}, &UserError{
			Message: "Start time cannot be in the past.",
			Detail:  fmt.Sprintf("Start time resolved to %s", begin.Format("Mon 02 Jan 15:04")),
			Hint:    "Specify a future time, e.g. 'intra slot open tomorrow 14:00-16:00' or '+1h 2h'.",
		}
	}

	return begin, end, nil
}

func parseFlexibleLocalTime(raw string, now, anchorDate time.Time) (time.Time, bool, error) {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false, errors.New("empty time")
	}

	lower := strings.ToLower(s)
	if lower == "now" {
		return ceilQuarterHour(now.Add(time.Hour)), true, nil
	}
	if strings.HasPrefix(lower, "+") {
		if dur, err := time.ParseDuration(strings.TrimSpace(lower[1:])); err == nil && dur > 0 {
			return ceilQuarterHour(now.Add(dur)), true, nil
		}
	}

	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(loc), true, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true, nil
		}
	}

	fields := strings.Fields(lower)
	if len(fields) == 2 && (fields[0] == "today" || fields[0] == "tomorrow" || fields[0] == "tom") {
		hm, err := time.ParseInLocation("15:04", fields[1], loc)
		if err != nil {
			return time.Time{}, false, err
		}
		base := now
		if fields[0] == "tomorrow" || fields[0] == "tom" {
			base = base.AddDate(0, 0, 1)
		}
		return time.Date(base.Year(), base.Month(), base.Day(), hm.Hour(), hm.Minute(), 0, 0, loc), true, nil
	}

	if hm, err := time.ParseInLocation("15:04", s, loc); err == nil {
		base := now
		if !anchorDate.IsZero() {
			base = anchorDate
		}
		return time.Date(base.Year(), base.Month(), base.Day(), hm.Hour(), hm.Minute(), 0, 0, loc), false, nil
	}

	return time.Time{}, false, fmt.Errorf("unsupported time format %q", raw)
}

func isQuarterHourAligned(t time.Time) bool {
	return t.Minute()%15 == 0 && t.Second() == 0 && t.Nanosecond() == 0
}

func formatSlotDuration(d time.Duration) string {
	totalMins := int(d.Minutes())
	if totalMins < 60 {
		return fmt.Sprintf("%dm", totalMins)
	}
	h := totalMins / 60
	m := totalMins % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

func renderSlotBlocks(title string, blocks []slotBlock, showStatus bool, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	var lines []string
	header := fmt.Sprintf("%s (%d)", title, len(blocks))
	lines = append(lines, sectionHeader(header, boldStyle, mutedStyle, width))

	if len(blocks) == 0 {
		lines = append(lines, mutedStyle.Render("  No evaluation slots scheduled."))
		return strings.Join(lines, "\n")
	}

	dayW := 10
	rangeW := 13
	durW := 6
	statusW := 6
	if !showStatus {
		statusW = 0
	}

	for _, b := range blocks {
		dayStr := b.BeginAt.Local().Format("Mon 02 Jan")
		rangeStr := fmt.Sprintf("%s - %s", b.BeginAt.Local().Format("15:04"), b.EndAt.Local().Format("15:04"))
		durStr := formatSlotDuration(b.Duration())
		countStr := fmt.Sprintf("%d slots", len(b.SlotIDs))
		if len(b.SlotIDs) == 1 {
			countStr = "1 slot"
		}

		if width < 52 {
			dayStr = b.BeginAt.Local().Format("01-02")
			dayW = 5
		}

		parts := []string{
			"  " + mutedStyle.Render(truncatePad(dayStr, dayW)),
			valueStyle.Render(truncatePad(rangeStr, rangeW)),
			boldStyle.Render(truncatePad(durStr, durW)),
		}
		used := 2 + dayW + 2 + rangeW + 2 + durW

		if showStatus {
			statusText := "free"
			stStyle := okStyle
			if b.Booked {
				statusText = "booked"
				stStyle = warnStyle
			}
			parts = append(parts, stStyle.Render(truncatePad(statusText, statusW)))
			used += 2 + statusW
		}

		rem := width - used - 2
		if rem >= 6 {
			parts = append(parts, mutedStyle.Render(truncatePad(countStr, rem)))
		}
		lines = append(lines, strings.Join(parts, "  "))
	}
	return strings.Join(lines, "\n")
}

func renderRawSlots(slots []api.Slot, width int) string {
	width = clampInt(width, minProfileWidth, maxProfileWidth)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	valueStyle := lipgloss.NewStyle()

	sorted := make([]api.Slot, len(slots))
	copy(sorted, slots)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].BeginAt.Before(sorted[j].BeginAt)
	})

	var lines []string
	lines = append(lines, sectionHeader(fmt.Sprintf("RAW SLOTS (%d)", len(sorted)), boldStyle, mutedStyle, width))
	if len(sorted) == 0 {
		lines = append(lines, mutedStyle.Render("  No evaluation slots scheduled."))
		return strings.Join(lines, "\n")
	}

	idW := 10
	dayW := 10
	if width < 52 {
		dayW = 5
	}
	rangeW := 13
	for _, s := range sorted {
		dayFmt := "Mon 02 Jan"
		if width < 52 {
			dayFmt = "01-02"
		}
		statusText := "free"
		stStyle := okStyle
		if s.IsBooked() {
			statusText = "booked"
			stStyle = warnStyle
		}
		statusW := clampInt(width-4-idW-dayW-rangeW-6, 4, 8)
		lines = append(lines, fmt.Sprintf("  %s  %s  %s  %s",
			mutedStyle.Render(truncatePad("#"+strconv.Itoa(s.ID), idW)),
			mutedStyle.Render(truncatePad(s.BeginAt.Local().Format(dayFmt), dayW)),
			valueStyle.Render(truncatePad(s.BeginAt.Local().Format("15:04")+" - "+s.EndAt.Local().Format("15:04"), rangeW)),
			stStyle.Render(truncatePad(statusText, statusW)),
		))
	}
	return strings.Join(lines, "\n")
}
