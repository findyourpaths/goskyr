package generate

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/findyourpaths/goskyr/fetch"
	"github.com/findyourpaths/goskyr/observability"
	"github.com/findyourpaths/goskyr/output"
	"github.com/findyourpaths/goskyr/scrape"
	"github.com/findyourpaths/phil/datetime"
	"github.com/kr/pretty"
	"github.com/samber/lo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"golang.org/x/net/html"
)

// var DoDebug = false

var DoDebug = true

// maxClassIntersectionVariantsPerLocation bounds the opt-in structural
// alternatives added beside one class-intersection-squashed location. Eight
// covers the observed seven-member CMS field family with one spare. A larger
// family retains no specific alternatives, because choosing a partial subset
// would ask structural generation to guess which sibling has domain meaning.
const maxClassIntersectionVariantsPerLocation = 8

// analyzePage parses HTML and discovers repeating patterns by tokenizing the HTML, tracking element
// paths, and identifying fields that appear at least minOcc times.
func analyzePage(ctx context.Context, opts ConfigOptions, htmlStr string, minOcc int) ([]*locationProps, []*locationProps, error) {
	// Tracing
	ctx, span := otel.Tracer("github.com/findyourpaths/goskyr/generate").Start(ctx, fmt.Sprintf("generate.analyzePage(%d)", minOcc))

	// Metering
	a := &Analyzer{
		Tokenizer:   html.NewTokenizer(strings.NewReader(htmlStr)),
		NumChildren: map[string]int{},
		ChildNodes:  map[string][]node{},
		FindNext:    opts.configID.Field == "" && opts.configID.SubID == "",
	}
	var locManRaws []string
	var locManSquasheds []string
	var locManFilteredMins []string
	var retLocMans []string
	var pagManRaws []string
	var pagManSquasheds []string
	var pagManFilteredMins []string
	var retPagMans []string
	defer func() {
		observability.Add(ctx, observability.Instruments.Generate, 1,
			attribute.Int("arg.minocc", minOcc),
			attribute.Int("int.locman_1.len", len(a.LocMan)),
			attribute.String("int.locman_1.raws", strings.Join(locManRaws, "\n")),
			attribute.String("int.locman_2.squasheds", strings.Join(locManSquasheds, "\n")),
			attribute.String("int.locman_3.filtered_mins", strings.Join(locManFilteredMins, "\n")),
			attribute.String("ret.locman_4", strings.Join(retLocMans, "\n")),
			attribute.Int("int.pagman_1.len", len(a.PagMan)),
			attribute.String("int.pagman_1.raws", strings.Join(pagManRaws, "\n")),
			attribute.String("int.pagman_2.squasheds", strings.Join(pagManSquasheds, "\n")),
			attribute.String("int.pagman_3.filtered_mins", strings.Join(pagManFilteredMins, "\n")),
			attribute.String("ret.pagman_4", strings.Join(retPagMans, "\n")),
		)
		span.End()
	}()

	// Logging
	if output.WriteSeparateLogFiles && opts.ConfigOutputDir != "" {
		prevLogger, err := output.SetDefaultLogger(filepath.Join(opts.ConfigOutputDir, opts.configID.String()+"_analyzePage_log.txt"), slog.LevelDebug)
		if err != nil {
			return nil, nil, err
		}
		defer output.RestoreDefaultLogger(prevLogger)
	}
	slog.Info("analyzePage()", "opts", opts)
	// defer slog.Info("analyzePage() returning")

	a.Parse()
	for i, lp := range a.LocMan {
		locManRaws = append(locManRaws, lp.DebugString())
		if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
			slog.Debug("raw", "i", i, "lp", lp.DebugString())
		}
	}
	for i, lp := range a.PagMan {
		pagManRaws = append(pagManRaws, lp.DebugString())
		if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
			slog.Debug("raw pags", "i", i, "lp", lp.DebugString())
		}
	}

	a.LocMan = squashLocationManagerWithClassIntersectionVariants(a.LocMan, minOcc, opts.RetainParallelSiblingVariants)
	a.PagMan = squashLocationManager(a.PagMan, 3)
	for i, lp := range a.LocMan {
		locManSquasheds = append(locManSquasheds, lp.DebugString())
		if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
			slog.Debug("after squashing", "i", i, "lp", lp.DebugString())
		}
	}
	for i, lp := range a.PagMan {
		pagManSquasheds = append(pagManSquasheds, lp.DebugString())
		if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
			slog.Debug("after squashing pags", "i", i, "lp", lp.DebugString())
		}
	}

	// Set the field names now and log what gets filtered out.
	if err := a.LocMan.setFieldNames(opts.ModelName, opts.WordsDir); err != nil {
		return nil, nil, err
	}

	// Snapshot the named, squashed manager so parallel sibling variants dropped
	// by the frequency/static filters below can be rescued afterwards.
	var preFilterLocMan locationManager
	if opts.RetainParallelSiblingVariants {
		preFilterLocMan = append(locationManager{}, a.LocMan...)
	}

	a.LocMan = filterBelowMinCount(a.LocMan, minOcc)
	a.PagMan = filterBelowMinCount(a.PagMan, 3)
	for i, lp := range a.LocMan {
		locManFilteredMins = append(locManFilteredMins, lp.DebugString())
		if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
			slog.Debug("after filtering min count", "i", i, "lp", lp.DebugString())
		}
	}
	for i, lp := range a.PagMan {
		pagManFilteredMins = append(pagManFilteredMins, lp.DebugString())
		if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
			slog.Debug("after filtering min count pags", "i", i, "lp", lp.DebugString())
		}
	}

	slog.Debug("in analyzePage()", "opts.OnlyVaryingFields", opts.OnlyVaryingFields)
	if opts.OnlyVaryingFields {
		var evidenceMatched []bool
		a.LocMan, evidenceMatched = filterStaticFieldsWithEvidence(a.LocMan, opts.StaticFieldEvidence)
		for i, matched := range evidenceMatched {
			if matched && i < len(opts.staticFieldEvidenceMatched) {
				opts.staticFieldEvidenceMatched[i] = true
			}
		}
		a.PagMan = filterStaticFields(a.PagMan)
		for i, lp := range a.LocMan {
			retLocMans = append(retLocMans, lp.DebugString())
			if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
				slog.Debug("after filtering static", "i", i, "lp", lp.DebugString())
			}
		}
		for i, lp := range a.PagMan {
			retPagMans = append(retPagMans, lp.DebugString())
			if DoDebug && slog.Default().Enabled(ctx, slog.LevelDebug) {
				slog.Debug("after filtering static pags", "i", i, "lp", lp.DebugString())
			}
		}
	}

	if opts.RetainParallelSiblingVariants {
		retained := retainParallelSiblingVariants(preFilterLocMan, a.LocMan, minOcc)
		a.LocMan = append(a.LocMan, retained...)
		for _, lp := range retained {
			retLocMans = append(retLocMans, lp.DebugString())
		}
	}

	slog.Debug("in analyzePage(), final", "len(a.LocMan)", len(a.LocMan))
	slog.Debug("in analyzePage(), final", "len(a.PagMan)", len(a.PagMan))

	if len(a.LocMan) == 0 {
		slog.Info("no fields found", "opts", opts, "minOcc", minOcc)
		return nil, nil, nil
	}

	var lps []*locationProps
	if opts.Batch {
		lps = a.LocMan
	} else {
		a.LocMan.setColors()
		a.LocMan.selectFieldsTable()
		for _, lm := range a.LocMan {
			if lm.selected {
				lps = append(lps, lm)
			}
		}
	}
	if len(lps) == 0 {
		return nil, nil, fmt.Errorf("no fields selected")
	}
	return lps, append(a.NextPaths, a.PagMan...), nil
}

