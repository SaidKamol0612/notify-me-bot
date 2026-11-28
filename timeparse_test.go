package main

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	ok := map[string]time.Duration{
		"45m":                 45 * time.Minute,
		"2h30m":               150 * time.Minute,
		"2h 30m":              150 * time.Minute,
		"1d":                  24 * time.Hour,
		"1w 2d":               9 * 24 * time.Hour,
		" 10M ":               10 * time.Minute,
		"45 daqiqa":           45 * time.Minute,
		"10 daq":              10 * time.Minute,
		"2 soat 30 daqiqa":    150 * time.Minute,
		"2 soat va 30 daqiqa": 150 * time.Minute,
		"2 soat, 30 daqiqa":   150 * time.Minute,
		"3 kun":               72 * time.Hour,
		"1 Hafta":             7 * 24 * time.Hour,
	}
	for in, want := range ok {
		got, err := parseDuration(in)
		if err != nil || got != want {
			t.Errorf("parseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "10", "10x", "0m", "5m later", "2y", "400d", "va 5 daqiqa", "5 soat x 2 daqiqa"} {
		if _, err := parseDuration(in); err == nil {
			t.Errorf("parseDuration(%q) expected error", in)
		}
	}
}

func TestParseDateTime(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Tashkent")
	now := time.Date(2026, 11, 29, 14, 0, 0, 0, loc)
	cases := map[string]time.Time{
		"18:30":            time.Date(2026, 11, 29, 18, 30, 0, 0, loc),
		"09:00":            time.Date(2026, 11, 30, 9, 0, 0, 0, loc), // passed -> tomorrow
		"tomorrow 09:00":   time.Date(2026, 11, 30, 9, 0, 0, 0, loc),
		"Today 15:00":      time.Date(2026, 11, 29, 15, 0, 0, 0, loc),
		"bugun 15:00":      time.Date(2026, 11, 29, 15, 0, 0, 0, loc),
		"Ertaga 09:00":     time.Date(2026, 11, 30, 9, 0, 0, 0, loc),
		"indinga 09:00":    time.Date(2026, 12, 1, 9, 0, 0, 0, loc),
		"25.12 10:00":      time.Date(2026, 12, 25, 10, 0, 0, 0, loc),
		"01.01 10:00":      time.Date(2027, 1, 1, 10, 0, 0, 0, loc),
		"2026-12-25 10:00": time.Date(2026, 12, 25, 10, 0, 0, 0, loc),
		"25.12.2026 10:00": time.Date(2026, 12, 25, 10, 0, 0, 0, loc),
	}
	for in, want := range cases {
		got, err := parseDateTime(in, loc, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("parseDateTime(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"today 09:00", "bugun 09:00", "kecha 09:00", "2025-01-01 10:00", "25:00", "next friday"} {
		if _, err := parseDateTime(in, loc, now); err == nil {
			t.Errorf("parseDateTime(%q) expected error", in)
		}
	}
}

func TestReminderNext(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	start := time.Date(2026, 10, 24, 9, 0, 0, 0, loc) // DST ends on Oct 25
	r := &Reminder{NextAt: start, Repeat: RepeatDaily, TZ: "Europe/Berlin"}

	next, ok := r.Next(start)
	if !ok || !next.Equal(time.Date(2026, 10, 25, 9, 0, 0, 0, loc)) {
		t.Errorf("daily across DST: got %v", next)
	}

	// Bot was offline for 3 days: skip missed occurrences.
	next, _ = r.Next(time.Date(2026, 10, 27, 9, 1, 0, 0, loc))
	if !next.Equal(time.Date(2026, 10, 28, 9, 0, 0, 0, loc)) {
		t.Errorf("daily catch-up: got %v", next)
	}

	r = &Reminder{NextAt: start, Repeat: RepeatInterval, IntervalSec: 7200, TZ: "Europe/Berlin"}
	next, _ = r.Next(start.Add(5 * time.Hour))
	if !next.Equal(start.Add(6 * time.Hour)) {
		t.Errorf("interval catch-up: got %v", next)
	}

	r = &Reminder{NextAt: start}
	if _, ok := r.Next(start); ok {
		t.Error("one-time reminder should not repeat")
	}
}

func TestFormatUz(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Tashkent")
	got := formatTime(time.Date(2026, 12, 1, 9, 5, 0, 0, loc), loc)
	if got != "1-dekabr 2026 (seshanba), 09:05" {
		t.Errorf("formatTime = %q", got)
	}
	if got := formatDuration(26*time.Hour + 30*time.Minute); got != "1 kun 2 soat 30 daqiqa" {
		t.Errorf("formatDuration = %q", got)
	}
}
