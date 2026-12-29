package scrape

import (
	"net/url"
	"testing"

	"github.com/findyourpaths/goskyr/fetch"
)

// TestPaginatorNextURL covers Integral Coaching Canada's script pager, whose
// Next control carries data-id="2" and no link, and New Ventures West's pagerless list.
func TestPaginatorNextURL(t *testing.T) {
	current := "https://www.integralcoachingcanada.com/FindACoach/FindACoach?pageNumber=1"
	link, err := url.Parse("https://www.integralcoachingcanada.com/FindACoach/2")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		pag   Paginator
		value string
		want  string
	}{
		{"query param replaces page number", Paginator{QueryParam: "pageNumber"}, "2", "https://www.integralcoachingcanada.com/FindACoach/FindACoach?pageNumber=2"},
		{"location value only signals continuation", Paginator{QueryParam: "pageNumber"}, " 3 " + RecordSeparator + "4", "https://www.integralcoachingcanada.com/FindACoach/FindACoach?pageNumber=2"},
		{"empty value stops", Paginator{QueryParam: "pageNumber"}, " ", ""},
		{"without query param the link is used", Paginator{}, "2", "https://www.integralcoachingcanada.com/FindACoach/2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PaginatorNextURL(tt.pag, current, tt.value, link)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("PaginatorNextURL() = %q, want %q", got, tt.want)
			}
		})
	}
	if got, err := PaginatorNextURL(Paginator{QueryParam: "_paged"}, "https://newventureswest.com/find-a-coach", "https://newventureswest.com/coach/x/", link); err != nil || got != "https://newventureswest.com/find-a-coach?_paged=2" {
		t.Fatalf("absent _paged: got %q, %v", got, err)
	}
}

func TestPageQueryParamStopsWhenNextIsAbsent(t *testing.T) {
	const root = "https://example.com/coaches"
	cache := fetch.NewMemoryCache(nil)
	cache.Set(root+"?page=1", testHTTPResponse(`<article><h2>First</h2></article><a class="next" data-id="2">Next</a>`))
	cache.Set(root+"?page=2", testHTTPResponse(`<article><h2>Second</h2></article>`))

	scraper := Scraper{
		URL: root + "?page=1", Selector: "article",
		Paginators: []Paginator{{Location: ElementLocation{Selector: "a.next", Attr: "data-id"}, QueryParam: "page"}},
		Fields:     []Field{{Name: "title", Type: "text", ElementLocations: ElementLocations{{Selector: "h2"}}}},
	}
	var config Config
	records, err := Page(t.Context(), cache, &config, &scraper, &config.Global, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0]["title"] != "First" || records[1]["title"] != "Second" {
		t.Fatalf("records = %v, want both pages in order", records)
	}
}
