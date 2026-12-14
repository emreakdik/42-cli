package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/emreakdik/42-cli/internal/api"
)

const (
	schedulerDays      = 7
	slotsPerDay        = 96
	slotStep           = 15 * time.Minute
	minSchedulerWidth  = 44
	maxSchedulerWidth  = 88
	defaultViewHeight  = 24
	schedulerChromeRow = 8
)

type slotWindow struct {
	Begin time.Time
	End   time.Time
}

func ceilQuarterHour(t time.Time) time.Time {
	loc := t.Location()
	if loc == nil {
		loc = time.Local
	}
	base := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	if t.Second() > 0 || t.Nanosecond() > 0 {
		base = base.Add(time.Minute)
	}
	rem := base.Minute() % 15
	if rem != 0 {
		base = base.Add(time.Duration(15-rem) * time.Minute)
	}
	return base
}

func slotTimestampKey(t time.Time) int64 {
	return t.Truncate(time.Minute).Unix()
}

func expandExistingSlots(existing []api.Slot) (free map[int64]bool, booked map[int64]bool) {
	free = make(map[int64]bool)
	booked = make(map[int64]bool)
	for _, s := range existing {
		b := s.BeginAt.Local().Truncate(time.Minute)
		e := s.EndAt.Local().Truncate(time.Minute)
		if !e.After(b) {
			e = b.Add(slotStep)
		}
		for cur := b; cur.Before(e); cur = cur.Add(slotStep) {
			key := slotTimestampKey(cur)
			if s.IsBooked() {
				booked[key] = true
				delete(free, key)
			} else if !booked[key] {
				free[key] = true
			}
		}
	}
	return free, booked
}

func computeSlotDiff(existing []api.Slot, desired map[int64]bool) (toCreate []slotWindow, toDelete []int) {
	existingFree := make(map[int64]bool)
	existingAll := make(map[int64]bool)

	type freeRecord struct {
		id  int
		key int64
		ts  time.Time
	}
	var freeList []freeRecord

	for _, s := range existing {
		b := s.BeginAt.Local().Truncate(time.Minute)
		key := slotTimestampKey(b)
		e := s.EndAt.Local().Truncate(time.Minute)
		if !e.After(b) {
			e = b.Add(slotStep)
		}
		for cur := b; cur.Before(e); cur = cur.Add(slotStep) {
			existingAll[slotTimestampKey(cur)] = true
		}
		if s.IsBooked() {
			continue
		}
		existingFree[key] = true
		freeList = append(freeList, freeRecord{id: s.ID, key: key, ts: b})
	}

	sort.SliceStable(freeList, func(i, j int) bool {
		if !freeList[i].ts.Equal(freeList[j].ts) {
			return freeList[i].ts.Before(freeList[j].ts)
		}
		return freeList[i].id < freeList[j].id
	})
	for _, rec := range freeList {
		if !desired[rec.key] {
			toDelete = append(toDelete, rec.id)
		}
	}

	var addKeys []int64
	for tsKey, want := range desired {
		if want && !existingFree[tsKey] && !existingAll[tsKey] {
			addKeys = append(addKeys, tsKey)
		}
	}
	sort.Slice(addKeys, func(i, j int) bool { return addKeys[i] < addKeys[j] })

	for _, k := range addKeys {
		begin := time.Unix(k, 0).In(time.Local)
		end := begin.Add(slotStep)
		if len(toCreate) > 0 && toCreate[len(toCreate)-1].End.Equal(begin) {
			toCreate[len(toCreate)-1].End = end
		} else {
			toCreate = append(toCreate, slotWindow{Begin: begin, End: end})
		}
	}

	return toCreate, toDelete
}

type slotSchedulerModel struct {
	now          time.Time
	minCreatable time.Time
	days         []time.Time
	existing     []api.Slot
	existingFree map[int64]bool
	booked       map[int64]bool
	desired      map[int64]bool

	dayIdx     int
	cursor     int
	offset     int
	width      int
	height     int
	statusNote string
	confirmed  bool
	canceled   bool
}

func newSlotSchedulerModel(existing []api.Slot, now time.Time, preferExisting bool, width, height int) slotSchedulerModel {
	loc := now.Location()
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	days := make([]time.Time, schedulerDays)
	for i := 0; i < schedulerDays; i++ {
		days[i] = todayStart.AddDate(0, 0, i)
	}

	existingFree, booked := expandExistingSlots(existing)
	desired := make(map[int64]bool, len(existingFree))
	for k, v := range existingFree {
		if v {
			desired[k] = true
		}
	}

	minCreatable := ceilQuarterHour(now.Add(time.Hour))

	m := slotSchedulerModel{
		now:          now,
		minCreatable: minCreatable,
		days:         days,
		existing:     existing,
		existingFree: existingFree,
		booked:       booked,
		desired:      desired,
		width:        clampInt(width, minSchedulerWidth, maxSchedulerWidth),
		height:       height,
	}
	if m.height <= 0 {
		m.height = defaultViewHeight
	}

	m.setInitialCursor(preferExisting)
	m.ensureVisible()
	return m
}

