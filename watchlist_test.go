package silo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListsReadBothNativeListsWithOpaqueCursors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("X-Profile-Id") != "chosen" || r.Header.Get("Authorization") != "Bearer sa_fixture" {
			t.Error("list read lost scope or attempted mutation")
		}
		switch r.URL.Path {
		case "/api/v2/watchlist":
			if r.URL.Query().Get("cursor") != "opaque/first+?" || r.URL.Query().Get("limit") != "2" {
				t.Error("opaque page request changed")
			}
			fmt.Fprint(w, `{"items":[{"content_id":"native","type":"series","title":"Available","added_at":"2020-01-01T00:00:00Z"}],"page":{"has_more":true,"next_cursor":"next"}}`)
		case "/api/v2/watchlist/titles":
			fmt.Fprint(w, `{"items":[{"media_type":"movie","tmdb_id":123,"title":"External","added_at":"2020-02-01T00:00:00.123Z","status":"future_status"}],"page":{"has_more":false}}`)
		case "/api/v2/capabilities/personal-lists":
			fmt.Fprint(w, `{"membership_supported":true,"revision":"opaque","state":"available","allowed":true}`)
		default:
			t.Error("unexpected API call")
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, "sa_fixture", WithProfile("chosen"))
	if err != nil {
		t.Fatal(err)
	}
	available, err := c.Lists.ListWatchlist(context.Background(), ListRequest{Limit: 2, Cursor: "opaque/first+?"})
	if err != nil || len(available.Items) != 1 || available.Items[0].ID != "native" || !available.Page.HasMore {
		t.Fatal(available, err)
	}
	external, err := c.Lists.ListWatchlistTitles(context.Background(), ListRequest{Limit: 2})
	if err != nil || len(external.Items) != 1 || external.Items[0].TMDB != 123 || external.Items[0].Status != "future_status" {
		t.Fatal(external, err)
	}
	capability, err := c.Lists.Capabilities(context.Background())
	if err != nil || !capability.Allowed || !capability.MembershipSupported {
		t.Fatal(capability, err)
	}
}

func TestListContractRejectsIncompleteEvidence(t *testing.T) {
	for _, fixture := range []struct {
		name, path, body string
		status           int
	}{
		{"missing_envelope", "watchlist", `{}`, 200},
		{"null_envelope", "watchlist", `{"items":null}`, 200},
		{"missing_identity", "watchlist", `{"items":[{"type":"series"}]}`, 200},
		{"stalled_page", "watchlist", `{"items":[],"page":{"has_more":true,"next_cursor":"same"}}`, 200},
		{"external_namespace", "watchlist/titles", `{"items":[{"media_type":"episode","tmdb_id":1,"title":"Wrong","status":"active","added_at":"2020-01-01T00:00:00Z"}]}`, 200},
		{"missing_capability", "capabilities/personal-lists", `{"state":"available","revision":"r"}`, 200},
		{"denied", "watchlist", `{"secret":"not returned"}`, 403},
		{"quota", "watchlist", `{}`, 429},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(fixture.status)
				fmt.Fprint(w, fixture.body)
			}))
			defer srv.Close()
			c, _ := NewClient(srv.URL, "sa_fixture", WithProfile("p"))
			var err error
			switch fixture.path {
			case "watchlist":
				_, err = c.Lists.ListWatchlist(context.Background(), ListRequest{Limit: 1, Cursor: "same"})
			case "watchlist/titles":
				_, err = c.Lists.ListWatchlistTitles(context.Background(), ListRequest{Limit: 1})
			default:
				_, err = c.Lists.Capabilities(context.Background())
			}
			if err == nil {
				t.Fatal("incomplete evidence accepted")
			}
			if fixture.status != 200 {
				var status *HTTPError
				if !errors.As(err, &status) || status.StatusCode != fixture.status {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestListsRequireProfileAndRespectCancellation(t *testing.T) {
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reads++; fmt.Fprint(w, `{"items":[]}`) }))
	defer srv.Close()
	c, _ := NewClient(srv.URL, "sa_fixture")
	if _, err := c.Lists.ListWatchlist(context.Background(), ListRequest{Limit: 1}); err == nil {
		t.Fatal("missing profile accepted")
	}
	c, _ = NewClient(srv.URL, "sa_fixture", WithProfile("p"))
	if _, err := c.Lists.ListWatchlist(context.Background(), ListRequest{Limit: 0}); err == nil {
		t.Fatal("invalid limit accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Lists.ListWatchlist(ctx, ListRequest{Limit: 1}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if reads != 0 {
		t.Fatal("invalid/cancelled request reached source")
	}
}
