package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	latestReleaseURL = "https://api.github.com/repos/developaaah/pgp-manager/releases/latest"
	requestTimeout   = 8 * time.Second
)

// NewerRelease returns "" when currentVersion is up to date or a development build.
func NewerRelease(ctx context.Context, currentVersion string) (string, error) {
	if !strings.HasPrefix(currentVersion, "v") {
		return "", nil
	}
	latest, err := latestRelease(ctx, currentVersion)
	if err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	if !versionLess(currentVersion, latest) {
		return "", nil
	}
	return latest, nil
}

func latestRelease(ctx context.Context, currentVersion string) (tag string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "pgp-manager/"+currentVersion)

	client := &http.Client{Timeout: requestTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("server returned status %d", resp.StatusCode)
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return "", fmt.Errorf("decode release: %w", err)
	}
	return release.TagName, nil
}

func versionLess(a, b string) bool {
	partsA, partsB := parseVersion(a), parseVersion(b)
	for i := range partsA {
		if partsA[i] != partsB[i] {
			return partsA[i] < partsB[i]
		}
	}
	return false
}

func parseVersion(version string) [3]int {
	var numbers [3]int
	for i, part := range strings.SplitN(strings.TrimPrefix(version, "v"), ".", len(numbers)) {
		digits, _, _ := strings.Cut(part, "-")
		if number, err := strconv.Atoi(digits); err == nil {
			numbers[i] = number
		}
	}
	return numbers
}