func (m *slotSchedulerModel) setInitialCursor(preferExisting bool) {
	if preferExisting {
		for dIdx, d := range m.days {
			for sIdx := 0; sIdx < slotsPerDay; sIdx++ {
				key := slotTimestampKey(d.Add(time.Duration(sIdx) * slotStep))
				if m.existingFree[key] {
					m.dayIdx = dIdx
					m.cursor = sIdx
					return
				}
			}
		}
	}

	// Default for open: ceil(now+1h) on Today, or Tomorrow 09:00 if after 22:45.
	todayCutoff := m.days[0].Add(22*time.Hour + 45*time.Minute)
	if m.minCreatable.After(todayCutoff) && len(m.days) > 1 {
		m.dayIdx = 1
		m.cursor = 9 * 4 // 09:00
		return
	}

	m.dayIdx = 0
	idx := int(m.minCreatable.Sub(m.days[0]) / slotStep)
	if idx < 0 {
		idx = 0
	}
	if idx >= slotsPerDay {
		idx = slotsPerDay - 1
	}
	m.cursor = idx
}

func (m slotSchedulerModel) slotTime(dayIdx, slotIdx int) time.Time {
	return m.days[dayIdx].Add(time.Duration(slotIdx) * slotStep)
}

func (m slotSchedulerModel) isToggleable(t time.Time) (bool, string) {
	key := slotTimestampKey(t)
	if m.booked[key] {
		return false, "Booked evaluation slots cannot be changed."
	}
	if !m.existingFree[key] && t.Before(m.minCreatable) {
		return false, "New slots must start at least 1 hour from now."
	}
	return true, ""
}

func (m slotSchedulerModel) Init() tea.Cmd {
	return nil
}

func (m slotSchedulerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = clampInt(msg.Width-2, minSchedulerWidth, maxSchedulerWidth)
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.ensureVisible()
		return m, nil

	case tea.KeyMsg:
		m.statusNote = ""
		switch msg.Type {
		case tea.KeyCtrlC, tea.KeyEsc:
			m.canceled = true
			return m, tea.Quit

		case tea.KeyEnter:
			m.confirmed = true
			return m, tea.Quit

		case tea.KeyUp, tea.KeyCtrlP:
			m.moveCursor(-1)
			return m, nil

		case tea.KeyDown, tea.KeyCtrlN:
			m.moveCursor(1)
			return m, nil

		case tea.KeyPgUp:
			m.moveCursor(-4)
			return m, nil

		case tea.KeyPgDown:
			m.moveCursor(4)
			return m, nil

		case tea.KeyLeft, tea.KeyShiftTab:
			m.switchDay(-1)
			return m, nil

		case tea.KeyRight, tea.KeyTab:
			m.switchDay(1)
			return m, nil

		case tea.KeySpace:
			m.toggleRange(1)
			return m, nil

		case tea.KeyRunes:
			switch string(msg.Runes) {
			case "q":
				m.canceled = true
				return m, tea.Quit
			case "s":
				m.confirmed = true
				return m, tea.Quit
			case "k":
				m.moveCursor(-1)
			case "j":
				m.moveCursor(1)
			case "h":
				m.switchDay(-1)
			case "l":
				m.switchDay(1)
			case " ":
				m.toggleRange(1)
			case "1":
				m.toggleRange(4)
			case "2":
				m.toggleRange(8)
			}
			return m, nil
		}
	}
	return m, nil
}

func (m *slotSchedulerModel) moveCursor(delta int) {
	m.cursor = clampInt(m.cursor+delta, 0, slotsPerDay-1)
	m.ensureVisible()
}

func (m *slotSchedulerModel) switchDay(delta int) {
	m.dayIdx = (m.dayIdx + delta + len(m.days)) % len(m.days)
	m.ensureVisible()
}

func (m *slotSchedulerModel) toggleRange(count int) {
	dayStart := m.days[m.dayIdx]
	var toggleableKeys []int64
	allOn := true
	var blockNote string

	for i := 0; i < count; i++ {
		idx := m.cursor + i
		if idx >= slotsPerDay {
			break
		}
		t := dayStart.Add(time.Duration(idx) * slotStep)
		ok, note := m.isToggleable(t)
		if !ok {
			if blockNote == "" {
				blockNote = note
			}
			continue
		}
		key := slotTimestampKey(t)
		toggleableKeys = append(toggleableKeys, key)
		if !m.desired[key] {
			allOn = false
		}
	}

	if len(toggleableKeys) == 0 {
		if blockNote != "" {
			m.statusNote = blockNote
		}
		return
	}

	targetState := !allOn
	for _, key := range toggleableKeys {
		if targetState {
			m.desired[key] = true
		} else {
			delete(m.desired, key)
		}
	}
}

