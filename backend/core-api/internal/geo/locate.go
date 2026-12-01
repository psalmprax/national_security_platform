package geo

import (
	"encoding/json"
	"math"
	"sort"
)

// Locator answers "which country is this point in?" for places near the
// deployment's own country, and gives the neighbouring countries' outlines
// for drawing around it.
//
// A point counts as the deployment's own when it lies inside the national
// outline (the imported official one if there is one, else the built-in
// one). Outside it, the point is placed in the neighbour whose built-in
// outline contains it. Points in neither (at sea, or in a sliver where two
// simplified borders do not quite meet) belong to no other country, so the
// nearest home area may still name them.
type Locator struct {
	home       *shape
	neighbours []*shape
	others     []*shape // further away: checked last
	frame      [4]float64
}

type shape struct {
	iso2, name string
	draw       json.RawMessage  // the lighter outline, for drawing
	polys      [][][][2]float64 // polygons → rings → points
	boxes      [][4]float64     // one box per polygon
	bounds     [4]float64
}

// NeighbourOutline is a neighbouring country clipped to the area around
// the deployment's map.
type NeighbourOutline struct {
	ISO2    string          `json:"iso2"`
	Name    string          `json:"name"`
	Outline json.RawMessage `json:"outline"`
}

// NewLocator prepares a locator for country c. outline is its imported
// official outline, if any.
func NewLocator(c *Country, outline json.RawMessage) *Locator {
	l := &Locator{}
	if len(outline) > 0 {
		l.home = newShape(c.ISO2, c.Name, outline)
	}
	if l.home == nil {
		l.home = newShape(c.ISO2, c.Name, firstOf(c.Shape, c.Outline))
	}
	view := c.Bounds
	if len(outline) > 0 {
		if b, err := BoundsOf(outline); err == nil {
			view = b
		}
	}
	l.frame = Frame(view)
	loadOnce.Do(load)
	seen := map[string]bool{c.ISO2: true}
	for _, other := range byCode {
		if seen[other.ISO2] {
			continue
		}
		seen[other.ISO2] = true
		other = InView(other, c.View) // neighbours drawn from the same point of view
		s := newShape(other.ISO2, other.Name, firstOf(other.Shape, other.Outline))
		if s == nil {
			continue
		}
		if !s.near(l.frame) {
			l.others = append(l.others, s)
			continue
		}
		s.draw = other.Outline
		l.neighbours = append(l.neighbours, s)
	}
	sort.Slice(l.neighbours, func(i, j int) bool { return l.neighbours[i].iso2 < l.neighbours[j].iso2 })
	return l
}

// Frame is the area drawn around a country's map: its bounds widened so
// that the neighbours fill a map panel of any shape.
func Frame(b [4]float64) [4]float64 {
	pad := math.Max(b[2]-b[0], b[3]-b[1]) * 0.9
	pad = math.Min(math.Max(pad, 4), 20)
	return [4]float64{b[0] - pad, math.Max(b[1]-pad, -90), b[2] + pad, math.Min(b[3]+pad, 90)}
}

// Outside reports the country a point is in when that is not the
// deployment's own.
func (l *Locator) Outside(lon, lat float64) (iso2, name string, outside bool) {
	if l == nil || l.home == nil || !finite(lon, lat) || (lon == 0 && lat == 0) {
		return "", "", false
	}
	if l.home.contains(lon, lat) {
		return "", "", false
	}
	for _, group := range [][]*shape{l.neighbours, l.others} {
		for _, n := range group {
			if n.contains(lon, lat) {
				return n.iso2, n.name, true
			}
		}
	}
	return "", "", false
}

// Neighbours lists the countries around the map, clipped to its frame.
func (l *Locator) Neighbours() []NeighbourOutline {
	out := []NeighbourOutline{}
	if l == nil {
		return out
	}
	centre := (l.frame[0] + l.frame[2]) / 2
	for _, fine := range l.neighbours {
		n := newShape(fine.iso2, fine.name, fine.draw)
		if n == nil {
			continue
		}
		var polys [][][][2]float64
		for i, poly := range n.polys {
			shift := nearestShift((n.boxes[i][0]+n.boxes[i][2])/2, centre)
			var rings [][][2]float64
			for ri, ring := range poly {
				moved := make([][2]float64, len(ring))
				for k, p := range ring {
					moved[k] = [2]float64{p[0] + shift, p[1]}
				}
				clipped := clipRing(moved, l.frame)
				if len(clipped) < 4 {
					if ri == 0 {
						break // the outer ring is outside the frame: drop the polygon
					}
					continue
				}
				rings = append(rings, clipped)
			}
			if len(rings) > 0 {
				polys = append(polys, rings)
			}
		}
		// About 100 m of precision on a national map, 1 km on a continental one.
		digits := 3.0
		if l.frame[2]-l.frame[0] > 40 {
			digits = 2
		}
		polys = roundPolys(polys, digits)
		if len(polys) == 0 {
			continue
		}
		geom, _ := json.Marshal(map[string]any{"type": "MultiPolygon", "coordinates": polys})
		out = append(out, NeighbourOutline{ISO2: n.iso2, Name: n.name, Outline: geom})
	}
	return out
}

