// Package cron ports the parts of dragonmantank/cron-expression (v3) that
// Pterodactyl uses for schedules: validating an expression and finding its
// next run date with the same field-by-field search.
package cron

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	minute = iota
	hour
	day
	month
	weekday
)

// ErrImpossible is the library's "Impossible CRON expression".
var ErrImpossible = errors.New("impossible CRON expression")

type field struct {
	start, end int
	literals   map[string]int
}

var fields = [5]field{
	{0, 59, nil},
	{0, 23, nil},
	{1, 31, nil},
	{1, 12, map[string]int{"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4, "MAY": 5, "JUN": 6, "JUL": 7, "AUG": 8, "SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12}},
	{0, 7, map[string]int{"MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6, "SUN": 7}},
}

func (f field) convert(v string) string {
	if n, ok := f.literals[strings.ToUpper(v)]; ok {
		return strconv.Itoa(n)
	}
	return v
}

// isNumeric is PHP's is_numeric for the strings cron fields hold.
func isNumeric(s string) bool {
	t := strings.TrimLeft(s, " \t\n\r\v\f")
	if t == "" {
		return false
	}
	_, err := strconv.ParseFloat(strings.TrimRight(t, " \t\n\r\v\f"), 64)
	if err != nil || strings.ContainsAny(t, "xXpP_") || strings.EqualFold(t, "inf") || strings.EqualFold(t, "nan") || strings.HasPrefix(strings.ToLower(t), "+inf") || strings.HasPrefix(strings.ToLower(t), "-inf") {
		return false
	}
	return true
}

// phpInt is (int) on a numeric-ish string.
func phpInt(s string) int {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || (end == 0 && (s[end] == '-' || s[end] == '+'))) {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

func validInt(s string) bool {
	// filter_var(FILTER_VALIDATE_INT) and truthy.
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	if t[0] == '+' || t[0] == '-' {
		t = t[1:]
	}
	if t == "" || (len(t) > 1 && t[0] == '0') {
		return false
	}
	for _, c := range t {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil && n != 0
}

func (f field) validateBasic(value string) bool {
	value = f.convert(value)
	if value == "*" {
		return true
	}
	if strings.Contains(value, ",") {
		for _, item := range strings.Split(value, ",") {
			if !f.validateBasic(item) {
				return false
			}
		}
		return true
	}
	if strings.Contains(value, "/") {
		parts := strings.Split(value, "/")
		if len(parts) != 2 {
			// PHP's list() assignment ignores extra parts.
			parts = parts[:2]
		}
		if isNumeric(parts[0]) {
			return false
		}
		return f.validateBasic(parts[0]) && validInt(parts[1])
	}
	if strings.Contains(value, "-") {
		if strings.Count(value, "-") > 1 {
			return false
		}
		chunks := strings.Split(value, "-")
		chunks[0], chunks[1] = f.convert(chunks[0]), f.convert(chunks[1])
		if chunks[0] == "*" || chunks[1] == "*" {
			return false
		}
		return f.validateBasic(chunks[0]) && f.validateBasic(chunks[1])
	}
	if !isNumeric(value) || strings.Contains(value, ".") {
		return false
	}
	n := phpInt(value)
	return n >= f.start && n <= f.end
}

func validate(pos int, value string) bool {
	f := fields[pos]
	basic := f.validateBasic(value)
	switch pos {
	case day:
		if strings.Contains(value, ",") && (strings.Contains(value, "W") || strings.Contains(value, "L")) {
			return false
		}
		if !basic {
			if value == "?" || value == "L" {
				return true
			}
			if strings.HasSuffix(value, "W") {
				return validate(day, strings.TrimSuffix(value, "W"))
			}
			return false
		}
	case weekday:
		if !basic {
			if value == "?" {
				return true
			}
			if strings.Contains(value, "#") {
				chunks := strings.Split(value, "#")
				c0 := f.convert(chunks[0])
				if f.validateBasic(c0) && isNumeric(chunks[1]) && phpInt(chunks[1]) >= 1 && phpInt(chunks[1]) <= 5 && float64(phpInt(chunks[1])) == mustFloat(chunks[1]) {
					return true
				}
			}
			if strings.HasSuffix(value, "L") {
				return validate(weekday, strings.TrimSuffix(value, "L"))
			}
			return false
		}
	}
	return basic
}

func mustFloat(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

// Expression is a parsed five field cron expression.
type Expression struct {
	parts []string
}

var aliases = map[string]string{
	"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *",
	"@weekly": "0 0 * * 0", "@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
}

// Parse validates an expression like `new CronExpression($expr)`.
func Parse(expr string) (*Expression, error) {
	if a, ok := aliases[strings.ToLower(expr)]; ok {
		expr = a
	}
	split := strings.Fields(expr)
	invalid := fmt.Errorf("%s is not a valid CRON expression", expr)
	if len(split) < 5 || split[0] == "?" || split[1] == "?" || split[3] == "?" || (split[2] == "?" && split[4] == "?") {
		return nil, invalid
	}
	if len(split) > 5 {
		return nil, fmt.Errorf("%d is not a valid position", 6)
	}
	for i, p := range split {
		if !validate(i, p) {
			return nil, fmt.Errorf("Invalid CRON field value %s at position %d", p, i)
		}
	}
	return &Expression{parts: split}, nil
}

// Next returns the next run date after now (getNextRunDate()).
func Next(minuteF, hourF, dayOfMonth, monthF, dayOfWeek string, now time.Time) (time.Time, error) {
	e, err := Parse(strings.Join([]string{minuteF, hourF, dayOfMonth, monthF, dayOfWeek}, " "))
	if err != nil {
		return time.Time{}, err
	}
	return e.Next(now)
}

// Next is getRunDate($now, 0, false, false).
func (e *Expression) Next(now time.Time) (t time.Time, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return e.next(now)
}

func (e *Expression) next(now time.Time) (time.Time, error) {
	current := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), 0, 0, now.Location())
	if e.parts[day] != "*" && e.parts[weekday] != "*" {
		dom, err := Parse(fmt.Sprintf("%s %s %s %s *", e.parts[0], e.parts[1], e.parts[2], e.parts[3]))
		if err != nil {
			return time.Time{}, err
		}
		dow, err := Parse(fmt.Sprintf("%s %s * %s %s", e.parts[0], e.parts[1], e.parts[3], e.parts[4]))
		if err != nil {
			return time.Time{}, err
		}
		var combined []time.Time
		if e.parts[day] != "?" {
			if t, err := dom.next(now); err == nil {
				combined = append(combined, t)
			} else if !errors.Is(err, ErrImpossible) {
				return time.Time{}, err
			}
		}
		if e.parts[weekday] != "?" {
			if t, err := dow.next(now); err == nil {
				combined = append(combined, t)
			} else if !errors.Is(err, ErrImpossible) {
				return time.Time{}, err
			}
		}
		if len(combined) == 0 {
			return time.Time{}, errors.New("undefined array key 0")
		}
		sort.Slice(combined, func(i, j int) bool { return combined[i].Before(combined[j]) })
		return combined[0], nil
	}

	order := []int{month, day, weekday, hour, minute}
	run := current
	for i := 0; i < 1000; i++ {
		ok := true
		for _, pos := range order {
			part := e.parts[pos]
			if part == "*" {
				continue
			}
			satisfied := false
			if !strings.Contains(part, ",") {
				s, err := satisfiedBy(pos, run, part)
				if err != nil {
					return time.Time{}, err
				}
				satisfied = s
			} else {
				for _, lp := range strings.Split(part, ",") {
					s, err := satisfiedBy(pos, run, strings.TrimSpace(lp))
					if err != nil {
						return time.Time{}, err
					}
					if s {
						satisfied = true
						break
					}
				}
			}
			if !satisfied {
				run = increment(pos, run, part)
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if run.Equal(current) {
			mp := e.parts[minute]
			if mp == "*" {
				run = increment(minute, run, "")
			} else {
				run = increment(minute, run, mp)
			}
			continue
		}
		return run, nil
	}
	return time.Time{}, ErrImpossible
}

// isSatisfied is AbstractField::isSatisfied.
func (f field) isSatisfied(v int, value string) (bool, error) {
	if strings.Contains(value, "/") {
		return f.inIncrements(v, value)
	}
	if strings.Contains(value, "-") {
		parts := strings.SplitN(value, "-", 2)
		lo, hi := f.convert(strings.TrimSpace(parts[0])), f.convert(strings.TrimSpace(parts[1]))
		return float64(v) >= mustFloat(lo) && float64(v) <= mustFloat(hi), nil
	}
	return value == "*" || v == phpInt(value), nil
}

func (f field) inIncrements(v int, value string) (bool, error) {
	chunks := strings.SplitN(value, "/", 2)
	rng := strings.TrimSpace(chunks[0])
	step := ""
	if len(chunks) > 1 {
		step = strings.TrimSpace(chunks[1])
	}
	if step == "" || step == "0" {
		return false, nil
	}
	if rng == "*" {
		rng = fmt.Sprintf("%d-%d", f.start, f.end)
	}
	rc := strings.SplitN(rng, "-", 2)
	start := phpInt(rc[0])
	end := start
	if len(rc) > 1 {
		end = phpInt(rc[1])
	}
	if start < f.start || start > f.end || start > end {
		panic("Invalid range start requested")
	}
	if end < f.start || end > f.end || end < start {
		panic("Invalid range end requested")
	}
	st := phpInt(step)
	var values []int
	switch {
	case st > f.end:
		values = []int{f.start + st%(f.end-f.start+1)}
	case st > end-start:
		values = []int{start}
	default:
		for i := start; i <= end; i += st {
			values = append(values, i)
		}
	}
	return slices.Contains(values, v), nil
}

func (f field) rangeFor(expr string, max int) []int {
	expr = f.convert(expr)
	if strings.Contains(expr, ",") {
		var out []int
		for _, r := range strings.Split(expr, ",") {
			out = append(out, f.rangeFor(r, f.end)...)
		}
		return out
	}
	if strings.Contains(expr, "-") || strings.Contains(expr, "/") {
		var offset, to string
		step := 1
		if !strings.Contains(expr, "/") {
			p := strings.Split(expr, "-")
			offset, to = f.convert(p[0]), f.convert(p[1])
		} else {
			r := strings.SplitN(expr, "/", 2)
			step = phpInt(strings.TrimSpace(r[1]))
			rr := strings.SplitN(strings.TrimSpace(r[0]), "-", 2)
			offset = rr[0]
			to = strconv.Itoa(max)
			if len(rr) > 1 {
				to = rr[1]
			}
		}
		if offset == "*" {
			offset = strconv.Itoa(f.start)
		}
		var values []int
		if step >= f.end {
			values = []int{f.start + step%(f.end-f.start+1)}
		} else {
			if step <= 0 {
				step = 1
			}
			for i := phpInt(offset); i <= phpInt(to); i += step {
				values = append(values, i)
			}
		}
		sort.Ints(values)
		return values
	}
	return []int{phpInt(expr)}
}

func daysIn(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
}

// isoWeekday is format('N'): Monday 1 to Sunday 7.
func isoWeekday(t time.Time) int {
	if t.Weekday() == time.Sunday {
		return 7
	}
	return int(t.Weekday())
}

func satisfiedBy(pos int, t time.Time, value string) (bool, error) {
	f := fields[pos]
	switch pos {
	case minute:
		if value == "?" {
			return true, nil
		}
		return f.isSatisfied(t.Minute(), value)
	case hour:
		return f.isSatisfied(t.Hour(), value)
	case month:
		if value == "?" {
			return true, nil
		}
		return f.isSatisfied(int(t.Month()), f.convert(value))
	case day:
		if value == "?" {
			return true, nil
		}
		if value == "L" {
			return t.Day() == daysIn(t), nil
		}
		if w := strings.Index(value, "W"); w > 0 {
			target := phpInt(value[:w])
			nearest, ok := nearestWeekday(t, target)
			if !ok {
				return false, errors.New("Unable to return nearest weekday")
			}
			return t.Day() == nearest, nil
		}
		return f.isSatisfied(t.Day(), value)
	case weekday:
		if value == "?" {
			return true, nil
		}
		value = f.convert(value)
		if l := strings.Index(value, "L"); l > 0 {
			wd := phpInt(f.convert(value[:l])) % 7
			return wd == int(t.Weekday()) && daysIn(t)-t.Day() < 7, nil
		}
		if h := strings.Index(value, "#"); h > 0 {
			parts := strings.SplitN(value, "#", 2)
			nth := phpInt(parts[1])
			wdS := parts[0]
			if wdS == "0" {
				wdS = "7"
			}
			wd := phpInt(f.convert(wdS))
			if isoWeekday(t) != wd {
				return false, nil
			}
			count, d := 0, 1
			last := daysIn(t)
			for d < last+1 {
				if isoWeekday(time.Date(t.Year(), t.Month(), d, 0, 0, 0, 0, t.Location())) == wd {
					count++
					if count >= nth {
						break
					}
				}
				d++
			}
			return t.Day() == d, nil
		}
		if strings.Contains(value, "-") {
			parts := strings.Split(value, "-")
			if parts[0] == "7" {
				parts[0] = "0"
			} else if len(parts) > 1 && parts[1] == "0" {
				parts[1] = "7"
			}
			value = strings.Join(parts, "-")
		}
		useN := false
		for _, c := range value {
			if phpInt(string(c)) == 7 {
				useN = true
			}
		}
		v := int(t.Weekday())
		if useN {
			v = isoWeekday(t)
		}
		return f.isSatisfied(v, value)
	}
	return false, nil
}

func nearestWeekday(t time.Time, target int) (int, bool) {
	last := daysIn(t)
	if target < 1 || target > last {
		// createFromFormat overflows into the next month.
		d := time.Date(t.Year(), t.Month(), target, 0, 0, 0, 0, t.Location())
		if isoWeekday(d) < 6 {
			return d.Day(), d.Month() == t.Month()
		}
		return 0, false
	}
	d := time.Date(t.Year(), t.Month(), target, 0, 0, 0, 0, t.Location())
	if isoWeekday(d) < 6 {
		return target, true
	}
	for _, i := range []int{-1, 1, -2, 2} {
		adj := target + i
		if adj > 0 && adj <= last {
			dd := time.Date(t.Year(), t.Month(), adj, 0, 0, 0, 0, t.Location())
			if isoWeekday(dd) < 6 {
				return adj, true
			}
		}
	}
	return 0, false
}

func setTime(t time.Time, h, m int) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, t.Location())
}

func increment(pos int, t time.Time, parts string) time.Time {
	switch pos {
	case month:
		return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
	case day, weekday:
		return setTime(t.AddDate(0, 0, 1), 0, 0)
	case hour:
		orig := t
		if parts == "" || parts == "*" {
			return setTimeHour(t.Add(time.Hour), orig)
		}
		var hours []int
		for _, p := range strings.Split(parts, ",") {
			hours = append(hours, fields[hour].rangeFor(p, 23)...)
		}
		cur := t.Hour()
		position := 0
		for i := 0; i < len(hours)-1; i++ {
			if cur >= hours[i] && cur < hours[i+1] {
				position = i + 1
				break
			}
		}
		target := hours[position]
		oh := t.Hour()
		if oh >= target {
			t = t.Add(time.Duration(24-oh) * time.Hour)
			oh = t.Hour()
		}
		t = t.Add(time.Duration(target-oh) * time.Hour)
		return setTimeHour(t, orig)
	case minute:
		if parts == "" {
			return t.Add(time.Minute)
		}
		list := strings.Split(parts, ",")
		// PHP's sort() compares numeric strings as numbers.
		sort.SliceStable(list, func(i, j int) bool {
			if isNumeric(list[i]) && isNumeric(list[j]) {
				return mustFloat(list[i]) < mustFloat(list[j])
			}
			return list[i] < list[j]
		})
		var minutes []int
		for _, p := range list {
			minutes = append(minutes, fields[minute].rangeFor(p, 59)...)
		}
		cur := t.Minute()
		position := 0
		for i := 0; i < len(minutes)-1; i++ {
			if cur >= minutes[i] && cur < minutes[i+1] {
				position = i + 1
				break
			}
		}
		target := minutes[position]
		om := t.Minute()
		if om >= target {
			t = t.Add(time.Duration(60-om) * time.Minute)
			om = t.Minute()
		}
		return t.Add(time.Duration(target-om) * time.Minute)
	}
	return t
}

func setTimeHour(t, orig time.Time) time.Time {
	t = setTime(t, t.Hour(), 0)
	if !t.After(orig) {
		t = t.Add(time.Hour)
	}
	return t
}
