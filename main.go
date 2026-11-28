package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // embed tz database so time zone selection works in minimal containers

	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	tele "gopkg.in/telebot.v3"
)

func main() {
	_ = godotenv.Load() // optional .env for local runs

	token := os.Getenv("BOT_TOKEN")
	if token == "" {
		log.Fatal("BOT_TOKEN is not set")
	}
	redisDB, _ := strconv.Atoi(os.Getenv("REDIS_DB"))
	defaultLoc, err := time.LoadLocation(envOr("DEFAULT_TZ", "UTC"))
	if err != nil {
		log.Fatalf("bad DEFAULT_TZ: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rdb := redis.NewClient(&redis.Options{
		Addr:     envOr("REDIS_ADDR", "localhost:6379"),
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       redisDB,
	})
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis: %v", err)
	}
	store := &Store{rdb: rdb}

	bot, err := tele.NewBot(tele.Settings{
		Token:  token,
		Poller: &tele.LongPoller{Timeout: 10 * time.Second},
		// Handle updates one at a time: keeps the in-memory dialog state race-free.
		// Notifications are sent by the scheduler goroutine and aren't affected.
		Synchronous: true,
		OnError: func(err error, c tele.Context) {
			log.Printf("bot error: %v", err)
		},
	})
	if err != nil {
		log.Fatalf("telegram: %v", err)
	}

	app := &App{
		bot:        bot,
		store:      store,
		defaultLoc: defaultLoc,
		dialogs:    &Dialogs{m: map[int64]*draft{}},
	}
	app.register()

	if n, err := store.PendingCount(ctx); err == nil {
		log.Printf("restored %d pending reminder(s) from redis", n)
	}

	go app.runScheduler(ctx)
	go bot.Start()
	log.Printf("bot @%s started", bot.Me.Username)

	<-ctx.Done()
	log.Println("shutting down")
	bot.Stop()
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
