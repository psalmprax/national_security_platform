package inbound

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"national_security_platform/backend/core-api/internal/geo"
)

// A USSD screen holds at most 182 characters; menus are paged to fit.
const ussdBudget = 170

// Menu runs the USSD report menu. Gateways send the whole path of choices
// at every step ("" then "1" then "1*3" …), so the menu keeps no state:
// Step replays the path and answers the screen it leads to.
type Menu struct {
	Places *Places
	// Level1 and Level2 are what the country calls its areas (Region,
	// District).
	Level1, Level2 string
	Lang           string
}

// Outcome is the next screen: Reply is shown, End closes the session, and
// Submit, when set, is the report to send.
type Outcome struct {
	Reply  string
	End    bool
	Submit *Submission
}

// Submission is a confirmed report.
type Submission struct {
	Type  string
	Place *Place
}

// list is one menu of choices, paged.
type list struct {
	header  string
	options []string
}

// pages splits the options into screens that fit the budget, numbering
// at most 9 per screen; "0" goes to the next screen and "00" back.
func (l list) pages(more, back string) [][]int {
	var out [][]int
	i := 0
	for i < len(l.options) || len(out) == 0 {
		used := utf8.RuneCountInString(l.header) + 1
		if len(out) > 0 {
			used += utf8.RuneCountInString("00 "+back) + 1
		}
		reserve := utf8.RuneCountInString("0 "+more) + 1
		var page []int
		for i < len(l.options) && len(page) < 9 {
			line := utf8.RuneCountInString(fmt.Sprintf("%d %s", len(page)+1, l.options[i])) + 1
			avail := ussdBudget - used
			if i < len(l.options)-1 {
				avail -= reserve // room for "0 More"
			}
			if line > avail && len(page) > 0 {
				break
			}
			used += line
			page = append(page, i)
			i++
		}
		out = append(out, page)
		if len(page) == 0 {
			break
		}
	}
	return out
}

func (l list) render(page int, pages [][]int, more, back string) string {
	var b strings.Builder
	b.WriteString(l.header)
	for n, idx := range pages[page] {
		fmt.Fprintf(&b, "\n%d %s", n+1, l.options[idx])
	}
	if page+1 < len(pages) {
		b.WriteString("\n0 " + more)
	}
	if page > 0 {
		b.WriteString("\n00 " + back)
	}
	return b.String()
}

// choose walks one list along the path from position at; it returns the
// chosen option's index (-1 while still browsing) and the path position
// after it, or ok=false for a choice not on the screen.
func (l list) choose(path []string, at int, more, back string) (choice, next, page int, ok bool) {
	pages := l.pages(more, back)
	page = 0
	for at < len(path) {
		in := strings.TrimSpace(path[at])
		at++
		switch {
		case in == "0" && page+1 < len(pages):
			page++
		case in == "00" && page > 0:
			page--
		default:
			n, err := strconv.Atoi(in)
			if err != nil || n < 1 || n > len(pages[page]) {
				return 0, at, page, false
			}
			return pages[page][n-1], at, page, true
		}
	}
	return -1, at, page, true
}

func shorten(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func areaNames(areas []geo.Area, unknown string) []string {
	out := make([]string, 0, len(areas)+1)
	for _, a := range areas {
		out = append(out, shorten(a.Name, 26))
	}
	return append(out, unknown)
}

// Step answers the screen that the path of choices leads to.
func (m Menu) Step(ctx context.Context, text string) Outcome {
	lang := m.Lang
	if lang == "" {
		lang = "en"
	}
	more, back := msg(lang, "more"), msg(lang, "back")
	var path []string
	if strings.TrimSpace(text) != "" {
		path = strings.Split(text, "*")
	}
	invalid := Outcome{Reply: msg(lang, "invalid"), End: true}

	// 1. What happened.
	types := list{header: msg(lang, "what")}
	for _, t := range Types {
		types.options = append(types.options, label(t, lang))
	}
	ti, at, page, ok := types.choose(path, 0, more, back)
	if !ok {
		return invalid
	}
	if ti < 0 {
		return Outcome{Reply: types.render(page, types.pages(more, back), more, back)}
	}
	sub := &Submission{Type: Types[ti].Code}

	// 2. Where: first-level area, then second-level, each with "I don't know".
	level1 := m.Places.Level1(ctx)
	if len(level1) > 0 {
		l1 := list{header: fmt.Sprintf(msg(lang, "where1"), m.Level1), options: areaNames(level1, msg(lang, "unknown"))}
		ci, next, page, ok := l1.choose(path, at, more, back)
		if !ok {
			return invalid
		}
		if ci < 0 {
			return Outcome{Reply: l1.render(page, l1.pages(more, back), more, back)}
		}
		at = next
		if ci < len(level1) {
			chosen := level1[ci]
			sub.Place = m.Places.ByID(ctx, chosen.ID)
			if level2 := m.Places.Level2(ctx, chosen.ID); len(level2) > 0 {
				l2 := list{header: fmt.Sprintf(msg(lang, "where2"), m.Level2), options: areaNames(level2, msg(lang, "unknown"))}
				ci, next, page, ok := l2.choose(path, at, more, back)
				if !ok {
					return invalid
				}
				if ci < 0 {
					return Outcome{Reply: l2.render(page, l2.pages(more, back), more, back)}
				}
				at = next
				if ci < len(level2) {
					if p := m.Places.ByID(ctx, level2[ci].ID); p != nil {
						sub.Place = p
					}
				}
			}
		}
	}

	// 3. Confirm.
	summary := label(Types[ti], lang)
	if name := sub.Place.Name(); name != "" {
		summary += ", " + name
	}
	if at >= len(path) {
		return Outcome{Reply: fmt.Sprintf(msg(lang, "confirm"), shorten(summary, 90))}
	}
	switch strings.TrimSpace(path[at]) {
	case "1":
		return Outcome{End: true, Submit: sub}
	case "2":
		return Outcome{Reply: msg(lang, "cancelled"), End: true}
	}
	return invalid
}
