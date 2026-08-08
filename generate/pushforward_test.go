package generate

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/findyourpaths/goskyr/fetch"
	"github.com/findyourpaths/goskyr/observability"
	"github.com/findyourpaths/goskyr/output"
	"github.com/findyourpaths/goskyr/scrape"
)

// twoTableFixtureHTML reproduces the IFS level-1 North American training list
// shape: two structurally different sibling tables. The first is nested
// div.content > div.main > div.rows > table > tbody > tr under a
// "view-trainings american trainings-index-view" wrapper; the second sits
// directly at div.rows > table.cols-3.sticky-enabled > tbody > tr under a
// "view-trainings american" wrapper. The lockstep class-intersection merge of
// the two shapes diverges just below the wrappers, so the shared root selector
// lands on the wrappers, above the row level.
func twoTableFixtureHTML() string {
	var b strings.Builder
	b.WriteString("<html><body><div class=\"region-content\">")

	b.WriteString(`<div class="view-trainings american trainings-index-view"><div class="content"><div class="main"><div class="rows"><table><tbody>`)
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&b,
			"<tr><td><a href=\"/trainings/nested-%d\">Level 1 Training %d</a></td><td>City %d, USA</td><td>September %d, 2026</td></tr>",
			i, i, i, i,
		)
	}
	b.WriteString(`</tbody></table></div></div></div></div>`)

	b.WriteString(`<div class="view-trainings american"><div class="rows"><table class="cols-3 sticky-enabled"><tbody>`)
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&b,
			"<tr><td><a href=\"/trainings/direct-%d\">Online Level 1 Training %d</a></td><td>Town %d, Canada</td><td>October %d, 2026</td></tr>",
			i, i, i, i,
		)
	}
	b.WriteString(`</tbody></table></div></div>`)

	b.WriteString("</div></body></html>")
	return b.String()
}

const twoTableFixtureMinOcc = 5

const twoTableFixtureWrapperSelector = "body > div.region-content > div.view-trainings.american"

const twoTableNestedRowSelector = "body > div.region-content > div.view-trainings.american > div.content > div.main > div.rows > table > tbody > tr"

const twoTableDirectRowSelector = "body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr"

const twoTableNestedTbodySelector = "body > div.region-content > div.view-trainings.american > div.content > div.main > div.rows > table > tbody"

const twoTableDirectTbodySelector = "body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody"

// pristineTwoTableFixtureSummary is the complete generation output for the
// fixture, captured by running this fixture against the generate package
// BEFORE pushForwardRootBranches and the honesty guard existed. The flag-off
// identity test asserts current flag-off generation still reproduces it
// exactly. It is also the defect record: the derived shared root
// (…__n05a) stops at the wrappers with 2 matches — below the minimum
// occurrence of 5 that the pass was generated for — and no nested candidate
// reaches the row level; the only row-adjacent nested boundaries are per-cell
// (td, 24 and 18 records) or anchor-only (td > a, dropping the location and
// date columns).
var pristineTwoTableFixtureSummary = []string{
	`id=ifs-institute-example-trainings-north-american__n05a strategy="" selector="body > div.region-content > div.view-trainings.american" matches=2 records=2`,
	`id=ifs-institute-example-trainings-north-american__n05aaaaaaaa strategy="" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody > tr > td" matches=24 records=24`,
	`id=ifs-institute-example-trainings-north-american__n05aaaaaaaaa strategy="" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody > tr > td > a" matches=8 records=8`,
	`id=ifs-institute-example-trainings-north-american__n05abaaaa strategy="" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr > td" matches=18 records=18`,
	`id=ifs-institute-example-trainings-north-american__n05abaaaaa strategy="" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr > td > a" matches=6 records=6`,
	`id=ifs-institute-example-trainings-north-american__s05aa strategy="sequential" selector="body > div.region-content > div.view-trainings.american.trainings-index-view" matches=1 records=1`,
	`id=ifs-institute-example-trainings-north-american__s05aaaaaaa strategy="sequential" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody" matches=1 records=8`,
	`id=ifs-institute-example-trainings-north-american__s05aaaaaaaa strategy="sequential" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody > tr" matches=8 records=7`,
	`id=ifs-institute-example-trainings-north-american__s05ab strategy="sequential" selector="body > div.region-content > div.view-trainings.american" matches=2 records=1`,
	`id=ifs-institute-example-trainings-north-american__s05abaaa strategy="sequential" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody" matches=1 records=6`,
	`id=ifs-institute-example-trainings-north-american__s05abaaaa strategy="sequential" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr" matches=6 records=5`,
}

