package fetcher

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type slowResolver struct {
	calls atomic.Int32
	sha   atomic.Value
	err   error
	delay time.Duration
}

func (s *slowResolver) Resolve(context.Context, string, string) (string, error) {
	s.calls.Add(1)
	time.Sleep(s.delay)
	if s.err != nil {
		return "", s.err
	}
	return s.sha.Load().(string), nil
}

func newCachingResolver(inner *slowResolver, now *time.Time) (*CachingResolver, *Metrics) {
	metrics := NewMetrics(prometheus.NewRegistry())
	return &CachingResolver{Inner: inner, TTL: time.Minute, Now: func() time.Time { return *now }, Metrics: metrics}, metrics
}

func TestSourceKeyNormalisesSchemeAndHost(t *testing.T) {
	if SourceKey("HTTPS://Example.TEST/Org/Repo.git", "main") != SourceKey("https://example.test/Org/Repo.git", "main") {
		t.Error("scheme and host case changed the key")
	}
	if SourceKey("https://example.test/org/repo.git", "main") == SourceKey("https://example.test/Org/Repo.git", "main") {
		t.Error("path case did not change the key")
	}
	if SourceKey("https://example.test/repo.git", "main") == SourceKey("https://example.test/repo.git", "dev") {
		t.Error("ref did not change the key")
	}
}

func TestCachingResolverCollapsesConcurrentCalls(t *testing.T) {
	now := time.Unix(0, 0)
	inner := &slowResolver{delay: 50 * time.Millisecond}
	inner.sha.Store("a")
	resolver, _ := newCachingResolver(inner, &now)

	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if sha, err := resolver.Resolve(context.Background(), "https://h/r.git", "main"); err != nil || sha != "a" {
				t.Errorf("Resolve = %q, %v", sha, err)
			}
		}()
	}
	wg.Wait()
	if n := inner.calls.Load(); n != 1 {
		t.Errorf("inner resolver called %d times, want 1", n)
	}
}

func TestCachingResolverServesFromCacheUntilTheTTL(t *testing.T) {
	now := time.Unix(0, 0)
	inner := &slowResolver{}
	inner.sha.Store("a")
	resolver, metrics := newCachingResolver(inner, &now)
	ctx := context.Background()

	_, _ = resolver.Resolve(ctx, "https://h/r.git", "main")
	now = now.Add(59 * time.Second)
	_, _ = resolver.Resolve(ctx, "https://h/r.git", "main")
	if n := inner.calls.Load(); n != 1 {
		t.Fatalf("inner called %d times within the TTL, want 1", n)
	}
	now = now.Add(2 * time.Second)
	inner.sha.Store("b")
	if sha, _ := resolver.Resolve(ctx, "https://h/r.git", "main"); sha != "b" {
		t.Errorf("after the TTL Resolve = %q, want b", sha)
	}
	if got := testutil.ToFloat64(metrics.checks.WithLabelValues("git", "updated")); got != 2 {
		t.Errorf("updated checks = %v, want 2 (first resolve and the change)", got)
	}
	now = now.Add(2 * time.Minute)
	_, _ = resolver.Resolve(ctx, "https://h/r.git", "main")
	if got := testutil.ToFloat64(metrics.checks.WithLabelValues("git", "unchanged")); got != 1 {
		t.Errorf("unchanged checks = %v, want 1", got)
	}
}

func TestCachingResolverCachesErrors(t *testing.T) {
	now := time.Unix(0, 0)
	inner := &slowResolver{err: errors.New("boom")}
	resolver, metrics := newCachingResolver(inner, &now)
	ctx := context.Background()

	for range 3 {
		if _, err := resolver.Resolve(ctx, "https://h/r.git", "main"); err == nil {
			t.Fatal("expected the cached error")
		}
	}
	if n := inner.calls.Load(); n != 1 {
		t.Errorf("inner called %d times, want 1", n)
	}
	if got := testutil.ToFloat64(metrics.checks.WithLabelValues("git", "Unknown")); got != 1 {
		t.Errorf("Unknown checks = %v, want 1", got)
	}
}
