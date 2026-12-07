package ratelimit

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/go-redis/redis"
)

func TestLoginLimiterMemory(t *testing.T) {
	store := NewMemoryStore()
	now := time.Unix(1_000_000, 0)
	store.now = func() time.Time { return now }
	exerciseLimiter(t, store, func(d time.Duration) { now = now.Add(d) })
}

// TestLoginLimiterRedis runs the same checks against a real Redis when
// GOSHORTEN_TEST_REDIS (host:port) is set.
func TestLoginLimiterRedis(t *testing.T) {
	addr := os.Getenv("GOSHORTEN_TEST_REDIS")
	if addr == "" {
		t.Skip("GOSHORTEN_TEST_REDIS not set; skipping Redis rate-limit test")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	if err := client.Ping().Err(); err != nil {
		t.Fatalf("redis ping: %v", err)
	}
	store := &RedisStore{Client: client, Prefix: "goshorten-test:" + strconv.FormatInt(time.Now().UnixNano(), 10) + ":"}
	// Real time: use a short window and sleep past it.
	exerciseLimiterWindow(t, store, 300*time.Millisecond, func(d time.Duration) { time.Sleep(d) })
}

func exerciseLimiter(t *testing.T, store Store, advance func(time.Duration)) {
	exerciseLimiterWindow(t, store, 15*time.Minute, advance)
}

func exerciseLimiterWindow(t *testing.T, store Store, window time.Duration, advance func(time.Duration)) {
	t.Helper()
	ctx := context.Background()
	l := &LoginLimiter{Store: store, MaxPerIP: 5, MaxPerAccount: 3, Window: window,
		OnError: func(err error) { t.Errorf("store error: %v", err) }}

	// Per-account: 3 failures from different IPs lock the account.
	for i := 0; i < 3; i++ {
		if err := l.Check(ctx, "10.0.0."+strconv.Itoa(i), "Victim@example.com"); err != nil {
			t.Fatalf("attempt %d refused early: %v", i, err)
		}
		l.Failure(ctx, "10.0.0."+strconv.Itoa(i), "victim@example.com")
	}
	err := l.Check(ctx, "10.0.0.99", "VICTIM@example.com ")
	var le *LimitedError
	if !errors.As(err, &le) || !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("account not locked after 3 failures: %v", err)
	}
	if le.RetryAfter <= 0 || le.RetryAfter > window {
		t.Fatalf("RetryAfter = %v, want within (0, %v]", le.RetryAfter, window)
	}
	// Other accounts are unaffected.
	if err := l.Check(ctx, "10.0.0.99", "someone@example.com"); err != nil {
		t.Fatalf("unrelated account refused: %v", err)
	}

	// Per-IP: 5 failures from one IP across different accounts lock the IP.
	for i := 0; i < 5; i++ {
		l.Failure(ctx, "192.0.2.1", "user"+strconv.Itoa(i)+"@example.com")
	}
	if err := l.Check(ctx, "192.0.2.1", "fresh@example.com"); err == nil {
		t.Fatal("IP not limited after 5 failures")
	}

	// Success resets the account counter but not the IP counter.
	l.Failure(ctx, "198.51.100.1", "ok@example.com")
	l.Failure(ctx, "198.51.100.1", "ok@example.com")
	l.Success(ctx, "ok@example.com")
	l.Failure(ctx, "198.51.100.1", "ok@example.com")
	l.Failure(ctx, "198.51.100.1", "ok@example.com")
	if err := l.Check(ctx, "198.51.100.1", "ok@example.com"); err != nil {
		t.Fatalf("success did not reset account counter: %v", err)
	}

	// Windows expire.
	advance(window + 50*time.Millisecond)
	if err := l.Check(ctx, "10.0.0.99", "victim@example.com"); err != nil {
		t.Fatalf("account still locked after window: %v", err)
	}
	if err := l.Check(ctx, "192.0.2.1", "fresh@example.com"); err != nil {
		t.Fatalf("IP still locked after window: %v", err)
	}
}

func TestNilLimiterAllows(t *testing.T) {
	var l *LoginLimiter
	if err := l.Check(context.Background(), "1.2.3.4", "a@b.c"); err != nil {
		t.Fatal(err)
	}
	l.Failure(context.Background(), "1.2.3.4", "a@b.c")
	l.Success(context.Background(), "a@b.c")
}