// pushForwardTwoTableFixtureSummary is the complete flag-on generation output
// for the fixture. The pushed branches (p1: the direct cols-3 table, p2: the
// nested table) root generation at each table's row level; each branch's
// per-row records are emitted in sequential form (rooted at the table's tbody,
// splitting records by internal repetition) because that candidate is inserted
// before its record-identical nested row-level twin, which record
// deduplication then prunes. The honesty guard is nested-only, so the
// wrapper-level sequential candidates (matches 1 and 2, below the minimum
// occurrence of 5) are emitted, while every emitted nested candidate matches
// at least the minimum occurrence.
var pushForwardTwoTableFixtureSummary = []string{
	`id=ifs-institute-example-trainings-north-american__n05ap1a strategy="" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr > td" matches=18 records=18`,
	`id=ifs-institute-example-trainings-north-american__n05ap1aa strategy="" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr > td > a" matches=6 records=6`,
	`id=ifs-institute-example-trainings-north-american__n05ap2a strategy="" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody > tr > td" matches=24 records=24`,
	`id=ifs-institute-example-trainings-north-american__n05ap2aa strategy="" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody > tr > td > a" matches=8 records=8`,
	`id=ifs-institute-example-trainings-north-american__s05aa strategy="sequential" selector="body > div.region-content > div.view-trainings.american.trainings-index-view" matches=1 records=1`,
	`id=ifs-institute-example-trainings-north-american__s05ab strategy="sequential" selector="body > div.region-content > div.view-trainings.american" matches=2 records=1`,
	`id=ifs-institute-example-trainings-north-american__s05ap1 strategy="sequential" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody" matches=1 records=6`,
	`id=ifs-institute-example-trainings-north-american__s05ap1a strategy="sequential" selector="body > div.region-content > div.view-trainings.american > div.rows > table.cols-3.sticky-enabled > tbody > tr" matches=6 records=5`,
	`id=ifs-institute-example-trainings-north-american__s05ap2 strategy="sequential" selector="body > div.region-content > div.view-trainings.american > div.content > div.main > div.rows > table > tbody" matches=1 records=8`,
	`id=ifs-institute-example-trainings-north-american__s05ap2a strategy="sequential" selector="body > div.region-content > div.view-trainings.american.trainings-index-view > div.content > div.main > div.rows > table > tbody > tr" matches=8 records=7`,
}

func twoTableFixtureConfigs(t *testing.T, opts ConfigOptions) (map[string]*scrape.Config, *fetch.Document) {
	t.Helper()
	ctx := context.Background()
	endFn, err := observability.InitAll(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatalf("InitAll: %v", err)
	}
	t.Cleanup(func() {
		if err := endFn(); err != nil {
			t.Fatalf("end observability: %v", err)
		}
	})

	doc, err := fetch.NewDocumentFromString(twoTableFixtureHTML())
	if err != nil {
		t.Fatalf("NewDocumentFromString: %v", err)
	}
	opts.Batch = true
	opts.URL = "https://ifs-institute.example/trainings/north-american"
	opts.MinOccs = []int{twoTableFixtureMinOcc}
	opts, err = InitOpts(opts)
	if err != nil {
		t.Fatalf("InitOpts: %v", err)
	}
	configs, err := ConfigurationsForGQDocument(ctx, nil, opts, doc)
	if err != nil {
		t.Fatalf("ConfigurationsForGQDocument: %v", err)
	}
	return configs, doc
}

func twoTableConfigSummaries(configs map[string]*scrape.Config, doc *fetch.Document) []string {
	var lines []string
	for _, c := range configs {
		sel := c.Scrapers[0].Selector
		lines = append(lines, fmt.Sprintf("id=%s strategy=%q selector=%q matches=%d records=%d",
			c.ID.String(), c.Scrapers[0].Strategy, sel, selectorMatchCount(doc, sel), len(c.Records)))
	}
	sort.Strings(lines)
	return lines
}

func findConfigBySelector(configs map[string]*scrape.Config, selector, strategy string) *scrape.Config {
	for _, c := range configs {
		if c.Scrapers[0].Selector == selector && c.Scrapers[0].Strategy == strategy {
			return c
		}
	}
	return nil
}

func recordsWithExactValue(recs output.Records, want string) []output.Record {
	var out []output.Record
	for _, rec := range recs {
		for _, v := range rec {
			if s, ok := v.(string); ok && s == want {
				out = append(out, rec)
				break
			}
		}
	}
	return out
}

