package main

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxDuration = 366 * 24 * time.Hour

// Uzbek words and English short units are both accepted. Longer alternatives
// come first so "daqiqa" isn't read as "d".
var durRe = regexp.MustCompile(`(\d+)\s*(hafta|kun|soat|daqiqa|daq|min|w|d|h|m)`)

var durUnits = map[string]time.Duration{
	"hafta": 7 * 24 * time.Hour, "w": 7 * 24 * time.Hour,
	"kun": 24 * time.Hour, "d": 24 * time.Hour,
	"soat": time.Hour, "h": time.Hour,
	"daqiqa": time.Minute, "daq": time.Minute, "min": time.Minute, "m": time.Minute,
}

// isFiller reports whether the text between two duration parts can be ignored
// ("2 soat 30 daqiqa", "2 soat, 30 daqiqa", "2 soat va 30 daqiqa").
func isFiller(s string) bool {
	s = strings.Trim(s, " ,")
	return s == "" || s == "va"
}

// parseDuration accepts e.g. "45 daqiqa", "2 soat 30 daqiqa", "3 kun", "1 hafta", "2h30m", "1d".
func parseDuration(s string) (time.Duration, error) {
	errBad := errors.New("45 daqiqa, 2 soat 30 daqiqa, 3 kun yoki 1 hafta kabi formatda yozing")
	s = strings.ToLower(strings.TrimSpace(s))
	matches := durRe.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return 0, errBad
	}
	var total time.Duration
	pos := 0
	for i, m := range matches {
		gap := s[pos:m[0]]
		if (i == 0 && strings.TrimSpace(gap) != "") || (i > 0 && !isFiller(gap)) {
			return 0, errBad
		}
		n, err := strconv.Atoi(s[m[2]:m[3]])
		if err != nil || n > 1_000_000 {
			return 0, errBad
		}
		total += time.Duration(n) * durUnits[s[m[4]:m[5]]]
		if total > maxDuration {
			return 0, errors.New("juda uzoq muddat (eng koʻpi 1 yil)")
		}
		pos = m[1]
	}
	if strings.TrimSpace(s[pos:]) != "" {
		return 0, errBad
	}
	if total < time.Minute {
		return 0, errors.New("eng kami 1 daqiqa boʻlishi kerak")
	}
	return total, nil
}

var dayWords = map[string]int{
	"bugun": 0, "ertaga": 1, "indinga": 2,
	"today": 0, "tomorrow": 1,
}

// parseDateTime parses a user-entered date/time in loc. Accepted forms:
//
//	2026-12-01 09:00 | 01.12.2026 09:00 | 01.12 09:00 | bugun 09:00 | ertaga 09:00 | indinga 09:00 | 09:00
//
// A bare time that already passed today means tomorrow; a date without a year
// that already passed this year means next year.
func parseDateTime(s string, loc *time.Location, now time.Time) (time.Time, error) {
	s = strings.Join(strings.Fields(strings.ToLower(s)), " ")
	now = now.In(loc)
	errBad := errors.New("tushunmadim. Misollar: 18:30, ertaga 09:00, 25.12 10:00, 2026-12-25 10:00")
	errPast := errors.New("bu vaqt allaqachon oʻtib ketgan")

	for _, layout := range []string{"2006-01-02 15:04", "02.01.2006 15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			if !t.After(now) {
				return time.Time{}, errPast
			}
			return t, nil
		}
	}

	if t, err := time.ParseInLocation("02.01 15:04", s, loc); err == nil {
		t = time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
		if !t.After(now) {
			t = t.AddDate(1, 0, 0)
		}
		return t, nil
	}

	dayOffset, explicitDay := 0, false
	if word, rest, ok := strings.Cut(s, " "); ok {
		if off, known := dayWords[word]; known {
			s, dayOffset, explicitDay = rest, off, true
		}
	}
	clock, err := time.Parse("15:04", s)
	if err != nil {
		return time.Time{}, errBad
	}
	t := time.Date(now.Year(), now.Month(), now.Day()+dayOffset, clock.Hour(), clock.Minute(), 0, 0, loc)
	if !t.After(now) {
		if explicitDay {
			return time.Time{}, errPast
		}
		t = t.AddDate(0, 0, 1)
	}
	return t, nil
}
