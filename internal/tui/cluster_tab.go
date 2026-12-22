package tui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const clusterFallbackName = "other"

var (
	tuiHostThreePartRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9-]*?[0-9]+[a-zA-Z]?)([a-zA-Z])([0-9]+)([a-zA-Z])([0-9]+)$`)
	tuiHostTwoPartRe   = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9-]*?[0-9]+)([_-]?)([a-zA-Z])([0-9]+)$`)
)

type tuiClusterDensity int

const (
	tuiDensityAuto tuiClusterDensity = iota
	tuiDensityNormal
	tuiDensityCompact
	tuiDensityMini
	tuiDensityMicro
)

func (d tuiClusterDensity) Label() string {
	switch d {
	case tuiDensityAuto:
		return "auto"
	case tuiDensityNormal:
		return "normal"
	case tuiDensityCompact:
		return "compact"
	case tuiDensityMini:
		return "mini"
	case tuiDensityMicro:
		return "micro"
	default:
		return "auto"
	}
}

func (d tuiClusterDensity) Next() tuiClusterDensity {
	return (d + 1) % 5
}

type tuiClusterLayout struct {
	Density    tuiClusterDensity
	CellWidth  int
	CellHeight int
	Gap        int
	RowLabelW  int
	ShortHost  bool
}

func (l tuiClusterLayout) Pitch() int {
	return l.CellWidth + l.Gap
}

type tuiClusterSeat struct {
	Host     string
	Row      int
	Seat     int
	Location *api.Location
}

type tuiClusterGrid struct {
	Name        string
	RowPrefix   string
	SeatPrefix  string
	MaxRow      int
	MaxSeat     int
	ActiveCount int
	Seats       [][]tuiClusterSeat
}

func buildTUIClusterGrids(locations []api.Location) []tuiClusterGrid {
	return buildTUIClusterGridsWithHosts(locations, nil)
}

