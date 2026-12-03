// One-off DB wipe — drops user data so the new vault-wired flow starts clean.
// Run via: go run ./cmd/wipe (DATABASE_URL + REDIS_URL must be set in env).
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx := context.Background()

	pgURL := os.Getenv("DATABASE_URL")
	if pgURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL not set")
		os.Exit(1)
	}
	pool, err := pgxpool.New(ctx, pgURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pg connect:", err)
		os.Exit(1)
	}
	defer pool.Close()

	tables := []string{"audit_log", "transactions", "vouchers", "devices", "users"}
	for _, t := range tables {
		if _, err := pool.Exec(ctx, fmt.Sprintf("DROP TABLE IF EXISTS %s CASCADE", t)); err != nil {
			fmt.Fprintf(os.Stderr, "drop %s: %v\n", t, err)
			os.Exit(1)
		}
		fmt.Println("dropped", t)
	}

	if rURL := os.Getenv("REDIS_URL"); rURL != "" {
		opt, err := redis.ParseURL(rURL)
		if err != nil {
			fmt.Fprintln(os.Stderr, "redis parse:", err)
			os.Exit(1)
		}
		rdb := redis.NewClient(opt)
		defer rdb.Close()
		keys := []string{"listener:last_block"}
		nukePatterns := []string{"voucher:nonce:*", "voucher:quota:*", "otp:*", "jwt:blacklist:*"}
		for _, k := range keys {
			rdb.Del(ctx, k)
			fmt.Println("redis del", k)
		}
		for _, pat := range nukePatterns {
			iter := rdb.Scan(ctx, 0, pat, 0).Iterator()
			for iter.Next(ctx) {
				rdb.Del(ctx, iter.Val())
			}
			fmt.Println("redis cleared", pat)
		}
	}

	fmt.Println("wipe complete")
}
