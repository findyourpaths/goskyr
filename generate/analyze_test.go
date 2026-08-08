package generate

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/findyourpaths/goskyr/fetch"
	"github.com/findyourpaths/goskyr/observability"
)

// TestCheckAndUpdateLocPropsVaryingPostClasses verifies that checkAndUpdateLocProps
// merges nodes that differ only in CMS-generated per-page classes like WordPress
// post-9762 vs post-8954. These classes are stripped before comparison.
func TestCheckAndUpdateLocPropsVaryingPostClasses(t *testing.T) {
	// Page 1: div.content-area.post-1001.product.type-product.status-publish > h1.product-title
	// Page 2: div.content-area.post-2002.product.type-product.status-publish > h1.product-title
	old := &locationProps{
		textIndex: 0,
		attr:      "",
		path: path{
			{tagName: "div", classes: []string{"content-area", "post-1001", "product", "type-product", "status-publish"}},
			{tagName: "h1", classes: []string{"product-title", "entry-title"}},
		},
		count:    1,
		examples: []string{"Workshop A"},
	}

	new := &locationProps{
		textIndex: 0,
		attr:      "",
		path: path{
			{tagName: "div", classes: []string{"content-area", "post-2002", "product", "type-product", "status-publish"}},
			{tagName: "h1", classes: []string{"product-title", "entry-title"}},
		},
		count:    1,
		examples: []string{"Workshop B"},
	}

	merged := checkAndUpdateLocProps(old, new)
	if !merged {
		t.Fatal("expected paths to merge (differ only in post-NNNNN) but they did not")
	}

	if old.count != 2 {
		t.Errorf("expected count 2, got %d", old.count)
	}

	// The merged path should have post-NNNNN stripped
	wrapperClasses := old.path[0].classes
	if !slices.Contains(wrapperClasses, "content-area") {
		t.Error("expected 'content-area' in merged classes")
	}
	if !slices.Contains(wrapperClasses, "product") {
		t.Error("expected 'product' in merged classes")
	}
	if slices.Contains(wrapperClasses, "post-1001") {
		t.Error("'post-1001' should be stripped from merged classes")
	}
	if slices.Contains(wrapperClasses, "post-2002") {
		t.Error("'post-2002' should be stripped from merged classes")
	}

	// h1 classes should be fully preserved (no auto-generated classes)
	h1Classes := old.path[1].classes
	if len(h1Classes) != 2 || !slices.Contains(h1Classes, "product-title") || !slices.Contains(h1Classes, "entry-title") {
		t.Errorf("expected h1 classes [product-title, entry-title], got %v", h1Classes)
	}
}

// TestCheckAndUpdateLocPropsBeaverBuilderContentIDs verifies that fl-builder-content-NNNN
// classes are stripped, allowing pages with different Beaver Builder content IDs to merge.
func TestCheckAndUpdateLocPropsBeaverBuilderContentIDs(t *testing.T) {
	old := &locationProps{
		textIndex: 0,
		attr:      "",
		path: path{
			{tagName: "div", classes: []string{"fl-builder-content", "fl-builder-content-6725", "fl-builder-global-templates-locked", "product"}},
		},
		count:    1,
		examples: []string{"val1"},
	}

	new := &locationProps{
		textIndex: 0,
		attr:      "",
		path: path{
			{tagName: "div", classes: []string{"fl-builder-content", "fl-builder-content-8090", "fl-builder-global-templates-locked", "product"}},
		},
		count:    1,
		examples: []string{"val2"},
	}

	merged := checkAndUpdateLocProps(old, new)
	if !merged {
		t.Fatal("expected paths to merge (differ only in fl-builder-content-NNNN) but they did not")
	}

	classes := old.path[0].classes
	if slices.Contains(classes, "fl-builder-content-6725") {
		t.Error("fl-builder-content-6725 should be stripped")
	}
	if slices.Contains(classes, "fl-builder-content-8090") {
		t.Error("fl-builder-content-8090 should be stripped")
	}
	if !slices.Contains(classes, "fl-builder-content") {
		t.Error("fl-builder-content (no number) should be preserved")
	}
	if !slices.Contains(classes, "product") {
		t.Error("product should be preserved")
	}
}