func buildTUIClusterGridsWithHosts(locations []api.Location, knownHosts []string) []tuiClusterGrid {
	type coord struct {
		row  int
		seat int
	}
	type acc struct {
		name       string
		rowPrefix  string
		seatPrefix string
		row0Sep    string
		hasRowZero bool
		maxRowNum  int
		maxSeat    int
		byCoord    map[coord]api.Location
		unparsed   []api.Location
	}

	accs := make(map[string]*acc)
	getAcc := func(name string) *acc {
		k := strings.ToLower(name)
		a, ok := accs[k]
		if !ok {
			a = &acc{name: name, byCoord: make(map[coord]api.Location)}
			accs[k] = a
		}
		return a
	}

	for _, raw := range knownHosts {
		host := strings.TrimSpace(raw)
		if dot := strings.IndexByte(host, '.'); dot > 0 {
			host = host[:dot]
		}
		if host == "" {
			continue
		}
		if m := tuiHostThreePartRe.FindStringSubmatch(host); len(m) == 6 {
			row, errR := strconv.Atoi(m[3])
			seat, errS := strconv.Atoi(m[5])
			if errR == nil && errS == nil && row >= 0 && seat > 0 {
				a := getAcc(m[1])
				if a.rowPrefix == "" {
					a.rowPrefix = m[2]
				}
				if a.seatPrefix == "" {
					a.seatPrefix = m[4]
				}
				if row == 0 {
					a.hasRowZero = true
				}
				if row > a.maxRowNum {
					a.maxRowNum = row
				}
				if seat > a.maxSeat {
					a.maxSeat = seat
				}
			}
			continue
		}
		if m := tuiHostTwoPartRe.FindStringSubmatch(host); len(m) == 5 {
			seat, errS := strconv.Atoi(m[4])
			if errS == nil && seat > 0 {
				a := getAcc(m[1])
				sep := m[2]
				row := 1
				if sep != "" {
					row = 0
					a.hasRowZero = true
					if a.row0Sep == "" {
						a.row0Sep = sep
					}
				}
				if a.seatPrefix == "" {
					a.seatPrefix = m[3]
				}
				if row > a.maxRowNum {
					a.maxRowNum = row
				}
				if seat > a.maxSeat {
					a.maxSeat = seat
				}
			}
		}
	}

	for _, loc := range locations {
		host := strings.TrimSpace(loc.Host)
		if dot := strings.IndexByte(host, '.'); dot > 0 {
			host = host[:dot]
		}
		if host == "" {
			continue
		}
		locCopy := loc
		locCopy.Host = host

		if m := tuiHostThreePartRe.FindStringSubmatch(host); len(m) == 6 {
			row, errR := strconv.Atoi(m[3])
			seat, errS := strconv.Atoi(m[5])
			if errR == nil && errS == nil && row >= 0 && seat > 0 {
				a := getAcc(m[1])
				if a.rowPrefix == "" {
					a.rowPrefix = m[2]
				}
				if a.seatPrefix == "" {
					a.seatPrefix = m[4]
				}
				if row == 0 {
					a.hasRowZero = true
				}
				if row > a.maxRowNum {
					a.maxRowNum = row
				}
				if seat > a.maxSeat {
					a.maxSeat = seat
				}
				c := coord{row: row, seat: seat}
				if prev, exists := a.byCoord[c]; !exists || locCopy.BeginAt.After(prev.BeginAt) {
					a.byCoord[c] = locCopy
				}
				continue
			}
		}

		if m := tuiHostTwoPartRe.FindStringSubmatch(host); len(m) == 5 {
			seat, errS := strconv.Atoi(m[4])
			if errS == nil && seat > 0 {
				a := getAcc(m[1])
				sep := m[2]
				row := 1
				if sep != "" {
					row = 0
					a.hasRowZero = true
					if a.row0Sep == "" {
						a.row0Sep = sep
					}
				}
				if a.seatPrefix == "" {
					a.seatPrefix = m[3]
				}
				if row > a.maxRowNum {
					a.maxRowNum = row
				}
				if seat > a.maxSeat {
					a.maxSeat = seat
				}
				c := coord{row: row, seat: seat}
				if prev, exists := a.byCoord[c]; !exists || locCopy.BeginAt.After(prev.BeginAt) {
					a.byCoord[c] = locCopy
				}
				continue
			}
		}

		a := getAcc(clusterFallbackName)
		a.unparsed = append(a.unparsed, locCopy)
	}

	var grids []tuiClusterGrid
	for _, a := range accs {
		if a.name == clusterFallbackName && len(a.unparsed) > 0 {
			sort.Slice(a.unparsed, func(i, j int) bool {
				return tuiNaturalLess(a.unparsed[i].Host, a.unparsed[j].Host)
			})
			const cols = 6
			rows := (len(a.unparsed) + cols - 1) / cols
			maxCols := cols
			if len(a.unparsed) < cols {
				maxCols = len(a.unparsed)
			}
			seats := make([][]tuiClusterSeat, rows)
			for r := 0; r < rows; r++ {
				seats[r] = make([]tuiClusterSeat, maxCols)
				for s := 0; s < maxCols; s++ {
					idx := r*cols + s
					cell := tuiClusterSeat{Row: r + 1, Seat: s + 1}
					if idx < len(a.unparsed) {
						loc := a.unparsed[idx]
						cell.Host = loc.Host
						cell.Location = &loc
					}
					seats[r][s] = cell
				}
			}
			grids = append(grids, tuiClusterGrid{
				Name:        a.name,
				MaxRow:      rows,
				MaxSeat:     maxCols,
				ActiveCount: len(a.unparsed),
				Seats:       seats,
			})
			continue
		}

		if a.maxSeat <= 0 || (!a.hasRowZero && a.maxRowNum <= 0) {
			continue
		}
		startRow := 1
		if a.hasRowZero {
			startRow = 0
		}
		rowCount := a.maxRowNum - startRow + 1
		seats := make([][]tuiClusterSeat, rowCount)
		for ri := 0; ri < rowCount; ri++ {
			r := startRow + ri
			rowCells := make([]tuiClusterSeat, a.maxSeat)
			for s := 1; s <= a.maxSeat; s++ {
				host := fmt.Sprintf("%s%s%d", a.name, a.seatPrefix, s)
				if r == 0 && a.row0Sep != "" {
					host = fmt.Sprintf("%s%s%s%d", a.name, a.row0Sep, a.seatPrefix, s)
				} else if a.rowPrefix != "" {
					host = fmt.Sprintf("%s%s%d%s%d", a.name, a.rowPrefix, r, a.seatPrefix, s)
				}
				cell := tuiClusterSeat{Host: host, Row: r, Seat: s}
				if loc, ok := a.byCoord[coord{row: r, seat: s}]; ok {
					locCopy := loc
					cell.Host = locCopy.Host
					cell.Location = &locCopy
				}
				rowCells[s-1] = cell
			}
			seats[ri] = rowCells
		}
		grids = append(grids, tuiClusterGrid{
			Name:        a.name,
			RowPrefix:   a.rowPrefix,
			SeatPrefix:  a.seatPrefix,
			MaxRow:      rowCount,
			MaxSeat:     a.maxSeat,
			ActiveCount: len(a.byCoord),
			Seats:       seats,
		})
	}

	sort.Slice(grids, func(i, j int) bool {
		if grids[i].Name == clusterFallbackName {
			return false
		}
		if grids[j].Name == clusterFallbackName {
			return true
		}
		return tuiNaturalLess(grids[i].Name, grids[j].Name)
	})
	return grids
}

