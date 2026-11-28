package main

import (
	"context"
	"fmt"
	"html"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	tele "gopkg.in/telebot.v3"
)

const (
	maxTextLen       = 1000
	maxRemindersUser = 100
	maxListed        = 40
	defaultSnooze    = 10 * time.Minute
)

type App struct {
	bot        *tele.Bot
	store      *Store
	defaultLoc *time.Location
	dialogs    *Dialogs
}

// ---- dialog state (kept in memory: an unfinished dialog is fine to lose on restart) ----

type step int

const (
	stepText step = iota + 1
	stepWhen
	stepDate
	stepDelay
	stepRepeat
	stepInterval
	stepTZ // typing a custom time zone name
)

type draft struct {
	step     step
	text     string
	at       time.Time
	repeat   Repeat
	interval time.Duration
}

type Dialogs struct {
	mu sync.Mutex
	m  map[int64]*draft
}

func (d *Dialogs) Get(chat int64) *draft {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.m[chat]
}

func (d *Dialogs) Set(chat int64, dr *draft) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.m[chat] = dr
}

func (d *Dialogs) Delete(chat int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.m, chat)
}

// ---- keyboards ----

// Reply keyboard (always visible under the input field) for the main features.
var (
	btnMenuNew      = tele.Btn{Text: "➕ Yangi eslatma"}
	btnMenuList     = tele.Btn{Text: "📋 Eslatmalarim"}
	btnMenuSettings = tele.Btn{Text: "⚙️ Sozlamalar"}
	btnMenuHelp     = tele.Btn{Text: "❓ Yordam"}
	btnMenuCancel   = tele.Btn{Text: "❌ Bekor qilish"}
)

func mainMenu() *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{ResizeKeyboard: true, IsPersistent: true}
	m.Reply(m.Row(btnMenuNew, btnMenuList), m.Row(btnMenuSettings, btnMenuHelp))
	return m
}

// cancelMenu replaces the main menu while a dialog is in progress.
func cancelMenu() *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{ResizeKeyboard: true, IsPersistent: true}
	m.Reply(m.Row(btnMenuCancel))
	return m
}

// Inline buttons attached to specific messages.
var (
	btnSettings  = tele.Btn{Unique: "set"}
	btnTZ        = tele.Btn{Unique: "tz"}
	btnSnoozeSet = tele.Btn{Unique: "snzset"}
	btnWhen      = tele.Btn{Unique: "when"}
	btnDelay     = tele.Btn{Unique: "delay"}
	btnRepeat    = tele.Btn{Unique: "repeat"}
	btnDel       = tele.Btn{Unique: "del"}
	btnSnooze    = tele.Btn{Unique: "snz"}
	btnDone      = tele.Btn{Unique: "done"}
	btnStop      = tele.Btn{Unique: "stop"}
)

func whenMarkup() *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{}
	m.Inline(m.Row(
		m.Data("📅 Aniq sana/vaqtda", btnWhen.Unique, "date"),
		m.Data("⏳ Maʼlum vaqtdan keyin", btnWhen.Unique, "delay"),
	))
	return m
}

func delayMarkup() *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{}
	m.Inline(
		m.Row(m.Data("10 daq", btnDelay.Unique, "10m"), m.Data("30 daq", btnDelay.Unique, "30m"), m.Data("1 soat", btnDelay.Unique, "1h")),
		m.Row(m.Data("3 soat", btnDelay.Unique, "3h"), m.Data("1 kun", btnDelay.Unique, "1d"), m.Data("1 hafta", btnDelay.Unique, "1w")),
	)
	return m
}

func repeatMarkup() *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{}
	m.Inline(
		m.Row(m.Data("Yoʻq, bir marta", btnRepeat.Unique, "none")),
		m.Row(m.Data("Har kuni", btnRepeat.Unique, "daily"), m.Data("Har hafta", btnRepeat.Unique, "weekly")),
		m.Row(m.Data("Boshqa oraliq…", btnRepeat.Unique, "custom")),
	)
	return m
}

