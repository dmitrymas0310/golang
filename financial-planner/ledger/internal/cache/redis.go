package cache

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const operationTimeout = 500 * time.Millisecond

var (
	mu     sync.RWMutex
	client *Cache
)

func optionsFromEnv() (*redis.Options, error) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	database := 0
	if value := os.Getenv("REDIS_DB"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 0 {
			return nil, errors.New("REDIS_DB must be a non-negative integer")
		}
		database = parsed
	}
	return &redis.Options{
		Addr:                  addr,
		DB:                    database,
		Password:              os.Getenv("REDIS_PASSWORD"),
		MaxRetries:            -1,
		DialTimeout:           operationTimeout,
		ReadTimeout:           operationTimeout,
		WriteTimeout:          operationTimeout,
		ContextTimeoutEnabled: true,
	}, nil
}

// Cache владеет отдельным клиентом Redis и не использует глобальное состояние.
type Cache struct {
	client *redis.Client
}

func New(ctx context.Context) (*Cache, error) {
	options, err := optionsFromEnv()
	if err != nil {
		return nil, err
	}
	connection := redis.NewClient(options)
	pingCtx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	if err := connection.Ping(pingCtx).Err(); err != nil {
		connection.Close()
		return nil, fmt.Errorf("connect to Redis: %w", err)
	}
	log.Printf("Redis connected: addr=%s db=%d", options.Addr, options.DB)
	return &Cache{client: connection}, nil
}

// Init оставлена для совместимости старых пакетных функций Ledger.
func Init(ctx context.Context) error {
	connection, err := New(ctx)
	if err != nil {
		return err
	}
	mu.Lock()
	previous := client
	client = connection
	mu.Unlock()
	if previous != nil {
		previous.Close()
	}
	return nil
}

func current() *Cache {
	mu.RLock()
	defer mu.RUnlock()
	return client
}

// Get возвращает found=false для отсутствующего ключа или неинициализированного кеша.
func Get(ctx context.Context, key string) ([]byte, bool, error) {
	return current().Get(ctx, key)
}

func (c *Cache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if c == nil {
		return nil, false, nil
	}
	connection := c.client
	if connection == nil {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	value, err := connection.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return value, true, nil
}

func Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return current().Set(ctx, key, value, ttl)
}

func (c *Cache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if c == nil {
		return nil
	}
	connection := c.client
	if connection == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return connection.Set(ctx, key, value, ttl).Err()
}

func Delete(ctx context.Context, key string) error {
	return current().Delete(ctx, key)
}

func (c *Cache) Delete(ctx context.Context, key string) error {
	if c == nil || c.client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	return c.client.Del(ctx, key).Err()
}

func Close() error {
	mu.Lock()
	previous := client
	client = nil
	mu.Unlock()
	if previous != nil {
		return previous.Close()
	}
	return nil
}

func (c *Cache) Close() error {
	if c == nil {
		return nil
	}
	return c.client.Close()
}