// findSharedRootSelector finds the common parent selector that contains all discovered field locations
// by walking up the DOM tree and finding where paths diverge.
func findSharedRootSelector(ctx context.Context, gqdoc *fetch.Document, lps []*locationProps) path {
	// Tracing
	ctx, span := otel.Tracer("github.com/findyourpaths/goskyr/generate").Start(ctx, fmt.Sprintf("generate.findSharedRootSelector(%d)", len(lps)))

	// Metering
	status := "unknown"
	var i int
	var j int
	var retPath path
	defer func() {
		observability.Add(ctx, observability.Instruments.Generate, 1,
			attribute.String("status", status),
			attribute.Int("arg.lps.len", len(lps)),
			attribute.Int("int.i", i),
			attribute.Int("int.j", j),
			attribute.String("ret", retPath.string()),
		)
		span.End()
	}()

	// Logging
	if DoDebug {
		slog.Debug("findSharedRootSelector()", "len(lps)", len(lps))
	}
	if len(lps) == 1 {
		status = "singleton"
		if DoDebug {
			slog.Debug("in findSharedRootSelector(), found singleton, returning", "lps[0].path.string()", lps[0].path.string())
		}
		retPath = pullBackRootSelector(ctx, lps[0].path, gqdoc, lps[0].count)
		return retPath
	}
	if DoDebug {
		for j, lp := range lps {
			slog.Debug("in findSharedRootSelector(), all", "j", j, "lp", lp.DebugString())
		}
	}
	// Walk DOM paths in lockstep, merging nodes via class intersection.
	// mergedPath accumulates the shared structural path with intersected classes.
	var mergedPath path
	for i = 0; ; i++ {
		if DoDebug {
			slog.Debug("in findSharedRootSelector()", "i", i)
		}
		var merged node
		var lp *locationProps
		for j, lp = range lps {
			if DoDebug {
				slog.Debug("in findSharedRootSelector()", "  j", j, "lp", lp.DebugString())
			}
			if i+1 == len(lp.path) {
				status = "end"
				if DoDebug {
					slog.Debug("in findSharedRootSelector(), returning end", "mergedPath", mergedPath.string())
				}
				retPath = pullBackRootSelector(ctx, mergedPath, gqdoc, lp.count)
				return retPath
			}

			if j == 0 {
				merged = lp.path[i]
			} else {
				// Structural match: same tag + overlapping classes → merge via intersection.
				matched, m := merged.structuralMatch(lp.path[i])
				if !matched {
					status = "divergence"
					if DoDebug {
						slog.Debug("in findSharedRootSelector(), found divergence, returning", "mergedPath", mergedPath.string())
					}
					retPath = pullBackRootSelector(ctx, mergedPath, gqdoc, lp.count)
					return retPath
				}
				merged = m
			}
		}
		mergedPath = append(mergedPath, merged)
	}
}

// pullBackRootSelector adjusts the root selector by pulling back to a parent element if the
// selector matches more elements than expected, ensuring it targets the repeating container.
func pullBackRootSelector(ctx context.Context, rootSel path, gqdoc *fetch.Document, count int) path {
	// Tracing
	ctx, span := otel.Tracer("github.com/findyourpaths/goskyr/generate").Start(ctx, fmt.Sprintf("generate.pullBackRootSelector(%d)", len(rootSel)))

	// Metering
	// status := "unknown"
	// var i int
	var ret path
	var selLen int
	defer func() {
		observability.Add(ctx, observability.Instruments.Generate, 1,
			// attribute.String("status", status),
			attribute.String("arg.root_sel", rootSel.string()),
			attribute.Int("arg.count", count),
			attribute.Int("int.sel.len", selLen),
			attribute.String("ret", ret.string()),
		)
		span.End()
	}()

	// Logging
	if DoDebug {
		slog.Debug("pullBackRootSelector()", "len(rootSel)", len(rootSel))
	}

	ret = rootSel
	prev := ret
	if len(ret) == 0 {
		return ret
	}

	// For sequential scraping with email HTML, try to find the shallowest div-ending selector
	// Email HTML often has structure like: body > ... > div > div (section containers)
	// followed by deeper nesting for individual elements.
	// We want to group at the section level, not the deep element level.

	// Collect all potential selectors, looking for div-ending selectors that are divisors of count
	var candidates []struct {
		path  path
		count int
	}
	testRet := ret
	for len(testRet) > 3 {
		testStr := testRet.string()
		testLen := gqdoc.Document.Selection.Find(testStr).Filter(testStr).Length()

		// Accept selectors where count is a multiple of testLen (more sections than fields is OK)
		// or where testLen equals count (exact match)
		if testLen > 0 && (count%testLen == 0 || testLen == count) {
			candidates = append(candidates, struct {
				path  path
				count int
			}{testRet, testLen})
		}

		testRet = testRet[:len(testRet)-1]
	}

	// Prefer the shallowest div-ending selector with a reasonable count ratio
	// A "reasonable" ratio means we don't have too many sections per field (e.g., < 20)
	for _, candidate := range candidates {
		if len(candidate.path) > 0 && candidate.path[len(candidate.path)-1].tagName == "div" {
			ratio := candidate.count / count
			if ratio == 1 || (ratio > 1 && ratio < 20) {
				slog.Info("pullBackRootSelector() found div-ending selector",
					"selector", candidate.path.string(),
					"selectorCount", candidate.count,
					"fieldCount", count,
					"ratio", ratio)
				return candidate.path
			}
		}
	}

	// If no div-ending selector found, use standard pullback logic
	for {
		retStr := ret.string()
		selLen = gqdoc.Document.Selection.Find(retStr).Filter(retStr).Length()
		if selLen == count {
			return ret
		}
		if selLen%count != 0 {
			// something went wrong
			return prev
		}
		if len(ret) == 0 {
			break
		}
		prev = ret
		ret = ret[:len(ret)-1]
	}

	return ret
}