var tzChoices = []struct{ label, zone string }{
	{"🇺🇿 Toshkent", "Asia/Tashkent"},
	{"🇰🇿 Olmaota", "Asia/Almaty"},
	{"🇷🇺 Moskva", "Europe/Moscow"},
	{"🇹🇷 Istanbul", "Europe/Istanbul"},
	{"🇦🇪 Dubay", "Asia/Dubai"},
	{"🇰🇷 Seul", "Asia/Seoul"},
	{"🇩🇪 Berlin", "Europe/Berlin"},
	{"🇬🇧 London", "Europe/London"},
	{"🇺🇸 Nyu-York", "America/New_York"},
	{"🌐 UTC", "UTC"},
}

func tzMarkup() *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{}
	var rows []tele.Row
	for i := 0; i < len(tzChoices); i += 2 {
		row := tele.Row{m.Data(tzChoices[i].label, btnTZ.Unique, tzChoices[i].zone)}
		if i+1 < len(tzChoices) {
			row = append(row, m.Data(tzChoices[i+1].label, btnTZ.Unique, tzChoices[i+1].zone))
		}
		rows = append(rows, row)
	}
	rows = append(rows,
		m.Row(m.Data("✏️ Boshqa…", btnTZ.Unique, "other")),
		m.Row(m.Data("⬅️ Orqaga", btnSettings.Unique, "back")),
	)
	m.Inline(rows...)
	return m
}

// snoozeChoices are the options for the snooze-duration setting, in minutes.
var snoozeChoices = []int{5, 10, 15, 30, 60, 180}

func snoozeMarkup(current time.Duration) *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{}
	var row tele.Row
	var rows []tele.Row
	for _, min := range snoozeChoices {
		label := formatDuration(time.Duration(min) * time.Minute)
		if time.Duration(min)*time.Minute == current {
			label = "✅ " + label
		}
		row = append(row, m.Data(label, btnSnoozeSet.Unique, strconv.Itoa(min)))
		if len(row) == 3 {
			rows, row = append(rows, row), nil
		}
	}
	rows = append(rows, m.Row(m.Data("⬅️ Orqaga", btnSettings.Unique, "back")))
	m.Inline(rows...)
	return m
}

func notificationMarkup(r *Reminder, snooze time.Duration) *tele.ReplyMarkup {
	m := &tele.ReplyMarkup{}
	id := member(r.ID)
	if r.Repeat == RepeatNone {
		mins := strconv.Itoa(int(snooze / time.Minute))
		m.Inline(m.Row(
			m.Data("⏰ +"+formatDuration(snooze), btnSnooze.Unique, id+"|"+mins+"m"),
			m.Data("✅ Bajarildi", btnDone.Unique, id),
		))
	} else {
		m.Inline(m.Row(m.Data("🛑 Takrorlashni toʻxtatish", btnStop.Unique, id)))
	}
	return m
}

// ---- setup ----

const helpText = `🔔 Men eslatma botiman: aytgan vaqtingizda — bir marta, maʼlum vaqtdan keyin yoki muntazam ravishda — sizga eslatib turaman.`

func (a *App) register() {
	b := a.bot
	b.Handle("/start", a.onStart)
	b.Handle(&btnMenuNew, a.onNew)
	b.Handle(&btnMenuList, a.onList)
	b.Handle(&btnMenuSettings, a.onSettings)
	b.Handle(&btnMenuHelp, a.onHelp)
	b.Handle(&btnMenuCancel, a.onCancel)
	b.Handle(tele.OnText, a.onText)

	b.Handle(&btnSettings, a.onSettingsButton)
	b.Handle(&btnTZ, a.onTZButton)
	b.Handle(&btnSnoozeSet, a.onSnoozeSet)

	b.Handle(&btnWhen, a.onWhen)
	b.Handle(&btnDelay, a.onDelayButton)
	b.Handle(&btnRepeat, a.onRepeat)
	b.Handle(&btnDel, a.onDelete)
	b.Handle(&btnSnooze, a.onSnooze)
	b.Handle(&btnDone, a.onDone)
	b.Handle(&btnStop, a.onStop)

	// Main features live on the reply keyboard; only /start stays as a command.
	if err := b.SetCommands([]tele.Command{
		{Text: "start", Description: "Asosiy menyu"},
	}); err != nil {
		log.Printf("set commands: %v", err)
	}
}

