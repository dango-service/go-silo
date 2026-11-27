// Package silo implements the native Silo v2 read contract. It never writes
// playback state to the source server.
package silo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	base           string
	token, profile string
	http           *http.Client
}

type ClientOption func(*clientOptions)
type clientOptions struct {
	profile string
	http    *http.Client
}

// HTTPError reports transport status without retaining credentials or bodies.
type HTTPError struct {
	StatusCode int
	Endpoint   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("Silo %s returned HTTP %d (check API key permissions and selected profile)", e.Endpoint, e.StatusCode)
}

func WithProfile(profileID string) ClientOption {
	return func(o *clientOptions) { o.profile = profileID }
}
func WithHTTPClient(client *http.Client) ClientOption {
	return func(o *clientOptions) { o.http = client }
}

// NewClient uses a durable Silo API key (Authorization: Bearer sa_...). Profile keys
// and account keys are both accepted, but a profile is always selected explicitly.
func NewClient(base, token string, options ...ClientOption) (*Client, error) {
	var opts clientOptions
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("Silo requires an HTTP(S) server base URL without credentials, query or fragment")
	}
	if strings.HasSuffix(u.Path, "/api/v2") {
		u.Path = strings.TrimSuffix(u.Path, "/api/v2")
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("Silo API key is required")
	}
	if !strings.HasPrefix(strings.TrimSpace(token), "sa_") {
		return nil, fmt.Errorf("use a durable Silo API key (sa_...), not a temporary login token")
	}
	h := http.Client{Timeout: 15 * time.Second}
	if opts.http != nil {
		h = *opts.http
	}
	if h.Timeout <= 0 {
		h.Timeout = 15 * time.Second
	}
	// Never forward a key to a reverse proxy's login page or another origin.
	h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: u.String(), token: strings.TrimSpace(token), profile: strings.TrimSpace(opts.profile), http: &h}, nil
}

type Page struct {
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}
type Collection[T any] struct {
	Items []T  `json:"items"`
	Page  Page `json:"page"`
}