// TestCheckAndUpdateLocPropsDrupalViewIDs verifies that Drupal's per-render
// js-view-dom-id hashes do not split one structural field into count-1 columns.
func TestCheckAndUpdateLocPropsDrupalViewIDs(t *testing.T) {
	old := &locationProps{
		attr: "href",
		path: path{
			{tagName: "div", classes: []string{"views-element-container"}},
			{tagName: "div", classes: []string{"js-view-dom-id-c4784e6de400096e"}},
			{tagName: "a", classes: []string{"website"}},
		},
		count:    1,
		examples: []string{"https://alice.example"},
	}
	new := &locationProps{
		attr: "href",
		path: path{
			{tagName: "div", classes: []string{"views-element-container"}},
			{tagName: "div", classes: []string{"js-view-dom-id-58c08a4c74af54dc"}},
			{tagName: "a", classes: []string{"website"}},
		},
		count:    1,
		examples: []string{"https://bob.example"},
	}

	if !checkAndUpdateLocProps(old, new) {
		t.Fatal("expected paths with distinct Drupal view instance IDs to merge")
	}
	if old.count != 2 {
		t.Fatalf("merged count = %d, want 2", old.count)
	}
	if got := old.path[1].classes; len(got) != 0 {
		t.Fatalf("generated Drupal view classes survived merge: %v", got)
	}
}

func TestCheckAndUpdateLocPropsVaryingRecordStateClasses(t *testing.T) {
	locations := locationManager{}
	for _, availability := range []string{"yes", "limited", "no"} {
		locations = mergeLocationProp(locations, &locationProps{
			attr: "href",
			path: path{
				{tagName: "article", classes: []string{"practitioner-profile", "practice-availability-" + availability}},
				{tagName: "div", classes: []string{"main"}},
				{tagName: "a", classes: []string{"website"}},
			},
			count:    1,
			examples: []string{"https://" + availability + ".example"},
		})
	}

	if len(locations) != 1 {
		t.Fatalf("record-state variants produced %d locations, want 1", len(locations))
	}
	if got, want := locations[0].path.string(), "article.practitioner-profile > div.main > a.website"; got != want {
		t.Fatalf("merged selector = %q, want %q", got, want)
	}
	if got := locations[0].count; got != 3 {
		t.Fatalf("merged count = %d, want 3", got)
	}
}

func TestCheckAndUpdateLocPropsDoesNotMergeRoleClasses(t *testing.T) {
	old := &locationProps{
		path: path{
			{tagName: "div", classes: []string{"block", "header"}},
			{tagName: "a", classes: []string{"link"}},
		},
	}
	new := &locationProps{
		path: path{
			{tagName: "div", classes: []string{"block", "footer"}},
			{tagName: "a", classes: []string{"link"}},
		},
	}

	if checkAndUpdateLocProps(old, new) {
		t.Fatal("distinct header and footer roles merged")
	}
}

func TestCheckAndUpdateLocPropsMergesOptionalPictureWrapper(t *testing.T) {
	wrapped := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "picture"},
			{tagName: "img", classes: []string{"el-image"}},
		},
		count:    1,
		examples: []string{"wrapped.jpg"},
	}
	direct := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "img", classes: []string{"el-image"}},
		},
		count:    1,
		examples: []string{"direct.jpg"},
	}

	if !checkAndUpdateLocProps(wrapped, direct) {
		t.Fatal("direct and picture-wrapped images did not merge")
	}
	if got, want := wrapped.path.string(), "article.card > div.media > img.el-image"; got != want {
		t.Fatalf("canonical path = %q, want %q", got, want)
	}
	if got, want := wrapped.count, 2; got != want {
		t.Fatalf("merged count = %d, want %d", got, want)
	}
	if got, want := len(wrapped.alternativePaths), 1; got != want {
		t.Fatalf("alternative path count = %d, want %d", got, want)
	}
	if got, want := wrapped.alternativePaths[0].string(), "article.card > div.media > picture > img.el-image"; got != want {
		t.Fatalf("alternative path = %q, want %q", got, want)
	}

	rootSelector := path{
		{tagName: "article", classes: []string{"card"}},
	}
	if got, want := relativeLocationSelector(wrapped, rootSelector), "div.media > img.el-image, div.media > picture > img.el-image"; got != want {
		t.Fatalf("field selector = %q, want %q", got, want)
	}
}