// selectorMatchCount returns how many DOM nodes the selector string matches in
// the document, using the same Find/Filter idiom as pullBackRootSelector.
func selectorMatchCount(gqdoc *fetch.Document, selStr string) int {
	if selStr == "" {
		return 0
	}
	return gqdoc.Document.Selection.Find(selStr).Filter(selStr).Length()
}

// pushedRootBranch pairs a pushed-forward record-boundary selector with the
// field locations that live beneath it. Field selectors generated relative to
// root stay valid because root is a structural prefix (with intersected
// classes) of every member location's path.
type pushedRootBranch struct {
	root path
	lps  []*locationProps
}

// pushForwardRootBranches is the symmetric counterpart of pullBackRootSelector.
// The lockstep class-intersection merge in findSharedRootSelector stops at the
// first structural divergence, so on a page with structurally different sibling
// record containers (e.g. two tables whose row nesting depths differ) the
// shared root lands on the containers' wrappers and every candidate folds all
// rows into one record per wrapper. When the derived root selects fewer nodes
// than minOcc even though every retained field occurs at least minOcc times,
// this walks DOWN from the derived root, splitting into a branch per structural
// divergence, and pushes each branch's root to the deepest element whose DOM
// match count is at least minOcc and evenly divides the branch's dominant field
// occurrence count (equality included) — e.g. the `tbody > tr` level matching 8
// for fields occurring 8 (or, merged across columns, 16) times. Only branches
// that reach such an honest record boundary are returned; the caller still runs
// the ordinary expansion from the derived root, so no existing candidate space
// is lost. Like the derivation it complements, this is purely structural: DOM
// paths and match counts decide everything.
func pushForwardRootBranches(ctx context.Context, gqdoc *fetch.Document, lps []*locationProps, rootSel path, minOcc int) []pushedRootBranch {
	// Tracing
	ctx, span := otel.Tracer("github.com/findyourpaths/goskyr/generate").Start(ctx, fmt.Sprintf("generate.pushForwardRootBranches(%d, %q, %d)", len(lps), rootSel.string(), minOcc))

	// Metering
	var rets []string
	defer func() {
		observability.Add(ctx, observability.Instruments.Generate, 1,
			attribute.Int("arg.lps.len", len(lps)),
			attribute.String("arg.root_sel", rootSel.string()),
			attribute.Int("arg.minocc", minOcc),
			attribute.String("ret", strings.Join(rets, "\n")),
		)
		span.End()
	}()

	if minOcc <= 0 || len(lps) == 0 {
		return nil
	}
	if selectorMatchCount(gqdoc, rootSel.string()) >= minOcc {
		// The derived root already selects an honest record boundary.
		return nil
	}
	for _, lp := range lps {
		if len(lp.path) <= len(rootSel) {
			// A root that already reaches a field's leaf (possible for a
			// singleton location) cannot be pushed further down.
			return nil
		}
	}

	var branches []pushedRootBranch
	branchIndexByRoot := map[string]int{}
	emit := func(root path, branchLPs []*locationProps) {
		if len(root) <= len(rootSel) {
			return
		}
		key := root.string()
		if i, found := branchIndexByRoot[key]; found {
			branches[i].lps = append(branches[i].lps, branchLPs...)
			return
		}
		branchIndexByRoot[key] = len(branches)
		branches = append(branches, pushedRootBranch{root: root, lps: branchLPs})
	}

	var descend func(cur path, curLPs []*locationProps, best path)
	descend = func(cur path, curLPs []*locationProps, best path) {
		depth := len(cur)

		// Group members by structural match at this depth, merging classes by
		// intersection exactly as findSharedRootSelector and findClusters do.
		type branchGroup struct {
			merged node
			lps    []*locationProps
			atLeaf bool
		}
		var groups []branchGroup
		for _, lp := range curLPs {
			n := lp.path[depth]
			placed := false
			for gi := range groups {
				if ok, m := groups[gi].merged.structuralMatch(n); ok {
					groups[gi].merged = m
					groups[gi].lps = append(groups[gi].lps, lp)
					groups[gi].atLeaf = groups[gi].atLeaf || len(lp.path) <= depth+1
					placed = true
					break
				}
			}
			if !placed {
				groups = append(groups, branchGroup{merged: n, lps: []*locationProps{lp}, atLeaf: len(lp.path) <= depth+1})
			}
		}

		for _, g := range groups {
			gBest := best
			if len(groups) > 1 {
				// A structural divergence starts a fresh branch: roots above
				// the split belong to the ordinary derived-root expansion.
				gBest = nil
			}
			if g.atLeaf {
				// A member's leaf sits at the next level; the branch root must
				// stay strictly above the fields it scopes, mirroring
				// findSharedRootSelector's end condition.
				emit(gBest, g.lps)
				continue
			}
			next := appendPath(cur, g.merged)
			dominantCount := 0
			for _, lp := range g.lps {
				if lp.count > dominantCount {
					dominantCount = lp.count
				}
			}
			if n := selectorMatchCount(gqdoc, next.string()); n >= minOcc && dominantCount%n == 0 {
				gBest = next
			}
			descend(next, g.lps, gBest)
		}
	}
	descend(rootSel, lps, nil)

	for _, b := range branches {
		rets = append(rets, fmt.Sprintf("%q: %d locations", b.root.string(), len(b.lps)))
		if DoDebug {
			slog.Debug("pushForwardRootBranches() pushed", "root", b.root.string(), "len(lps)", len(b.lps))
		}
	}
	return branches
}

// shortenRootSelector shortens a path by removing elements from the beginning until a threshold
// number of classes is found, reducing selector specificity.
func shortenRootSelector(p path) path {
	// the following algorithm is a bit arbitrary. Let's
	// see if it works.
	nrTotalClasses := 0
	thresholdTotalClasses := 3
	for i := len(p) - 1; i >= 0; i-- {
		nrTotalClasses += len(p[i].classes)
		if nrTotalClasses >= thresholdTotalClasses {
			return p[i:]
		}
	}
	return p
}

var datetimeFieldThreshold = 0.25

var datetimeWeekdays = "sun|sunday|mon|monday|tue|tues|tuesday|wed|weds|wednesday|thu|thus|thursday|fri|friday|saturday|sat"
var datetimeMonths = "jan|january|feb|february|mar|march|apr|april|may|jun|june|jul|july|aug|august|sep|sept|september|oct|october|nov|november|dec|december"
var datetimeFieldRE = regexp.MustCompile(`(?i)\b(?:(?:19|20)\d{2}|` + datetimeMonths + `|` + datetimeWeekdays + `)\b`)

var datetimeTokenRE = regexp.MustCompile(`(?i)^(?:` + datetimeMonths + `|` + datetimeWeekdays + `|am|pm|noon|midnight|from|to|at|until|through|utc|gmt|est|edt|cst|cdt|mst|mdt|pst|pdt|bst|cet|cest|sast|ist|aest|aedt)$`)

