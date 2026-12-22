package cache

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Random generations avoid reusing a version after eviction or a Redis restart.
// Generations have no TTL: a slow reader must never outlive its invalidation.
var getVersioned = redis.NewScript(`
local version = redis.call('GET', KEYS[2])
if not version then
    version = ARGV[1]
    redis.call('SET', KEYS[2], version)
    redis.call('DEL', KEYS[1])
end
return {version, redis.call('GET', KEYS[1])}
`)

var setIfVersion = redis.NewScript(`
if redis.call('GET', KEYS[2]) ~= ARGV[1] then
    return 0
end
redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3])
return 1
`)

var invalidate = redis.NewScript(`
redis.call('SET', KEYS[2], ARGV[1])
redis.call('DEL', KEYS[1])
return 1
`)

var errUnavailable = errors.New("Redis cache is not initialized")

func GetVersioned(ctx context.Context, key string) ([]byte, string, bool, error) {
	return current().GetVersioned(ctx, key)
}

// GetVersioned atomically reads both the generation and cached data. Losing a
// generation invalidates its data too, including entries from older releases.
func (c *Cache) GetVersioned(ctx context.Context, key string) ([]byte, string, bool, error) {
	if c == nil || c.client == nil {
		return nil, "", false, errUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	result, err := getVersioned.Run(ctx, c.client, []string{key, key + ":version"}, rand.Text()).Slice()
	if err != nil {
		return nil, "", false, err
	}
	version := result[0].(string)
	if result[1] == nil {
		return nil, version, false, nil
	}
	return []byte(result[1].(string)), version, true, nil
}

func SetIfVersion(ctx context.Context, key string, value []byte, version string, ttl time.Duration) (bool, error) {
	return current().SetIfVersion(ctx, key, value, version, ttl)
}

// SetIfVersion refuses stale fills from any Ledger replica. A missing generation
// is also a mismatch, so eviction cannot revive an old database snapshot.
func (c *Cache) SetIfVersion(ctx context.Context, key string, value []byte, version string, ttl time.Duration) (bool, error) {
	if c == nil || c.client == nil {
		return false, errUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	result, err := setIfVersion.Run(ctx, c.client, []string{key, key + ":version"}, version, value, ttl.Milliseconds()).Int()
	return result == 1, err
}

func Invalidate(ctx context.Context, key string) error {
	return current().Invalidate(ctx, key)
}

// Invalidate changes the generation and deletes the value in one Redis command.
func (c *Cache) Invalidate(ctx context.Context, key string) error {
	if c == nil || c.client == nil {
		return errUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return invalidate.Run(ctx, c.client, []string{key, key + ":version"}, rand.Text()).Err()
}