func (a *App) userLoc(ctx context.Context, chat int64) *time.Location {
	tz, err := a.store.GetTZ(ctx, chat)
	if err == nil && tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return a.defaultLoc
}

func (a *App) userSnooze(ctx context.Context, chat int64) time.Duration {
	if d, err := a.store.GetSnooze(ctx, chat); err == nil && d > 0 {
		return d
	}
	return defaultSnooze
}

// removeKeyboard strips inline buttons from the message a callback came from,
// so old dialog buttons can't be pressed twice.
func removeKeyboard(c tele.Context) {
	if msg := c.Message(); msg != nil {
		_, _ = c.Bot().EditReplyMarkup(msg, nil)
	}
}

// ---- commands ----

func (a *App) onStart(c tele.Context) error {
	a.dialogs.Delete(c.Chat().ID)
	return c.Send("👋 Assalomu alaykum!\n\n"+helpText, tele.ModeHTML, mainMenu())
}

func (a *App) onHelp(c tele.Context) error {
	return c.Send(helpText, tele.ModeHTML, mainMenu())
}

func (a *App) onNew(c tele.Context) error {
	ctx := context.Background()
	n, err := a.store.CountByChat(ctx, c.Chat().ID)
	if err != nil {
		return a.fail(c, err)
	}
	if n >= maxRemindersUser {
		return c.Send(fmt.Sprintf("Sizda allaqachon %d ta eslatma bor. Avval «📋 Eslatmalarim» orqali baʼzilarini oʻchiring.", n), mainMenu())
	}
	a.dialogs.Set(c.Chat().ID, &draft{step: stepText})
	return c.Send("📝 Nima haqida eslatay?", cancelMenu())
}

func (a *App) onCancel(c tele.Context) error {
	if a.dialogs.Get(c.Chat().ID) == nil {
		return c.Send("Bekor qilinadigan amal yoʻq.", mainMenu())
	}
	a.dialogs.Delete(c.Chat().ID)
	return c.Send("Bekor qilindi.", mainMenu())
}

// ---- settings ----
// The settings screen is a single message that is edited in place as the user
// navigates between the overview and the individual pickers.

func (a *App) settingsView(chat int64) (string, *tele.ReplyMarkup) {
	ctx := context.Background()
	loc := a.userLoc(ctx, chat)
	snooze := a.userSnooze(ctx, chat)
	text := fmt.Sprintf("⚙️ <b>Sozlamalar</b>\n\n🌍 Vaqt mintaqasi: <b>%s</b> (hozir %s)\n⏰ Kechiktirish vaqti: <b>%s</b>",
		loc.String(), time.Now().In(loc).Format("15:04"), formatDuration(snooze))
	m := &tele.ReplyMarkup{}
	m.Inline(
		m.Row(m.Data("🌍 Vaqt mintaqasi", btnSettings.Unique, "tz")),
		m.Row(m.Data("⏰ Kechiktirish vaqti", btnSettings.Unique, "snooze")),
	)
	return text, m
}

func (a *App) onSettings(c tele.Context) error {
	text, markup := a.settingsView(c.Chat().ID)
	return c.Send(text, tele.ModeHTML, markup)
}

func (a *App) onSettingsButton(c tele.Context) error {
	_ = c.Respond()
	chat := c.Chat().ID
	switch c.Data() {
	case "tz":
		loc := a.userLoc(context.Background(), chat)
		return c.Edit(fmt.Sprintf("🌍 Vaqt mintaqasini tanlang (hozirgi: <b>%s</b>):", loc.String()),
			tele.ModeHTML, tzMarkup())
	case "snooze":
		return c.Edit("⏰ Eslatmadagi kechiktirish tugmasi uni qancha vaqtga surishini tanlang:",
			snoozeMarkup(a.userSnooze(context.Background(), chat)))
	default:
		text, markup := a.settingsView(chat)
		return c.Edit(text, tele.ModeHTML, markup)
	}
}