// dateDominatedText reports whether date-ish tokens (numbers, month and
// weekday names, meridiems, timezone abbreviations, range connectives)
// account for at least half of the value's alphanumeric content. An event
// title that merely embeds a date span ("Workshop Name | Singapore |
// July 7 - 10, 2026") parses as a datetime, but the column is a text column:
// a schedule row is mostly date text, a title is mostly words.
func dateDominatedText(s string) bool {
	totalAlnum, dateAlnum := 0, 0
	for _, tok := range strings.Fields(strings.ToLower(s)) {
		var alnum strings.Builder
		hasDigit := false
		for _, r := range tok {
			if r >= '0' && r <= '9' {
				hasDigit = true
			}
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				alnum.WriteRune(r)
			}
		}
		if alnum.Len() == 0 {
			continue
		}
		totalAlnum += alnum.Len()
		if hasDigit || datetimeTokenRE.MatchString(alnum.String()) {
			dateAlnum += alnum.Len()
		}
	}
	if totalAlnum == 0 {
		return false
	}
	return dateAlnum*2 >= totalAlnum
}

// processFields converts discovered location properties into scrape field definitions by determining
// field types (text, url, date) and constructing relative selectors from the root.
func processFields(ctx context.Context, exsCache map[string]string, lps []*locationProps, rootSelector path) []scrape.Field {
	// Tracing
	ctx, span := otel.Tracer("github.com/findyourpaths/goskyr/generate").Start(ctx, fmt.Sprintf("generate.processFields(%d, %q)", len(lps), rootSelector.string()))

	// Metering
	var rs []scrape.Field
	// var i int
	// var j int
	// var ret path
	defer func() {
		observability.Add(ctx, observability.Instruments.Generate, 1,
			attribute.String("arg.lps", fmt.Sprintf("%# v\n", pretty.Formatter(lps))),
			// attribute.Int("arg.lps.len", len(lps)),
			// 	attribute.Int("int.i", i),
			// 	attribute.Int("int.j", j),
			attribute.String("ret", fmt.Sprintf("%# v\n", pretty.Formatter(rs))),
		)
		span.End()
	}()

	// Logging
	slog.Debug("processFields()", "len(lps)", len(lps))

	// zone, _ := time.Now().Zone()
	// zone = strings.Replace(zone, "CEST", "CET", 1) // quick hack for issue #209
	// dateField := scrape.Field{
	// 	Name:         "date",
	// 	Type:         "date",
	// 	DateLocation: zone,
	// }

	slog.Debug("in processFields()", "len(rootSelector)", len(rootSelector), "rootSelector", rootSelector.string())
	for _, lp := range lps {
		// slog.Debug("in processFields()", "e.path", e.path.string())
		// slog.Debug("in processFields()", "e.path[len(rootSelector):]", e.path[len(rootSelector):].string())
		fLoc := scrape.ElementLocation{
			Selector: relativeLocationSelector(lp, rootSelector),
			// Don't set ChildIndex - it's incompatible with the default EntireSubtree behavior
			// ChildIndex: lp.textIndex,
			Attr: lp.attr,
			// EntireSubtree and AllNodes default to true at runtime (see getTextString)
		}
		fName := lp.name
		fType := "text"
		if fLoc.Attr == "href" || fLoc.Attr == "src" {
			fType = "url"
		} else {
			num := 0
			for _, ex := range lp.examples {
				if _, found := exsCache[ex]; found {
					num += 1
					continue
				}

				if !datetimeFieldRE.MatchString(ex) {
					slog.Debug("in processFields(), no datetimes match in field", "ex", ex)
					continue
				}

				if !dateDominatedText(ex) {
					slog.Debug("in processFields(), field value is mostly non-date text", "ex", ex)
					continue
				}

				slog.Debug("in processFields(), parsing field value with datetime", "ex", ex)
				// fmt.Printf("ex: %#v\n", ex)
				now := datetime.NewDateTimeForNow()
				rngs, err := datetime.Parse(ex, datetime.ParseOptions{
					MinDateTime:     now,
					DefaultLocation: time.Local,
					DefaultYear:     now.Date.Year,
				})
				if err != nil {
					exsCache[ex] = ""
					slog.Warn("parse error", "err", err)
				}
				// fmt.Printf("rngs: %#v\n", rngs)
				if datetime.HasStartMonthAndDay(rngs) {
					// fmt.Printf("rngs.Items[0].Start: %#v\n", rngs.Items[0].Start)
					exsCache[ex] = rngs.String()
					num += 1
				}
			}
			if float64(num)/float64(len(lp.examples)) > datetimeFieldThreshold {
				// fName = fmt.Sprintf("date"
				fType = "date_time_tz_ranges"
			}
		}
		// if strings.HasPrefix(lp.name, "date-component") {
		// 	cd := date.CoveredDateParts{
		// 		Day:   strings.Contains(lp.name, "day"),
		// 		Month: strings.Contains(lp.name, "month"),
		// 		Year:  strings.Contains(lp.name, "year"),
		// 		Time:  strings.Contains(lp.name, "time"),
		// 	}
		// 	format, lang := date.GetDateFormatMulti(lp.examples, cd)
		// 	dateField.Components = append(dateField.Components, scrape.DateComponent{
		// 		ElementLocation: loc,
		// 		Covers:          cd,
		// 		Layout:          []string{format},
		// 	})
		// 	if dateField.DateLanguage == "" {
		// 		// first lang wins
		// 		dateField.DateLanguage = lang
		// 	}
		// 	continue
		// }

		f := scrape.Field{
			Name:             fName,
			Type:             fType,
			ElementLocations: []scrape.ElementLocation{fLoc},
			// Required defaults to false - fields are optional by default
			// Validation of required fields happens downstream in the consumer
		}
		rs = append(rs, f)
	}

	// if len(dateField.Components) > 0 {
	// 	fields = append(fields, dateField)
	// }
	slog.Debug("processFields() returning", "len(rs)", len(rs))
	return rs
}

func relativeLocationSelector(lp *locationProps, rootSelector path) string {
	paths := make([]path, 0, 1+len(lp.alternativePaths))
	paths = append(paths, lp.path)
	paths = append(paths, lp.alternativePaths...)
	selectors := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, locationPath := range paths {
		selector := locationPath[len(rootSelector):].string()
		if seen[selector] {
			continue
		}
		seen[selector] = true
		selectors = append(selectors, selector)
	}
	sort.Strings(selectors)
	return strings.Join(selectors, ", ")
}

// squashLocationManager merges different locationProps into one
// based on their similarity, producing two candidate families per repeating
// pattern: the fully nth-child-stripped selector (one field spanning every
// sibling position) and, when the pattern repeats often enough, a positional
// variant that preserves only the leaf-most nth-child (one field per sibling
// position — e.g. the date that is always the card's second paragraph). The
// tricky question is 'when are two locationProps close enough to be merged
// into one?'
func squashLocationManager(l locationManager, minOcc int) locationManager {
	return squashLocationManagerWithClassIntersectionVariants(l, minOcc, false)
}