func TestCheckAndUpdateLocPropsDoesNotMergeArbitraryWrapper(t *testing.T) {
	direct := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "img", classes: []string{"el-image"}},
		},
	}
	linked := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "a", classes: []string{"profile"}},
			{tagName: "img", classes: []string{"el-image"}},
		},
	}

	if checkAndUpdateLocProps(direct, linked) {
		t.Fatal("meaningful link wrapper merged as an optional structural wrapper")
	}
}

func TestCheckAndUpdateLocPropsRebasesPictureAlternativeAfterCanonicalWidening(t *testing.T) {
	wrappedStateA := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card", "card-state-featured"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "picture"},
			{tagName: "img", classes: []string{"el-image"}},
		},
		count: 1,
	}
	directStateA := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card", "card-state-featured"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "img", classes: []string{"el-image"}},
		},
		count: 1,
	}
	directStateB := &locationProps{
		attr: "src",
		path: path{
			{tagName: "article", classes: []string{"card", "card-state-standard"}},
			{tagName: "div", classes: []string{"media"}},
			{tagName: "img", classes: []string{"el-image"}},
		},
		count: 1,
	}

	if !checkAndUpdateLocProps(wrappedStateA, directStateA) {
		t.Fatal("state A direct and picture-wrapped images did not merge")
	}
	if !checkAndUpdateLocProps(wrappedStateA, directStateB) {
		t.Fatal("state B direct image did not merge into the existing location")
	}
	if got, want := wrappedStateA.path.string(), "article.card > div.media > img.el-image"; got != want {
		t.Fatalf("canonical path = %q, want %q", got, want)
	}
	if got, want := len(wrappedStateA.alternativePaths), 1; got != want {
		t.Fatalf("alternative path count = %d, want %d", got, want)
	}
	if got, want := wrappedStateA.alternativePaths[0].string(), "article.card > div.media > picture > img.el-image"; got != want {
		t.Fatalf("rebased alternative path = %q, want %q", got, want)
	}
	rootSelector := path{{tagName: "article", classes: []string{"card"}}}
	if got, want := relativeLocationSelector(wrappedStateA, rootSelector), "div.media > img.el-image, div.media > picture > img.el-image"; got != want {
		t.Fatalf("field selector = %q, want %q", got, want)
	}
}

// TestCheckAndUpdateLocPropsStructurallyDifferent verifies that nodes with different
// structural classes (not just auto-generated) are NOT merged.
func TestCheckAndUpdateLocPropsStructurallyDifferent(t *testing.T) {
	old := &locationProps{
		textIndex: 0,
		attr:      "",
		path: path{
			{tagName: "div", classes: []string{"header", "nav-bar", "main-menu"}},
		},
		count:    1,
		examples: []string{"Home"},
	}

	new := &locationProps{
		textIndex: 0,
		attr:      "",
		path: path{
			{tagName: "div", classes: []string{"footer", "nav-bar", "copyright"}},
		},
		count:    1,
		examples: []string{"(c) 2026"},
	}

	merged := checkAndUpdateLocProps(old, new)
	if merged {
		t.Fatal("expected paths NOT to merge (structurally different) but they did")
	}
}

// TestFilterAutoGeneratedClasses verifies the regex patterns.
func TestFilterAutoGeneratedClasses(t *testing.T) {
	tests := []struct {
		input    []string
		expected []string
	}{
		{
			input:    []string{"content-area", "post-1001", "product", "type-product"},
			expected: []string{"content-area", "product", "type-product"},
		},
		{
			input:    []string{"fl-builder-content", "fl-builder-content-6725", "fl-builder-global-templates-locked"},
			expected: []string{"fl-builder-content", "fl-builder-global-templates-locked"},
		},
		{
			input:    []string{"views-element-container", "js-view-dom-id-c4784e6de400096ea344a44cb2fc7c03"},
			expected: []string{"views-element-container"},
		},
		{
			input:    []string{"postid-456", "page-id-789", "wp-theme-bb"},
			expected: []string{"wp-theme-bb"},
		},
		{
			input:    []string{"product-title", "entry-title"},
			expected: []string{"product-title", "entry-title"},
		},
	}

	for _, tt := range tests {
		result := filterAutoGeneratedClasses(tt.input)
		if len(result) != len(tt.expected) {
			t.Errorf("filterAutoGeneratedClasses(%v) = %v, want %v", tt.input, result, tt.expected)
			continue
		}
		for i, r := range result {
			if r != tt.expected[i] {
				t.Errorf("filterAutoGeneratedClasses(%v)[%d] = %q, want %q", tt.input, i, r, tt.expected[i])
			}
		}
	}
}

