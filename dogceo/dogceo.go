// Package dogceo is the library behind the dogceo command line:
// the HTTP client, request shaping, and the typed data models for
// the Dog CEO's Dog API (dog.ceo).
package dogceo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Host is the site this client talks to.
const Host = "dog.ceo"

// Config holds all tunable parameters for the Client.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Timeout   time.Duration
	Retries   int
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() Config {
	return Config{
		BaseURL:   "https://dog.ceo",
		UserAgent: "Mozilla/5.0 (compatible; dogceo-cli/dev; +https://github.com/tamnd/dogceo-cli)",
		Rate:      300 * time.Millisecond,
		Timeout:   15 * time.Second,
		Retries:   3,
	}
}

// Client talks to dog.ceo over HTTP.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client configured with cfg.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// extractBreedFromURL extracts the breed name from a dog.ceo image URL.
// URL format: https://images.dog.ceo/breeds/{breed}/{filename}
// Sub-breed dirs look like "hound-afghan"; return "hound/afghan".
func extractBreedFromURL(url string) string {
	// find /breeds/ segment
	const marker = "/breeds/"
	idx := strings.Index(url, marker)
	if idx < 0 {
		return ""
	}
	rest := url[idx+len(marker):]
	// next segment is the breed directory name
	end := strings.Index(rest, "/")
	if end >= 0 {
		rest = rest[:end]
	}
	// "hound-afghan" -> "hound/afghan"
	return strings.ReplaceAll(rest, "-", "/")
}

// Random fetches count random dog images. If breed is non-empty, images come
// from that breed (or breed/sub-breed). count must be >= 1.
func (c *Client) Random(ctx context.Context, breed string, count int) ([]Image, error) {
	if count < 1 {
		count = 1
	}
	var u string
	if breed == "" {
		if count == 1 {
			u = c.cfg.BaseURL + "/api/breeds/image/random"
		} else {
			u = fmt.Sprintf("%s/api/breeds/image/random/%d", c.cfg.BaseURL, count)
		}
	} else {
		// breed may be "hound/afghan"
		parts := strings.SplitN(breed, "/", 2)
		if count == 1 {
			u = fmt.Sprintf("%s/api/breed/%s/images/random", c.cfg.BaseURL, strings.Join(parts, "/"))
		} else {
			u = fmt.Sprintf("%s/api/breed/%s/images/random/%d", c.cfg.BaseURL, strings.Join(parts, "/"), count)
		}
	}
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	// response is either {"message":"url",...} or {"message":["url",...],...}
	return decodeImageResponse(body)
}

// Breeds fetches all dog breeds sorted alphabetically.
// limit=0 returns all breeds.
func (c *Client) Breeds(ctx context.Context, limit int) ([]Breed, error) {
	u := c.cfg.BaseURL + "/api/breeds/list/all"
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp breedsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode breeds: %w", err)
	}
	names := make([]string, 0, len(resp.Message))
	for name := range resp.Message {
		names = append(names, name)
	}
	sort.Strings(names)
	if limit > 0 && limit < len(names) {
		names = names[:limit]
	}
	items := make([]Breed, 0, len(names))
	for _, name := range names {
		subs := resp.Message[name]
		if subs == nil {
			subs = []string{}
		}
		items = append(items, Breed{
			Name:      name,
			SubBreeds: subs,
		})
	}
	return items, nil
}

// Images fetches all images for the given breed (or breed/sub-breed).
// limit=0 returns all images; limit>0 truncates client-side.
func (c *Client) Images(ctx context.Context, breed string, limit int) ([]Image, error) {
	// breed may be "hound/afghan"
	parts := strings.SplitN(breed, "/", 2)
	u := fmt.Sprintf("%s/api/breed/%s/images", c.cfg.BaseURL, strings.Join(parts, "/"))
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	items, err := decodeImageResponse(body)
	if err != nil {
		return nil, err
	}
	if limit > 0 && limit < len(items) {
		items = items[:limit]
	}
	return items, nil
}

// SubBreeds fetches the list of sub-breeds for a given breed.
func (c *Client) SubBreeds(ctx context.Context, breed string) ([]Breed, error) {
	u := fmt.Sprintf("%s/api/breed/%s/list", c.cfg.BaseURL, breed)
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp imagesResponse // reuse: message is []string
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode sub-breeds: %w", err)
	}
	items := make([]Breed, 0, len(resp.Message))
	for _, sub := range resp.Message {
		items = append(items, Breed{
			Name:      breed + "/" + sub,
			SubBreeds: []string{},
		})
	}
	return items, nil
}

// decodeImageResponse handles both single-string and array message formats.
func decodeImageResponse(body []byte) ([]Image, error) {
	// try array first
	var arrResp imagesResponse
	if err := json.Unmarshal(body, &arrResp); err == nil && arrResp.Message != nil {
		items := make([]Image, 0, len(arrResp.Message))
		for _, u := range arrResp.Message {
			items = append(items, Image{URL: u, Breed: extractBreedFromURL(u)})
		}
		return items, nil
	}
	// try single string
	var singleResp randomResponse
	if err := json.Unmarshal(body, &singleResp); err == nil && singleResp.Message != "" {
		return []Image{{URL: singleResp.Message, Breed: extractBreedFromURL(singleResp.Message)}}, nil
	}
	return nil, fmt.Errorf("decode image response: unexpected format")
}

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	return b, err != nil, err
}

func (c *Client) pace() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Rate <= 0 {
		return
	}
	if wait := c.cfg.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	return min(time.Duration(attempt)*500*time.Millisecond, 5*time.Second)
}
