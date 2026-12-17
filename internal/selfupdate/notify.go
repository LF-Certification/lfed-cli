package selfupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	checkInterval = 24 * time.Hour

	// checkTimeout bounds the delay that the check adds to a command.
	checkTimeout = 2 * time.Second
)

// NewerRelease returns the version of the newest release when it is newer
// than running, and "" when it is not.
//
// It contacts GitHub at most once in 24 hours. The file update-check in the
// lfed cache directory holds the time of the last attempt. The attempt is
// recorded before the request, so a failed check also waits 24 hours and a
// host without network pays checkTimeout once in that time.
func (c *Client) NewerRelease(ctx context.Context, running string) (string, error) {
	current, err := releaseVersion(running)
	if err != nil {
		return "", nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	stamp := filepath.Join(dir, "lfed", "update-check")
	// #nosec G304 -- reads update-check timestamp under os.UserCacheDir
	if data, err := os.ReadFile(stamp); err == nil {
		last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
		if err == nil && time.Since(last) < checkInterval {
			return "", nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(stamp), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(stamp, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	latest, err := c.Latest(ctx)
	if err != nil {
		return "", fmt.Errorf("check for a newer lfed: %w", err)
	}
	if !latest.GreaterThan(current) {
		return "", nil
	}
	return latest.String(), nil
}