func (a *App) onTZButton(c tele.Context) error {
	chat := c.Chat().ID
	if c.Data() == "other" {
		_ = c.Respond()
		removeKeyboard(c)
		a.dialogs.Set(chat, &draft{step: stepTZ})
		return c.Send("Vaqt mintaqasi nomini yuboring, masalan: <code>Asia/Tashkent</code>\nBarcha nomlar: https://en.wikipedia.org/wiki/List_of_tz_database_time_zones",
			tele.ModeHTML, tele.NoPreview, cancelMenu())
	}
	loc, err := time.LoadLocation(c.Data())
	if err != nil {
		return a.fail(c, err)
	}
	if err := a.store.SetTZ(context.Background(), chat, loc.String()); err != nil {
		return a.fail(c, err)
	}
	_ = c.Respond(&tele.CallbackResponse{Text: "✅ Saqlandi"})
	text, markup := a.settingsView(chat)
	return c.Edit(text, tele.ModeHTML, markup)
}

func (a *App) onSnoozeSet(c tele.Context) error {
	chat := c.Chat().ID
	min, err := strconv.Atoi(c.Data())
	if err != nil || min <= 0 {
		return a.fail(c, fmt.Errorf("bad snooze value %q", c.Data()))
	}
	if err := a.store.SetSnooze(context.Background(), chat, time.Duration(min)*time.Minute); err != nil {
		return a.fail(c, err)
	}
	_ = c.Respond(&tele.CallbackResponse{Text: "✅ Saqlandi"})
	text, markup := a.settingsView(chat)
	return c.Edit(text, tele.ModeHTML, markup)
}

// setTZ handles a time zone typed as text (the "Boshqa…" option).
func (a *App) setTZ(c tele.Context, name string) error {
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" || name == "Local" {
		return c.Send("Bunday vaqt mintaqasi topilmadi. Asia/Tashkent yoki Europe/London kabi IANA nomini kiriting.")
	}
	if err := a.store.SetTZ(context.Background(), c.Chat().ID, loc.String()); err != nil {
		return a.fail(c, err)
	}
	a.dialogs.Delete(c.Chat().ID)
	return c.Send(fmt.Sprintf("✅ Vaqt mintaqasi oʻrnatildi: %s (hozir %s). Yangi eslatmalar shu vaqt boʻyicha ishlaydi.",
		loc.String(), time.Now().In(loc).Format("15:04")), mainMenu())
}

func (a *App) onList(c tele.Context) error {
	text, markup, err := a.renderList(c.Chat().ID)
	if err != nil {
		return a.fail(c, err)
	}
	return c.Send(text, tele.ModeHTML, markup)
}

func (a *App) renderList(chat int64) (string, *tele.ReplyMarkup, error) {
	list, err := a.store.ListByChat(context.Background(), chat)
	if err != nil {
		return "", nil, err
	}
	m := &tele.ReplyMarkup{}
	if len(list) == 0 {
		return "Sizda hali eslatmalar yoʻq. «➕ Yangi eslatma» tugmasi orqali yarating.", m, nil
	}
	var sb strings.Builder
	sb.WriteString("<b>Eslatmalaringiz</b>\n")
	var rows []tele.Row
	for i, r := range list {
		if i == maxListed {
			fmt.Fprintf(&sb, "\n…va yana %d ta", len(list)-maxListed)
			break
		}
		fmt.Fprintf(&sb, "\n<b>#%d</b> · %s · %s\n%s\n",
			r.ID, formatTime(r.NextAt, r.Location()), r.RepeatLabel(), html.EscapeString(truncate(r.Text, 120)))
		rows = append(rows, m.Row(m.Data(fmt.Sprintf("🗑 Oʻchirish #%d", r.ID), btnDel.Unique, member(r.ID))))
	}
	m.Inline(rows...)
	return sb.String(), m, nil
}

// ---- dialog ----

