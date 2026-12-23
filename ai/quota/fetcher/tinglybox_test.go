package fetcher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/ai/quota"
)

func TestTinglyBoxFetcher(t *testing.T) {
	t.Parallel()

	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"provider_type":"tingly_box","fetched_at":"2026-09-26T11:00:00Z","windows":[
			{"key":"upstream_1/5h","type":"session","kind":"limit","label":"upstream 1 · 5h","used":40,"limit":100,"used_percent":40,"unit":"percent","window_minutes":300}
		]}`))
	}))
	defer srv.Close()

	provider := &ai.Provider{
		UUID: "p1", Name: "central", APIBase: srv.URL + "/tingly/team/v1",
		AuthType: ai.AuthTypeAPIKey, Token: "tb-share-abc",
	}
	start := time.Now()
	usage, err := NewTinglyBoxFetcher().Fetch(context.Background(), provider)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if usage.FetchedAt.Before(start) || usage.FetchedAt.After(time.Now()) {
		t.Errorf("fetched_at = %v, want local fetch time", usage.FetchedAt)
	}
	source := time.Date(2026, 9, 26, 11, 0, 0, 0, time.UTC)
	if usage.UpstreamFetchedAt == nil || !usage.UpstreamFetchedAt.Equal(source) {
		t.Errorf("upstream_fetched_at = %v, want %v", usage.UpstreamFetchedAt, source)
	}
	if gotPath != "/tingly/team/quota" || gotAuth != "Bearer tb-share-abc" {
		t.Errorf("request = %s (auth %q), want /tingly/team/quota with the provider key", gotPath, gotAuth)
	}
	if usage.ProviderType != quota.ProviderTypeTinglyBox || usage.ProviderUUID != "p1" || usage.ProviderName != "central" {
		t.Errorf("usage identity = %s/%s/%s", usage.ProviderType, usage.ProviderUUID, usage.ProviderName)
	}
	if pct, ok := usage.Pct(); !ok || pct != 40 || usage.Windows[0].Label != "upstream 1 · 5h" {
		t.Errorf("windows = %+v", usage.Windows)
	}
}

func TestTinglyBoxFetcherExplainsRefusal(t *testing.T) {
	t.Parallel()

	for status, want := range map[int]string{
		http.StatusForbidden: "does not share quota",
		http.StatusNotFound:  "does not serve quota",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}))
		provider := &ai.Provider{APIBase: srv.URL + "/tingly/team", AuthType: ai.AuthTypeAPIKey, Token: "k"}
		_, err := NewTinglyBoxFetcher().Fetch(context.Background(), provider)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("status %d: err = %v, want %q", status, err, want)
		}
	}
}

func TestTinglyBoxFetcherKeepsLastKnownTime(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"fetched_at":"2024-01-01T00:00:00Z","freshness":"failed",
			"last_error":"upstream quota not current (failed)","last_error_at":"2024-01-01T01:00:00Z",
			"windows":[{"type":"session","used":40,"limit":100,"unit":"percent"}]}`))
	}))
	defer srv.Close()
	provider := &ai.Provider{APIBase: srv.URL + "/tingly/team", AuthType: ai.AuthTypeAPIKey, Token: "k"}
	usage, err := NewTinglyBoxFetcher().Fetch(context.Background(), provider)
	if err != nil {
		t.Fatal(err)
	}
	if !usage.FetchedAt.Equal(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("last-known reading was redated to %v", usage.FetchedAt)
	}
	if f, _ := usage.FreshnessAt(time.Now(), 0); f != quota.FreshnessFailed {
		t.Errorf("freshness = %s, want failed", f)
	}
}

type relayProviders struct{ p *ai.Provider }

func (r relayProviders) GetProviderByUUID(string) (*ai.Provider, error) { return r.p, nil }
func (r relayProviders) ListProviders() []*ai.Provider                  { return []*ai.Provider{r.p} }

func TestTinglyBoxRefreshReplacesStoredWindows(t *testing.T) {
	responses := make(chan *quota.ProviderUsage, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(<-responses)
	}))
	defer srv.Close()
	log := logrus.New()
	store, err := quota.NewGormStore(filepath.Join(t.TempDir(), "quota.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := &ai.Provider{UUID: "edge", APIBase: srv.URL + "/tingly/team", AuthType: ai.AuthTypeAPIKey, Token: "key"}
	manager := quota.NewManager(nil, store, relayProviders{p}, log)
	if err := manager.RegisterFetcher(NewTinglyBoxFetcher()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	source := time.Now().UTC().Add(-time.Hour)
	for i, used := range []float64{40, 75} {
		reset := source.Add(time.Duration(i+2) * time.Hour)
		responses <- quota.RelayUsage([]*quota.ProviderUsage{{
			ProviderUUID: "upstream", FetchedAt: source,
			Windows: []*quota.UsageWindow{{Key: "5h", Type: quota.WindowTypeSession, Used: used, Limit: 100, Unit: quota.UsageUnitPercent, ResetsAt: &reset}},
		}})
		result, err := manager.RefreshProvider(ctx, p.UUID)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := manager.GetQuota(ctx, p.UUID)
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range []*quota.ProviderUsage{result, stored} {
			if got.LastError != "" || len(got.Windows) != 1 {
				t.Fatalf("refresh %d: %+v", i, got)
			}
			w := got.Windows[0]
			if w.Used != used || w.UsedPercent != used || w.Available == nil || *w.Available != 100-used || w.ResetsAt == nil || !w.ResetsAt.Equal(reset) {
				t.Fatalf("refresh %d: unexpected window %+v", i, w)
			}
		}
	}
}
