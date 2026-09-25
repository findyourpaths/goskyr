package scrape

import (
	"context"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/findyourpaths/goskyr/fetch"
	"gopkg.in/yaml.v3"
)

func TestAncestorLocationPreservesContributionGroups(t *testing.T) {
	t.Parallel()
	const configYAML = `scrapers:
  - name: programme
    url: https://example.com/programme
    selector: .event
    fields:
      - name: title
        location: {selector: .title}
      - name: presenters
        location: {selector: .presenter}
      - name: schedule
        fields:
          - name: raw_text
            location: {ancestor_selector: .room, selector: .event-time}
      - name: detail
        type: url
        location: {selector: a, attr: href}
`
	// The first three cards preserve the IEC research-session shape: two
	// presenters in the first card, one each in the next two. A fourth card
	// rules out an implementation bounded to the observed three-card maximum.
	const html = `<html><body>
<div class="room"><div class="event-time">May 30, Friday • 11:30 – 13:30</div><div>
  <div class="event"><a href="/one"><div class="title">One</div><div class="presenter">Peter<br>Michael</div></a></div>
  <div class="event"><a href="/two"><div class="title">Two</div><div class="presenter">Marilyn</div></a></div>
  <div class="event"><a href="/three"><div class="title">Three</div><div class="presenter">Tridacna</div></a></div>
  <div class="event"><div class="title">Four</div><div class="presenter">Fourth</div></div>
</div></div>
<div class="room"><div class="event-time">May 31, Saturday • 09:00 – 10:00</div>
  <div class="event"><div class="title">Other room</div></div>
</div>
<div class="room"><div class="event-time">Must not inherit this outer time</div>
  <div class="room"><div class="event"><div class="title">Untimed inner room</div></div></div>
</div>
<div class="event"><div class="title">No room</div></div>
</body></html>`
	var cfg Config
	if err := yaml.Unmarshal([]byte(configYAML), &cfg); err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		t.Fatal(err)
	}
	records, err := GQDocument(context.Background(), &cfg, &cfg.Scrapers[0], fetch.NewDocument(doc))
	if err != nil {
		t.Fatal(err)
	}
	wantTitles := []string{"One", "Two", "Three", "Four", "Other room", "Untimed inner room", "No room"}
	wantPresenters := []string{"Peter" + UnitSeparator + "Michael", "Marilyn", "Tridacna", "Fourth", "", "", ""}
	if len(records) != len(wantTitles) {
		t.Fatalf("records = %d, want %d", len(records), len(wantTitles))
	}
	for i, record := range records {
		if record["title"] != wantTitles[i] || record["presenters"] != wantPresenters[i] {
			t.Errorf("card %d grouping = %#v", i, record)
		}
		wantTime := ""
		if i < 4 {
			wantTime = "May 30, Friday • 11:30 – 13:30"
		} else if i == 4 {
			wantTime = "May 31, Saturday • 09:00 – 10:00"
		}
		schedule, ok := record["schedule"].(map[string]any)
		if !ok || schedule["raw_text"] != wantTime {
			t.Errorf("card %d schedule = %#v, want %q", i, record["schedule"], wantTime)
		}
	}
	for i, want := range []string{"/one", "/two", "/three", ""} {
		if records[i]["detail"] != want {
			t.Errorf("card %d detail = %v, want %q", i, records[i]["detail"], want)
		}
	}
}

func TestAncestorLocationFieldKinds(t *testing.T) {
	t.Parallel()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`<section class="group" data-label="outer"><p class="shared"><b>Shared</b></p><a class="shared-link" href="/shared">More</a><article class="item group" data-label="self"><p class="shared">Local</p></article></section>`))
	if err != nil {
		t.Fatal(err)
	}
	sel := fetch.NewSelection(doc.Find("article"))
	for _, tc := range []struct {
		name     string
		location ElementLocation
		extract  func(*ElementLocation, *fetch.Selection) (string, error)
		want     string
	}{
		{"unchanged local text", ElementLocation{Selector: ".shared"}, getTextString, "Local"},
		{"ancestor attribute excludes self", ElementLocation{AncestorSelector: ".group", Attr: "data-label"}, getTextString, "outer"},
		{"ancestor text", ElementLocation{AncestorSelector: ".group", Selector: "section > p.shared"}, getTextString, "Shared"},
		{"ancestor selector alternatives", ElementLocation{AncestorSelector: ".absent, .group", Selector: "section > p.shared"}, getTextString, "Shared"},
		{"ancestor HTML", ElementLocation{AncestorSelector: ".group", Selector: "section > p.shared"}, getHTMLString, "<b>Shared</b>"},
		{"ancestor Markdown", ElementLocation{AncestorSelector: ".group", Selector: "section > p.shared"}, getMarkdownString, "**Shared**"},
		{"missing ancestor HTML", ElementLocation{AncestorSelector: ".missing", Selector: ".shared"}, getHTMLString, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.extract(&tc.location, sel)
			if err != nil || got != tc.want {
				t.Fatalf("extract = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
	loc := ElementLocation{AncestorSelector: ".group", Selector: "a.shared-link", Attr: "href"}
	raw, resolved, err := GetTextStringAndURL(&loc, sel, "https://example.com/programme")
	if err != nil || raw != "/shared" || resolved.String() != "https://example.com/shared" {
		t.Fatalf("URL = %q, %v, %v", raw, resolved, err)
	}
	for _, extract := range []func(*ElementLocation, *fetch.Selection) (string, error){getTextString, getHTMLString} {
		if _, err := extract(&ElementLocation{AncestorSelector: "["}, sel); err == nil {
			t.Fatal("invalid ancestor selector must fail")
		}
	}
}

func TestAncestorLocationSectionHeading(t *testing.T) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`<div class="program-overview"><h2 class="dayhead"><span class="num">Sightseeing Tour</span> | May 29, Monday - May 31, Wednesday </h2><div><div class="room tour"><div class="event">Tour</div></div></div></div>`))
	if err != nil {
		t.Fatal(err)
	}
	loc := ElementLocation{
		AncestorSelector: "div.program-overview:has(div.room.tour), div.program-overview:has(div.room.retreat)",
		Selector:         "h2.dayhead",
		RegexExtract:     RegexConfig{RegexPattern: `[A-Z][a-z]+ [0-9]{1,2},.*`},
	}
	got, err := getTextString(&loc, fetch.NewSelection(doc.Find(".event")))
	if err != nil || got != "May 29, Monday - May 31, Wednesday" {
		t.Fatalf("section date = %q, %v", got, err)
	}
}

