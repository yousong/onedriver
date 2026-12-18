package graph

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// offline unit tests for the renewal failure handling in Refresh()/
// ForceRefresh(): transient failures must never run the interactive oauth
// flow (which EOFs and log.Fatal()s mid-serve in headless/containerized
// setups) and must never mark stale tokens as fresh.

func newOfflineTestAuth(srvURL, dir string) *Auth {
	a := &Auth{}
	a.ClientID = "client"
	a.CodeURL = srvURL
	a.TokenURL = srvURL
	a.RedirectURL = srvURL
	a.AccessToken = "old-access"
	a.RefreshToken = "old-refresh"
	a.ExpiresIn = 3599
	a.ExpiresAt = 1 // already expired
	a.path = filepath.Join(dir, "auth.json")
	return a
}

func TestRefreshTransientKeepsState(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"error":"temporarily_unavailable"}`)
	}))
	defer srv.Close()

	a := newOfflineTestAuth(srv.URL, t.TempDir())
	a.Refresh()

	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("token endpoint hit %d times, want 1", got)
	}
	if a.AccessToken != "old-access" || a.RefreshToken != "old-refresh" {
		t.Error("transient renewal failure modified the tokens")
	}
	if a.ExpiresAt != 1 {
		t.Error("stale token was backdated as renewed after a transient failure")
	}
	if a.nextAttempt <= time.Now().Unix() {
		t.Error("no backoff scheduled after transient failure")
	}

	// second call within the backoff window must not hit the endpoint again
	a.Refresh()
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("backoff not honored, endpoint hit %d times", got)
	}
}

func TestRefreshMalformedBodyKeepsState(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 200 with a body that parses but carries no tokens (proxy HTML
		// error pages converted by middleboxes, unexpected schemas, ...)
		fmt.Fprint(w, `<html><body>nope</body></html>`)
	}))
	defer srv.Close()

	a := newOfflineTestAuth(srv.URL, t.TempDir())
	a.Refresh()
	if a.AccessToken != "old-access" || a.ExpiresAt != 1 {
		t.Error("malformed 200 response poisoned the renewal state")
	}
	if a.nextAttempt <= time.Now().Unix() {
		t.Error("no backoff scheduled after malformed response")
	}
}

func TestRefreshSuccessUpdates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh",`+
			`"expires_in":3599,"token_type":"Bearer"}`)
	}))
	defer srv.Close()

	a := newOfflineTestAuth(srv.URL, t.TempDir())
	a.Refresh()
	if a.AccessToken != "new-access" || a.RefreshToken != "new-refresh" {
		t.Fatal("successful renewal did not update tokens")
	}
	if a.ExpiresAt <= time.Now().Unix() {
		t.Error("successful renewal did not advance ExpiresAt")
	}
}

func TestForceRefreshWithUnexpiredAccessToken(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		fmt.Fprint(w, `{"access_token":"server-accepted","refresh_token":"new-refresh",`+
			`"expires_in":3599}`)
	}))
	defer srv.Close()

	a := newOfflineTestAuth(srv.URL, t.TempDir())
	a.ExpiresAt = time.Now().Unix() + 3600 // our bookkeeping thinks it is fine
	a.Refresh()                            // must be a no-op
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Fatalf("Refresh() renewed an unexpired token (%d hits)", got)
	}
	a.ForceRefresh() // HTTP 401 path: renew despite local bookkeeping
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("ForceRefresh() did not renew (hits=%d)", got)
	}
	if a.AccessToken != "server-accepted" {
		t.Error("ForceRefresh() did not apply the renewed token")
	}
}
