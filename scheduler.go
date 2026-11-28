package main

import (
	"context"
	"errors"
	"html"
	"log"
	"time"

	tele "gopkg.in/telebot.v3"
)

// runScheduler polls Redis every second for due reminders. Because all state
// lives in Redis, a restart simply resumes: reminders that came due while the
// bot was down are delivered on the first tick.
func (a *App) runScheduler(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		a.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *App) tick(ctx context.Context) {
	now := time.Now()
	ids, err := a.store.Due(ctx, now)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("scheduler: fetch due: %v", err)
		}
		return
	}
	for _, id := range ids {
		a.fire(ctx, id, now)
	}
}

func (a *App) fire(ctx context.Context, id int64, now time.Time) {
	r, err := a.store.Get(ctx, id)
	if err != nil {
		log.Printf("scheduler: load #%d: %v", id, err)
		return
	}
	if r == nil { // data gone, drop the orphan schedule entry
		_ = a.store.Unschedule(ctx, id)
		return
	}

	text := "🔔 <b>Eslatma</b>\n\n" + html.EscapeString(r.Text)
	if now.Sub(r.NextAt) > 2*time.Minute {
		text += "\n\n<i>Belgilangan vaqt: " + formatTime(r.NextAt, r.Location()) + " (kechikib yuborildi — bot oʻchiq edi)</i>"
	}

	// Send first, then update: a crash in between may cause a duplicate
	// notification on restart, but never a lost one.
	_, err = a.bot.Send(tele.ChatID(r.ChatID), text, tele.ModeHTML, notificationMarkup(r, a.userSnooze(ctx, r.ChatID)))
	if err != nil {
		var tgErr *tele.Error
		if errors.As(err, &tgErr) && tgErr.Code == 403 { // user blocked the bot / chat gone
			log.Printf("scheduler: #%d chat %d unreachable, deleting: %v", r.ID, r.ChatID, err)
			_ = a.store.Delete(ctx, r)
			return
		}
		log.Printf("scheduler: send #%d: %v (retrying in 30s)", r.ID, err)
		_ = a.store.Postpone(ctx, r.ID, now.Add(30*time.Second))
		return
	}

	if next, ok := r.Next(now); ok {
		r.NextAt = next
		err = a.store.Save(ctx, r)
	} else {
		err = a.store.Archive(ctx, r)
	}
	if err != nil {
		log.Printf("scheduler: update #%d: %v", r.ID, err)
	}
}
