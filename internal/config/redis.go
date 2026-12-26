package config

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// RDB is the global Redis client instance (kept for backward compatibility if needed).
var RDB *redis.Client

// ConnectRedis initializes and returns the Redis client.
func ConnectRedis() *redis.Client {
	redisURL := strings.TrimSpace(os.Getenv("REDIS_URL"))
	if redisURL == "" {
		// Fallback to local default if REDIS_URL is not set in development
		redisURL = "redis://localhost:6379"
		log.Println("REDIS_URL not set, falling back to default: redis://localhost:6379")
	}

	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatalf("Invalid REDIS_URL configuration: %v", err)
	}

	client := redis.NewClient(opt)

	// Test the connection with a short timeout context
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		log.Fatalf("Failed to connect to Redis server: %v", err)
	}

	log.Println("Connected to Redis successfully")

	// Assign to global variable for global accessibility if your legacy code requires it
	RDB = client
	return client
}
