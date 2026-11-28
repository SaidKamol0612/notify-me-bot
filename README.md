# notify-me

A simple Telegram reminder bot in Go ([telebot v3](https://github.com/tucnak/telebot)) backed by Redis. All bot messages are in Uzbek (Latin script).

## Features

- **One-time reminders** at a date/time: `18:30`, `bugun 15:00`, `ertaga 09:00`, `indinga 09:00`, `25.12 10:00`, `2026-12-25 10:00` (English `today`/`tomorrow` also work)
- **Delayed reminders**: `45 daqiqa`, `2 soat 30 daqiqa`, `3 kun`, `1 hafta` (short forms `45m`, `2h30m`, `3d`, `1w` also work), or quick buttons
- **Recurring**: every day, every week, or a custom interval (`30 daqiqa`, `2 soat`, `3 kun`)
- **Manage**: «📋 Eslatmalarim» shows your reminders with delete buttons
- Notifications have **Snooze** (duration set in ⚙️ Sozlamalar, default 10 min) and **Done** buttons, or **Stop repeating** for recurring ones
- Each user can set a **time zone** in «⚙️ Sozlamalar»; daily/weekly reminders keep their wall-clock time across DST changes
- **Survives restarts**: all reminders live in Redis. On startup the bot picks up every pending reminder. Ones that came due while it was offline are delivered right away with a "delivered late" note. Recurring ones then skip ahead to their next future time.

## Menu

The main features are on a **reply keyboard** that stays under the input field:

| Button | What it does |
|---|---|
| ➕ Yangi eslatma | Step-by-step dialog: text → when → repeat |
| 📋 Eslatmalarim | Show and delete reminders |
| ⚙️ Sozlamalar | Settings: time zone (common zones as buttons, or type any IANA name) and snooze duration |
| ❓ Yordam | Help |

While you create a reminder, the keyboard switches to a single **❌ Bekor qilish** (cancel) button. The main menu comes back when you finish or cancel. Choices inside a dialog, delete buttons, and snooze/stop buttons are **inline buttons** on the messages themselves. `/start` is the only command; it shows the menu.

## Setup

Needs Go 1.26+ and `make`. Get a bot token from [@BotFather](https://t.me/BotFather), then:

```sh
cp .env.example .env   # put the token in BOT_TOKEN
make run               # run locally against a local Redis
```

`make help` lists all targets.

## Deploy (alwaysdata)

alwaysdata kills compiles and has no Docker or systemd. So the binary is built locally, and both processes run as **services** that you start in the panel (**Advanced → Services**):

| Service | Command | Working directory | Monitoring command |
|---|---|---|---|
| `redis` | `./redis-server redis.conf` | `/home/saidkamol/redis` | `./check.sh` |
| `notify-me-bot` | `./notify-me` | `/home/saidkamol/notify-me-bot` | — |

- **Redis** is a statically built 7.2 in `~/redis`. It listens on port 8300 with a password and AOF persistence.
- **The bot** reads `~/notify-me-bot/.env` on the server: `REDIS_ADDR=services-saidkamol.alwaysdata.net:8300` plus the password.

Common tasks (they use the `notify-me-bot` SSH alias from `~/.ssh/config`):

```sh
make deploy        # build, git pull on the server, upload the binary
                   # then restart the notify-me-bot service in the panel
make redis-check   # is Redis answering?
make logs          # tail service logs
make ssh           # shell in the project dir on the server
```

## Configuration

| Variable | Default | Description |
|---|---|---|
| `BOT_TOKEN` | — | Telegram bot token (required) |
| `REDIS_ADDR` | `localhost:6379` | Redis address |
| `REDIS_PASSWORD` | empty | Redis password |
| `REDIS_DB` | `0` | Redis database number |
| `DEFAULT_TZ` | `UTC` | Time zone for users who haven't set one |

## Tests

```sh
go test ./...                                  # parsing + scheduling logic
REDIS_TEST_ADDR=localhost:6379 go test ./...   # also the Redis store (uses DB 15 and wipes it)
```

## Redis layout

| Key | Type | Content |
|---|---|---|
| `reminder:seq` | string | ID counter |
| `reminder:{id}` | string | Reminder JSON |
| `reminders:due` | zset | id → next fire time (unix). The scheduler polls this every second |
| `user:{chat}:reminders` | set | Active reminder ids for the list view |
| `user:{chat}:tz` | string | User's time zone |
| `user:{chat}:snooze` | string | Snooze duration in minutes |

Fired one-time reminders are kept for 24h so Snooze still works, then expire.

## Notes

- Run **one** bot instance per token. Stop any local `make run` while the alwaysdata service is up. The scheduler assumes it is the only one.
- If the bot crashes right after sending a notification, the user may get that notification twice. It is never lost.
- An unfinished dialog is kept in memory and is lost on restart. Saved reminders are not.
