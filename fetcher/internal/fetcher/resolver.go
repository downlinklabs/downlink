package fetcher

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// SourceKey identifies a distinct git source: the same key means the same content for the same ref.
func SourceKey(rawURL, ref string) string {
	normalised := rawURL
	if u, err := url.Parse(rawURL); err == nil {
		u.Scheme = strings.ToLower(u.Scheme)
		u.Host = strings.ToLower(u.Host)
		normalised = u.String()
	}
	return "git|" + normalised + "|" + ref
}

type resolution struct {
	sha string
	err error
	at  time.Time
}

// CachingResolver resolves each distinct source at most once per TTL, however many callers ask.
type CachingResolver struct {
	Inner   Resolver
	TTL     time.Duration
	Now     func() time.Time
	Metrics *Metrics

	group   singleflight.Group
	mu      sync.Mutex
	results map[string]resolution
	last    map[string]string
}

func (c *CachingResolver) Resolve(ctx context.Context, rawURL, ref string) (string, error) {
	key := SourceKey(rawURL, ref)
	if cached, ok := c.cached(key); ok {
		return cached.sha, cached.err
	}
	value, _, _ := c.group.Do(key, func() (any, error) {
		if cached, ok := c.cached(key); ok {
			return cached, nil
		}
		sha, err := c.Inner.Resolve(ctx, rawURL, ref)
		return c.store(key, sha, err), nil
	})
	result := value.(resolution)
	return result.sha, result.err
}

func (c *CachingResolver) cached(key string) (resolution, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, ok := c.results[key]
	if !ok || c.Now().Sub(result.at) >= c.TTL {
		return resolution{}, false
	}
	return result, true
}

func (c *CachingResolver) store(key, sha string, err error) resolution {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.results == nil {
		c.results, c.last = map[string]resolution{}, map[string]string{}
	}
	result := resolution{sha: sha, err: err, at: c.Now()}
	c.results[key] = result
	switch {
	case err != nil:
		c.Metrics.check(outcomeOf(err))
	case c.last[key] == sha:
		c.Metrics.check("unchanged")
	default:
		c.Metrics.check("updated")
		c.last[key] = sha
	}
	return result
}