func squashLocationManagerWithClassIntersectionVariants(l locationManager, minOcc int, retainClassVariants bool) locationManager {
	// Pre-compute: for each path (ignoring nth-child), count total occurrences.
	// This handles patterns that repeat across parallel subtrees (e.g., event cards
	// inside multiple profile pages in a concatenated document). The per-parent
	// nth-child index may be small (1-5) but the total count across the document
	// is large (80+). We strip nth-child when the total count >= minOcc.
	pathCounts := countPathsIgnoringNthChild(l)

	squashed := locationManager{}
	positional := locationManager{}
	strictFamilies := map[*locationProps]locationManager{}
	for i := len(l) - 1; i >= 0; i-- {
		lp := l[i]
		if variant := positionalNthChildVariant(lp, minOcc, pathCounts); variant != nil {
			positional = mergeLocationProp(positional, variant)
		}
		stripped := cloneLocationProps(lp)
		stripNthChild(stripped, minOcc, pathCounts)
		var family *locationProps
		squashed, family = mergeLocationPropFamily(squashed, stripped)
		if retainClassVariants {
			strictFamilies[family] = mergeExactLocationProp(strictFamilies[family], classSpecificLocationVariant(lp))
		}
	}
	if retainClassVariants {
		squashed = append(squashed, retainClassIntersectionVariants(strictFamilies, minOcc)...)
	}
	return append(squashed, positional...)
}

// countPathsIgnoringNthChild counts how many locationProps share the same path
// when all nth-child pseudo classes are removed. This gives the total document-wide
// occurrence count for each structural pattern.
func countPathsIgnoringNthChild(l locationManager) map[string]int {
	counts := map[string]int{}
	for _, lp := range l {
		key := pathStringWithoutNthChild(lp.path)
		counts[key]++
	}
	return counts
}

