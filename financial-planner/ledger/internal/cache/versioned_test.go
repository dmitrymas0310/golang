package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	redisserver "github.com/alicebob/miniredis/v2/server"
)

func versionedClients(t *testing.T) (*miniredis.Miniredis, *Cache, *Cache) {
	t.Helper()
	server := miniredis.RunT(t)
	t.Setenv("REDIS_ADDR", server.Addr())
	t.Setenv("REDIS_DB", "0")
	t.Setenv("REDIS_PASSWORD", "")
	a, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	b, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return server, a, b
}

func TestVersionedCacheAcrossClients(t *testing.T) {
	server, a, b := versionedClients(t)
	ctx := t.Context()
	const key = "user:alice:budgets:list"
	_, version, found, err := a.GetVersioned(ctx, key)
	if err != nil || found || version == "" {
		t.Fatal(version, found, err)
	}
	if stored, err := a.SetIfVersion(ctx, key, []byte("old"), version, 30*time.Second); err != nil || !stored {
		t.Fatal(stored, err)
	}
	if server.TTL(key) != 30*time.Second {
		t.Fatal("incorrect TTL")
	}
	value, gotVersion, found, err := b.GetVersioned(ctx, key)
	if err != nil || !found || string(value) != "old" || gotVersion != version {
		t.Fatal(string(value), gotVersion, found, err)
	}
	if err := b.Invalidate(ctx, key); err != nil {
		t.Fatal(err)
	}
	if server.Exists(key) {
		t.Fatal("invalidation left cached data")
	}
	// Even a reader slower than the data TTL cannot resurrect its snapshot.
	server.FastForward(time.Hour)
	_, nextVersion, found, err := b.GetVersioned(ctx, key)
	if err != nil || found || nextVersion == version {
		t.Fatal(nextVersion, found, err)
	}
	if stored, err := a.SetIfVersion(ctx, key, []byte("old"), version, 30*time.Second); err != nil || stored {
		t.Fatal(stored, err)
	}
	if stored, err := b.SetIfVersion(ctx, key, []byte("new"), nextVersion, 30*time.Second); err != nil || !stored {
		t.Fatal(stored, err)
	}
	if stored, err := a.SetIfVersion(ctx, key, []byte("old"), version, 30*time.Second); err != nil || stored {
		t.Fatal(stored, err)
	}
	if value, _ := server.Get(key); value != "new" {
		t.Fatal("stale fill overwrote new data", value)
	}
}

func TestVersionLossRejectsOldFills(t *testing.T) {
	for _, loss := range []string{"version eviction", "flush"} {
		t.Run(loss, func(t *testing.T) {
			server, a, b := versionedClients(t)
			const key = "user:alice:budgets:list"
			_, version, _, err := a.GetVersioned(t.Context(), key)
			if err != nil {
				t.Fatal(err)
			}
			if stored, err := a.SetIfVersion(t.Context(), key, []byte("old"), version, time.Minute); err != nil || !stored {
				t.Fatal(stored, err)
			}
			if loss == "flush" {
				server.FlushAll()
			} else {
				server.Del(key + ":version")
			}
			if stored, err := a.SetIfVersion(t.Context(), key, []byte("old"), version, time.Minute); err != nil || stored {
				t.Fatal(stored, err)
			}
			_, nextVersion, found, err := b.GetVersioned(t.Context(), key)
			if err != nil || found || nextVersion == version {
				t.Fatal(nextVersion, found, err)
			}
			if stored, err := a.SetIfVersion(t.Context(), key, []byte("old"), version, time.Minute); err != nil || stored {
				t.Fatal(stored, err)
			}
		})
	}
}

func TestVersionedOperationsRespectCancellation(t *testing.T) {
	_, c, _ := versionedClients(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, err := c.GetVersioned(ctx, "key"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := c.SetIfVersion(ctx, "key", nil, "v", time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := c.Invalidate(ctx, "key"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestClientRecoversWhenRedisStartsLater(t *testing.T) {
	server, c, _ := versionedClients(t)
	address := server.Addr()
	server.Close()
	// New must retain a usable client even while Redis is unavailable.
	late, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { late.Close() })
	if _, _, _, err := late.GetVersioned(t.Context(), "key"); err == nil {
		t.Fatal("unavailable Redis unexpectedly answered")
	}
	if err := server.StartAddr(address); err != nil {
		t.Fatal(err)
	}
	for _, client := range []*Cache{c, late} {
		_, version, found, err := client.GetVersioned(t.Context(), "key")
		if err != nil || found {
			t.Fatal(found, err)
		}
		if stored, err := client.SetIfVersion(t.Context(), "key", []byte("[]"), version, time.Minute); err != nil || !stored {
			t.Fatal(stored, err)
		}
		if err := client.Invalidate(t.Context(), "key"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVersionedOperationsTimeout(t *testing.T) {
	server, c, _ := versionedClients(t)
	// Existing connections must be established before the server stops replying.
	if _, _, _, err := c.GetVersioned(t.Context(), "key"); err != nil {
		t.Fatal(err)
	}
	server.Server().SetPreHook(func(_ *redisserver.Peer, _ string, _ ...string) bool { return true })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, _, _, err := c.GetVersioned(ctx, "key"); err == nil {
		t.Fatal("blocked Redis did not time out")
	}
	if time.Since(started) > time.Second {
		t.Fatal("Redis ignored request deadline")
	}
}