func tuiNaturalLess(a, b string) bool {
	al, bl := strings.ToLower(a), strings.ToLower(b)
	ia, ib := 0, 0
	for ia < len(al) && ib < len(bl) {
		da := unicode.IsDigit(rune(al[ia]))
		db := unicode.IsDigit(rune(bl[ib]))
		if da && db {
			ja := ia
			for ja < len(al) && unicode.IsDigit(rune(al[ja])) {
				ja++
			}
			jb := ib
			for jb < len(bl) && unicode.IsDigit(rune(bl[jb])) {
				jb++
			}
			na, _ := strconv.Atoi(al[ia:ja])
			nb, _ := strconv.Atoi(bl[ib:jb])
			if na != nb {
				return na < nb
			}
			ia, ib = ja, jb
			continue
		}
		if al[ia] != bl[ib] {
			return al[ia] < bl[ib]
		}
		ia++
		ib++
	}
	return len(al) < len(bl)
}

func computeTUIClusterLayout(width, availHeight, maxRow, maxSeat int, mode tuiClusterDensity) tuiClusterLayout {
	if maxRow < 1 {
		maxRow = 1
	}
	if maxSeat < 1 {
		maxSeat = 1
	}
	rowLabelW := 4
	if width < 50 {
		rowLabelW = 3
	}
	availW := width - rowLabelW - 3
	if availW < 12 {
		availW = 12
	}
	if availHeight < 1 {
		availHeight = 1
	}

	makeNormal := func() tuiClusterLayout {
		return tuiClusterLayout{Density: tuiDensityNormal, CellWidth: 18, CellHeight: 5, Gap: 1, RowLabelW: rowLabelW}
	}
	makeCompact := func() tuiClusterLayout {
		gap := 1
		if maxSeat*11-1 > availW {
			gap = 0
		}
		w := clampInt((availW+gap)/maxSeat-gap, 10, 13)
		return tuiClusterLayout{Density: tuiDensityCompact, CellWidth: w, CellHeight: 4, Gap: gap, RowLabelW: rowLabelW, ShortHost: true}
	}
	makeMini := func() tuiClusterLayout {
		gap := 1
		w := clampInt((availW+gap)/maxSeat-gap, 8, 12)
		if maxSeat*(w+gap)-gap > availW {
			gap = 0
			w = clampInt(availW/maxSeat, 7, 11)
		}
		return tuiClusterLayout{Density: tuiDensityMini, CellWidth: w, CellHeight: 2, Gap: gap, RowLabelW: rowLabelW, ShortHost: true}
	}
	makeMicro := func() tuiClusterLayout {
		gap := 1
		w := clampInt((availW+gap)/maxSeat-gap, 6, 11)
		if maxSeat*(w+gap)-gap > availW {
			gap = 0
			w = clampInt(availW/maxSeat, 6, 10)
		}
		return tuiClusterLayout{Density: tuiDensityMicro, CellWidth: w, CellHeight: 1, Gap: gap, RowLabelW: rowLabelW, ShortHost: true}
	}

	switch mode {
	case tuiDensityNormal:
		return makeNormal()
	case tuiDensityCompact:
		return makeCompact()
	case tuiDensityMini:
		return makeMini()
	case tuiDensityMicro:
		return makeMicro()
	}

	fits := func(l tuiClusterLayout) bool {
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
	return tuiClusterLayout{Density: tuiDensityMini, CellWidth: 10, CellHeight: 2, Gap: 1, RowLabelW: rowLabelW, ShortHost: true}
}

func (m DashboardModel) clusterBodyLayout(width, bodyHeight int) tuiClusterLayout {
	maxRow, maxSeat := 1, 1
	if m.clusterIdx >= 0 && m.clusterIdx < len(m.clusterGrids) {
		maxRow = m.clusterGrids[m.clusterIdx].MaxRow
		maxSeat = m.clusterGrids[m.clusterIdx].MaxSeat
	}
	// Reserve 3 lines inside cluster tab body: sub-cluster header, divider, selected-seat summary.
	availH := maxInt(bodyHeight-3, 1)
	return computeTUIClusterLayout(width, availH, maxRow, maxSeat, m.clusterDensity)
}

func (m *DashboardModel) ensureClusterVisible() {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.clusterGrids) {
		return
	}
	g := m.clusterGrids[m.clusterIdx]
	w := maxInt(m.width, 42)
	bodyH := maxInt(m.height-5, 4)
	layout := m.clusterBodyLayout(w, bodyH)

	visRows := maxInt((bodyH-3)/maxInt(layout.CellHeight, 1), 1)
	if m.clusterRowCursor < m.clusterRowOffset {
		m.clusterRowOffset = m.clusterRowCursor
	} else if m.clusterRowCursor >= m.clusterRowOffset+visRows {
		m.clusterRowOffset = m.clusterRowCursor - visRows + 1
	}
	m.clusterRowOffset = clampInt(m.clusterRowOffset, 0, maxInt(g.MaxRow-visRows, 0))

	availW := maxInt(w-layout.RowLabelW-3, 12)
	visCols := maxInt((availW+layout.Gap)/maxInt(layout.Pitch(), 1), 1)
	if m.clusterSeatCursor < m.clusterSeatOffset {
		m.clusterSeatOffset = m.clusterSeatCursor
	} else if m.clusterSeatCursor >= m.clusterSeatOffset+visCols {
		m.clusterSeatOffset = m.clusterSeatCursor - visCols + 1
	}
	m.clusterSeatOffset = clampInt(m.clusterSeatOffset, 0, maxInt(g.MaxSeat-visCols, 0))
}

