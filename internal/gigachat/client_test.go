package gigachat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// newTestClient serves tokens "t1", "t2", ... and delegates completions.
func newTestClient(t *testing.T, completion http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	var issued atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Basic key" {
			t.Errorf("oauth authorization = %q", got)
		}
		if got := r.FormValue("scope"); got != oauthScope {
			t.Errorf("scope = %q", got)
		}
		fmt.Fprintf(w, `{"access_token":"t%d","expires_at":%d}`,
			issued.Add(1), time.Now().Add(time.Hour).UnixMilli())
	})
	mux.HandleFunc("POST /completion", completion)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return New(Config{
		AuthKey:       "key",
		Model:         "model",
		AuthURL:       srv.URL + "/oauth",
		CompletionURL: srv.URL + "/completion",
	}), &issued
}

func answer(w http.ResponseWriter, _ *http.Request) {
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"o\"}}]}\n\n"+
		"data: {\"choices\":[{\"delta\":{\"content\":\"k\"}}],\"usage\":{\"total_tokens\":3}}\n\n"+
		"data: [DONE]\n\n")
}

func TestCompleteCachesToken(t *testing.T) {
	client, issued := newTestClient(t, answer)

	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			got, err := client.Complete(context.Background(), "system", "user", nil)
			if err != nil || got != "ok" {
				t.Errorf("Complete() = %q, %v", got, err)
			}
		})
	}
	wg.Wait()

	if n := issued.Load(); n != 1 {
		t.Errorf("tokens issued = %d, want 1", n)
	}
}

func TestCompleteRefreshesRejectedToken(t *testing.T) {
	client, issued := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer t1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		answer(w, r)
	})

	got, err := client.Complete(context.Background(), "system", "user", nil)
	if err != nil || got != "ok" {
		t.Fatalf("Complete() = %q, %v", got, err)
	}
	if n := issued.Load(); n != 2 {
		t.Errorf("tokens issued = %d, want 2", n)
	}
}

func TestCompleteErrors(t *testing.T) {
	tests := map[string]http.HandlerFunc{
		"server error": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"bad json":     func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "data: {\n") },
		"empty":        func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "data: [DONE]\n") },
		"truncated": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"o"}}]}`+"\n")
		},
	}
	for name, completion := range tests {
		t.Run(name, func(t *testing.T) {
			client, _ := newTestClient(t, completion)
			if _, err := client.Complete(context.Background(), "system", "user", nil); err == nil {
				t.Fatal("Complete() error = nil")
			}
		})
	}
}

func TestCompleteReportsProgress(t *testing.T) {
	client, _ := newTestClient(t, answer)

	var seen []string
	if _, err := client.Complete(context.Background(), "system", "user", func(text string) {
		seen = append(seen, text)
	}); err != nil {
		t.Fatal(err)
	}

	if want := []string{"o", "ok"}; !slices.Equal(seen, want) {
		t.Errorf("progress = %q, want %q", seen, want)
	}
}
