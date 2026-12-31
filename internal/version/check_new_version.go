package version

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/go-version"
)

const lastVersionURL = "https://api.github.com/repos/evg4b/uncors/releases/latest"

type versionInfo struct {
	Version string `json:"tag_name"`
}

func (checker *Checker) CheckNewVersion(ctx context.Context) (string, bool) {
	current, err := version.NewVersion(checker.currentVersion)
	if err != nil {
		return "", false
	}

	latest, err := checker.fetchLatest(ctx)
	if err != nil {
		return "", false
	}

	if !latest.GreaterThan(current) {
		return "", false
	}

	return latest.String(), true
}

func (checker *Checker) fetchLatest(ctx context.Context) (*version.Version, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, lastVersionURL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("failed to build the version check request: %w", err)
	}

	response, err := checker.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("version check request failed: %w", err)
	}

	defer response.Body.Close()

	lastVersionInfo := versionInfo{}

	err = json.NewDecoder(response.Body).Decode(&lastVersionInfo)
	if err != nil {
		return nil, fmt.Errorf("failed to parse the version check response: %w", err)
	}

	lastVersion, err := version.NewVersion(lastVersionInfo.Version)
	if err != nil {
		return nil, fmt.Errorf("failed to parse the latest version: %w", err)
	}

	return lastVersion, nil
}
