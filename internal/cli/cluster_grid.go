package cli

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/emreakdik/42-cli/internal/api"
)

const fallbackClusterName = "other"

var (
	// Matches standard 3-part 42 workstation hostnames such as c1r2s3, k1m2s3, k0r1p10, k1r0p1, paul-f4Ar1s2.
	hostThreePartRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9-]*?[0-9]+[a-zA-Z]?)([a-zA-Z])([0-9]+)([a-zA-Z])([0-9]+)$`)
	// Matches 2-part workstation hostnames without a row segment such as c1s5, k0_p4, k1_p1, k2-p4.
	hostTwoPartRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9-]*?[0-9]+)([_-]?)([a-zA-Z])([0-9]+)$`)
)

// parsedHost holds the structured cluster, row, and seat coordinates extracted from a 42 host name.
type parsedHost struct {
	Raw        string
	Cluster    string
	RowPrefix  string
	Row        int
	SeatPrefix string
	Seat       int
	Separator  string // "_" or "-" for rowless separated posts like k0_p4
	Structured bool
}

// clusterSeat represents a single desk cell in a cluster grid.
type clusterSeat struct {
	Host     string
	Row      int
	Seat     int
	Location *api.Location // nil when the seat is currently empty
}

// clusterGrid represents one cluster's full dynamic layout (MinRow..MaxRowNum x 1..MaxSeat).
type clusterGrid struct {
	Name        string
	RowPrefix   string
	SeatPrefix  string
	MinRow      int
	MaxRow      int // number of rows in Seats
	MaxSeat     int
	ActiveCount int
	Seats       [][]clusterSeat // [rowIdx][seatIdx], rowIdx 0 corresponds to MinRow
}

// parseHost parses a 42 workstation hostname (stripping any FQDN domain suffix) into cluster/row/seat.
func parseHost(raw string) parsedHost {
	host := strings.TrimSpace(raw)
	if dot := strings.IndexByte(host, '.'); dot > 0 {
		host = host[:dot]
	}
	if host == "" {
		return parsedHost{Raw: "", Cluster: fallbackClusterName}
	}

	if m := hostThreePartRe.FindStringSubmatch(host); len(m) == 6 {
		row, errR := strconv.Atoi(m[3])
		seat, errS := strconv.Atoi(m[5])
		if errR == nil && errS == nil && row >= 0 && seat > 0 {
			return parsedHost{
				Raw:        host,
				Cluster:    m[1],
				RowPrefix:  m[2],
				Row:        row,
				SeatPrefix: m[4],
				Seat:       seat,
				Structured: true,
			}
		}
	}

	if m := hostTwoPartRe.FindStringSubmatch(host); len(m) == 5 {
		seat, errS := strconv.Atoi(m[4])
		if errS == nil && seat > 0 {
			sep := m[2]
			row := 1
			if sep != "" {
				// Separated rowless seats (e.g. k0_p4 at 42 Mulhouse) live on row 0
				// so they belong to cluster k0 without colliding with k0r1p4.
				row = 0
			}
			return parsedHost{
				Raw:        host,
				Cluster:    m[1],
				RowPrefix:  "",
				Row:        row,
				SeatPrefix: m[3],
				Seat:       seat,
				Separator:  sep,
				Structured: true,
			}
		}
	}

	return parsedHost{
		Raw:        host,
		Cluster:    fallbackClusterName,
		Structured: false,
	}
}

// buildClusterGrids groups active locations into naturally-sorted dynamic cluster grids.
func buildClusterGrids(locations []api.Location) []clusterGrid {
	return buildClusterGridsWithHosts(locations, nil)
}