func recordHasValueContainingAll(rec output.Record, wants ...string) bool {
	for _, v := range rec {
		s, ok := v.(string)
		if !ok {
			continue
		}
		all := true
		for _, want := range wants {
			if !strings.Contains(s, want) {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}
	return false
}

// TestTwoTableFixtureRootStopsAtWrappersWithoutPushForward proves the defect:
// with the flag off, the derived shared root stops at the sibling tables'
// wrappers, the candidate generated there folds every row of a table into one
// record via multi-match field joins, its top-level selector matches fewer
// nodes than the minimum occurrence it was generated for, and no nested
// candidate places the record boundary at the row level of either table.
func TestTwoTableFixtureRootStopsAtWrappersWithoutPushForward(t *testing.T) {
	configs, doc := twoTableFixtureConfigs(t, ConfigOptions{})

	folded := findConfigBySelector(configs, twoTableFixtureWrapperSelector, "")
	if folded == nil {
		t.Fatalf("no nested candidate at the wrapper boundary %q; got:\n%s",
			twoTableFixtureWrapperSelector, strings.Join(twoTableConfigSummaries(configs, doc), "\n"))
	}
	if got := selectorMatchCount(doc, folded.Scrapers[0].Selector); got >= twoTableFixtureMinOcc {
		t.Fatalf("wrapper boundary matches %d nodes, expected the self-contradictory < %d", got, twoTableFixtureMinOcc)
	}
	if len(folded.Records) != 2 {
		t.Fatalf("wrapper-boundary candidate produced %d records, want 2 (one per wrapper)", len(folded.Records))
	}
	foldedRows := false
	for _, rec := range folded.Records {
		if recordHasValueContainingAll(rec, "Level 1 Training 1", "Level 1 Training 8") {
			foldedRows = true
		}
	}
	if !foldedRows {
		t.Fatalf("wrapper-boundary candidate did not fold all nested-table rows into one record: %v", folded.Records)
	}

	for _, c := range configs {
		if c.Scrapers[0].Strategy == "sequential" {
			continue
		}
		if strings.HasSuffix(c.Scrapers[0].Selector, "> tr") {
			t.Fatalf("flag-off generation unexpectedly produced a row-level nested candidate %q (selector %q)",
				c.ID.String(), c.Scrapers[0].Selector)
		}
	}
}

// TestTwoTableFixtureFlagOffIdentity asserts that generation with
// PushForwardRootSelector off (both zero-valued and explicitly false) exactly
// reproduces the output captured from the pre-change code.
func TestTwoTableFixtureFlagOffIdentity(t *testing.T) {
	zero, zeroDoc := twoTableFixtureConfigs(t, ConfigOptions{})
	explicit, explicitDoc := twoTableFixtureConfigs(t, ConfigOptions{PushForwardRootSelector: false})

	zeroSummary := twoTableConfigSummaries(zero, zeroDoc)
	explicitSummary := twoTableConfigSummaries(explicit, explicitDoc)

	if got, want := strings.Join(zeroSummary, "\n"), strings.Join(pristineTwoTableFixtureSummary, "\n"); got != want {
		t.Fatalf("flag-off generation diverged from the pre-change capture\ngot:\n%s\nwant:\n%s", got, want)
	}
	if got, want := strings.Join(explicitSummary, "\n"), strings.Join(zeroSummary, "\n"); got != want {
		t.Fatalf("explicit flag-off generation diverged from zero-value options\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestTwoTableFixturePushForwardReachesRowLevel proves the mechanism: with the
// flag on, each table gains an emitted candidate whose records are one per row
// carrying that row's title, location, and date. The pushed branch rooted at a
// table's row level generates that row-level nested candidate; the sequential
// candidate created during the same branch expansion — rooted at the table's
// tbody, splitting records by internal repetition — produces byte-identical
// records and is inserted first, so record deduplication emits the branch's
// per-row records in sequential form and prunes the nested twin. The honesty
// guard is nested-only: a sequential candidate's single-node container is its
// legitimate shape, so the below-minimum-occurrence sequential candidates the
// guard used to suppress are emitted again, while no emitted nested
// candidate's top-level selector matches fewer nodes than the minimum
// occurrence it was generated for.
func TestTwoTableFixturePushForwardReachesRowLevel(t *testing.T) {
	configs, doc := twoTableFixtureConfigs(t, ConfigOptions{PushForwardRootSelector: true})
	summaries := strings.Join(twoTableConfigSummaries(configs, doc), "\n")

	if want := strings.Join(pushForwardTwoTableFixtureSummary, "\n"); summaries != want {
		t.Fatalf("flag-on generation diverged from the expected candidate set\ngot:\n%s\nwant:\n%s", summaries, want)
	}

	nested := findConfigBySelector(configs, twoTableNestedTbodySelector, "sequential")
	if nested == nil {
		t.Fatalf("missing per-row candidate for the nested table %q; got:\n%s", twoTableNestedTbodySelector, summaries)
	}
	if len(nested.Records) != 8 {
		t.Fatalf("nested-table per-row candidate produced %d records, want 8 (one per row)", len(nested.Records))
	}
	for i := 1; i <= 8; i++ {
		rows := recordsWithExactValue(nested.Records, fmt.Sprintf("Level 1 Training %d", i))
		if len(rows) != 1 {
			t.Fatalf("row %d title found in %d records, want exactly 1 (no folding)", i, len(rows))
		}
		if !recordHasValueContainingAll(rows[0], fmt.Sprintf("City %d, USA", i)) ||
			!recordHasValueContainingAll(rows[0], fmt.Sprintf("September %d, 2026", i)) {
			t.Fatalf("row %d record lost its location or date column: %v", i, rows[0])
		}
	}

	direct := findConfigBySelector(configs, twoTableDirectTbodySelector, "sequential")
	if direct == nil {
		t.Fatalf("missing per-row candidate for the direct table %q; got:\n%s", twoTableDirectTbodySelector, summaries)
	}
	if len(direct.Records) != 6 {
		t.Fatalf("direct-table per-row candidate produced %d records, want 6 (one per row)", len(direct.Records))
	}
	for i := 1; i <= 6; i++ {
		rows := recordsWithExactValue(direct.Records, fmt.Sprintf("Online Level 1 Training %d", i))
		if len(rows) != 1 {
			t.Fatalf("direct row %d title found in %d records, want exactly 1 (no folding)", i, len(rows))
		}
	}

	// Honesty guard, scoped to nested candidates: sequential candidates are
	// exempt because a single-node container is their legitimate shape.
	for _, c := range configs {
		if c.Scrapers[0].Strategy == "sequential" {
			continue
		}
		sel := c.Scrapers[0].Selector
		if got := selectorMatchCount(doc, sel); got < twoTableFixtureMinOcc {
			t.Fatalf("nested candidate %q emitted with top-level selector %q matching %d nodes, below its minimum occurrence %d\nall:\n%s",
				c.ID.String(), sel, got, twoTableFixtureMinOcc, summaries)
		}
	}
}

// TestPushForwardRootBranchesOnTwoTableFixture exercises the seam directly:
// the derived shared root stops at the wrappers matching only 2 nodes, and the
// push-forward returns one branch per table rooted at that table's row level,
// partitioning the field locations between them. With an already-honest root
// it declines to push.
func TestPushForwardRootBranchesOnTwoTableFixture(t *testing.T) {
	ctx := context.Background()
	endFn, err := observability.InitAll(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatalf("InitAll: %v", err)
	}
	defer func() {
		if err := endFn(); err != nil {
			t.Fatalf("end observability: %v", err)
		}
	}()

	doc, err := fetch.NewDocumentFromString(twoTableFixtureHTML())
	if err != nil {
		t.Fatalf("NewDocumentFromString: %v", err)
	}
	lps, _, err := analyzePage(ctx, ConfigOptions{Batch: true}, twoTableFixtureHTML(), twoTableFixtureMinOcc)
	if err != nil {
		t.Fatalf("analyzePage: %v", err)
	}

	rootSel := findSharedRootSelector(ctx, doc, lps)
	if got := rootSel.string(); got != twoTableFixtureWrapperSelector {
		t.Fatalf("derived shared root = %q, want the wrapper boundary %q", got, twoTableFixtureWrapperSelector)
	}
	if got := selectorMatchCount(doc, rootSel.string()); got != 2 {
		t.Fatalf("derived shared root matches %d nodes, want 2 (the sibling wrappers)", got)
	}

	branches := pushForwardRootBranches(ctx, doc, lps, rootSel, twoTableFixtureMinOcc)
	if len(branches) != 2 {
		t.Fatalf("pushForwardRootBranches returned %d branches, want 2 (one per table); got %v", len(branches), branches)
	}
	gotRoots := map[string]int{}
	seen := map[*locationProps]bool{}
	for _, b := range branches {
		gotRoots[b.root.string()] = len(b.lps)
		if len(b.lps) == 0 {
			t.Fatalf("branch %q carries no field locations", b.root.string())
		}
		for _, lp := range b.lps {
			if seen[lp] {
				t.Fatalf("field location %q assigned to more than one branch", lp.path.string())
			}
			seen[lp] = true
			if len(lp.path) <= len(b.root) {
				t.Fatalf("branch root %q is not above field leaf %q", b.root.string(), lp.path.string())
			}
		}
	}
	for _, want := range []string{twoTableNestedRowSelector, twoTableDirectRowSelector} {
		if gotRoots[want] == 0 {
			t.Fatalf("missing pushed branch root %q; got %v", want, gotRoots)
		}
	}

	if got := pushForwardRootBranches(ctx, doc, lps, branches[0].root, twoTableFixtureMinOcc); got != nil {
		t.Fatalf("push-forward from an already-honest root returned %v, want nil", got)
	}
}