func newShape(iso2, name string, geometry json.RawMessage) *shape {
	if len(geometry) == 0 {
		return nil
	}
	merged, err := MergePolygons([]Feature{{Geometry: geometry}})
	if err != nil {
		// A collection (from repairing an outline): take its polygons.
		var gc struct {
			Geometries []json.RawMessage `json:"geometries"`
		}
		if json.Unmarshal(geometry, &gc) != nil || len(gc.Geometries) == 0 {
			return nil
		}
		var parts []Feature
		for _, g := range gc.Geometries {
			parts = append(parts, Feature{Geometry: g})
		}
		if merged, err = MergePolygons(parts); err != nil {
			return nil
		}
	}
	var mp struct {
		Coordinates [][][][]float64 `json:"coordinates"`
	}
	if json.Unmarshal(merged, &mp) != nil {
		return nil
	}
	s := &shape{iso2: iso2, name: name, bounds: [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}}
	for _, poly := range mp.Coordinates {
		var rings [][][2]float64
		box := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for _, ring := range poly {
			var r [][2]float64
			for _, p := range ring {
				if len(p) < 2 {
					continue
				}
				r = append(r, [2]float64{p[0], p[1]})
				box = [4]float64{math.Min(box[0], p[0]), math.Min(box[1], p[1]), math.Max(box[2], p[0]), math.Max(box[3], p[1])}
			}
			if len(r) >= 3 {
				rings = append(rings, r)
			}
		}
		if len(rings) == 0 {
			continue
		}
		s.polys = append(s.polys, rings)
		s.boxes = append(s.boxes, box)
		s.bounds = [4]float64{math.Min(s.bounds[0], box[0]), math.Min(s.bounds[1], box[1]), math.Max(s.bounds[2], box[2]), math.Max(s.bounds[3], box[3])}
	}
	if len(s.polys) == 0 {
		return nil
	}
	return s
}

// near reports whether any part of the shape falls in the frame.
func (s *shape) near(frame [4]float64) bool {
	centre := (frame[0] + frame[2]) / 2
	for _, b := range s.boxes {
		shift := nearestShift((b[0]+b[2])/2, centre)
		if b[0]+shift <= frame[2] && b[2]+shift >= frame[0] && b[1] <= frame[3] && b[3] >= frame[1] {
			return true
		}
	}
	return false
}

// contains tests a point, trying it a world to either side too, since some
// outlines run past ±180° to keep a country in one piece.
func (s *shape) contains(lon, lat float64) bool {
	for _, x := range [3]float64{lon, lon + 360, lon - 360} {
		for i, poly := range s.polys {
			b := s.boxes[i]
			if x < b[0] || x > b[2] || lat < b[1] || lat > b[3] {
				continue
			}
			inside := false
			for _, ring := range poly {
				for a, c := 0, len(ring)-1; a < len(ring); c, a = a, a+1 {
					xi, yi, xj, yj := ring[a][0], ring[a][1], ring[c][0], ring[c][1]
					if (yi > lat) != (yj > lat) && x < (xj-xi)*(lat-yi)/(yj-yi)+xi {
						inside = !inside
					}
				}
			}
			if inside {
				return true
			}
		}
	}
	return false
}

// nearestShift is the multiple of 360° that brings x closest to centre.
func nearestShift(x, centre float64) float64 {
	return math.Round((centre-x)/360) * 360
}

// clipRing cuts a ring to a box (Sutherland–Hodgman) and closes it.
func clipRing(ring [][2]float64, box [4]float64) [][2]float64 {
	inside := func(p [2]float64, edge int) bool {
		switch edge {
		case 0:
			return p[0] >= box[0]
		case 1:
			return p[0] <= box[2]
		case 2:
			return p[1] >= box[1]
		default:
			return p[1] <= box[3]
		}
	}
	cross := func(a, b [2]float64, edge int) [2]float64 {
		switch edge {
		case 0, 1:
			x := box[0]
			if edge == 1 {
				x = box[2]
			}
			t := (x - a[0]) / (b[0] - a[0])
			return [2]float64{x, a[1] + t*(b[1]-a[1])}
		default:
			y := box[1]
			if edge == 3 {
				y = box[3]
			}
			t := (y - a[1]) / (b[1] - a[1])
			return [2]float64{a[0] + t*(b[0]-a[0]), y}
		}
	}
	out := ring
	if n := len(out); n > 1 && out[0] == out[n-1] {
		out = out[:n-1]
	}
	for edge := 0; edge < 4 && len(out) > 0; edge++ {
		in := out
		out = nil
		prev := in[len(in)-1]
		for _, cur := range in {
			if inside(cur, edge) {
				if !inside(prev, edge) {
					out = append(out, cross(prev, cur, edge))
				}
				out = append(out, cur)
			} else if inside(prev, edge) {
				out = append(out, cross(prev, cur, edge))
			}
			prev = cur
		}
	}
	if len(out) < 3 {
		return nil
	}
	return append(out, out[0])
}

func roundPolys(polys [][][][2]float64, digits float64) [][][][2]float64 {
	scale := math.Pow(10, digits)
	r := func(v float64) float64 { return math.Round(v*scale) / scale }
	for _, poly := range polys {
		for ri, ring := range poly {
			kept := ring[:0]
			for _, p := range ring {
				q := [2]float64{r(p[0]), r(p[1])}
				if len(kept) > 0 && kept[len(kept)-1] == q {
					continue
				}
				kept = append(kept, q)
			}
			poly[ri] = kept
		}
	}
	// Rounding can collapse a sliver to fewer than four points: drop it.
	out := polys[:0]
	for _, poly := range polys {
		if len(poly) > 0 && len(poly[0]) >= 4 {
			rings := poly[:1]
			for _, ring := range poly[1:] {
				if len(ring) >= 4 {
					rings = append(rings, ring)
				}
			}
			out = append(out, rings)
		}
	}
	return out
}

func firstOf(a, b json.RawMessage) json.RawMessage {
	if len(a) > 0 {
		return a
	}
	return b
}

func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