// buildClusterGridsWithHosts seeds cluster dimensions from recently seen structured hostnames
// (without adding offline unstructured hosts to fallback "other") and populates active sessions.
func buildClusterGridsWithHosts(locations []api.Location, knownHosts []string) []clusterGrid {
	type coord struct {
		row  int
		seat int
	}
	type clusterAcc struct {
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

	accs := make(map[string]*clusterAcc)
	getAcc := func(name string) *clusterAcc {
		key := strings.ToLower(name)
		acc, ok := accs[key]
		if !ok {
			acc = &clusterAcc{
				name:    name,
				byCoord: make(map[coord]api.Location),
			}
			accs[key] = acc
		}
		return acc
	}

	for _, raw := range knownHosts {
		p := parseHost(raw)
		if !p.Structured {
			continue
		}
		acc := getAcc(p.Cluster)
		if acc.rowPrefix == "" && p.RowPrefix != "" {
			acc.rowPrefix = p.RowPrefix
		}
		if acc.seatPrefix == "" && p.SeatPrefix != "" {
			acc.seatPrefix = p.SeatPrefix
		}
		if p.Row == 0 {
			acc.hasRowZero = true
			if p.Separator != "" && acc.row0Sep == "" {
				acc.row0Sep = p.Separator
			}
		}
		if p.Row > acc.maxRowNum {
			acc.maxRowNum = p.Row
		}
		if p.Seat > acc.maxSeat {
			acc.maxSeat = p.Seat
		}
	}

	for _, loc := range locations {
		if strings.TrimSpace(loc.Host) == "" {
			continue
		}
		p := parseHost(loc.Host)
		locCopy := loc
		locCopy.Host = p.Raw

		if !p.Structured {
			acc := getAcc(fallbackClusterName)
			acc.unparsed = append(acc.unparsed, locCopy)
			continue
		}

		acc := getAcc(p.Cluster)
		if acc.rowPrefix == "" && p.RowPrefix != "" {
			acc.rowPrefix = p.RowPrefix
		}
		if acc.seatPrefix == "" && p.SeatPrefix != "" {
			acc.seatPrefix = p.SeatPrefix
		}
		if p.Row == 0 {
			acc.hasRowZero = true
			if p.Separator != "" && acc.row0Sep == "" {
				acc.row0Sep = p.Separator
			}
		}
		if p.Row > acc.maxRowNum {
			acc.maxRowNum = p.Row
		}
		if p.Seat > acc.maxSeat {
			acc.maxSeat = p.Seat
		}
		key := coord{row: p.Row, seat: p.Seat}
		if existing, exists := acc.byCoord[key]; !exists || locCopy.BeginAt.After(existing.BeginAt) {
			acc.byCoord[key] = locCopy
		}
	}

	var grids []clusterGrid
	for _, acc := range accs {
		if acc.name == fallbackClusterName && len(acc.unparsed) > 0 {
			sort.Slice(acc.unparsed, func(i, j int) bool {
				return naturalLess(acc.unparsed[i].Host, acc.unparsed[j].Host)
			})
			const cols = 6
			rows := (len(acc.unparsed) + cols - 1) / cols
			maxCols := cols
			if len(acc.unparsed) < cols {
				maxCols = len(acc.unparsed)
			}
			seats := make([][]clusterSeat, rows)
			for r := 0; r < rows; r++ {
				seats[r] = make([]clusterSeat, maxCols)
				for s := 0; s < maxCols; s++ {
					idx := r*cols + s
					cell := clusterSeat{Row: r + 1, Seat: s + 1}
					if idx < len(acc.unparsed) {
						loc := acc.unparsed[idx]
						cell.Host = loc.Host
						cell.Location = &loc
					}
					seats[r][s] = cell
				}
			}
			grids = append(grids, clusterGrid{
				Name:        acc.name,
				MinRow:      1,
				MaxRow:      rows,
				MaxSeat:     maxCols,
				ActiveCount: len(acc.unparsed),
				Seats:       seats,
			})
			continue
		}

		if acc.maxSeat <= 0 || (!acc.hasRowZero && acc.maxRowNum <= 0) {
			continue
		}

		startRow := 1
		if acc.hasRowZero {
			startRow = 0
		}
		rowCount := acc.maxRowNum - startRow + 1
		seats := make([][]clusterSeat, rowCount)
		for ri := 0; ri < rowCount; ri++ {
			r := startRow + ri
			rowCells := make([]clusterSeat, acc.maxSeat)
			for s := 1; s <= acc.maxSeat; s++ {
				host := formatSeatHost(acc.name, acc.rowPrefix, acc.row0Sep, r, acc.seatPrefix, s)
				cell := clusterSeat{
					Host: host,
					Row:  r,
					Seat: s,
				}
				if loc, ok := acc.byCoord[coord{row: r, seat: s}]; ok {
					locCopy := loc
					cell.Host = locCopy.Host
					cell.Location = &locCopy
				}
				rowCells[s-1] = cell
			}
			seats[ri] = rowCells
		}

		grids = append(grids, clusterGrid{
			Name:        acc.name,
			RowPrefix:   acc.rowPrefix,
			SeatPrefix:  acc.seatPrefix,
			MinRow:      startRow,
			MaxRow:      rowCount,
			MaxSeat:     acc.maxSeat,
			ActiveCount: len(acc.byCoord),
			Seats:       seats,
		})
	}

	sort.Slice(grids, func(i, j int) bool {
		if grids[i].Name == fallbackClusterName {
			return false
		}
		if grids[j].Name == fallbackClusterName {
			return true
		}
		return naturalLess(grids[i].Name, grids[j].Name)
	})

	return grids
}

func formatSeatHost(cluster, rowPrefix, row0Sep string, row int, seatPrefix string, seat int) string {
	if row == 0 && row0Sep != "" {
		return fmt.Sprintf("%s%s%s%d", cluster, row0Sep, seatPrefix, seat)
	}
	if rowPrefix != "" {
		return fmt.Sprintf("%s%s%d%s%d", cluster, rowPrefix, row, seatPrefix, seat)
	}
	return fmt.Sprintf("%s%s%d", cluster, seatPrefix, seat)
}

// findUserInGrids locates a login (case-insensitive) across all cluster grids.
func findUserInGrids(grids []clusterGrid, login string) (clusterIdx, rowIdx, seatIdx int, found bool) {
	target := strings.ToLower(strings.TrimSpace(login))
	if target == "" {
		return 0, 0, 0, false
	}
	for ci, g := range grids {
		for ri, row := range g.Seats {
			for si, cell := range row {
				if cell.Location != nil && strings.ToLower(cell.Location.User.Login) == target {
					return ci, ri, si, true
				}
			}
		}
	}
	return 0, 0, 0, false
}

// naturalLess compares strings so that numeric segments sort numerically (e.g. c2 < c10).
func naturalLess(a, b string) bool {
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