func (m *DashboardModel) focusClusterDefault() {
	if len(m.clusterGrids) == 0 {
		m.clusterIdx, m.clusterRowCursor, m.clusterSeatCursor = 0, 0, 0
		m.clusterRowOffset, m.clusterSeatOffset = 0, 0
		return
	}
	if m.me != nil && m.me.Login != "" {
		if m.jumpClusterToLogin(m.me.Login) {
			return
		}
	}
	m.clusterIdx = clampInt(m.clusterIdx, 0, len(m.clusterGrids)-1)
	m.focusFirstOccupiedSeatInCluster()
	m.ensureClusterVisible()
}

func (m *DashboardModel) focusFirstOccupiedSeatInCluster() {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.clusterGrids) {
		m.clusterRowCursor, m.clusterSeatCursor = 0, 0
		return
	}
	g := m.clusterGrids[m.clusterIdx]
	for ri, row := range g.Seats {
		for si, cell := range row {
			if cell.Location != nil {
				m.clusterRowCursor, m.clusterSeatCursor = ri, si
				return
			}
		}
	}
	m.clusterRowCursor, m.clusterSeatCursor = 0, 0
}

func (m *DashboardModel) jumpClusterToLogin(login string) bool {
	target := strings.ToLower(strings.TrimSpace(login))
	if target == "" {
		return false
	}
	for ci, g := range m.clusterGrids {
		for ri, row := range g.Seats {
			for si, cell := range row {
				if cell.Location != nil && strings.ToLower(cell.Location.User.Login) == target {
					m.clusterIdx, m.clusterRowCursor, m.clusterSeatCursor = ci, ri, si
					m.ensureClusterVisible()
					return true
				}
			}
		}
	}
	return false
}

