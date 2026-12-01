package warnings

import (
	"encoding/json"
	"encoding/xml"
	"strings"
	"time"
)

// maxRingPoints keeps CAP polygons to a size receivers accept.
const maxRingPoints = 500

// Rings reads the exterior rings of a GeoJSON Polygon or MultiPolygon
// (CAP polygons have no holes).
func Rings(area json.RawMessage) []Ring {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(area, &g) != nil {
		return nil
	}
	var polys [][][][2]float64
	switch g.Type {
	case "Polygon":
		var p [][][2]float64
		if json.Unmarshal(g.Coordinates, &p) == nil {
			polys = append(polys, p)
		}
	case "MultiPolygon":
		_ = json.Unmarshal(g.Coordinates, &polys)
	}
	var out []Ring
	for _, p := range polys {
		if len(p) == 0 || len(p[0]) < 4 {
			continue
		}
		out = append(out, thin(Ring(p[0])))
	}
	return out
}

// thin keeps every k-th point of a long ring, closed.
func thin(r Ring) Ring {
	if len(r) <= maxRingPoints {
		return r
	}
	step := (len(r) + maxRingPoints - 2) / (maxRingPoints - 1)
	var out Ring
	for i := 0; i < len(r)-1; i += step {
		out = append(out, r[i])
	}
	return append(out, out[0])
}

// ToCAP writes one of this deployment's warnings as a CAP 1.2 alert. With
// cancel set it writes the Cancel message that withdraws it.
func (w *Warning) ToCAP(cancel bool) *CAPAlert {
	a := &CAPAlert{
		Identifier: w.Identifier,
		Sender:     w.Sender,
		Sent:       CAPTime(w.Sent),
		Status:     w.Status,
		MsgType:    w.MsgType,
		Scope:      "Public",
		References: w.References,
	}
	if cancel && w.CancelledAt != nil {
		a.Identifier = w.Identifier + "-CANCEL"
		a.Sent = CAPTime(*w.CancelledAt)
		a.MsgType = "Cancel"
		a.References = w.Sender + "," + w.Identifier + "," + CAPTime(w.Sent)
	}
	info := CAPInfo{
		Language:     w.Language,
		Category:     w.Category,
		Event:        w.Event,
		ResponseType: w.ResponseType,
		Urgency:      w.Urgency,
		Severity:     w.Severity,
		Certainty:    w.Certainty,
		Expires:      CAPTime(w.Expires),
		SenderName:   w.SenderName,
		Headline:     w.Headline,
		Description:  w.Description,
		Instruction:  w.Instruction,
		Web:          w.Web,
		Contact:      w.Contact,
	}
	if w.Onset != nil {
		info.Onset = CAPTime(*w.Onset)
	}
	area := CAPArea{AreaDesc: w.AreaDesc}
	for _, r := range Rings(w.Area) {
		area.Polygon = append(area.Polygon, FormatCAPPolygon(r))
	}
	info.Area = []CAPArea{area}
	a.Info = []CAPInfo{info}
	return a
}

// PhoneMessage is what phones receive on the live link: a warning to show,
// or the withdrawal of one.
type PhoneMessage struct {
	Kind    string   `json:"kind"` // "warning" or "cancel"
	Warning *Warning `json:"warning"`
	SentAt  string   `json:"sent_at"`
}

// --- Atom feed ---------------------------------------------------------------

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Author  atomAuthor  `xml:"author"`
	Link    []atomLink  `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomEntry struct {
	ID      string   `xml:"id"`
	Title   string   `xml:"title"`
	Updated string   `xml:"updated"`
	Summary string   `xml:"summary,omitempty"`
	Link    atomLink `xml:"link"`
}

// Feed writes an Atom feed of CAP messages, the usual way agencies publish
// CAP (each entry links to one CAP document).
func Feed(title, feedURL, capBase, author string, list []Warning, now time.Time) ([]byte, error) {
	f := atomFeed{ID: feedURL, Title: title, Updated: now.UTC().Format(time.RFC3339), Author: atomAuthor{author},
		Link: []atomLink{{Rel: "self", Href: feedURL}}}
	for _, w := range list {
		e := atomEntry{
			ID: "urn:cap:" + w.Sender + ":" + w.Identifier, Title: firstNonEmpty(w.Headline, w.Event),
			Updated: w.Sent.UTC().Format(time.RFC3339), Summary: w.Event + " — " + w.AreaDesc,
			Link: atomLink{Rel: "alternate", Type: CAPContentType, Href: capBase + "/" + w.ID.String()},
		}
		f.Entries = append(f.Entries, e)
		if w.CancelledAt != nil {
			f.Entries = append(f.Entries, atomEntry{
				ID: "urn:cap:" + w.Sender + ":" + w.Identifier + "-CANCEL", Title: "Cancelled: " + firstNonEmpty(w.Headline, w.Event),
				Updated: w.CancelledAt.UTC().Format(time.RFC3339), Summary: "Withdrawn",
				Link: atomLink{Rel: "alternate", Type: CAPContentType, Href: capBase + "/" + w.ID.String() + "/cancel"},
			})
		}
	}
	body, err := xml.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// FeedLinks reads the links to CAP documents from an Atom or RSS feed, or
// returns nil if data is not a feed.
func FeedLinks(data []byte) []string {
	var feed struct {
		XMLName xml.Name
		Entries []struct {
			Links []struct {
				Href string `xml:"href,attr"`
				Type string `xml:"type,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
		} `xml:"entry"`
		Channel struct {
			Items []struct {
				Link      string `xml:"link"`
				Enclosure struct {
					URL string `xml:"url,attr"`
				} `xml:"enclosure"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if xml.Unmarshal(data, &feed) != nil {
		return nil
	}
	var out []string
	switch feed.XMLName.Local {
	case "feed":
		for _, e := range feed.Entries {
			best := ""
			for _, l := range e.Links {
				if strings.Contains(l.Type, "cap") || strings.HasSuffix(strings.ToLower(l.Href), ".xml") {
					best = l.Href
					break
				}
				if best == "" && (l.Rel == "" || l.Rel == "alternate") {
					best = l.Href
				}
			}
			if best != "" {
				out = append(out, best)
			}
		}
	case "rss":
		for _, it := range feed.Channel.Items {
			if it.Enclosure.URL != "" {
				out = append(out, it.Enclosure.URL)
			} else if it.Link != "" {
				out = append(out, strings.TrimSpace(it.Link))
			}
		}
	}
	return out
}
