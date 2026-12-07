package resource

import (
	"cmp"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// Visible returns the indexes into rows in the order the table shows them:
// the rows query matches (Filter), sorted by the column order names. Column
// is a column title, as the columns carry no other identity; an empty or
// unknown one leaves the matched rows in their order. Cells are display
// strings, so the compare is heuristic: two numbers (with %, comma
// grouping, or a Kubernetes quantity suffix) compare numerically, two ages
// ("45h", "2d3h") chronologically, everything else as case-insensitive
// text; mixed kinds compare textually. Ties break by namespace, then name,
// then the row's place, so the order is total and stable.
func Visible(columns []string, rows []Row, query string, order ui.SortOrder) []int {
	shown := Filter(rows, query)
	col := indexOf(columns, order.Column)
	if order.Column == "" || col < 0 {
		return shown
	}
	ns, name := indexOf(columns, "Namespace"), indexOf(columns, "Name")
	cellAt := func(row Row, i int) string {
		if i >= 0 && i < len(row.Cells) {
			return row.Cells[i]
		}
		return ""
	}
	nameOf := func(row Row) string {
		if name >= 0 {
			return cellAt(row, name)
		}
		return row.Name
	}
	neutral := func(value string) bool {
		value = strings.TrimSpace(value)
		return value == "" || value == dash || value == "<none>" || value == "<unset>"
	}
	// The column's type is the column's, not the pair's: numeric when
	// every value present reads as a quantity, age when every one reads
	// as an age (first, for the age columns, as "5m" reads both ways),
	// text when the values are mixed — a column of text with one number
	// in it orders as text, so the order stays honest.
	numeric, ages, any := true, true, false
	for _, row := range rows {
		value := cellAt(row, col)
		if neutral(value) {
			continue
		}
		any = true
		if _, ok := parseQuantity(value); !ok {
			numeric = false
		}
		if _, ok := parseAge(value); !ok {
			ages = false
		}
	}
	mode := sortText
	switch {
	case isAge(order.Column) && ages && any:
		mode = sortAge
	case numeric && any:
		mode = sortNumeric
	case ages && any:
		mode = sortAge
	}
	// Parse once per row, not per comparison.
	type keys struct {
		text      string
		num       float64
		dur       time.Duration
		empty     bool
		namespace string
		name      string
	}
	keysOf := make([]keys, len(rows))
	for i, row := range rows {
		value := cellAt(row, col)
		k := keys{namespace: cellAt(row, ns), name: nameOf(row), empty: neutral(value)}
		switch mode {
		case sortNumeric:
			k.num, _ = parseQuantity(value)
		case sortAge:
			k.dur, _ = parseAge(value)
		default:
			k.text = strings.ToLower(value)
		}
		keysOf[i] = k
	}
	sort.SliceStable(shown, func(i, j int) bool {
		a, b := keysOf[shown[i]], keysOf[shown[j]]
		c := 0
		// An empty value sorts after a present one in either direction,
		// as the inspect boards' unknowns do.
		if a.empty != b.empty && mode != sortText {
			if a.empty {
				return false
			}
			return true
		}
		switch mode {
		case sortNumeric:
			c = cmp.Compare(a.num, b.num)
		case sortAge:
			c = cmp.Compare(a.dur, b.dur)
		default:
			c = strings.Compare(a.text, b.text)
		}
		if order.Descending {
			c = -c
		}
		if c != 0 {
			return c < 0
		}
		if c := strings.Compare(a.namespace, b.namespace); c != 0 {
			return c < 0
		}
		return a.name < b.name
	})
	return shown
}

// The column types Visible sorts by.
const (
	sortText = iota
	sortNumeric
	sortAge
)

func indexOf(items []string, item string) int {
	for i, v := range items {
		if v == item {
			return i
		}
	}
	return -1
}

// quantityUnits are the suffixes parseQuantity reads: the binary ones
// (Ki, Mi, …) first, as they share their second letter with no decimal
// one, then the unambiguous decimal and sub-milli ones.
var quantityUnits = []struct {
	suffix string
	mult   float64
}{
	{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"Pi", 1 << 50}, {"Ei", 1 << 60},
	{"n", 1e-9}, {"u", 1e-6}, {"m", 1e-3}, {"k", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"P", 1e15}, {"E", 1e18},
}

// parseQuantity reads a display number: plain digits with optional comma
// grouping, a trailing %, or a Kubernetes quantity suffix (quantityUnits).
// Anything else, a name, an IP, a port list, is not a quantity.
func parseQuantity(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == dash {
		return 0, false
	}
	s = strings.TrimSuffix(s, "%")
	mult := 1.0
	for _, unit := range quantityUnits {
		if strings.HasSuffix(s, unit.suffix) && len(s) > len(unit.suffix) {
			s = strings.TrimSuffix(s, unit.suffix)
			mult = unit.mult
			break
		}
	}
	if strings.Contains(s, ",") {
		if !groupedNumber.MatchString(s) {
			return 0, false
		}
		s = strings.ReplaceAll(s, ",", "")
	}
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f * mult, true
}

// groupedNumber matches a comma-grouped number: "1,024", "-1,024.5".
// "1,2" or "12,34" are lists, not numbers.
var groupedNumber = regexp.MustCompile(`^[-+]?\d{1,3}(,\d{3})+(\.\d+)?$`)

// parseAge reads a kubectl age or duration ("45h", "2d3h", "5m30s", "3y",
// "0s") as a duration. The units are ageUnits'; anything else — a trailing
// number without one, an unknown unit — is not an age.
func parseAge(value string) (time.Duration, bool) {
	value = strings.TrimSuffix(strings.TrimSpace(value), " ago")
	var total time.Duration
	num := 0
	digits := false
	for _, r := range value {
		switch {
		case unicode.IsDigit(r):
			num = num*10 + int(r-'0')
			digits = true
		case digits:
			unit, ok := ageUnits[r]
			if !ok {
				return 0, false
			}
			total += time.Duration(num) * unit
			num, digits = 0, false
		default:
			return 0, false
		}
	}
	if digits || total == 0 && value != "0s" {
		return 0, false
	}
	return total, true
}
