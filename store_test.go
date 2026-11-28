package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Runs only when REDIS_TEST_ADDR is set; uses DB 15 and flushes it.
func TestStoreRoundTrip(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	defer rdb.Close()
	rdb.FlushDB(ctx)
	s := &Store{rdb: rdb}

	now := time.Now().Truncate(time.Second)
	id, _ := s.NextID(ctx)
	r := &Reminder{ID: id, ChatID: 42, Text: "hi", NextAt: now.Add(-time.Minute), TZ: "UTC"}
	if err := s.Save(ctx, r); err != nil {
		t.Fatal(err)
	}

	// A fresh Store (as after a restart) sees the overdue reminder.
	s2 := &Store{rdb: redis.NewClient(&redis.Options{Addr: addr, DB: 15})}
	due, err := s2.Due(ctx, now)
	if err != nil || len(due) != 1 || due[0] != id {
		t.Fatalf("due = %v, %v", due, err)
	}
	list, _ := s2.ListByChat(ctx, 42)
	if len(list) != 1 || list[0].Text != "hi" {
		t.Fatalf("list = %v", list)
	}

	// Archive: no longer due or listed, but still loadable for snooze.
	if err := s2.Archive(ctx, r); err != nil {
		t.Fatal(err)
	}
	due, _ = s2.Due(ctx, now)
	list, _ = s2.ListByChat(ctx, 42)
	got, _ := s2.Get(ctx, id)
	if len(due) != 0 || len(list) != 0 || got == nil {
		t.Fatalf("after archive: due=%v list=%v got=%v", due, list, got)
	}
	if ttl := rdb.TTL(ctx, keyReminder(id)).Val(); ttl <= 0 {
		t.Fatalf("expected TTL, got %v", ttl)
	}

	// Snooze re-saves and clears TTL.
	got.NextAt = now.Add(10 * time.Minute)
	s2.Save(ctx, got)
	if ttl := rdb.TTL(ctx, keyReminder(id)).Val(); ttl != -1 {
		t.Fatalf("expected no TTL after save, got %v", ttl)
	}

	s2.Delete(ctx, got)
	if g, _ := s2.Get(ctx, id); g != nil {
		t.Fatal("expected deleted")
	}
}