func (m *DashboardModel) moveClusterCursor(dRow, dSeat int) {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.clusterGrids) {
		return
	}
	g := m.clusterGrids[m.clusterIdx]
	if g.MaxRow <= 0 || g.MaxSeat <= 0 {
		return
	}
	m.clusterRowCursor = clampInt(m.clusterRowCursor+dRow, 0, g.MaxRow-1)
	m.clusterSeatCursor = clampInt(m.clusterSeatCursor+dSeat, 0, g.MaxSeat-1)
	m.ensureClusterVisible()
}

func (m *DashboardModel) switchSubCluster(delta int) {
	if len(m.clusterGrids) == 0 {
		return
	}
	m.clusterIdx = (m.clusterIdx + delta + len(m.clusterGrids)) % len(m.clusterGrids)
	m.clusterRowOffset, m.clusterSeatOffset = 0, 0
	m.focusFirstOccupiedSeatInCluster()
	m.ensureClusterVisible()
}

func (m DashboardModel) selectedClusterSeat() (tuiClusterSeat, bool) {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.clusterGrids) {
		return tuiClusterSeat{}, false
	}
	g := m.clusterGrids[m.clusterIdx]
	if m.clusterRowCursor < 0 || m.clusterRowCursor >= len(g.Seats) {
		return tuiClusterSeat{}, false
	}
	row := g.Seats[m.clusterRowCursor]
	if m.clusterSeatCursor < 0 || m.clusterSeatCursor >= len(row) {
		return tuiClusterSeat{}, false
	}
	return row[m.clusterSeatCursor], true
}

