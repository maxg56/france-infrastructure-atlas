package sncf

import (
	"fmt"
	"strconv"
	"strings"
)

// interval is a stretch of a line between two kilometre points, in km.
type interval struct{ from, to float64 }

// parseKP reads a kilometre point: "123+850" is 123.850 km, and "000-377" is
// 377 m before the origin (-0.377 km).
func parseKP(s string) (float64, error) {
	s = strings.TrimSpace(s)
	sep := strings.IndexAny(s, "+-")
	if sep <= 0 {
		return 0, fmt.Errorf("point kilométrique invalide : %q", s)
	}
	km, err1 := strconv.Atoi(s[:sep])
	m, err2 := strconv.Atoi(s[sep+1:])
	if err1 != nil || err2 != nil {
		return 0, fmt.Errorf("point kilométrique invalide : %q", s)
	}
	if s[sep] == '-' {
		return float64(km) - float64(m)/1000, nil
	}
	return float64(km) + float64(m)/1000, nil
}

func parseInterval(from, to string) (interval, error) {
	a, err := parseKP(from)
	if err != nil {
		return interval{}, err
	}
	b, err := parseKP(to)
	if err != nil {
		return interval{}, err
	}
	if a > b {
		a, b = b, a
	}
	return interval{a, b}, nil
}

func (i interval) length() float64 { return i.to - i.from }

// overlap is the length shared by two intervals; a zero-length interval
// inside the other counts as a tiny overlap so it can still be matched.
func (i interval) overlap(o interval) float64 {
	lo, hi := max(i.from, o.from), min(i.to, o.to)
	switch {
	case hi > lo:
		return hi - lo
	case hi == lo && (i.length() == 0 || o.length() == 0):
		return 1e-9
	default:
		return 0
	}
}

// segment is a valued stretch of a line from one of the SNCF datasets.
type segment struct {
	line  string
	span  interval
	value string
}

// segmentIndex finds, for a stretch of line, the value covering most of it.
type segmentIndex map[string][]segment

func newIndex(segs []segment) segmentIndex {
	idx := segmentIndex{}
	for _, s := range segs {
		if s.value == "" {
			continue
		}
		idx[s.line] = append(idx[s.line], s)
	}
	return idx
}

// minShare is the part of a section a value must cover to describe it.
const minShare = 0.5

// majority returns the value whose segments overlap span the most, provided
// it covers at least half of it; otherwise "".
func (idx segmentIndex) majority(line string, span interval) string {
	byValue := map[string]float64{}
	for _, s := range idx[line] {
		if o := s.span.overlap(span); o > 0 {
			byValue[s.value] += o
		}
	}
	best, bestLen := "", 0.0
	for v, l := range byValue {
		if l > bestLen || (l == bestLen && v < best) {
			best, bestLen = v, l
		}
	}
	if span.length() == 0 || bestLen/span.length() >= minShare {
		return best
	}
	return ""
}

// any returns a value of the line regardless of position (e.g. its name).
func (idx segmentIndex) any(line string) string {
	for _, s := range idx[line] {
		if s.value != "" {
			return s.value
		}
	}
	return ""
}