// pathStringWithoutNthChild returns the path string with all nth-child removed.
func pathStringWithoutNthChild(p path) string {
	var parts []string
	for _, n := range p {
		s := n.tagName
		for _, c := range n.classes {
			s += "." + c
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " > ")
}

func canonicalPathStringWithoutNthChild(p path) string {
	var parts []string
	for _, n := range p {
		s := n.tagName
		for _, class := range canonicalClasses(n.classes) {
			s += "." + class
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " > ")
}

// mergeLocationProp merges lp into the first matching entry of l
// (checkAndUpdateLocProps), appending it as a new entry when none matches.
func mergeLocationProp(l locationManager, lp *locationProps) locationManager {
	l, _ = mergeLocationPropFamily(l, lp)
	return l
}

func mergeLocationPropFamily(l locationManager, lp *locationProps) (locationManager, *locationProps) {
	for _, existing := range l {
		if checkAndUpdateLocProps(existing, lp) {
			return l, existing
		}
	}
	return append(l, lp), lp
}

// retainClassIntersectionVariants preserves a complete, bounded family of
// full-class alternatives that normal squashing merged into a broader selector.
// It is deliberately structural: occurrence floors and class subsets decide
// eligibility; no field names, values, or caller-provided semantics take part.
// A family larger than maxClassIntersectionVariantsPerLocation fails closed so
// generation never guesses a partial subset based on occurrence or lexical rank.
func retainClassIntersectionVariants(strictFamilies map[*locationProps]locationManager, minOcc int) locationManager {
	families := make([]*locationProps, 0, len(strictFamilies))
	for broad := range strictFamilies {
		families = append(families, broad)
	}
	sort.Slice(families, func(i, j int) bool { return families[i].path.string() < families[j].path.string() })
	retained := locationManager{}
	for _, broad := range families {
		eligible := locationManager{}
		for _, variant := range strictFamilies[broad] {
			if variant.count < minOcc || !classIntersectionLoss(broad, variant) {
				continue
			}
			eligible = append(eligible, variant)
		}
		if len(eligible) > maxClassIntersectionVariantsPerLocation {
			continue
		}
		sort.Slice(eligible, func(i, j int) bool { return eligible[i].path.string() < eligible[j].path.string() })
		retained = append(retained, eligible...)
	}
	return retained
}

func classSpecificLocationVariant(lp *locationProps) *locationProps {
	variant := cloneLocationProps(lp)
	for i := range variant.path {
		variant.path[i].classes = canonicalClasses(filterAutoGeneratedClasses(variant.path[i].classes))
		variant.path[i].pseudoClasses = nil
	}
	variant.iStrip = 0
	return variant
}

func canonicalClasses(classes []string) []string {
	classes = append([]string(nil), classes...)
	sort.Strings(classes)
	return slices.Compact(classes)
}

func sameClassSet(first, second []string) bool {
	return slices.Equal(canonicalClasses(first), canonicalClasses(second))
}

func mergeExactLocationProp(l locationManager, lp *locationProps) locationManager {
	for _, existing := range l {
		if !sameExactLocation(existing, lp) {
			continue
		}
		existing.count += lp.count
		existing.examples = append(existing.examples, lp.examples...)
		return l
	}
	return append(l, lp)
}

func sameExactLocation(first, second *locationProps) bool {
	if first.textIndex != second.textIndex || first.attr != second.attr || len(first.path) != len(second.path) {
		return false
	}
	for i, firstNode := range first.path {
		secondNode := second.path[i]
		if firstNode.tagName != secondNode.tagName || !sameClassSet(firstNode.classes, secondNode.classes) || !slices.Equal(firstNode.pseudoClasses, secondNode.pseudoClasses) {
			return false
		}
	}
	return true
}

func classIntersectionLoss(broad, variant *locationProps) bool {
	if broad.textIndex != variant.textIndex || broad.attr != variant.attr || len(broad.path) != len(variant.path) {
		return false
	}
	lost := false
	for i, broadNode := range broad.path {
		variantNode := variant.path[i]
		if broadNode.tagName != variantNode.tagName || !slices.Equal(broadNode.pseudoClasses, variantNode.pseudoClasses) {
			return false
		}
		if !sameClassSet(broadNode.classes, variantNode.classes) {
			lost = true
		}
	}
	return lost
}

// positionalNthChildVariant returns the positional candidate for a repeating
// pattern: a clone that preserves only the leaf-most nth-child (the sibling
// position that distinguishes fields within one repeated item) and wildcards
// every outer position. Returns nil when the pattern does not repeat >= minOcc
// times or carries no nth-child at all.
func positionalNthChildVariant(lp *locationProps, minOcc int, pathCounts map[string]int) *locationProps {
	if lp == nil || pathCounts[pathStringWithoutNthChild(lp.path)] < minOcc {
		return nil
	}
	preserveIndex := -1
	for i := len(lp.path) - 1; i >= 0; i-- {
		n := lp.path[i]
		if len(n.pseudoClasses) == 0 {
			continue
		}
		preserveIndex = i
		break
	}
	if preserveIndex == -1 {
		return nil
	}
	variant := cloneLocationProps(lp)
	for j := range variant.path {
		if j != preserveIndex {
			variant.path[j].pseudoClasses = nil
		}
	}
	variant.iStrip = preservedNthChildIStrip(preserveIndex)
	return variant
}

func cloneLocationProps(lp *locationProps) *locationProps {
	if lp == nil {
		return nil
	}
	out := *lp
	out.path = clonePath(lp.path)
	out.alternativePaths = make([]path, 0, len(lp.alternativePaths))
	for _, alternativePath := range lp.alternativePaths {
		out.alternativePaths = append(out.alternativePaths, clonePath(alternativePath))
	}
	out.examples = append([]string(nil), lp.examples...)
	return &out
}

// preservedNthChildIStrip maps a preserved path index to the iStrip value that
// wildcards every position below it: checkAndUpdateLocProps ignores
// pseudo-class mismatches at indexes <= iStrip when merging, so preserving
// index i means iStrip = i-1 (and -1 when i is 0, wildcarding nothing).
func preservedNthChildIStrip(preserved int) int {
	if preserved == 0 {
		return -1
	}
	return preserved - 1
}

// stripNthChild removes nth-child pseudo classes from path segments that represent
// repeating patterns. Uses two criteria (either sufficient):
//  1. The nth-child INDEX is >= minOcc (original heuristic: high index = many siblings)
//  2. The total document-wide count of this path (ignoring nth-child) is >= minOcc
//     (handles patterns in parallel subtrees, e.g., event cards across concatenated pages)
func stripNthChild(lps *locationProps, minOcc int, pathCounts map[string]int) {
	// Check if this entire path pattern repeats >= minOcc times across the document.
	// If so, strip ALL nth-child pseudo classes — the pattern is clearly repeating.
	totalCount := pathCounts[pathStringWithoutNthChild(lps.path)]
	if totalCount >= minOcc {
		for i := range lps.path {
			if len(lps.path[i].pseudoClasses) > 0 {
				lps.path[i].pseudoClasses = []string{}
				if lps.iStrip == 0 {
					lps.iStrip = i
				}
			}
		}
		return
	}

	// Original heuristic: strip nth-child where the index >= minOcc.
	iStrip := 0
	sub := 1
	if minOcc < 6 {
		sub = 2
	}
	for i := len(lps.path) - sub; i >= 0; i-- {
		if i < iStrip {
			lps.path[i].pseudoClasses = []string{}
		} else if len(lps.path[i].pseudoClasses) > 0 {
			ncIndex, _ := strconv.Atoi(strings.Replace(strings.Split(lps.path[i].pseudoClasses[0], "(")[1], ")", "", 1))
			if ncIndex >= minOcc {
				lps.path[i].pseudoClasses = []string{}
				iStrip = i
				lps.iStrip = iStrip
			}
		}
	}
}

// checkAndUpdateLocProps checks if two location properties represent the same field pattern and
// merges them if they match, returning true if merged.
func checkAndUpdateLocProps(old, new *locationProps) bool {
	// slog.Debug("checkAndUpdateLocProps()", "old.path", old.path, "new.path", new.path)
	// Returns true if the paths overlap and the rest of the
	// element location is identical. If true is returned,
	// the Selector of old will be updated if necessary.

	if old.textIndex != new.textIndex {
		// slog.Debug("in checkAndUpdateLocProps, old.textIndex != new.textIndex, returning false", "old.textIndex", old.textIndex, "new.textIndex", new.textIndex)
		return false
	}
	if old.attr != new.attr {
		// slog.Debug("in checkAndUpdateLocProps, old.attr != new.attr, returning false")
		return false
	}
	if len(old.path) != len(new.path) {
		shortPath, longPath, ok := mergeOptionalPicturePaths(old.path, new.path)
		if !ok {
			return false
		}
		old.path = shortPath
		old.alternativePaths = mergeAlternativePath(old.alternativePaths, longPath)
		for _, alternativePath := range new.alternativePaths {
			old.alternativePaths = mergeAlternativePath(old.alternativePaths, alternativePath)
		}
		old.alternativePaths = rebaseOptionalPicturePaths(old.path, old.alternativePaths)
		old.count++
		old.examples = append(old.examples, new.examples...)
		return true
	}

	newPath := make(path, 0, len(old.path)) // Pre-allocate with capacity
	for i, on := range old.path {
		if on.tagName != new.path[i].tagName {
			// slog.Debug("in checkAndUpdateLocProps, on.tagName != new.path[i].tagName, returning false")
			return false
		}

		pseudoClassesTmp := []string{}
		if i > old.iStrip {
			pseudoClassesTmp = new.path[i].pseudoClasses
		}

		// The following checks are not complete yet but suffice for now
		// with nth-child being our only pseudo class.
		if len(on.pseudoClasses) != len(pseudoClassesTmp) {
			return false // Mismatched pseudo-classes, no overlap
		}
		if len(on.pseudoClasses) == 1 && on.pseudoClasses[0] != pseudoClassesTmp[0] {
			return false // Mismatched pseudo-class values, no overlap
		}

		newNode := node{
			tagName:       on.tagName,
			pseudoClasses: on.pseudoClasses,
		}

		if len(on.classes) == 0 && len(new.path[i].classes) == 0 {
			newPath = append(newPath, newNode)
			continue
		}

		// Strip known auto-generated CMS classes (post-NNNNN, fl-builder-content-NNNN),
		// then merge via class intersection. This handles both WordPress per-page IDs
		// and arbitrary varying classes (e.g., event_listing_category-*) by keeping
		// only the classes shared across all pages at this structural position.
		oldFiltered := filterAutoGeneratedClasses(on.classes)
		newFiltered := filterAutoGeneratedClasses(new.path[i].classes)

		if len(oldFiltered) == 0 && len(newFiltered) == 0 {
			newPath = append(newPath, newNode)
			continue
		}

		sharedClasses, ok := mergeStructuralClasses(oldFiltered, newFiltered)
		if !ok {
			return false
		}
		newNode.classes = sharedClasses
		newPath = append(newPath, newNode)
	}

	// slog.Debug("in checkAndUpdateLocProps, incrementing")
	// If we get until here, there is an overlapping path.
	old.path = newPath
	for _, alternativePath := range new.alternativePaths {
		old.alternativePaths = mergeAlternativePath(old.alternativePaths, alternativePath)
	}
	old.alternativePaths = rebaseOptionalPicturePaths(old.path, old.alternativePaths)
	old.count++
	old.examples = append(old.examples, new.examples...)
	return true
}

func mergeOptionalPicturePaths(firstPath, secondPath path) (path, path, bool) {
	shortPath, longPath := firstPath, secondPath
	if len(shortPath) > len(longPath) {
		shortPath, longPath = longPath, shortPath
	}
	if len(longPath) != len(shortPath)+1 {
		return nil, nil, false
	}

	wrapperIndex := -1
	for i := 1; i < len(longPath)-1; i++ {
		if longPath[i].tagName == "picture" && longPath[i+1].tagName == "img" && shortPath[i].tagName == "img" {
			wrapperIndex = i
			break
		}
	}
	if wrapperIndex == -1 {
		return nil, nil, false
	}

	mergedShort := make(path, 0, len(shortPath))
	mergedLong := make(path, 0, len(longPath))
	for shortIndex, shortNode := range shortPath {
		longIndex := shortIndex
		if shortIndex >= wrapperIndex {
			longIndex++
		}
		mergedNode, ok := mergeOptionalPathNode(shortNode, longPath[longIndex])
		if !ok {
			return nil, nil, false
		}
		mergedShort = append(mergedShort, mergedNode)
		if shortIndex == wrapperIndex-1 {
			mergedLong = append(mergedLong, mergedNode, longPath[wrapperIndex])
			continue
		}
		mergedLong = append(mergedLong, mergedNode)
	}
	return mergedShort, mergedLong, true
}

func mergeOptionalPathNode(firstNode, secondNode node) (node, bool) {
	if firstNode.tagName != secondNode.tagName || !slices.Equal(firstNode.pseudoClasses, secondNode.pseudoClasses) {
		return node{}, false
	}
	classes, ok := mergeStructuralClasses(
		filterAutoGeneratedClasses(firstNode.classes),
		filterAutoGeneratedClasses(secondNode.classes),
	)
	if !ok {
		return node{}, false
	}
	return node{tagName: firstNode.tagName, classes: classes, pseudoClasses: firstNode.pseudoClasses}, true
}

func mergeAlternativePath(alternativePaths []path, candidatePath path) []path {
	for i, alternativePath := range alternativePaths {
		mergedPath, ok := mergeSameLengthPath(alternativePath, candidatePath)
		if !ok {
			continue
		}
		alternativePaths[i] = mergedPath
		return alternativePaths
	}
	return append(alternativePaths, clonePath(candidatePath))
}

func rebaseOptionalPicturePaths(canonicalPath path, alternativePaths []path) []path {
	rebasedPaths := make([]path, 0, len(alternativePaths))
	for _, alternativePath := range alternativePaths {
		_, rebasedPath, ok := mergeOptionalPicturePaths(canonicalPath, alternativePath)
		if !ok {
			rebasedPaths = append(rebasedPaths, clonePath(alternativePath))
			continue
		}
		rebasedPaths = mergeAlternativePath(rebasedPaths, rebasedPath)
	}
	return rebasedPaths
}

func mergeSameLengthPath(firstPath, secondPath path) (path, bool) {
	if len(firstPath) != len(secondPath) {
		return nil, false
	}
	mergedPath := make(path, 0, len(firstPath))
	for i, firstNode := range firstPath {
		mergedNode, ok := mergeOptionalPathNode(firstNode, secondPath[i])
		if !ok {
			return nil, false
		}
		mergedPath = append(mergedPath, mergedNode)
	}
	return mergedPath, true
}

// autoGeneratedClassRE matches CMS-generated per-page CSS classes that vary across
// pages of the same template. Stripping these before comparison allows goskyr to
// merge location props from different pages that share the same structural template.
//
// Patterns matched:
//   - WordPress: post-123, postid-456, page-id-789, attachment-789
//   - WooCommerce: product_cat-*, product_tag-*, product-type-*
//   - Beaver Builder: fl-builder-content-1234 (template content IDs)
//   - Drupal Views: js-view-dom-id-<hex> (per-render view instance IDs)
//   - Generic: *-id-123, *-post-123, any class that is ONLY digits
var autoGeneratedClassRE = regexp.MustCompile(
	`^(?:` +
		`post-\d+` + `|` + // WordPress post-NNNNN
		`postid-\d+` + `|` + // WordPress postid-NNNNN
		`page-id-\d+` + `|` + // WordPress page-id-NNNNN
		`attachment-\d+` + `|` + // WordPress attachment-NNNNN
		`fl-builder-content-\d+` + `|` + // Beaver Builder content IDs
		`js-view-dom-id-[0-9a-fA-F]+` + `|` + // Drupal per-render view instance IDs
		`\d+` + // Pure numeric classes
		`)$`)

// filterAutoGeneratedClasses returns classes with CMS-generated per-page classes removed.
func filterAutoGeneratedClasses(classes []string) []string {
	var filtered []string
	for _, c := range classes {
		if !autoGeneratedClassRE.MatchString(c) {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// filterBelowMinCount removes location properties with count below the minimum threshold.
func filterBelowMinCount(lps []*locationProps, minCount int) []*locationProps {
	var kept []*locationProps
	for _, lp := range lps {
		if lp.count < minCount {
			if DoDebug {
				slog.Debug("in filterBelowMinCount dropping", "minCount", minCount, "lp.count", lp.count, "lp.path", lp.path.string())
			}
			continue
		}
		kept = append(kept, lp)
	}
	return kept
}

// retainParallelSiblingVariants returns the below-minOcc locations from all
// (the squashed, named, pre-filter manager) that are structurally parallel
// siblings of a location kept by the frequency/static filters: same attribute,
// same text index, same path depth, and an identical parent path ignoring
// nth-child. This is the heterogeneous per-page shape case — a CMS field
// rendered as `wrapper > div > p` on most pages of a concatenated corpus and
// as `wrapper > div > div.field-name` on one page. The minority location can
// never merge with the majority column (different leaf tag/classes), occurs
// fewer than minOcc times, and carries one example, so both filters drop it
// and the minority page's field value vanishes from every generated candidate.
// Like positionalNthChildVariant, this preserves a structural alternative
// beside the ordinary result rather than changing how locations merge; the
// consumer's oracle/schema scoring owns semantic verification of the extra
// column. Rescued clones have remaining nth-child pseudo classes stripped so
// the selector is portable across pages (the leaf's structural classes are the
// discriminator, not its per-page sibling position).
func retainParallelSiblingVariants(all, kept locationManager, minOcc int) locationManager {
	type siblingContext struct {
		parent    string
		depth     int
		attr      string
		textIndex int
	}
	contextOf := func(lp *locationProps) siblingContext {
		return siblingContext{
			parent:    canonicalPathStringWithoutNthChild(lp.path[:len(lp.path)-1]),
			depth:     len(lp.path),
			attr:      lp.attr,
			textIndex: lp.textIndex,
		}
	}
	keptSet := make(map[*locationProps]bool, len(kept))
	keptContexts := map[siblingContext]bool{}
	for _, lp := range kept {
		keptSet[lp] = true
		if len(lp.path) == 0 {
			continue
		}
		keptContexts[contextOf(lp)] = true
	}
	var out locationManager
	for _, lp := range all {
		if keptSet[lp] || lp.count >= minOcc || len(lp.path) == 0 || len(lp.examples) == 0 {
			continue
		}
		if !keptContexts[contextOf(lp)] {
			continue
		}
		variant := cloneLocationProps(lp)
		for i := range variant.path {
			variant.path[i].pseudoClasses = nil
		}
		out = mergeLocationProp(out, variant)
	}
	return out
}

// filterStaticFields removes location properties where all examples have the
// same value, keeping only fields that vary across records.
func filterStaticFields(lps []*locationProps) locationManager {
	kept, _ := filterStaticFieldsWithEvidence(lps, nil)
	return kept
}

// filterStaticFieldsWithEvidence keeps varying locations plus otherwise-static
// locations whose normalized page-local examples and exact occurrence count
// match a supplied evidence row. The returned booleans align with evidence and
// report whether each row matched at least one location on this document.
func filterStaticFieldsWithEvidence(
	lps []*locationProps,
	evidence []StaticFieldEvidence,
) (locationManager, []bool) {
	var kept []*locationProps
	matched := make([]bool, len(evidence))
	for _, lp := range lps {
		varied := locationPropsVaries(lp)
		if DoDebug {
			slog.Debug("in filterStaticFields", "lp", lp.DebugString())
			slog.Debug("in filterStaticFields", "len(lp.examples)", len(lp.examples), "lp.examples[0]", lp.examples[0])
			slog.Debug("in filterStaticFields", "varied", varied)
		}
		if varied {
			kept = append(kept, lp)
			continue
		}
		keep := false
		for i, row := range evidence {
			if !staticFieldEvidenceMatchesLocation(row, lp) {
				continue
			}
			matched[i] = true
			keep = true
		}
		if keep {
			kept = append(kept, lp)
		}
	}
	return kept, matched
}

func locationPropsVaries(lp *locationProps) bool {
	if lp == nil || len(lp.examples) == 0 {
		return false
	}
	varied := false
	for i, example := range lp.examples {
		if DoDebug {
			slog.Debug("in filterStaticFields, looking for varying", "i", i, "ex", example)
		}
		if example != lp.examples[0] {
			varied = true
		}
	}
	return varied
}

func staticFieldEvidenceMatchesLocation(row StaticFieldEvidence, lp *locationProps) bool {
	if lp == nil || lp.count != row.OccurrenceCount || len(lp.examples) != len(row.Values) {
		return false
	}
	want := normalizeStaticFieldEvidenceValues(row.Values)
	got := normalizeStaticFieldEvidenceValues(lp.examples)
	return slices.Equal(got, want)
}

func normalizeStaticFieldEvidenceValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, normalizeStaticFieldEvidenceValue(value))
	}
	sort.Strings(out)
	return out
}

func normalizeStaticFieldEvidenceValue(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// findClusters groups field locations into clusters by extending the root selector by one level
// and grouping fields that share the same extended path.
func findClusters(ctx context.Context, lps []*locationProps, rootSelector path) map[string][]*locationProps {
	// Tracing
	ctx, span := otel.Tracer("github.com/findyourpaths/goskyr/generate").Start(ctx, fmt.Sprintf("generate.findClusters(%q)", rootSelector.string()))

	// Metering
	rets := map[string][]*locationProps{}

	// status := "unknown"
	// var recs output.Records
	// var clusters map[string][]*locationProps
	// var s scrape.Scraper
	// var include bool
	defer func() {
		observability.Add(ctx, observability.Instruments.Generate, 1,

			attribute.String("lps", fmt.Sprintf("%# v\n", pretty.Formatter(lps))),
			attribute.Int("lps.len", len(lps)),
			// attribute.String("status", status),
			// // 	// attribute.String("source", source),
			// attribute.String("arg.opts", opts.configID.String()),
			// attribute.Int("arg.lps.len", len(lps)),
			// attribute.String("arg.root_selector", rootSel),
			// attribute.Int("arg.pag_props.len", len(pagProps)),
			// attribute.Int("int.recs.len", len(recs)),
			// attribute.Int("int.recs.total_fields", recs.TotalFields()),
			// attribute.Int("int.clusters.len", len(clusters)),
			// attribute.String("int.scraper", fmt.Sprintf("%#v", s)),
			// attribute.Bool("int.include", include),
			// attribute.String("rets.summary", fmt.Sprintf("%# v\n", pretty.Formatter(rets))),
			attribute.String("rets", fmt.Sprintf("%# v\n", pretty.Formatter(rets))),
			attribute.Int("rets.len", len(rets)),
			attribute.String("rets.summary", strings.Join(lo.MapToSlice(rets, func(k string, v []*locationProps) string {
				return fmt.Sprintf("%q:\n%s", k, strings.Join(lo.Map(v, func(lp *locationProps, i int) string {
					return fmt.Sprintf("--> %q: %d", lp.path.string(), len(lp.examples))
				}), "\n"))
			}), "\n")),
			// attribute.String("rets.lens", lo.MapToSlice(rets, func(k string], v []*locationProps{}) string {
			// 	return fmt.Sprintf("%q: %d", k, len(v))

			// 	len(rets)),
		)

		span.End()
	}()

	// Logging
	slog.Debug("findClusters()", "len(lps)", len(lps), "len(rootSelector)", len(rootSelector), "rootSelector", rootSelector.string())

	newLen := len(rootSelector) + 1
	slog.Debug("in findClusters()", "newLen", newLen)

	// Group fields by structural match at the cluster position (rootSelector+1).
	// Fields whose nodes at this depth have the same tag and overlapping classes
	// are grouped together. This prevents category-specific classes from splitting
	// one logical cluster into many per-category clusters.
	type clusterGroup struct {
		merged node
		lps    []*locationProps
	}
	var groups []clusterGroup

	for _, lp := range lps {
		slog.Debug("in findClusters()", "lp", lp.DebugString())
		if newLen > len(lp.path) {
			continue
		}
		clusterNode := lp.path[newLen-1]

		// Find an existing group this node structurally matches
		matched := false
		for gi := range groups {
			if ok, m := groups[gi].merged.structuralMatch(clusterNode); ok {
				groups[gi].merged = m
				groups[gi].lps = append(groups[gi].lps, lp)
				matched = true
				break
			}
		}
		if !matched {
			groups = append(groups, clusterGroup{merged: clusterNode, lps: []*locationProps{lp}})
		}
	}

	// Build the return map keyed by the final merged selector string
	for _, g := range groups {
		key := appendPath(rootSelector, g.merged).string()
		rets[key] = g.lps
		slog.Debug("in findClusters()", "key", key, "len(lps)", len(g.lps))
	}
	return rets
}