func (m DashboardModel) renderClusterTab(width, bodyHeight int) []string {
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	activeTabStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	boldStyle := lipgloss.NewStyle().Bold(true)

	if m.me == nil {
		if m.loadingProfile {
			return []string{"", "  " + mutedStyle.Render("Loading your profile to resolve campus...")}
		}
		return []string{"", "  " + mutedStyle.Render("Profile unavailable. Press 'r' to retry.")}
	}
	if m.loadingCluster && !m.clusterLoaded {
		return []string{"", "  " + mutedStyle.Render(i18n.T("tui.msg.loading_cluster"))}
	}
	if len(m.clusterGrids) == 0 {
		return []string{"", "  " + mutedStyle.Render(i18n.T("tui.msg.no_active"))}
	}

	g := m.clusterGrids[clampInt(m.clusterIdx, 0, len(m.clusterGrids)-1)]
	layout := m.clusterBodyLayout(width, bodyHeight)

	// 1. Sub-cluster tabs + zoom tag
	totalActive := 0
	var tabs []string
	for i, cg := range m.clusterGrids {
		totalActive += cg.ActiveCount
		lbl := fmt.Sprintf("%s (%d)", strings.ToUpper(cg.Name), cg.ActiveCount)
		if i == m.clusterIdx {
			tabs = append(tabs, activeTabStyle.Render("["+lbl+"]"))
		} else {
			tabs = append(tabs, mutedStyle.Render(" "+lbl+" "))
		}
	}
	campusName := ""
	if len(m.me.Campus) > 0 {
		campusName = m.me.Campus[0].Name
	}
	zoomTag := layout.Density.Label()
	if m.clusterDensity == tuiDensityAuto {
		zoomTag = "auto:" + zoomTag
	}
	leftHeader := "  " + accentStyle.Render(strings.ToUpper(campusName)) + " " + strings.Join(tabs, " ")
	rightHeader := mutedStyle.Render(fmt.Sprintf("%d %s · %s", totalActive, i18n.T("tui.label.active"), zoomTag))
	gap := maxInt(width-lipgloss.Width(leftHeader)-lipgloss.Width(rightHeader), 2)

	var lines []string
	lines = append(lines, truncateStyledLine(leftHeader+strings.Repeat(" ", gap)+rightHeader, width))

	// 2. Selected seat summary line
	now := m.now()
	if cell, ok := m.selectedClusterSeat(); ok {
		var seatInfo string
		if cell.Location != nil {
			age := ""
			if !cell.Location.BeginAt.IsZero() {
				age = " · " + i18n.T("tui.label.online") + " " + formatDurationHM(now.Sub(cell.Location.BeginAt))
			}
			dn := ""
			if name := strings.TrimSpace(cell.Location.User.DisplayName); name != "" {
				dn = " (" + name + ")"
			}
			seatInfo = "  " + boldStyle.Render(cell.Host) + " · " + boldStyle.Render("@"+cell.Location.User.Login) + mutedStyle.Render(dn+age)
		} else {
			seatInfo = "  " + boldStyle.Render(cell.Host) + " · " + mutedStyle.Render(i18n.T("tui.label.empty"))
		}
		lines = append(lines, truncateStyledLine(seatInfo, width))
	} else {
		lines = append(lines, "")
	}

	// 3. Grid viewport
	availH := maxInt(bodyHeight-len(lines), 1)
	visRows := maxInt(availH/maxInt(layout.CellHeight, 1), 1)
	availW := maxInt(width-layout.RowLabelW-3, 12)
	visCols := maxInt((availW+layout.Gap)/maxInt(layout.Pitch(), 1), 1)

	rowEnd := min(m.clusterRowOffset+visRows, g.MaxRow)
	seatEnd := min(m.clusterSeatOffset+visCols, g.MaxSeat)
	myLower := strings.ToLower(m.me.Login)

	for ri := m.clusterRowOffset; ri < rowEnd; ri++ {
		row := g.Seats[ri]
		rp := strings.ToUpper(g.RowPrefix)
		if rp == "" {
			rp = "R"
		}
		rowNum := ri + 1
		if len(row) > 0 {
			rowNum = row[0].Row
		}
		lbl := truncatePad(fmt.Sprintf("%s%d", rp, rowNum), layout.RowLabelW)
		if layout.CellHeight >= 4 {
			lbl = "\n" + lbl
		}
		parts := make([]string, 0, (seatEnd-m.clusterSeatOffset)*2+2)
		parts = append(parts, "  "+mutedStyle.Render(lbl), " ")
		for si := m.clusterSeatOffset; si < seatEnd; si++ {
			if si > m.clusterSeatOffset && layout.Gap > 0 {
				parts = append(parts, strings.Repeat(" ", layout.Gap))
			}
			cell := row[si]
			selected := ri == m.clusterRowCursor && si == m.clusterSeatCursor
			isMe := cell.Location != nil && myLower != "" && strings.ToLower(cell.Location.User.Login) == myLower
			parts = append(parts, renderTUIClusterCell(cell, g.Name, selected, isMe, now, layout))
		}
		joined := lipgloss.JoinHorizontal(lipgloss.Top, parts...)
		for _, subLine := range strings.Split(joined, "\n") {
			lines = append(lines, truncateStyledLine(subLine, width))
		}
	}

	return lines
}

