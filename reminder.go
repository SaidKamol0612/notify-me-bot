package main

import (
	"fmt"
	"strings"
	"time"
)

type Repeat string

const (
	RepeatNone     Repeat = ""
	RepeatDaily    Repeat = "daily"
	RepeatWeekly   Repeat = "weekly"
	RepeatInterval Repeat = "interval"
)

type Reminder struct {
	ID          int64     `json:"id"`
	ChatID      int64     `json:"chat_id"`
	Text        string    `json:"text"`
	NextAt      time.Time `json:"next_at"`
	Repeat      Repeat    `json:"repeat,omitempty"`
	IntervalSec int64     `json:"interval_sec,omitempty"`
	TZ          string    `json:"tz"`
	CreatedAt   time.Time `json:"created_at"`
}

func (r *Reminder) Location() *time.Location {
	if loc, err := time.LoadLocation(r.TZ); err == nil {
		return loc
	}
	return time.UTC
}

// Next returns the first occurrence strictly after `after`, skipping any
// occurrences missed while the bot was offline. ok=false for one-time reminders.
func (r *Reminder) Next(after time.Time) (time.Time, bool) {
	t := r.NextAt.In(r.Location())
	switch r.Repeat {
	case RepeatDaily, RepeatWeekly:
		days := 1
		if r.Repeat == RepeatWeekly {
			days = 7
		}
		for !t.After(after) {
			t = t.AddDate(0, 0, days) // AddDate keeps wall-clock time across DST
		}
		return t, true
	case RepeatInterval:
		d := time.Duration(r.IntervalSec) * time.Second
		if d <= 0 {
			return time.Time{}, false
		}
		if !t.After(after) {
			n := after.Sub(t)/d + 1
			t = t.Add(n * d)
		}
		return t, true
	default:
		return time.Time{}, false
	}
}

func (r *Reminder) RepeatLabel() string {
	switch r.Repeat {
	case RepeatDaily:
		return "har kuni"
	case RepeatWeekly:
		return "har hafta"
	case RepeatInterval:
		return "har " + formatDuration(time.Duration(r.IntervalSec)*time.Second)
	default:
		return "bir marta"
	}
}

var (
	uzWeekdays = [...]string{"yakshanba", "dushanba", "seshanba", "chorshanba", "payshanba", "juma", "shanba"}
	uzMonths   = [...]string{"yanvar", "fevral", "mart", "aprel", "may", "iyun", "iyul", "avgust", "sentabr", "oktabr", "noyabr", "dekabr"}
)

// formatTime renders e.g. "1-dekabr 2026 (dushanba), 09:00".
func formatTime(t time.Time, loc *time.Location) string {
	t = t.In(loc)
	return fmt.Sprintf("%d-%s %d (%s), %s",
		t.Day(), uzMonths[t.Month()-1], t.Year(), uzWeekdays[t.Weekday()], t.Format("15:04"))
}

// formatDuration renders durations like "1 kun 2 soat 30 daqiqa".
func formatDuration(d time.Duration) string {
	d = d.Round(time.Minute)
	if d < time.Minute {
		return "1 daqiqadan kam"
	}
	days := d / (24 * time.Hour)
	d -= days * 24 * time.Hour
	hours := d / time.Hour
	d -= hours * time.Hour
	mins := d / time.Minute
	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%d kun", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%d soat", hours))
	}
	if mins > 0 {
		parts = append(parts, fmt.Sprintf("%d daqiqa", mins))
	}
	return strings.Join(parts, " ")
}
