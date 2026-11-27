package silo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSiloCredentialsCannotFollowRedirects(t *testing.T) {
	seen := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen++; fmt.Fprint(w, `{"items":[]}`) }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 302) }))
	defer source.Close()
	c, err := NewClient(source.URL, "sa_secret", WithProfile("profile"), WithHTTPClient(source.Client()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Libraries(context.Background()); err == nil || seen != 0 {
		t.Fatalf("redirect followed: err=%v requests=%d", err, seen)
	}
}

func TestSiloTypedErrorsAndEnvelopeContract(t *testing.T) {
	for _, fixture := range []struct {
		name, body string
		status     int
	}{
		{"forbidden", `{"secret":"must not be returned"}`, 403},
		{"missing_items", `{"data":[]}`, 200},
		{"null_items", `{"items":null}`, 200},
		{"incomplete_list", `{"items":[],"page":{"has_more":true,"next_cursor":"next"}}`, 200},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(fixture.status)
				fmt.Fprint(w, fixture.body)
			}))
			defer srv.Close()
			client, err := NewClient(srv.URL, "sa_fixture", WithProfile("p"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Libraries(context.Background())
			if err == nil {
				t.Fatal("invalid response was accepted")
			}
			if fixture.status == 403 {
				var status *HTTPError
				if !errors.As(err, &status) || status.StatusCode != 403 {
					t.Fatalf("missing typed HTTP status: %v", err)
				}
			}
		})
	}
}
func TestSiloRejectsUnsafeOrNonBaseURLs(t *testing.T) {
	for _, base := range []string{"ftp://host", "http://user:password@host", "http://host?token=secret", "http://host#fragment", "relative"} {
		if _, err := NewClient(base, "sa_fixture", WithProfile("p")); err == nil {
			t.Fatalf("accepted %s", base)
		}
	}
}

func TestProgressWireContractDoesNotHideMissingEvidence(t *testing.T) {
	for _, body := range []string{
		`{"completed":true,"updated_at":""}`,
		`{"media_item_id":"episode","updated_at":""}`,
		`{"media_item_id":"episode","completed":null,"updated_at":""}`,
		`{"media_item_id":"episode","completed":true}`,
	} {
		var progress Progress
		if err := json.Unmarshal([]byte(body), &progress); err == nil {
			t.Fatalf("missing evidence accepted: %s", body)
		}
	}
	var progress Progress
	if err := json.Unmarshal([]byte(`{"media_item_id":"episode","completed":false,"updated_at":""}`), &progress); err != nil {
		t.Fatalf("explicit unplayed state and unknown date must remain representable: %v", err)
	}
}
