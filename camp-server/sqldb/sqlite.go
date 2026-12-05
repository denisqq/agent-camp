package sqldb

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Driver pragmas run whenever database/sql opens a physical connection.
func sqliteSource(source string) (string, error) {
	timeout := 5 * time.Second
	if value := os.Getenv("CAMP_SQLITE_BUSY_TIMEOUT"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d < 0 || d%time.Millisecond != 0 || d.Milliseconds() > math.MaxInt32 {
			return "", fmt.Errorf("CAMP_SQLITE_BUSY_TIMEOUT must be a non-negative whole number of milliseconds up to %dms", math.MaxInt32)
		}
		timeout = d
	}
	path, query, _ := strings.Cut(source, "?")
	options, err := url.ParseQuery(query)
	if err != nil {
		return "", fmt.Errorf("invalid SQLite connection options")
	}
	options.Set("_timeout", strconv.FormatInt(timeout.Milliseconds(), 10))
	options.Set("_journal", "WAL")
	options.Set("_fk", "ON")
	switch mode := strings.ToUpper(os.Getenv("CAMP_SQLITE_SYNCHRONOUS")); mode {
	case "":
	case "NORMAL", "FULL", "EXTRA":
		options.Set("_sync", mode)
	default:
		return "", fmt.Errorf("CAMP_SQLITE_SYNCHRONOUS must be NORMAL, FULL or EXTRA")
	}
	return path + "?" + options.Encode(), nil
}
