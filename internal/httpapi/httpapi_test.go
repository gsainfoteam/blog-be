package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsainfoteam/blog-be/internal/reaction"
)

const pageID = "0123456789abcdef0123456789abcdef"

// fakeStore mimics the Postgres semantics (floor at 0) in memory.
type fakeStore struct {
	mu   sync.Mutex
	data map[string]reaction.Counts
	err  error
}

func newFake() *fakeStore { return &fakeStore{data: map[string]reaction.Counts{}} }

func (f *fakeStore) Reactions(_ context.Context, id string) (reaction.Counts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := reaction.Counts{}
	for k, v := range f.data[id] {
		out[k] = v
	}
	return out, nil
}

func (f *fakeStore) AddReaction(_ context.Context, id, typ string, d int) (reaction.Counts, error) {
	f.mu.Lock()
	if f.err != nil {
		f.mu.Unlock()
		return nil, f.err
	}
	if f.data[id] == nil {
		f.data[id] = reaction.Counts{}
	}
	f.data[id][typ] = max(f.data[id][typ]+int64(d), 0)
	f.mu.Unlock()
	return f.Reactions(context.Background(), id)
}

func newServer(st ReactionStore, mut ...func(*Options)) http.Handler {
	o := Options{
		Reactions:      st,
		AllowedOrigins: []string{"https://blog.gistory.me", "http://localhost:3000"},
		IPs:            IPResolver{TrustHeaders: true},
	}
	for _, m := range mut {
		m(&o)
	}
	return NewRouter(o)
}