func TestConfigurationsForGQDocumentStaticFieldEvidenceBoundsExpansionAndReportsMatches(t *testing.T) {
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

	doc, err := fetch.NewDocumentFromString(`<html><body><main class="directory">
<article class="person"><h2>Aga</h2><div class="role">Assessor</div><div class="chrome">Directory</div></article>
<article class="person"><h2>Ada</h2><div class="chrome">Directory</div></article>
<article class="person"><h2>Alex</h2><div class="chrome">Directory</div></article>
<article class="person"><h2>Ari</h2><div class="chrome">Directory</div></article>
</main></body></html>`)
	if err != nil {
		t.Fatalf("NewDocumentFromString: %v", err)
	}
	opts, err := InitOpts(ConfigOptions{
		Batch:             true,
		URL:               "https://example.com/trainers",
		MinOccs:           []int{1},
		MinRecords:        2,
		OnlyVaryingFields: true,
		StaticFieldEvidence: []StaticFieldEvidence{
			{Values: []string{"  Assessor\n"}, OccurrenceCount: 1},
			{Values: []string{"Directory", "Directory", "Directory"}, OccurrenceCount: 3},
			{Values: []string{"Mentor"}, OccurrenceCount: 1},
		},
	})
	if err != nil {
		t.Fatalf("InitOpts: %v", err)
	}

	configs, report, err := ConfigurationsForGQDocumentWithEvidenceReport(ctx, nil, opts, doc)
	if err != nil {
		t.Fatalf("ConfigurationsForGQDocumentWithEvidenceReport: %v", err)
	}
	if len(configs) == 0 {
		t.Fatal("ConfigurationsForGQDocumentWithEvidenceReport returned no configs")
	}
	if !slices.Equal(report.MatchedEvidenceIndexes, []int{0}) {
		t.Fatalf("matched evidence indexes = %v, want [0]", report.MatchedEvidenceIndexes)
	}
	if !slices.Equal(report.UnmatchedEvidenceIndexes, []int{1, 2}) {
		t.Fatalf("unmatched evidence indexes = %v, want [1 2]", report.UnmatchedEvidenceIndexes)
	}
	for _, config := range configs {
		for recordIndex, record := range config.Records {
			for fieldName, value := range record {
				if value == "Directory" {
					t.Fatalf("config %q record %d field %q retained unrelated static chrome", config.ID, recordIndex, fieldName)
				}
			}
		}
	}
}

func TestConfigurationsForGQDocumentStaticFieldEvidenceRequiresVaryingMode(t *testing.T) {
	t.Parallel()
	_, _, err := ConfigurationsForGQDocumentWithEvidenceReport(context.Background(), nil, ConfigOptions{
		StaticFieldEvidence: []StaticFieldEvidence{{Values: []string{"Assessor"}, OccurrenceCount: 1}},
	}, nil)
	if err == nil {
		t.Fatal("ConfigurationsForGQDocumentWithEvidenceReport error = nil, want OnlyVaryingFields contract error")
	}
}

func TestFindClustersDoesNotMutateRootBackedFieldPaths(t *testing.T) {
	cardPath := path{
		{tagName: "body"},
		{tagName: "div", classes: []string{"container"}},
		{tagName: "div", classes: []string{"main", "current"}},
		{tagName: "article", classes: []string{"card", "article"}},
		{tagName: "div", classes: []string{"card-body"}},
		{tagName: "div", classes: []string{"name"}},
	}
	rootSelector := cardPath[:2]
	cardLP := &locationProps{path: cardPath, count: 10, examples: []string{"Abby"}}
	formLP := &locationProps{
		path: path{
			{tagName: "body"},
			{tagName: "div", classes: []string{"container"}},
			{tagName: "form"},
			{tagName: "select"},
		},
		count:    10,
		examples: []string{"filter"},
	}

	ctx := context.Background()
	endFn, err := observability.InitAll(ctx, t.TempDir(), true)
	if err != nil {
		t.Fatalf("%v", err)
	}
	defer func() {
		if err := endFn(); err != nil {
			t.Fatalf("%v", err)
		}
	}()

	clusters := findClusters(ctx, []*locationProps{cardLP, formLP}, rootSelector)
	cardKey := "body > div.container > div.main.current"
	if _, ok := clusters[cardKey]; !ok {
		t.Fatalf("missing card cluster %q; got keys %v", cardKey, clusters)
	}
	if got := cardLP.path[2].string(); got != "div.main.current" {
		t.Fatalf("card path mutated at cluster node: got %q", got)
	}
	if got := clonePath(clusters[cardKey][0].path[:len(rootSelector)+1]).string(); got != cardKey {
		t.Fatalf("recursive root = %q, want %q", got, cardKey)
	}
}