func renderTUIClusterCell(cell tuiClusterSeat, clusterName string, selected, isMe bool, now time.Time, layout tuiClusterLayout) string {
	emptyColor := lipgloss.AdaptiveColor{Light: "#D0D7DE", Dark: "#30363D"}
	occColor := lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"}
	meColor := lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"}
	cursorColor := lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"}

	muted := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	bold := lipgloss.NewStyle().Bold(true)
	meStyle := lipgloss.NewStyle().Bold(true).Foreground(meColor)
	cursorStyle := lipgloss.NewStyle().Bold(true).Foreground(cursorColor)

	host := cell.Host
	if host == "" {
		host = fmt.Sprintf("r%ds%d", cell.Row, cell.Seat)
	}
	if layout.ShortHost && clusterName != "" && clusterName != clusterFallbackName &&
		len(host) > len(clusterName) && strings.EqualFold(host[:len(clusterName)], clusterName) {
		host = host[len(clusterName):]
	}

	switch layout.Density {
	case tuiDensityMini:
		tw := maxInt(layout.CellWidth-1, 3)
		barColor, barChar := emptyColor, "│"
		hLine := muted.Render(truncatePad(host, tw))
		lLine := muted.Render(truncatePad("·", tw))
		if cell.Location != nil {
			barColor, barChar = occColor, "┃"
			if isMe {
				barColor = meColor
				lLine = meStyle.Render(truncatePad("★"+cell.Location.User.Login, tw))
			} else {
				lLine = bold.Render(truncatePad(cell.Location.User.Login, tw))
			}
		}
		if selected {
			barColor, barChar = cursorColor, "▌"
			hLine = cursorStyle.Render(truncatePad(host, tw))
		}
		bar := lipgloss.NewStyle().Foreground(barColor).Render(barChar)
		return bar + hLine + "\n" + bar + lLine

	case tuiDensityMicro:
		tw := maxInt(layout.CellWidth-1, 3)
		barColor, barChar := emptyColor, "·"
		content := muted.Render(truncatePad(host, tw))
		if cell.Location != nil {
			barColor, barChar = occColor, "●"
			if isMe {
				barColor, barChar = meColor, "★"
				content = meStyle.Render(truncatePad(cell.Location.User.Login, tw))
			} else {
				content = bold.Render(truncatePad(cell.Location.User.Login, tw))
			}
		}
		if selected {
			barColor, barChar = cursorColor, "▸"
			if cell.Location != nil {
				content = cursorStyle.Render(truncatePad(cell.Location.User.Login, tw))
			} else {
				content = cursorStyle.Render(truncatePad(host, tw))
			}
		}
		return lipgloss.NewStyle().Foreground(barColor).Render(barChar) + content
	}

	padX := 1
	if layout.Density == tuiDensityCompact {
		padX = 0
	}
	innerW := maxInt(layout.CellWidth-2, 4)
	tw := maxInt(innerW-padX*2, 2)

	border := lipgloss.RoundedBorder()
	borderColor := emptyColor
	hLine := muted.Render(truncatePad(host, tw))
	lLine := muted.Render(truncatePad("·", tw))
	eLine := muted.Render(truncatePad("", tw))

	if cell.Location != nil {
		borderColor = occColor
		if isMe {
			borderColor = meColor
			lLine = meStyle.Render(truncatePad("★ "+cell.Location.User.Login, tw))
		} else {
			lLine = bold.Render(truncatePad(cell.Location.User.Login, tw))
		}
		if layout.Density == tuiDensityNormal {
			if !cell.Location.BeginAt.IsZero() {
				age := formatDurationHM(now.Sub(cell.Location.BeginAt))
				if len(host)+1+len(age) <= tw {
					hLine = muted.Render(host + strings.Repeat(" ", tw-len(host)-len(age)) + age)
				}
			}
			dn := strings.TrimSpace(cell.Location.User.DisplayName)
			if dn == "" {
				dn = "online"
			}
			eLine = muted.Render(truncatePad(dn, tw))
		}
	}
	if selected {
		border = lipgloss.ThickBorder()
		borderColor = cursorColor
		if cell.Location == nil {
			hLine = cursorStyle.Render(truncatePad(host, tw))
		}
	}

	box := lipgloss.NewStyle().Border(border).BorderForeground(borderColor).Width(innerW).Padding(0, padX)
	if layout.Density == tuiDensityNormal {
		return box.Render(hLine + "\n" + lLine + "\n" + eLine)
	}
	return box.Render(hLine + "\n" + lLine)
}