func do(h http.Handler, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "10.0.0.1:1234"
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestGetReturnsAllTypesAndCacheHeader(t *testing.T) {
	h := newServer(newFake())
	rec := do(h, "GET", "/articles/"+pageID+"/reactions", "")
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"clap":0,"fire":0,"like":0,"love":0}` {
		t.Errorf("body = %s", got)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, s-maxage=30, stale-while-revalidate=60" {
		t.Errorf("Cache-Control = %q", cc)
	}
}

func TestPostIncrementAndFloor(t *testing.T) {
	h := newServer(newFake())
	path := "/articles/" + pageID + "/reactions"
	if rec := do(h, "POST", path, `{"type":"like","delta":-1}`); rec.Code != 200 ||
		!strings.Contains(rec.Body.String(), `"like":0`) {
		t.Fatalf("floor failed: %d %s", rec.Code, rec.Body)
	}
	do(h, "POST", path, `{"type":"like","delta":1}`)
	rec := do(h, "POST", path, `{"type":"like","delta":1}`)
	if !strings.Contains(rec.Body.String(), `"like":2`) {
		t.Errorf("body = %s", rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("POST Cache-Control = %q", cc)
	}
	for i := 0; i < 5; i++ {
		rec = do(h, "POST", path, `{"type":"like","delta":-1}`)
	}
	if !strings.Contains(rec.Body.String(), `"like":0`) {
		t.Errorf("count went below zero: %s", rec.Body)
	}
}

func TestPostCountersAreIsolatedPerArticleAndFormat(t *testing.T) {
	h := newServer(newFake())
	do(h, "POST", "/articles/"+pageID+"/reactions", `{"type":"fire","delta":1}`)
	uuid := "01234567-89ab-cdef-0123-456789abcdef"
	if rec := do(h, "GET", "/articles/"+uuid+"/reactions", ""); !strings.Contains(rec.Body.String(), `"fire":1`) {
		t.Errorf("hyphenated id should share counter: %s", rec.Body)
	}
	other := strings.Repeat("a", 32)
	if rec := do(h, "GET", "/articles/"+other+"/reactions", ""); !strings.Contains(rec.Body.String(), `"fire":0`) {
		t.Errorf("other article leaked: %s", rec.Body)
	}
}

func TestValidation(t *testing.T) {
	h := newServer(newFake())
	path := "/articles/" + pageID + "/reactions"
	cases := []struct{ name, path, body string }{
		{"bad type", path, `{"type":"angry","delta":1}`},
		{"missing type", path, `{"delta":1}`},
		{"delta zero", path, `{"type":"like","delta":0}`},
		{"delta two", path, `{"type":"like","delta":2}`},
		{"missing delta", path, `{"type":"like"}`},
		{"delta string", path, `{"type":"like","delta":"1"}`},
		{"unknown field", path, `{"type":"like","delta":1,"x":1}`},
		{"trailing data", path, `{"type":"like","delta":1}{}`},
		{"not json", path, `nope`},
		{"empty body", path, ``},
		{"oversized", path, `{"type":"like","delta":1,"pad":"` + strings.Repeat("x", 2048) + `"}`},
		{"bad page id", "/articles/not-a-notion-id/reactions", `{"type":"like","delta":1}`},
		{"short page id", "/articles/abc123/reactions", `{"type":"like","delta":1}`},
	}
	for _, c := range cases {
		if rec := do(h, "POST", c.path, c.body); rec.Code != 400 {
			t.Errorf("%s: status %d, body %s", c.name, rec.Code, rec.Body)
		}
	}
	if rec := do(h, "GET", "/articles/zzz/reactions", ""); rec.Code != 400 {
		t.Errorf("GET bad id: %d", rec.Code)
	}
}

func TestStoreErrorIs500AndDoesNotLeak(t *testing.T) {
	st := newFake()
	st.err = errors.New("secret dsn failure")
	h := newServer(st)
	for _, rec := range []*httptest.ResponseRecorder{
		do(h, "GET", "/articles/"+pageID+"/reactions", ""),
		do(h, "POST", "/articles/"+pageID+"/reactions", `{"type":"like","delta":1}`),
	} {
		if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("status %d body %s", rec.Code, rec.Body)
		}
	}
}

func TestHealthz(t *testing.T) {
	if rec := do(newServer(newFake()), "GET", "/healthz", ""); rec.Code != 200 {
		t.Errorf("status %d", rec.Code)
	}
}

func TestCORS(t *testing.T) {
	h := newServer(newFake())
	path := "/articles/" + pageID + "/reactions"

	rec := do(h, "GET", path, "", "Origin", "https://blog.gistory.me")
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://blog.gistory.me" {
		t.Errorf("allowed origin not echoed: %v", rec.Header())
	}
	rec = do(h, "GET", path, "", "Origin", "https://evil.example")
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("disallowed origin got ACAO %q", v)
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Origin") {
		t.Error("missing Vary: Origin")
	}

	rec = do(h, "OPTIONS", path, "", "Origin", "http://localhost:3000",
		"Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "content-type")
	if rec.Code != 204 ||
		rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" ||
		rec.Header().Get("Access-Control-Allow-Methods") != "GET, POST, OPTIONS" ||
		!strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "Content-Type") {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
	rec = do(h, "OPTIONS", path, "", "Origin", "https://evil.example", "Access-Control-Request-Method", "POST")
	if rec.Code != 403 || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("disallowed preflight: %d %v", rec.Code, rec.Header())
	}
}

func TestRateLimitPostOnlyPerIP(t *testing.T) {
	h := newServer(newFake(), func(o *Options) { o.RateLimitPerMinute = 3 })
	path := "/articles/" + pageID + "/reactions"
	body := `{"type":"like","delta":1}`
	for i := 0; i < 3; i++ {
		if rec := do(h, "POST", path, body, "X-Forwarded-For", "1.1.1.1"); rec.Code != 200 {
			t.Fatalf("request %d: %d", i, rec.Code)
		}
	}
	rec := do(h, "POST", path, body, "X-Forwarded-For", "1.1.1.1", "Origin", "https://blog.gistory.me")
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("4th request: %d %v", rec.Code, rec.Header())
	}
	if rec.Header().Get("Access-Control-Allow-Origin") == "" {
		t.Error("429 must carry CORS headers so the browser can read it")
	}
	if rec := do(h, "POST", path, body, "X-Forwarded-For", "2.2.2.2"); rec.Code != 200 {
		t.Errorf("other IP limited: %d", rec.Code)
	}
	for i := 0; i < 10; i++ { // GET is never limited
		if rec := do(h, "GET", path, "", "X-Forwarded-For", "1.1.1.1"); rec.Code != 200 {
			t.Fatalf("GET limited: %d", rec.Code)
		}
	}
}

func TestRateLimiterWindowResets(t *testing.T) {
	l := NewRateLimiter(2, time.Minute)
	now := time.Unix(1_000_000, 0)
	l.now = func() time.Time { return now }
	l.Allow("a")
	l.Allow("a")
	if ok, retry := l.Allow("a"); ok || retry <= 0 || retry > time.Minute {
		t.Errorf("expected deny with retry, got %v %v", ok, retry)
	}
	now = now.Add(61 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Error("window should have reset")
	}
	if len(l.entries) != 1 {
		t.Errorf("stale entries not collected: %d", len(l.entries))
	}
}

func TestClientIP(t *testing.T) {
	req := func(remote, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	trusted := IPResolver{TrustHeaders: true}
	cidr := IPResolver{TrustHeaders: true, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}
	off := IPResolver{}
	tests := []struct {
		name string
		r    IPResolver
		req  *http.Request
		want string
	}{
		{"first xff value", trusted, req("10.0.0.1:1", "1.2.3.4, 5.6.7.8"), "1.2.3.4"},
		{"no xff", trusted, req("10.0.0.1:1", ""), "10.0.0.1"},
		{"garbage xff falls back", trusted, req("10.0.0.1:1", "not-an-ip"), "10.0.0.1"},
		{"ipv6", trusted, req("10.0.0.1:1", "2001:db8::1"), "2001:db8::1"},
		{"headers untrusted", off, req("10.0.0.1:1", "1.2.3.4"), "10.0.0.1"},
		{"peer in cidr", cidr, req("10.1.2.3:1", "1.2.3.4"), "1.2.3.4"},
		{"peer outside cidr", cidr, req("192.168.1.1:1", "1.2.3.4"), "192.168.1.1"},
	}
	for _, tc := range tests {
		if got := tc.r.ClientIP(tc.req); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

type fakeViews struct {
	mu sync.Mutex
	n  map[string]int64
}

func (f *fakeViews) Views(_ context.Context, id string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n[id], nil
}

func (f *fakeViews) AddView(_ context.Context, id string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n[id]++
	return f.n[id], nil
}

func TestViews(t *testing.T) {
	h := newServer(newFake(), func(o *Options) { o.Views = &fakeViews{n: map[string]int64{}} })
	path := "/articles/" + pageID + "/views"

	if rec := do(h, "GET", path, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"views":0`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	do(h, "POST", path, "")
	rec := do(h, "POST", path, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"views":2`) {
		t.Fatalf("post: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache-control: %q", rec.Header().Get("Cache-Control"))
	}
	if rec := do(h, "POST", "/articles/bad/views", ""); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}