func TestSquashLocationManagerPreservesPositionalSiblingAlternatives(t *testing.T) {
	lps := locationManager{}
	for record := 1; record <= 2; record++ {
		for paragraph := 1; paragraph <= 3; paragraph++ {
			lps = append(lps, &locationProps{
				textIndex: 0,
				path: path{
					{tagName: "body"},
					{tagName: "div", classes: []string{"card"}, pseudoClasses: []string{fmt.Sprintf("nth-child(%d)", record)}},
					{tagName: "p", pseudoClasses: []string{fmt.Sprintf("nth-child(%d)", paragraph)}},
				},
				count:    1,
				examples: []string{fmt.Sprintf("record %d paragraph %d", record, paragraph)},
			})
		}
	}

	got := squashLocationManager(lps, 2)
	countByPath := map[string]int{}
	for _, lp := range got {
		countByPath[lp.path.string()] = lp.count
	}

	if countByPath["body > div.card > p"] != 6 {
		t.Fatalf("broad p count = %d, want 6; got %#v", countByPath["body > div.card > p"], countByPath)
	}
	for paragraph := 1; paragraph <= 3; paragraph++ {
		selector := fmt.Sprintf("body > div.card > p:nth-child(%d)", paragraph)
		if countByPath[selector] != 2 {
			t.Fatalf("%s count = %d, want 2; got %#v", selector, countByPath[selector], countByPath)
		}
	}
	if countByPath["body > div.card:nth-child(1) > p"] != 0 {
		t.Fatalf("record-position variant survived; got %#v", countByPath)
	}
}

func TestRetainParallelSiblingVariantsKeepsMinorityShapeColumn(t *testing.T) {
	wrapper := path{
		{tagName: "body"},
		{tagName: "article", classes: []string{"training"}},
		{tagName: "div", classes: []string{"field-item", "field-trainers-display"}},
		{tagName: "div"},
	}
	majority := &locationProps{
		path:     append(clonePath(wrapper), node{tagName: "p"}),
		count:    4,
		examples: []string{"Sue Richmond", "David Allick", "Osnat Arbel", "Uli Sondermann-Becker"},
	}
	minority := &locationProps{
		path: append(clonePath(wrapper), node{
			tagName:       "div",
			classes:       []string{"field-item", "field-first-name"},
			pseudoClasses: []string{"nth-child(1)"},
		}),
		count:    1,
		examples: []string{"Analía Castaños-Davis, MA, LMHC"},
	}
	unrelated := &locationProps{
		path: path{
			{tagName: "body"},
			{tagName: "footer"},
			{tagName: "p", pseudoClasses: []string{"nth-child(2)"}},
		},
		count:    1,
		examples: []string{"Copyright"},
	}
	staticLabels := &locationProps{
		path:     append(clonePath(wrapper), node{tagName: "strong", classes: []string{"label"}}),
		count:    4,
		examples: []string{"Trainers", "Trainers", "Trainers", "Trainers"},
	}
	all := locationManager{majority, minority, unrelated, staticLabels}
	kept := locationManager{majority}

	got := retainParallelSiblingVariants(all, kept, 2)
	if len(got) != 1 {
		t.Fatalf("retained %d variants, want 1 (the parallel minority shape); got %#v", len(got), got)
	}
	want := "body > article.training > div.field-item.field-trainers-display > div > div.field-item.field-first-name"
	if got[0].path.string() != want {
		t.Fatalf("retained path = %q, want %q (nth-child stripped)", got[0].path.string(), want)
	}
	if got[0] == minority {
		t.Fatal("retained variant must be a clone, not the original locationProps")
	}
}