func (m slotSchedulerModel) visibleRows() int {
	rows := m.height - schedulerChromeRow
	if rows < 6 {
		rows = 6
	}
	if rows > 20 {
		rows = 20
	}
	return rows
}

func (m *slotSchedulerModel) ensureVisible() {
	vis := m.visibleRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	} else if m.cursor >= m.offset+vis {
		m.offset = m.cursor - vis + 1
	}
	maxOffset := slotsPerDay - vis
	if maxOffset < 0 {
		maxOffset = 0
	}
	m.offset = clampInt(m.offset, 0, maxOffset)
}

func (m slotSchedulerModel) pendingCounts() (toOpen, toClose int) {
	for k, want := range m.desired {
		if want && !m.existingFree[k] && !m.booked[k] {
			toOpen++
		}
	}
	for k := range m.existingFree {
		if !m.desired[k] {
			toClose++
		}
	}
	return toOpen, toClose
}

func (m slotSchedulerModel) View() string {
	if m.confirmed || m.canceled {
		return ""
	}

	width := clampInt(m.width, minSchedulerWidth, maxSchedulerWidth)

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	addStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	delStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	bookedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	normalStyle := lipgloss.NewStyle()

	var lines []string

	// Title header + pending delta
	toOpen, toClose := m.pendingCounts()
	pendingPlain := "No pending changes"
	pendingStyled := mutedStyle.Render(pendingPlain)
	if toOpen > 0 || toClose > 0 {
		var parts []string
		if toOpen > 0 {
			parts = append(parts, fmt.Sprintf("+%d open (%s)", toOpen, formatSlotDuration(time.Duration(toOpen)*slotStep)))
		}
		if toClose > 0 {
			parts = append(parts, fmt.Sprintf("-%d close (%s)", toClose, formatSlotDuration(time.Duration(toClose)*slotStep)))
		}
		pendingPlain = "Pending: " + strings.Join(parts, ", ")
		pendingStyled = addStyle.Render(truncateRunes(pendingPlain, width-20))
	}

	titleLeft := "SLOT SCHEDULER"
	if width >= 62 {
		gap := maxInt(width-len(titleLeft)-lipgloss.Width(pendingPlain), 2)
		lines = append(lines, boldStyle.Render(titleLeft)+strings.Repeat(" ", gap)+pendingStyled)
	} else {
		lines = append(lines, boldStyle.Render(titleLeft))
		lines = append(lines, pendingStyled)
	}

	// Day tabs
	var tabs []string
	for i, d := range m.days {
		label := m.formatDayTab(i, d)
		if i == m.dayIdx {
			tabs = append(tabs, addStyle.Render("["+label+"]"))
		} else {
			tabs = append(tabs, mutedStyle.Render(" "+label+" "))
		}
	}
	tabLine := strings.Join(tabs, "")
	if lipgloss.Width(tabLine) > width {
		tabLine = m.compactDayTabLine(width, addStyle, mutedStyle)
	}
	lines = append(lines, tabLine)
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))

	// Slot viewport
	vis := m.visibleRows()
	end := m.offset + vis
	if end > slotsPerDay {
		end = slotsPerDay
	}

	for idx := m.offset; idx < end; idx++ {
		t := m.slotTime(m.dayIdx, idx)
		tEnd := t.Add(slotStep)
		key := slotTimestampKey(t)

		pointer := "  "
		timeStyle := normalStyle
		if idx == m.cursor {
			pointer = addStyle.Render("❯ ")
			timeStyle = boldStyle
		}

		timeRange := fmt.Sprintf("%s - %s", t.Format("15:04"), tEnd.Format("15:04"))

		var stateRendered string
		switch {
		case m.booked[key]:
			stateRendered = bookedStyle.Render("● booked")
		case m.existingFree[key] && m.desired[key]:
			stateRendered = okStyle.Render("■ open")
		case !m.existingFree[key] && m.desired[key]:
			stateRendered = addStyle.Render("+ open")
		case m.existingFree[key] && !m.desired[key]:
			stateRendered = delStyle.Render("- close")
		case t.Before(m.minCreatable):
			stateRendered = mutedStyle.Render("· too soon")
			if idx != m.cursor {
				timeStyle = mutedStyle
			}
		default:
			stateRendered = mutedStyle.Render("·")
		}

		row := pointer + timeStyle.Render(truncatePad(timeRange, 13)) + "  " + stateRendered
		lines = append(lines, truncateStyledLine(row, width))
	}

	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	if m.statusNote != "" {
		lines = append(lines, bookedStyle.Render(truncateRunes(m.statusNote, width)))
	} else {
		daySummary := fmt.Sprintf("%s · Day %d/%d", m.days[m.dayIdx].Format("Mon 02 Jan"), m.dayIdx+1, len(m.days))
		lines = append(lines, mutedStyle.Render(truncateRunes(daySummary, width)))
	}

	controls := "Space: ±15m  1: ±1h  2: ±2h  ←/→: day  Enter: apply  Esc: cancel"
	if width < 66 {
		controls = "Spc:±15m  1:±1h  2:±2h  ←/→:day  Ent:ok  Esc:quit"
	}
	lines = append(lines, mutedStyle.Render(truncateRunes(controls, width)))

	return strings.Join(lines, "\n")
}

