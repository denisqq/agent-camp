package sqldb

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type poolSettings struct {
	maxOpen     int
	maxIdle     int
	maxLifetime time.Duration
	maxIdleTime time.Duration
}

func postgresPoolSettings() (poolSettings, error) {
	maxOpen, err := poolInt("CAMP_DATABASE_MAX_OPEN_CONNS", 8, 1)
	if err != nil {
		return poolSettings{}, err
	}
	maxIdle, err := poolInt("CAMP_DATABASE_MAX_IDLE_CONNS", min(2, maxOpen), 0)
	if err != nil {
		return poolSettings{}, err
	}
	if maxIdle > maxOpen {
		return poolSettings{}, fmt.Errorf("CAMP_DATABASE_MAX_IDLE_CONNS must not exceed CAMP_DATABASE_MAX_OPEN_CONNS")
	}
	lifetime, err := poolDuration("CAMP_DATABASE_CONN_MAX_LIFETIME", 30*time.Minute)
	if err != nil {
		return poolSettings{}, err
	}
	idleTime, err := poolDuration("CAMP_DATABASE_CONN_MAX_IDLE_TIME", 0)
	if err != nil {
		return poolSettings{}, err
	}
	return poolSettings{maxOpen: maxOpen, maxIdle: maxIdle, maxLifetime: lifetime, maxIdleTime: idleTime}, nil
}

func poolInt(key string, fallback, minimum int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < minimum {
		return 0, fmt.Errorf("%s must be an integer of at least %d", key, minimum)
	}
	return n, nil
}

func poolDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(key)
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%s must be a non-negative duration such as 30m", key)
	}
	return d, nil
}