func TestAnalyzePageRetainParallelSiblingVariantsIsOptIn(t *testing.T) {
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

	htmlStr := `<html><body><main>
<article class="training"><div class="field-item field-trainers-display"><div><p>Sue Richmond</p></div></div></article>
<article class="training"><div class="field-item field-trainers-display"><div><p>David Allick</p></div></div></article>
<article class="training"><div class="field-item field-trainers-display"><div><p>Osnat Arbel</p></div></div></article>
<article class="training"><div class="field-item field-trainers-display"><div><p>Uli Sondermann-Becker</p></div></div></article>
<article class="training"><div class="field-item field-trainers-display"><div><div class="field-item field-first-name">Analía Castaños-Davis, MA, LMHC</div></div></div></article>
</main></body></html>`

	without, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true}, htmlStr, 2)
	if err != nil {
		t.Fatalf("analyzePage without retention: %v", err)
	}
	with, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true, RetainParallelSiblingVariants: true}, htmlStr, 2)
	if err != nil {
		t.Fatalf("analyzePage with retention: %v", err)
	}

	minorityPath := "body > main > article.training > div.field-item.field-trainers-display > div > div.field-item.field-first-name"
	if hasLocationPath(without, minorityPath) {
		t.Fatalf("default analysis retained minority path %q", minorityPath)
	}
	if !hasLocationPath(with, minorityPath) {
		t.Fatalf("enabled analysis omitted minority path %q", minorityPath)
	}
}

func TestAnalyzePageRetainParallelSiblingVariantsFailsClosedOnClassFamilyOverflow(t *testing.T) {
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

	// Nine non-domain sibling classes exceed the enabled cap at its first
	// unsupported cardinality. Default and explicit
	// flag-off analysis must remain exact, while flag-on retains no partial subset.
	var html strings.Builder
	html.WriteString("<html><body><main>")
	for record := 0; record < 3; record++ {
		html.WriteString(`<article class="course">`)
		for variant := 0; variant < maxClassIntersectionVariantsPerLocation+1; variant++ {
			fmt.Fprintf(&html,
				`<div class="field-item kind-%02d field-type--text-long field--label-above"><div><p>value-%02d-%02d</p></div></div>`,
				variant, variant, record,
			)
		}
		html.WriteString("</article>")
	}
	html.WriteString("</main></body></html>")
	htmlStr := html.String()

	baseline, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true}, htmlStr, 2)
	if err != nil {
		t.Fatalf("analyzePage baseline: %v", err)
	}
	flagOff, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true, RetainParallelSiblingVariants: false}, htmlStr, 2)
	if err != nil {
		t.Fatalf("analyzePage flag off: %v", err)
	}
	if !reflect.DeepEqual(flagOff, baseline) {
		t.Fatalf("flag-off locations changed\nbaseline: %#v\nflag-off: %#v", baseline, flagOff)
	}
	with, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true, RetainParallelSiblingVariants: true}, htmlStr, 2)
	if err != nil {
		t.Fatalf("analyzePage with retention: %v", err)
	}
	if !reflect.DeepEqual(with, baseline) {
		t.Fatalf("overflowing enabled analysis retained a partial family\nbaseline: %#v\nenabled: %#v", baseline, with)
	}

	broadPath := "body > main > article.course > div.field-item.field-type--text-long.field--label-above > div > p"
	if !hasLocationPath(baseline, broadPath) {
		t.Fatalf("baseline omitted broad path %q", broadPath)
	}
	for variant := 0; variant < maxClassIntersectionVariantsPerLocation+1; variant++ {
		want := fmt.Sprintf("body > main > article.course > div.field--label-above.field-item.field-type--text-long.kind-%02d > div > p", variant)
		if hasLocationPath(baseline, want) {
			t.Fatalf("flag-off analysis retained class-specific path %q", want)
		}
		if hasLocationPath(with, want) {
			t.Fatalf("overflowing enabled analysis retained class-specific path %q", want)
		}
	}
	if !hasLocationPath(with, broadPath) {
		t.Fatalf("enabled analysis omitted %q", broadPath)
	}
}

