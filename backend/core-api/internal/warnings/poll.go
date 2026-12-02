package warnings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Poller reads other agencies' CAP feeds (NSP_CAP_FEEDS: Atom or RSS feeds
// of CAP messages, or single CAP documents) and imports what concerns the
// country. Messages already seen are skipped without being fetched again.
type Poller struct {
	Feeds    []string
	Interval time.Duration
	Client   *http.Client
	// Import stores a CAP document and delivers it (Store.Import followed
	// by Deliverer.Deliver).
	Import func(ctx context.Context, doc []byte, source string) error

	mu   sync.Mutex
	seen map[string]time.Time // CAP document URL → when first fetched
}

// ParseFeeds reads NSP_CAP_FEEDS: URLs separated by commas or spaces.
func ParseFeeds(v string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if u, err := url.Parse(f); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
			out = append(out, f)
		}
	}
	return out
}

// Run polls until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	if len(p.Feeds) == 0 {
		return
	}
	interval := p.Interval
	if interval <= 0 {
		interval = 2 * time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		for _, f := range p.Feeds {
			if err := p.Poll(ctx, f); err != nil {
				log.Printf("⚠️ CAP feed %s: %v", f, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Poller) get(ctx context.Context, u string) ([]byte, error) {
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/atom+xml, application/rss+xml, "+CAPContentType+", application/xml, text/xml")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// Poll reads one feed once.
func (p *Poller) Poll(ctx context.Context, feed string) error {
	data, err := p.get(ctx, feed)
	if err != nil {
		return err
	}
	links := FeedLinks(data)
	if links == nil {
		// Not a feed: a single CAP document.
		return p.Import(ctx, data, feed)
	}
	base, _ := url.Parse(feed)
	p.mu.Lock()
	if p.seen == nil {
		p.seen = map[string]time.Time{}
	}
	// Forget links not seen for a week, so the set stays small.
	for k, t := range p.seen {
		if time.Since(t) > 7*24*time.Hour {
			delete(p.seen, k)
		}
	}
	p.mu.Unlock()
	var errs []error
	for _, l := range links {
		ref, err := url.Parse(strings.TrimSpace(l))
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref).String()
		p.mu.Lock()
		_, done := p.seen[abs]
		p.mu.Unlock()
		if done {
			continue
		}
		doc, err := p.get(ctx, abs)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", abs, err))
			continue
		}
		if err := p.Import(ctx, doc, abs); err != nil && !errors.Is(err, ErrNotForUs) {
			errs = append(errs, fmt.Errorf("%s: %w", abs, err))
			continue
		}
		p.mu.Lock()
		p.seen[abs] = time.Now()
		p.mu.Unlock()
	}
	return errors.Join(errs...)
}
