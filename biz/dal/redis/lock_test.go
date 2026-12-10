package redis

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
)

func TestTryLockAcquires(t *testing.T) {
	for _, duration := range []time.Duration{30 * time.Minute, 10 * time.Second} {
		t.Run(duration.String(), func(t *testing.T) {
			startLockTestRedis(t)
			lock := NewLock(context.Background(), "test:lock", "owner", duration)
			if !lock.TryLock() {
				t.Fatalf("could not acquire a lock with TTL %s", duration)
			}
		})
	}
}

func TestTryLockRejectsContenderBeforeExpiry(t *testing.T) {
	const duration = 500 * time.Millisecond
	server, contender := setUpHeldLock(t, duration)

	server.FastForward(duration - time.Millisecond)
	if contender.TryLock() {
		t.Fatal("a second owner acquired the lock before its TTL elapsed")
	}
}

func TestTryLockAllowsContenderAfterExpiry(t *testing.T) {
	const duration = 500 * time.Millisecond
	server, contender := setUpHeldLock(t, duration)

	server.FastForward(duration)
	if !contender.TryLock() {
		t.Fatal("the lock was still held after its TTL elapsed")
	}
}

func setUpHeldLock(t *testing.T, duration time.Duration) (*miniredis.Miniredis, *Lock) {
	t.Helper()
	server := startLockTestRedis(t)
	ctx := context.Background()
	const key = "test:lock"
	if !NewLock(ctx, key, "owner", duration).TryLock() {
		t.Fatalf("test setup could not acquire a lock with TTL %s", duration)
	}
	return server, NewLock(ctx, key, "contender", duration)
}

func startLockTestRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous := RedisClient
	RedisClient = client
	t.Cleanup(func() {
		RedisClient = previous
		client.Close()
	})
	return server
}