func (a *App) onText(c tele.Context) error {
	chat := c.Chat().ID
	d := a.dialogs.Get(chat)
	text := strings.TrimSpace(c.Text())
	if d == nil {
		return c.Send("Quyidagi menyudan foydalaning 👇", mainMenu())
	}
	loc := a.userLoc(context.Background(), chat)

	switch d.step {
	case stepText:
		if text == "" {
			return c.Send("Iltimos, matn yuboring.")
		}
		if len([]rune(text)) > maxTextLen {
			return c.Send(fmt.Sprintf("Matn juda uzun, %d belgidan oshmasin.", maxTextLen))
		}
		d.text, d.step = text, stepWhen
		return c.Send("Qachon eslatay?", whenMarkup())

	case stepWhen, stepRepeat:
		return c.Send("Iltimos, yuqoridagi tugmalardan birini tanlang yoki «❌ Bekor qilish» ni bosing.")

	case stepDate:
		t, err := parseDateTime(text, loc, time.Now())
		if err != nil {
			return c.Send("⚠️ " + capitalize(err.Error()))
		}
		d.at = t
		return a.askRepeat(c, d, loc)

	case stepDelay:
		dur, err := parseDuration(text)
		if err != nil {
			return c.Send("⚠️ " + capitalize(err.Error()))
		}
		d.at = time.Now().Add(dur)
		return a.askRepeat(c, d, loc)

	case stepInterval:
		dur, err := parseDuration(text)
		if err != nil {
			return c.Send("⚠️ " + capitalize(err.Error()))
		}
		d.repeat, d.interval = RepeatInterval, dur
		return a.finish(c, d)

	case stepTZ:
		return a.setTZ(c, text)
	}
	return nil
}

func (a *App) askRepeat(c tele.Context, d *draft, loc *time.Location) error {
	d.step = stepRepeat
	return c.Send(fmt.Sprintf("Birinchi eslatma: <b>%s</b>\n\nTakrorlansinmi?", formatTime(d.at, loc)),
		tele.ModeHTML, repeatMarkup())
}

func (a *App) onWhen(c tele.Context) error {
	d := a.dialogs.Get(c.Chat().ID)
	if d == nil || d.step != stepWhen {
		removeKeyboard(c)
		return c.Respond(&tele.CallbackResponse{Text: "Bu jarayon yakunlangan. «➕ Yangi eslatma» ni bosing."})
	}
	removeKeyboard(c)
	_ = c.Respond()
	if c.Data() == "date" {
		d.step = stepDate
		loc := a.userLoc(context.Background(), c.Chat().ID)
		return c.Send(fmt.Sprintf(
			"Sana va vaqtni yuboring (%s), masalan:\n<code>18:30</code>\n<code>ertaga 09:00</code>\n<code>25.12 10:00</code>\n<code>2026-12-25 10:00</code>",
			loc.String()), tele.ModeHTML)
	}
	d.step = stepDelay
	return c.Send("Qancha vaqtdan keyin? Tanlang yoki yozing, masalan: <code>45 daqiqa</code>, <code>2 soat 30 daqiqa</code>, <code>3 kun</code>:",
		tele.ModeHTML, delayMarkup())
}

func (a *App) onDelayButton(c tele.Context) error {
	d := a.dialogs.Get(c.Chat().ID)
	removeKeyboard(c)
	if d == nil || d.step != stepDelay {
		return c.Respond(&tele.CallbackResponse{Text: "Bu jarayon yakunlangan. «➕ Yangi eslatma» ni bosing."})
	}
	_ = c.Respond()
	dur, err := parseDuration(c.Data())
	if err != nil {
		return a.fail(c, err)
	}
	d.at = time.Now().Add(dur)
	return a.askRepeat(c, d, a.userLoc(context.Background(), c.Chat().ID))
}

func (a *App) onRepeat(c tele.Context) error {
	d := a.dialogs.Get(c.Chat().ID)
	removeKeyboard(c)
	if d == nil || d.step != stepRepeat {
		return c.Respond(&tele.CallbackResponse{Text: "Bu jarayon yakunlangan. «➕ Yangi eslatma» ni bosing."})
	}
	_ = c.Respond()
	switch c.Data() {
	case "daily":
		d.repeat = RepeatDaily
	case "weekly":
		d.repeat = RepeatWeekly
	case "custom":
		d.step = stepInterval
		return c.Send("Qanchalik tez-tez? Masalan: <code>30 daqiqa</code>, <code>2 soat</code>, <code>3 kun</code>:", tele.ModeHTML)
	default:
		d.repeat = RepeatNone
	}
	return a.finish(c, d)
}

