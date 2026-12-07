// Package ratelimit provides fixed-window failure counters used to throttle
// credential guessing. Counters live in Redis so limits hold across replicas;
// an in-memory store is available for tests and single-process use.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis"
)

// Store is a set of counters that expire a fixed window after their first hit.
type Store interface {
	// Count returns the current count for key and how long until it resets.
	Count(ctx context.Context, key string) (int64, time.Duration, error)
	// Incr adds one to key, starting a new window of length window if the key
	// does not exist yet.
	Incr(ctx context.Context, key string, window time.Duration) error
	// Reset clears key.
	Reset(ctx context.Context, key string) error
}

// --- Redis store ----------------------------------------------------------

// RedisStore keeps counters in Redis.
type RedisStore struct {
	Client *redis.Client
	Prefix string
}

// incrScript increments a counter and makes sure it has an expiry, atomically,
// so a counter can never be left without a TTL (which would lock it forever).
var incrScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 or redis.call('PTTL', KEYS[1]) < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return n`)

func (s *RedisStore) key(k string) string { return s.Prefix + k }

// Count implements Store.
func (s *RedisStore) Count(_ context.Context, key string) (int64, time.Duration, error) {
	k := s.key(key)
	n, err := s.Client.Get(k).Int64()
	if err == redis.Nil {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	ttl, err := s.Client.PTTL(k).Result()
	if err != nil {
		return n, 0, err
	}
	if ttl < 0 {
		ttl = 0
	}
	return n, ttl, nil
}

// Incr implements Store.
func (s *RedisStore) Incr(_ context.Context, key string, window time.Duration) error {
	return incrScript.Run(s.Client, []string{s.key(key)}, window.Milliseconds()).Err()
}

// Reset implements Store.
func (s *RedisStore) Reset(_ context.Context, key string) error {
	return s.Client.Del(s.key(key)).Err()
}

// --- In-memory store -------------------------------------------------------

// MemoryStore keeps counters in process memory.
type MemoryStore struct {
	mu      sync.Mutex
	entries map[string]*memEntry
	now     func() time.Time
}

type memEntry struct {
	count   int64
	expires time.Time
}

// NewMemoryStore returns an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{entries: map[string]*memEntry{}, now: time.Now}
}

func (m *MemoryStore) live(key string) *memEntry {
	e, ok := m.entries[key]
	if !ok {
		return nil
	}
	if !m.now().Before(e.expires) {
		delete(m.entries, key)
		return nil
	}
	return e
}

// Count implements Store.
func (m *MemoryStore) Count(_ context.Context, key string) (int64, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.live(key)
	if e == nil {
		return 0, 0, nil
	}
	return e.count, e.expires.Sub(m.now()), nil
}

// Incr implements Store.
func (m *MemoryStore) Incr(_ context.Context, key string, window time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.live(key)
	if e == nil {
		// Opportunistically drop expired entries so the map cannot grow forever.
		for k := range m.entries {
			m.live(k)
		}
		e = &memEntry{expires: m.now().Add(window)}
		m.entries[key] = e
	}
	e.count++
	return nil
}

// Reset implements Store.
func (m *MemoryStore) Reset(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, key)
	return nil
}

// --- Login limiter ---------------------------------------------------------

// ErrTooManyAttempts is returned when a login is refused by the limiter.
var ErrTooManyAttempts = errors.New("too many failed sign-in attempts")

// LimitedError carries how long the caller should wait.
type LimitedError struct {
	RetryAfter time.Duration
}

func (e *LimitedError) Error() string { return ErrTooManyAttempts.Error() }

// Unwrap lets errors.Is(err, ErrTooManyAttempts) match.
func (e *LimitedError) Unwrap() error { return ErrTooManyAttempts }

// LoginLimiter throttles failed password logins per client IP and per account.
// The per-account limit is what stops a targeted guess against one user even
// when the attacker rotates IPs; the per-IP limit slows credential stuffing
// across many accounts from one source.
type LoginLimiter struct {
	Store         Store
	MaxPerIP      int64         // failed attempts allowed per IP per window (<=0 disables)
	MaxPerAccount int64         // failed attempts allowed per account per window (<=0 disables)
	Window        time.Duration // length of the counting window
	// OnError is called when the store fails; the limiter then fails open so a
	// Redis outage cannot lock everyone out. May be nil.
	OnError func(error)
}

func ipKey(ip string) string { return "login:ip:" + ip }

func accountKey(email string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return "login:acct:" + hex.EncodeToString(h[:])
}

func (l *LoginLimiter) report(err error) {
	if err != nil && l.OnError != nil {
		l.OnError(err)
	}
}

// Check returns a *LimitedError if either the IP or the account has used up
// its failures for the current window.
func (l *LoginLimiter) Check(ctx context.Context, ip, email string) error {
	if l == nil || l.Store == nil {
		return nil
	}
	check := func(key string, max int64) error {
		if max <= 0 {
			return nil
		}
		n, ttl, err := l.Store.Count(ctx, key)
		if err != nil {
			l.report(err)
			return nil
		}
		if n >= max {
			return &LimitedError{RetryAfter: ttl}
		}
		return nil
	}
	if ip != "" {
		if err := check(ipKey(ip), l.MaxPerIP); err != nil {
			return err
		}
	}
	return check(accountKey(email), l.MaxPerAccount)
}

// Failure records a failed attempt against the IP and the account.
func (l *LoginLimiter) Failure(ctx context.Context, ip, email string) {
	if l == nil || l.Store == nil {
		return
	}
	if ip != "" && l.MaxPerIP > 0 {
		l.report(l.Store.Incr(ctx, ipKey(ip), l.Window))
	}
	if l.MaxPerAccount > 0 {
		l.report(l.Store.Incr(ctx, accountKey(email), l.Window))
	}
}

// Success clears the account's failure count after a correct password. The IP
// counter is left alone so one valid login cannot reset a stuffing run.
func (l *LoginLimiter) Success(ctx context.Context, email string) {
	if l == nil || l.Store == nil {
		return
	}
	l.report(l.Store.Reset(ctx, accountKey(email)))
}