func (c *Collection[T]) UnmarshalJSON(data []byte) error {
	var raw struct {
		Items *[]T `json:"items"`
		Page  Page `json:"page"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Items == nil {
		return fmt.Errorf("missing Silo v2 items array")
	}
	c.Items, c.Page = *raw.Items, raw.Page
	return nil
}

type Profile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	HasPIN bool   `json:"has_pin"`
}
type Library struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}
type Progress struct {
	ItemID    string  `json:"media_item_id"`
	Completed bool    `json:"completed"`
	UpdatedAt string  `json:"updated_at"`
	Position  float64 `json:"position_seconds"`
	Duration  float64 `json:"duration_seconds"`
}

func (p *Progress) UnmarshalJSON(data []byte) error {
	type wireProgress Progress
	var value wireProgress
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if value.ItemID == "" || fields["completed"] == nil || string(fields["completed"]) == "null" || fields["updated_at"] == nil {
		return fmt.Errorf("Silo progress is missing its item, completed flag or source timestamp")
	}
	*p = Progress(value)
	return nil
}

type Item struct {
	ID            string   `json:"content_id"`
	Type          string   `json:"type"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"original_title"`
	SeriesID      string   `json:"series_id"`
	SeriesTitle   string   `json:"series_title"`
	TVDB          string   `json:"tvdb_id"`
	TMDB          string   `json:"tmdb_id"`
	IMDB          string   `json:"imdb_id"`
	Year          int      `json:"year"`
	Season        *int     `json:"season_number"`
	Episode       *int     `json:"episode_number"`
	Genres        []string `json:"genres"`
	Keywords      []string `json:"keywords"`
	Poster        string   `json:"poster_url"`
}

type Season struct {
	Number int `json:"season_number"`
	Count  int `json:"episode_count"`
}
type Episode struct {
	ID      string `json:"content_id"`
	Season  int    `json:"season_number"`
	Number  int    `json:"episode_number"`
	Title   string `json:"title"`
	TVDB    string `json:"tvdb_id"`
	TMDB    string `json:"tmdb_id"`
	IMDB    string `json:"imdb_id"`
	Aired   string `json:"air_date"`
	Runtime int    `json:"runtime"`
}

func (c *Client) Seasons(ctx context.Context, series, library string) ([]Season, error) {
	var result Collection[Season]
	err := c.get(ctx, "catalog/series/"+url.PathEscape(series)+"/seasons", url.Values{"library_id": {library}, "include_artwork": {"false"}}, &result)
	if err == nil && result.Page.HasMore {
		err = fmt.Errorf("Silo season list is incomplete")
	}
	return result.Items, err
}
func (c *Client) Episodes(ctx context.Context, series, library string, season int) ([]Episode, error) {
	var result Collection[Episode]
	err := c.get(ctx, fmt.Sprintf("catalog/series/%s/seasons/%d/episodes", url.PathEscape(series), season), url.Values{"library_id": {library}}, &result)
	if err == nil && result.Page.HasMore {
		err = fmt.Errorf("Silo episode list is incomplete")
	}
	return result.Items, err
}

func (c *Client) get(ctx context.Context, endpoint string, q url.Values, out any) error {
	u := c.base + "/api/v2/" + endpoint
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Accept", "application/json")
	r.Header.Set("X-Silo-Client", "Dango")
	if c.profile != "" {
		r.Header.Set("X-Profile-Id", c.profile)
	}
	res, err := c.http.Do(r)
	if err != nil {
		return fmt.Errorf("Silo request failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &HTTPError{StatusCode: res.StatusCode, Endpoint: endpoint}
	}
	const maxBody = 8 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(b) > maxBody {
		return fmt.Errorf("Silo response exceeds 8 MiB")
	}
	if err = json.NewDecoder(bytes.NewReader(b)).Decode(out); err != nil {
		return fmt.Errorf("invalid Silo v2 response for %s: %w", endpoint, err)
	}
	return nil
}

func (c *Client) Profiles(ctx context.Context) ([]Profile, error) {
	var result Collection[Profile]
	err := c.get(ctx, "profiles", nil, &result)
	if err == nil && result.Page.HasMore {
		err = fmt.Errorf("Silo profile list is incomplete")
	}
	return result.Items, err
}
func (c *Client) Libraries(ctx context.Context) ([]Library, error) {
	var result Collection[Library]
	err := c.get(ctx, "user/libraries", nil, &result)
	if err == nil && result.Page.HasMore {
		err = fmt.Errorf("Silo library list is incomplete")
	}
	return result.Items, err
}
func (c *Client) CompletedProgress(ctx context.Context, library, cursor string, limit int) (Collection[Progress], error) {
	var result Collection[Progress]
	if c.profile == "" || strings.TrimSpace(library) == "" || limit < 1 || limit > 200 {
		return result, fmt.Errorf("Silo completed progress requires an explicit profile, library and a limit between 1 and 200")
	}
	q := url.Values{"status": {"completed"}, "library_id": {library}, "limit": {fmt.Sprint(limit)}}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	err := c.get(ctx, "progress", q, &result)
	return result, err
}
func (c *Client) Item(ctx context.Context, id string) (*Item, error) {
	var result Item
	err := c.get(ctx, "catalog/items/"+url.PathEscape(id), nil, &result)
	if err == nil && (result.ID != id || result.Type == "") {
		return nil, fmt.Errorf("Silo returned metadata for a different item")
	}
	return &result, err
}
func (c *Client) Collections(ctx context.Context, id string) ([]string, error) {
	var result Collection[struct {
		Title string `json:"title"`
		Name  string `json:"name"`
	}]
	err := c.get(ctx, "catalog/items/"+url.PathEscape(id)+"/collections", nil, &result)
	if err != nil {
		return nil, err
	}
	if result.Page.HasMore {
		return nil, fmt.Errorf("Silo collection scope is incomplete")
	}
	names := make([]string, 0, len(result.Items))
	for _, v := range result.Items {
		if v.Title != "" {
			names = append(names, v.Title)
		} else {
			names = append(names, v.Name)
		}
	}
	return names, nil
}