func (a *App) finish(c tele.Context, d *draft) error {
	ctx := context.Background()
	chat := c.Chat().ID
	loc := a.userLoc(ctx, chat)
	id, err := a.store.NextID(ctx)
	if err != nil {
		return a.fail(c, err)
	}
	r := &Reminder{
		ID:          id,
		ChatID:      chat,
		Text:        d.text,
		NextAt:      d.at,
		Repeat:      d.repeat,
		IntervalSec: int64(d.interval / time.Second),
		TZ:          loc.String(),
		CreatedAt:   time.Now(),
	}
	if err := a.store.Save(ctx, r); err != nil {
		return a.fail(c, err)
	}
	a.dialogs.Delete(chat)
	return c.Send(fmt.Sprintf("✅ Eslatma <b>#%d</b> saqlandi\n\n%s\n🕒 %s\n🔁 %s",
		r.ID, html.EscapeString(r.Text), formatTime(r.NextAt, loc), r.RepeatLabel()), tele.ModeHTML, mainMenu())
}

// ---- reminder buttons ----

// ownedReminder loads the reminder referenced by a callback and checks it belongs to the chat.
func (a *App) ownedReminder(c tele.Context, rawID string) (*Reminder, error) {
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		return nil, nil
	}
	r, err := a.store.Get(context.Background(), id)
	if err != nil || r == nil || r.ChatID != c.Chat().ID {
		return nil, err
	}
	return r, nil
}

func (a *App) onDelete(c tele.Context) error {
	r, err := a.ownedReminder(c, c.Data())
	if err != nil {
		return a.fail(c, err)
	}
	if r != nil {
		if err := a.store.Delete(context.Background(), r); err != nil {
			return a.fail(c, err)
		}
	}
	_ = c.Respond(&tele.CallbackResponse{Text: "Oʻchirildi"})
	text, markup, err := a.renderList(c.Chat().ID)
	if err != nil {
		return a.fail(c, err)
	}
	return c.Edit(text, tele.ModeHTML, markup)
}

func (a *App) onSnooze(c tele.Context) error {
	rawID, rawDur, _ := strings.Cut(c.Data(), "|")
	r, err := a.ownedReminder(c, rawID)
	if err != nil {
		return a.fail(c, err)
	}
	removeKeyboard(c)
	if r == nil {
		return c.Respond(&tele.CallbackResponse{Text: "Bu eslatma endi mavjud emas."})
	}
	dur, err := parseDuration(rawDur)
	if err != nil {
		return a.fail(c, err)
	}
	r.NextAt = time.Now().Add(dur)
	if err := a.store.Save(context.Background(), r); err != nil {
		return a.fail(c, err)
	}
	return c.Respond(&tele.CallbackResponse{
		Text: "Kechiktirildi: " + r.NextAt.In(r.Location()).Format("15:04"),
	})
}

func (a *App) onDone(c tele.Context) error {
	removeKeyboard(c)
	return c.Respond(&tele.CallbackResponse{Text: "👍"})
}

func (a *App) onStop(c tele.Context) error {
	r, err := a.ownedReminder(c, c.Data())
	if err != nil {
		return a.fail(c, err)
	}
	removeKeyboard(c)
	if r != nil {
		if err := a.store.Delete(context.Background(), r); err != nil {
			return a.fail(c, err)
		}
	}
	return c.Respond(&tele.CallbackResponse{Text: "Toʻxtatildi. Bu eslatma endi takrorlanmaydi."})
}

// ---- helpers ----

func (a *App) fail(c tele.Context, err error) error {
	log.Printf("error (chat %d): %v", c.Chat().ID, err)
	if c.Callback() != nil {
		_ = c.Respond(&tele.CallbackResponse{Text: "Xatolik yuz berdi, qayta urinib koʻring."})
		return nil
	}
	return c.Send("⚠️ Xatolik yuz berdi, iltimos, qayta urinib koʻring.")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