func TestFollowingSiblingLocationPreservesBiographySections(t *testing.T) {
	t.Parallel()
	const configYAML = `scrapers:
  - name: biographies
    url: https://example.com/presenters
    selector: section > h3
    fields:
      - name: name
        location: {}
      - name: biography
        type: html
        location: {following_siblings_until: 'h2, h3'}
`
	const markup = `<section><h3>About Ute</h3><p>Ute paragraph one.</p><p><b>Ute paragraph two.</b></p><h3>About Martina</h3><p>Martina biography.</p><h3>Empty</h3><h3>About Roman</h3><p>Roman biography.</p><h2>Other content</h2><p>Must not enter Roman's biography.</p></section><section><h3>Final person</h3><p>Final biography.</p></section><p>Outside both sections.</p>`
	var cfg Config
	if err := yaml.Unmarshal([]byte(configYAML), &cfg); err != nil {
		t.Fatal(err)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(markup))
	if err != nil {
		t.Fatal(err)
	}
	records, err := GQDocument(context.Background(), &cfg, &cfg.Scrapers[0], fetch.NewDocument(doc))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Ute paragraph one." + HTMLNodeSeparator + "<b>Ute paragraph two.</b>", "Martina biography.", "", "Roman biography.", "Final biography."}
	if len(records) != len(want) {
		t.Fatalf("records=%d, want %d", len(records), len(want))
	}
	for i, w := range want {
		if records[i]["biography"] != w {
			t.Errorf("biography %d=%q, want %q", i, records[i]["biography"], w)
		}
	}
}

func TestFollowingSiblingLocationFieldKinds(t *testing.T) {
	t.Parallel()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(`<section><h3 id="person">Person</h3><p class="wanted"><b>First</b></p><div><p class="wanted">Second</p><h3>Nested heading is inside the section</h3><a href="/profile">Profile</a></div><p class="wanted">Third</p><h3>Other person</h3><p class="wanted">Wrong</p></section>`))
	if err != nil {
		t.Fatal(err)
	}
	sel := fetch.NewSelection(doc.Find("#person"))
	loc := ElementLocation{FollowingSiblingsUntil: "h3", Selector: ".wanted"}
	got, err := getHTMLString(&loc, sel)
	if err != nil {
		t.Fatal(err)
	}
	want := "<b>First</b>" + HTMLNodeSeparator + "Second" + HTMLNodeSeparator + "Third"
	if got != want {
		t.Fatalf("range selection=%q, want %q", got, want)
	}
	got, err = getMarkdownString(&loc, sel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "**First**") || strings.Contains(got, "Wrong") {
		t.Fatalf("Markdown range=%q", got)
	}
	loc.Selector = "a"
	loc.Attr = "href"
	text, link, err := GetTextStringAndURL(&loc, sel, "https://example.com/people")
	if err != nil {
		t.Fatal(err)
	}
	if text != "/profile" || link == nil || link.String() != "https://example.com/profile" {
		t.Fatalf("range URL=(%q,%v)", text, link)
	}
	for _, bad := range []ElementLocation{{FollowingSiblingsUntil: "["}, {FollowingSiblingsUntil: "h3", Selector: "["}, {FollowingSiblingsUntil: "h3", AncestorSelector: "section"}} {
		if _, err := getHTMLString(&bad, sel); err == nil {
			t.Errorf("invalid context accepted: %+v", bad)
		}
	}
}
