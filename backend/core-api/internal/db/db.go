package db

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// AreaCountry is the deployment's country (ISO 3166-1 alpha-2): place names
// come from its own administrative areas.
var AreaCountry = "NG"

// OutsideCountry, when set, reports the country a point is in if that is
// not the deployment's own (see geo.Locator). Incidents there are named
// after that country, not after the nearest home area.
var OutsideCountry func(lon, lat float64) (iso2, name string, outside bool)

var (
	Pool          *pgxpool.Pool
	RedisClient   *redis.Client
	RedisDisabled bool
)

// InitRedis initializes the Redis client with resilience
func InitRedis() error {
	redisAddr := os.Getenv("REDIS_URL")
	if redisAddr == "" {
		redisAddr = "redis:6379"
	}

	RedisClient = redis.NewClient(&redis.Options{
		Addr:            redisAddr,
		MaxRetries:      2,
		MinIdleConns:    5,
		ConnMaxIdleTime: 5 * time.Minute,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := RedisClient.Ping(ctx).Err(); err != nil {
		RedisDisabled = true
		return fmt.Errorf("unable to ping redis (marking DISBLED): %w", err)
	}

	log.Println("✅ Redis connection established")
	return nil
}

// InitDB initializes the database connection pool
func InitDB() error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return fmt.Errorf("DATABASE_URL environment variable is not set")
	}

	config, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return fmt.Errorf("unable to parse database URL: %w", err)
	}
	config.MaxConns = PoolSize(dbURL, os.Getenv("NSP_DB_POOL_SIZE"), runtime.NumCPU())

	Pool, err = pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return fmt.Errorf("unable to create connection pool: %w", err)
	}

	// Test the connection
	if err := Pool.Ping(context.Background()); err != nil {
		return fmt.Errorf("unable to ping database: %w", err)
	}

	log.Printf("✅ Database connection established (pool of %d connections)", config.MaxConns)
	return nil
}

// maxDatabasePoolConns is a hard per-process ceiling. Deployments should
// size pools against the database's connection budget and replica count;
// accepting unbounded values risks exhausting the database.
const maxDatabasePoolConns = 256

// boundedPoolSize validates a parsed connection count before converting it
// to the driver's int32 type. Invalid values use the safe default; excessive
// values are capped to the hard per-process ceiling.
func boundedPoolSize(n int) int32 {
	if n < 1 {
		return 4
	}
	if n > maxDatabasePoolConns {
		return maxDatabasePoolConns
	}
	return int32(n)
}

// PoolSize is how many connections the ordinary pool may open: the
// database URL's pool_max_conns when it names one, else NSP_DB_POOL_SIZE,
// else the driver's default (4, or one per CPU). A larger pool is not
// faster when the database is the busy part: in CI's load test 16
// connections made requests wait longer than 4 did. nsp_db_pool_* in
// /metrics shows whether requests wait for a connection. Values are capped
// at maxDatabasePoolConns per process.
func PoolSize(dbURL, setting string, cpus int) int32 {
	if strings.Contains(dbURL, "pool_max_conns") {
		if c, err := pgxpool.ParseConfig(dbURL); err == nil && c.MaxConns > 0 {
			return boundedPoolSize(int(c.MaxConns))
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(setting)); err == nil {
		return boundedPoolSize(n)
	}
	return boundedPoolSize(max(4, cpus))
}

// FastPool is the SOS fast lane: a few connections kept for SOS reports and
// sensor events only, so a surge of routine requests that takes every
// connection in Pool cannot make an SOS wait for one. Its transactions ask
// CockroachDB's admission control for critical priority, so an overloaded
// cluster serves them first. Nil until InitFastPool; callers fall back to
// Pool.
var FastPool *pgxpool.Pool

// InitFastPool opens the fast lane (NSP_SOS_POOL_SIZE connections,
// default 4).
func InitFastPool() error {
	config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	size := 4
	if n, err := strconv.Atoi(os.Getenv("NSP_SOS_POOL_SIZE")); err == nil {
		size = n
	}
	maxConns := boundedPoolSize(size)
	config.MaxConns, config.MinConns = maxConns, min(maxConns, 2)
	config.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		// Older CockroachDB versions do not know the setting; the lane still
		// has its own connections.
		_, _ = c.Exec(ctx, `SET default_transaction_quality_of_service = critical`)
		return nil
	}
	FastPool, err = pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		return err
	}
	log.Printf("🚑 SOS fast lane: %d reserved database connections at critical priority", maxConns)
	return nil
}

// Fast is the fast lane, or Pool when there is none.
func Fast() *pgxpool.Pool {
	if FastPool != nil {
		return FastPool
	}
	return Pool
}

// Close closes the database connection pool
func Close() {
	if FastPool != nil {
		FastPool.Close()
	}
	if Pool != nil {
		Pool.Close()
	}
	if RedisClient != nil {
		RedisClient.Close()
	}
}
