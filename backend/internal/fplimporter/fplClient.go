package fplimporter

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ErrNotAvailableYet is returned when FPL responds 404 for a resource that only
// becomes public later — most importantly entry picks, which stay hidden until
// the gameweek deadline passes.
var ErrNotAvailableYet = fmt.Errorf("resource not published by FPL yet")

// ErrNeedsAuth is returned for endpoints that require a logged-in session.
var ErrNeedsAuth = fmt.Errorf("endpoint requires an authenticated FPL session")

const fplBase = "https://fantasy.premierleague.com/api"

// FPL rejects requests carrying Go's default User-Agent, so every call goes
// through this helper.
const userAgent = "Mozilla/5.0 (compatible; fpl-assistant/1.0)"

var httpClient = &http.Client{Timeout: 20 * time.Second}

// getJSON fetches url and decodes it into out. cookie may be empty; when set it
// is sent verbatim as the Cookie header so authenticated endpoints work.
func getJSON(ctx context.Context, url, cookie string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch %s: %w", url, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrNotAvailableYet
	case http.StatusForbidden, http.StatusUnauthorized:
		return ErrNeedsAuth
	default:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("fetch %s: HTTP %d: %s", url, resp.StatusCode, string(b))
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode %s: %w", url, err)
	}
	return nil
}