func (m slotSchedulerModel) formatDayTab(idx int, d time.Time) string {
	switch idx {
	case 0:
		return "Today"
	case 1:
		return "Tomorrow"
	default:
		return d.Format("Mon 02")
	}
}

func (m slotSchedulerModel) compactDayTabLine(width int, activeStyle, mutedStyle lipgloss.Style) string {
	var parts []string
	for i, d := range m.days {
		label := d.Format("02")
		if i == 0 {
			label = "Tod"
		} else if i == 1 {
			label = "Tom"
		}
		if i == m.dayIdx {
			parts = append(parts, activeStyle.Render("["+label+"]"))
		} else {
			parts = append(parts, mutedStyle.Render(label))
		}
	}
	return truncateStyledLine(strings.Join(parts, " "), width)
}

func truncateStyledLine(s string, maxWidth int) string {
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(maxWidth).Render(s)
}

func runSlotScheduler(ctx context.Context, client *api.Client, me *api.User, preferExisting bool, out io.Writer) error {
	existing, err := client.GetMySlots(ctx)
	if err != nil {
		return err
	}

	if preferExisting {
		hasFree := false
		for _, s := range existing {
			if !s.IsBooked() {
				hasFree = true
				break
			}
		}
		if !hasFree {
			return &UserError{
				Message: "You have no free evaluation slots to close.",
				Hint:    "Run 'intra slot open 14:00-16:00' or 'intra slot' to add availability.",
			}
		}
	}

	width := detectTerminalWidth(out)
	height := defaultViewHeight
	if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if _, h, err := term.GetSize(int(f.Fd())); err == nil && h > 0 {
			height = h
		}
	} else if term.IsTerminal(int(os.Stdout.Fd())) {
		if _, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && h > 0 {
			height = h
		}
	}

	model := newSlotSchedulerModel(existing, time.Now(), preferExisting, width, height)
	finalModel, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}

	res, ok := finalModel.(slotSchedulerModel)
	if !ok || res.canceled || !res.confirmed {
		fmt.Fprintln(out, "No slot changes made.")
		return nil
	}

	toCreate, toDelete := computeSlotDiff(existing, res.desired)
	if len(toCreate) == 0 && len(toDelete) == 0 {
		fmt.Fprintln(out, "No slot changes made.")
		return nil
	}

	openedCount := 0
	for _, w := range toCreate {
		created, cErr := client.CreateSlots(ctx, me.ID, w.Begin, w.End)
		if cErr != nil {
			var apiErr *api.APIError
			if errors.As(cErr, &apiErr) && (apiErr.StatusCode == http.StatusUnprocessableEntity || apiErr.StatusCode == http.StatusForbidden) {
				return &UserError{
					Message: fmt.Sprintf("Could not open slot window %s - %s.", w.Begin.Format("Mon 15:04"), w.End.Format("15:04")),
					Detail:  cleanAPIMessage(apiErr.Message),
					Hint:    "42 Intra requires new slots to start at least 1 hour from now and not overlap existing slots.",
					Cause:   cErr,
				}
			}
			return cErr
		}
		if len(created) > 0 {
			openedCount += len(created)
		} else {
			openedCount += int(w.End.Sub(w.Begin) / slotStep)
		}
	}

	closedCount := 0
	for _, id := range toDelete {
		if dErr := client.DeleteSlot(ctx, id); dErr != nil {
			return &UserError{
				Message: fmt.Sprintf("Failed while closing slot #%d (closed %d of %d).", id, closedCount, len(toDelete)),
				Hint:    "Run 'intra slot list' to verify your remaining slots.",
				Cause:   dErr,
			}
		}
		closedCount++
	}

	var summary []string
	if openedCount > 0 {
		summary = append(summary, fmt.Sprintf("opened %d (%s)", openedCount, formatSlotDuration(time.Duration(openedCount)*slotStep)))
	}
	if closedCount > 0 {
		summary = append(summary, fmt.Sprintf("closed %d (%s)", closedCount, formatSlotDuration(time.Duration(closedCount)*slotStep)))
	}
	fmt.Fprintf(out, "Updated slots: %s.\n", strings.Join(summary, ", "))
	return nil
}