func TestAnalyzePageRetainParallelSiblingVariantsPreservesIFSCMSFieldFamily(t *testing.T) {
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

	// The real IFS detail family has seven structural siblings: trainers,
	// application, schedule, location, coordinator, additional information,
	// and introduction. Ten pages use a p trainer leaf; the eleventh uses the
	// minority field-first-name div leaf that the sibling-retention rule joins.
	fieldClasses := []string{
		"field-location",
		"field-schedule",
		"field-trainers-display",
		"field-to-apply",
		"field-coordinator",
		"field-additional-information",
		"field-intro",
	}
	if got, want := len(fieldClasses), maxClassIntersectionVariantsPerLocation-1; got != want {
		t.Fatalf("IFS fixture variants = %d, want exactly one below cap %d", got, maxClassIntersectionVariantsPerLocation)
	}
	var html strings.Builder
	html.WriteString("<html><body><main>")
	for page := 0; page < 11; page++ {
		html.WriteString(`<article class="training">`)
		for _, class := range fieldClasses {
			if (class == "field-additional-information" && page >= 5) || (class == "field-intro" && page >= 3) {
				continue
			}
			fmt.Fprintf(&html, `<div class="field-item %s field-type--text-long field--label-above"><div>`, class)
			if class == "field-trainers-display" && page == 10 {
				fmt.Fprintf(&html, `<div class="field-item field-first-name field-type--string field--label-hidden">trainer-%d</div>`, page)
			} else {
				fmt.Fprintf(&html, "<p>%s-%d</p>", class, page)
			}
			html.WriteString("</div></div>")
		}
		html.WriteString("</article>")
	}
	html.WriteString("</main></body></html>")

	baseline, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true}, html.String(), 2)
	if err != nil {
		t.Fatalf("analyzePage baseline: %v", err)
	}
	with, _, err := analyzePage(ctx, ConfigOptions{Batch: true, OnlyVaryingFields: true, RetainParallelSiblingVariants: true}, html.String(), 2)
	if err != nil {
		t.Fatalf("analyzePage with retention: %v", err)
	}
	if got, want := len(with)-len(baseline), len(fieldClasses)+1; got != want {
		t.Fatalf("enabled additions = %d, want seven class variants plus one minority trainer leaf = %d", got, want)
	}

	broadPath := "body > main > article.training > div.field-item.field-type--text-long.field--label-above > div > p"
	if !hasLocationPath(baseline, broadPath) || !hasLocationPath(with, broadPath) {
		t.Fatalf("broad CMS selector missing: baseline=%#v with=%#v", baseline, with)
	}
	wantVariantClasses := map[string]string{
		"field-additional-information": "field--label-above.field-additional-information.field-item.field-type--text-long",
		"field-coordinator":            "field--label-above.field-coordinator.field-item.field-type--text-long",
		"field-intro":                  "field--label-above.field-intro.field-item.field-type--text-long",
		"field-location":               "field--label-above.field-item.field-location.field-type--text-long",
		"field-schedule":               "field--label-above.field-item.field-schedule.field-type--text-long",
		"field-to-apply":               "field--label-above.field-item.field-to-apply.field-type--text-long",
		"field-trainers-display":       "field--label-above.field-item.field-trainers-display.field-type--text-long",
	}
	for fieldClass, selectorClasses := range wantVariantClasses {
		want := fmt.Sprintf("body > main > article.training > div.%s > div > p", selectorClasses)
		if !hasLocationPath(with, want) {
			t.Fatalf("enabled analysis omitted CMS class variant %q for %s; got %q", want, fieldClass, locationPaths(with))
		}
	}
	trainerPath := "body > main > article.training > div.field--label-above.field-item.field-trainers-display.field-type--text-long > div > p"
	minorityTrainerPath := "body > main > article.training > div.field-item.field-trainers-display.field-type--text-long.field--label-above > div > div.field-item.field-first-name.field-type--string.field--label-hidden"
	if !hasLocationPath(with, trainerPath) || !hasLocationPath(with, minorityTrainerPath) {
		t.Fatalf("trainer shapes missing: majority=%t minority=%t", hasLocationPath(with, trainerPath), hasLocationPath(with, minorityTrainerPath))
	}
}

