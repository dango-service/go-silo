package silo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestServicesPreserveOriginalClientMethods(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]string{
			"/api/v2/profiles":                            `{"items":[{"id":"p","name":"Profile"}]}`,
			"/api/v2/user/libraries":                      `{"items":[{"id":"l","name":"Series","type":"series"}]}`,
			"/api/v2/progress":                            `{"items":[{"media_item_id":"i","completed":true,"updated_at":""}]}`,
			"/api/v2/catalog/items/i":                     `{"content_id":"i","type":"series"}`,
			"/api/v2/catalog/items/i/collections":         `{"items":[{"title":"Collection"}]}`,
			"/api/v2/catalog/series/i/seasons":            `{"items":[{"season_number":1,"episode_count":2}]}`,
			"/api/v2/catalog/series/i/seasons/1/episodes": `{"items":[{"content_id":"e","season_number":1,"episode_number":1}]}`,
		}[r.URL.Path]
		if body == "" {
			t.Error("unexpected service endpoint")
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, "sa_fixture", WithProfile("p"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, fixture := range []struct {
		name            string
		legacy, service func() (any, error)
	}{
		{"profiles", func() (any, error) { return c.Profiles(ctx) }, func() (any, error) { return c.Accounts.Profiles(ctx) }},
		{"libraries", func() (any, error) { return c.Libraries(ctx) }, func() (any, error) { return c.Library.List(ctx) }},
		{"progress", func() (any, error) { return c.CompletedProgress(ctx, "l", "", 1) }, func() (any, error) { return c.Playback.CompletedProgress(ctx, "l", "", 1) }},
		{"item", func() (any, error) { return c.Item(ctx, "i") }, func() (any, error) { return c.Catalog.Item(ctx, "i") }},
		{"collections", func() (any, error) { return c.Collections(ctx, "i") }, func() (any, error) { return c.Catalog.Collections(ctx, "i") }},
		{"seasons", func() (any, error) { return c.Seasons(ctx, "i", "l") }, func() (any, error) { return c.Catalog.Seasons(ctx, "i", "l") }},
		{"episodes", func() (any, error) { return c.Episodes(ctx, "i", "l", 1) }, func() (any, error) { return c.Catalog.Episodes(ctx, "i", "l", 1) }},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			a, err := fixture.legacy()
			if err != nil {
				t.Fatal(err)
			}
			b, err := fixture.service()
			if err != nil || !reflect.DeepEqual(a, b) {
				t.Fatal(a, b, err)
			}
		})
	}
}

func TestTransportPreservesQuotaDelayAndBodyBudget(t *testing.T) {
	for _, kind := range []string{"quota", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if kind == "quota" {
					w.Header().Set("Retry-After", "3")
					w.WriteHeader(429)
					return
				}
				fmt.Fprint(w, `{"items":[]}`+strings.Repeat(" ", 8<<20))
			}))
			defer srv.Close()
			c, _ := NewClient(srv.URL, "sa_fixture", WithProfile("p"))
			_, err := c.Lists.ListWatchlist(context.Background(), ListRequest{Limit: 1})
			if err == nil {
				t.Fatal("budget or quota was silently accepted")
			}
			if kind == "quota" {
				var status *HTTPError
				if !errors.As(err, &status) || status.StatusCode != 429 || status.RetryAfter != 3*time.Second {
					t.Fatal(err)
				}
			}
		})
	}
}
