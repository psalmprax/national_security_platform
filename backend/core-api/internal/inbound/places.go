package inbound

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"national_security_platform/backend/core-api/internal/geo"
)

// AreaLister lists the deployment's areas of one level (geo.Store does).
type AreaLister interface {
	Areas(ctx context.Context, level int) ([]geo.Area, error)
}

// Place is where a report says it happened: one of the deployment's own
// areas, located at a point inside it (approximate: location_source AREA).
type Place struct {
	Level1ID, Level1Name string
	Level2ID, Level2Name string
	Lat, Lon             float64
}

// Name is how the place is written in replies and incident text.
func (p *Place) Name() string {
	switch {
	case p == nil:
		return ""
	case p.Level2Name != "" && p.Level1Name != "":
		return p.Level2Name + ", " + p.Level1Name
	case p.Level2Name != "":
		return p.Level2Name
	}
	return p.Level1Name
}

// Places keeps the deployment's areas for matching and menus, reloaded
// every few minutes so newly imported areas appear without a restart.
type Places struct {
	Source AreaLister
	TTL    time.Duration

	mu      sync.Mutex
	loaded  time.Time
	level1  []geo.Area
	level2  []geo.Area
	byID    map[string]geo.Area
	matcher []nameEntry
}

type nameEntry struct {
	key  string // folded words, space-separated
	area geo.Area
}

func (p *Places) load(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	ttl := p.TTL
	if ttl == 0 {
		ttl = 5 * time.Minute
	}
	if p.byID != nil && time.Since(p.loaded) < ttl {
		return nil
	}
	l1, err := p.Source.Areas(ctx, 1)
	if err != nil {
		return err
	}
	l2, err := p.Source.Areas(ctx, 2)
	if err != nil {
		return err
	}
	byID := map[string]geo.Area{}
	var m []nameEntry
	for _, a := range append(append([]geo.Area{}, l1...), l2...) {
		byID[a.ID] = a
		k := foldPhrase(a.Name)
		if k != "" {
			m = append(m, nameEntry{k, a})
		}
		// People write "Ho", not "Ho Municipal"; "Ikeja", not "Ikeja LGA".
		if short := stripSuffix(k); short != k && short != "" {
			m = append(m, nameEntry{short, a})
		}
	}
	// Longest names first, so "Accra Metropolitan" wins over "Accra";
	// districts before regions of the same length (more precise).
	sort.SliceStable(m, func(i, j int) bool {
		if len(m[i].key) != len(m[j].key) {
			return len(m[i].key) > len(m[j].key)
		}
		return m[i].area.Level > m[j].area.Level
	})
	p.level1, p.level2, p.byID, p.matcher, p.loaded = l1, l2, byID, m, time.Now()
	return nil
}

// Match finds the deployment's area named in a message, or nil.
func (p *Places) Match(ctx context.Context, message string) *Place {
	if p == nil || p.Source == nil || p.load(ctx) != nil {
		return nil
	}
	hay := " " + foldPhrase(message) + " "
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range p.matcher {
		if strings.Contains(hay, " "+e.key+" ") {
			return p.place(e.area)
		}
	}
	return nil
}

// place builds a Place from an area (and its parent). Callers hold mu.
func (p *Places) place(a geo.Area) *Place {
	out := &Place{}
	if a.Level == 2 {
		out.Level2ID, out.Level2Name = a.ID, a.Name
		if parent, ok := p.byID[a.ParentID]; ok {
			out.Level1ID, out.Level1Name = parent.ID, parent.Name
		}
	} else {
		out.Level1ID, out.Level1Name = a.ID, a.Name
	}
	if a.Center == nil {
		return nil // an area without a shape cannot place a report
	}
	out.Lon, out.Lat = a.Center[0], a.Center[1]
	return out
}

// ByID returns the place for one area, or nil.
func (p *Places) ByID(ctx context.Context, id string) *Place {
	if p == nil || p.Source == nil || p.load(ctx) != nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	a, ok := p.byID[id]
	if !ok {
		return nil
	}
	return p.place(a)
}

// Level1 lists the first-level areas; Level2 those under one of them.
func (p *Places) Level1(ctx context.Context) []geo.Area {
	if p == nil || p.Source == nil || p.load(ctx) != nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.level1
}

func (p *Places) Level2(ctx context.Context, parent string) []geo.Area {
	if p == nil || p.Source == nil || p.load(ctx) != nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []geo.Area
	for _, a := range p.level2 {
		if a.ParentID == parent {
			out = append(out, a)
		}
	}
	return out
}

var suffixes = []string{
	"LOCAL GOVERNMENT AREA", "LOCAL GOVERNMENT", "METROPOLITAN", "MUNICIPALITY", "MUNICIPAL", "DISTRICT",
	"SUBCOUNTY", "SUB COUNTY", "COUNTY", "REGION", "PROVINCE", "STATE", "LGA", "DEPARTEMENT", "COMMUNE",
}

func stripSuffix(k string) string {
	for _, suf := range suffixes {
		if strings.HasSuffix(k, " "+suf) {
			return strings.TrimSuffix(k, " "+suf)
		}
	}
	return k
}

// foldPhrase folds every word of s and joins them with single spaces.
func foldPhrase(s string) string {
	var words []string
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '-' || r == '/' || r == ',' || r == '.' || r == '\'' }) {
		if f := fold(w); f != "" {
			words = append(words, f)
		}
	}
	return strings.Join(words, " ")
}