func TestSquashClassIntersectionVariantsCanonicalizesClassOrder(t *testing.T) {
	raw := locationManager{
		&locationProps{path: path{{tagName: "body"}, {tagName: "div", classes: []string{"component", "panel", "kind-primary"}}, {tagName: "p"}}, count: 1, examples: []string{"one"}},
		&locationProps{path: path{{tagName: "body"}, {tagName: "div", classes: []string{"kind-primary", "panel", "component"}}, {tagName: "p"}}, count: 1, examples: []string{"two"}},
		&locationProps{path: path{{tagName: "body"}, {tagName: "div", classes: []string{"component", "panel", "kind-secondary"}}, {tagName: "p"}}, count: 1, examples: []string{"three"}},
		&locationProps{path: path{{tagName: "body"}, {tagName: "div", classes: []string{"component", "panel", "kind-secondary"}}, {tagName: "p"}}, count: 1, examples: []string{"four"}},
	}

	got := squashLocationManagerWithClassIntersectionVariants(raw, 2, true)
	if len(got) != 3 {
		t.Fatalf("class-variant inputs produced %d locations, want broad plus two strict variants: %#v", len(got), got)
	}
	broadPath := "body > div.component.panel > p"
	if !hasLocationPath(got, broadPath) {
		t.Fatalf("ordinary broad selector missing: %#v", got)
	}
	for _, lp := range got {
		if lp.path.string() == broadPath && lp.count != 4 {
			t.Fatalf("ordinary broad count = %d, want 4", lp.count)
		}
		if lp.path.string() == "body > div.component.kind-primary.panel > p" && lp.count == 2 {
			return
		}
	}
	t.Fatalf("canonical primary strict selector with count 2 missing: %#v", got)
}

func TestSquashClassIntersectionVariantsRetainsNoPartialOverflowFamily(t *testing.T) {
	raw := locationManager{}
	for variant := maxClassIntersectionVariantsPerLocation; variant >= 0; variant-- {
		class := fmt.Sprintf("kind-%02d", variant)
		for i := 0; i < 2; i++ {
			raw = append(raw, &locationProps{
				path:     path{{tagName: "body"}, {tagName: "div", classes: []string{"component", "panel", class}}, {tagName: "p"}},
				count:    1,
				examples: []string{fmt.Sprintf("%s-%d", class, i)},
			})
		}
	}

	got := squashLocationManagerWithClassIntersectionVariants(raw, 2, true)
	if len(got) != 1 {
		t.Fatalf("overflow family produced %d locations, want broad selector only: %#v", len(got), got)
	}
	for variant := 0; variant <= maxClassIntersectionVariantsPerLocation; variant++ {
		want := fmt.Sprintf("body > div.component.kind-%02d.panel > p", variant)
		if hasLocationPath(got, want) {
			t.Fatalf("partial overflow variant %q survived: %#v", want, got)
		}
	}
}

func hasLocationPath(lps []*locationProps, want string) bool {
	for _, lp := range lps {
		if lp.path.string() == want {
			return true
		}
	}
	return false
}

func locationPaths(lps []*locationProps) []string {
	paths := make([]string, 0, len(lps))
	for _, lp := range lps {
		paths = append(paths, lp.path.string())
	}
	return paths
}

func TestDateDominatedText(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		// Schedule rows: mostly date text.
		{text: "Saturday, June 27, 2026 | 6 pm - 9 pm", want: true},
		{text: "17:00 PM – 21:00 PM (SAST)", want: true},
		{text: "Begins: Friday, 03-Jul-2026", want: true},
		{text: "2026-08-29 @10:00 AM - 2026-08-30@05:00 PM", want: true},
		{text: "Monday, June 15, 2026 6:00 - 7:30 pm CST", want: true},
		// Titles and prose that merely embed a date: mostly words.
		{text: "Development by Design | Singapore | July 7 - 10, 2026", want: false},
		{text: "Type, Teach, Transform through the 27 Enneagram Subtypes | Virtual | July 17-24, 2026", want: false},
		{text: "The Art of Enneagram Typing and Training | VIRTUAL | August 17 - 28, 2026", want: false},
		{text: "Join us on Saturday, June 27 for a wonderful workshop about the nine personality types and their wings", want: false},
		{text: "", want: false},
	}
	for _, tc := range cases {
		if got := dateDominatedText(tc.text); got != tc.want {
			t.Errorf("dateDominatedText(%q) = %v, want %v", tc.text, got, tc.want)
		}
	}
}
