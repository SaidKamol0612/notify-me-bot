package main

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis layout:
//
//	reminder:seq             INCR counter for IDs
//	reminder:{id}            JSON-encoded Reminder
//	reminders:due            ZSET id -> NextAt (unix seconds), drives the scheduler
//	user:{chat}:reminders    SET of active reminder ids for the list view
//	user:{chat}:tz           IANA time zone name
//	user:{chat}:snooze       snooze duration in minutes
const (
	keySeq = "reminder:seq"
	keyDue = "reminders:due"
	// Fired one-time reminders are kept this long so "Snooze" still works.
	firedTTL = 24 * time.Hour
)

func keyReminder(id int64) string  { return "reminder:" + strconv.FormatInt(id, 10) }
func keyUserSet(chat int64) string { return "user:" + strconv.FormatInt(chat, 10) + ":reminders" }
func keyUserSnooze(chat int64) string {
	return "user:" + strconv.FormatInt(chat, 10) + ":snooze"
}
func keyUserTZ(chat int64) string { return "user:" + strconv.FormatInt(chat, 10) + ":tz" }
func member(id int64) string      { return strconv.FormatInt(id, 10) }

type Store struct {
	rdb *redis.Client
}

func (s *Store) NextID(ctx context.Context) (int64, error) {
	return s.rdb.Incr(ctx, keySeq).Result()
}

// Save stores the reminder and (re)schedules it as active.
func (s *Store) Save(ctx context.Context, r *Reminder) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Set(ctx, keyReminder(r.ID), data, 0) // SET also clears any TTL left by Archive
		p.ZAdd(ctx, keyDue, redis.Z{Score: float64(r.NextAt.Unix()), Member: member(r.ID)})
		p.SAdd(ctx, keyUserSet(r.ChatID), member(r.ID))
		return nil
	})
	return err
}

func (s *Store) Get(ctx context.Context, id int64) (*Reminder, error) {
	data, err := s.rdb.Get(ctx, keyReminder(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Reminder
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) Delete(ctx context.Context, r *Reminder) error {
	_, err := s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Del(ctx, keyReminder(r.ID))
		p.ZRem(ctx, keyDue, member(r.ID))
		p.SRem(ctx, keyUserSet(r.ChatID), member(r.ID))
		return nil
	})
	return err
}

// Archive deactivates a fired one-time reminder but keeps its data briefly for snoozing.
func (s *Store) Archive(ctx context.Context, r *Reminder) error {
	_, err := s.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.ZRem(ctx, keyDue, member(r.ID))
		p.SRem(ctx, keyUserSet(r.ChatID), member(r.ID))
		p.Expire(ctx, keyReminder(r.ID), firedTTL)
		return nil
	})
	return err
}

// Postpone moves a reminder's delivery attempt without changing its stored schedule (used for retries).
func (s *Store) Postpone(ctx context.Context, id int64, at time.Time) error {
	return s.rdb.ZAdd(ctx, keyDue, redis.Z{Score: float64(at.Unix()), Member: member(id)}).Err()
}

func (s *Store) Unschedule(ctx context.Context, id int64) error {
	return s.rdb.ZRem(ctx, keyDue, member(id)).Err()
}

// Due returns ids of reminders whose time has come.
func (s *Store) Due(ctx context.Context, now time.Time) ([]int64, error) {
	members, err := s.rdb.ZRangeByScore(ctx, keyDue, &redis.ZRangeBy{
		Min: "-inf", Max: strconv.FormatInt(now.Unix(), 10), Count: 100,
	}).Result()
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members))
	for _, m := range members {
		if id, err := strconv.ParseInt(m, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *Store) PendingCount(ctx context.Context) (int64, error) {
	return s.rdb.ZCard(ctx, keyDue).Result()
}

func (s *Store) CountByChat(ctx context.Context, chat int64) (int64, error) {
	return s.rdb.SCard(ctx, keyUserSet(chat)).Result()
}

// ListByChat returns the chat's active reminders sorted by next occurrence.
func (s *Store) ListByChat(ctx context.Context, chat int64) ([]*Reminder, error) {
	ids, err := s.rdb.SMembers(ctx, keyUserSet(chat)).Result()
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = "reminder:" + id
	}
	vals, err := s.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	var out []*Reminder
	for i, v := range vals {
		str, ok := v.(string)
		if !ok { // dangling id: clean it up
			s.rdb.SRem(ctx, keyUserSet(chat), ids[i])
			continue
		}
		var r Reminder
		if json.Unmarshal([]byte(str), &r) == nil {
			out = append(out, &r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NextAt.Before(out[j].NextAt) })
	return out, nil
}

func (s *Store) GetTZ(ctx context.Context, chat int64) (string, error) {
	tz, err := s.rdb.Get(ctx, keyUserTZ(chat)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return tz, err
}

func (s *Store) GetSnooze(ctx context.Context, chat int64) (time.Duration, error) {
	min, err := s.rdb.Get(ctx, keyUserSnooze(chat)).Int()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return time.Duration(min) * time.Minute, err
}

func (s *Store) SetSnooze(ctx context.Context, chat int64, d time.Duration) error {
	return s.rdb.Set(ctx, keyUserSnooze(chat), int(d/time.Minute), 0).Err()
}

func (s *Store) SetTZ(ctx context.Context, chat int64, tz string) error {
	return s.rdb.Set(ctx, keyUserTZ(chat), tz, 0).Err()
}
