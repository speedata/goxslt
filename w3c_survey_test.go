package goxslt

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// w3cBaselineFile lists every W3C test case that passed in the last survey
// run with W3C_UPDATE_BASELINE=1, one "category/set/test-case" per line.
const w3cBaselineFile = "testdata/w3c_baseline.txt"

// w3cSlowSet ("category/set") takes several times as long as all other sets
// together and needs gigabytes of memory. The survey leaves it out unless
// W3C_SURVEY_FULL is set.
const w3cSlowSet = "misc/unicode-90"

// surveyWorkers is the number of test sets the survey runs at the same time.
// It stays well below the number of CPUs because of the 5s per-test timeout.
var surveyWorkers = min(4, max(1, runtime.NumCPU()/2))

// surveyCaseTimeout is the time limit for a single test case. The cases of
// w3cSlowSet get more, because some of them take 4s even on an idle machine.
const (
	surveyCaseTimeout  = 5 * time.Second
	slowSetCaseTimeout = 20 * time.Second
)

// slowSetWorkers is the number of processes that run w3cSlowSet. The settings
// in slowSetEnv keep them from spending most of their time in the garbage
// collector, and limit the memory of the few that have a large document.
const slowSetWorkers = 4

var slowSetEnv = []string{"GOMAXPROCS=3", "GOGC=400", "GOMEMLIMIT=3GiB"}

// TestW3CSurvey runs ALL test cases from ALL test sets using subprocess isolation
// and produces a comprehensive report. Skipped by default.
// Run with: W3C_SURVEY=1 go test -v -run 'TestW3CSurvey$' -timeout 3600s ./...
//
// Test cases whose catalog dependencies goxslt does not meet (see
// w3c_deps_test.go) are reported as N/A and not run. The survey compares the
// passing tests with testdata/w3c_baseline.txt and fails on regressions; set
// W3C_UPDATE_BASELINE=1 to rewrite the baseline instead.
//
// w3cSlowSet only runs with W3C_SURVEY_FULL=1. Without it, its baseline
// entries are neither compared nor changed.
func TestW3CSurvey(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping W3C survey in short mode")
	}
	if os.Getenv("W3C_SURVEY") == "" {
		t.Skip("skipping W3C survey (set W3C_SURVEY=1 to run)")
	}
	if _, err := os.Stat(w3cTestSuiteDir); os.IsNotExist(err) {
		t.Skip("W3C XSLT test suite not found at", w3cTestSuiteDir)
	}

	// Compile test binary once for reuse.
	testBinary := filepath.Join(t.TempDir(), "goxslt_survey.test")
	buildCmd := exec.Command("go", "test", "-c", "-o", testBinary)
	buildCmd.Dir = "."
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("compiling test binary: %v\n%s", err, out)
	}

	// Find all test-set XML files.
	testSetFiles, err := filepath.Glob(filepath.Join(w3cTestSuiteDir, "tests", "*", "*", "_*-test-set.xml"))
	if err != nil {
		t.Fatal(err)
	}

	full := os.Getenv("W3C_SURVEY_FULL") != ""
	slowDir := filepath.Join(w3cTestSuiteDir, "tests", filepath.FromSlash(w3cSlowSet))
	var files, slowFiles []string
	for _, tsFile := range testSetFiles {
		if filepath.Dir(tsFile) == slowDir {
			slowFiles = append(slowFiles, tsFile)
		} else {
			files = append(files, tsFile)
		}
	}

	var allStats []surveySetStats
	record := func(o surveyOutcome) {
		stats := o.stats
		if o.err != nil {
			t.Errorf("%s: %v", stats.File, o.err)
		}
		allStats = append(allStats, stats)
		fmt.Printf("  %-10s %-40s pass=%d fail=%d panic=%d skip=%d n/a=%d total=%d slowest=%.1fs\n",
			stats.Category, stats.Name, stats.Pass, stats.Fail, stats.Panic, stats.Skip, stats.NA, stats.Total, stats.Slowest)
	}
	for o := range runSurveySets(testBinary, files, surveyWorkers) {
		record(o)
	}
	if full {
		// On its own, so that it does not slow down the other sets.
		for o := range runSurveySets(testBinary, slowFiles, 1) {
			record(o)
		}
	} else {
		fmt.Printf("  %s left out (set W3C_SURVEY_FULL=1 to run it)\n", w3cSlowSet)
	}

	printSurveyReport(allStats)
	compareSurveyBaseline(t, testBinary, allStats, full)
}

// surveyOutcome is the result of one runSurveySet call.
type surveyOutcome struct {
	stats surveySetStats
	err   error
}

// runSurveySets runs the test-set files in the given number of parallel
// subprocesses and delivers the outcomes in the order they finish.
func runSurveySets(testBinary string, files []string, workers int) <-chan surveyOutcome {
	jobs := make(chan string)
	outcomes := make(chan surveyOutcome)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for tsFile := range jobs {
				stats, err := runSurveySet(testBinary, tsFile)
				outcomes <- surveyOutcome{stats, err}
			}
		})
	}
	go func() {
		for _, tsFile := range files {
			jobs <- tsFile
		}
		close(jobs)
		wg.Wait()
		close(outcomes)
	}()
	return outcomes
}

// surveySetStats holds the outcome of one test-set file.
type surveySetStats struct {
	File     string // path of the test-set file
	Category string // e.g. "insn"
	Dir      string // test-set directory below the category, e.g. "copy"
	Name     string // test-set file name without "_" and "-test-set.xml"
	Cases    []string

	surveySetResult
}

// surveySetResult is what a TestW3CSurveyOneSet subprocess reports, as JSON
// on a line starting with "SURVEY_RESULT:".
type surveySetResult struct {
	Total     int            `json:"total"`
	Pass      int            `json:"pass"`
	Fail      int            `json:"fail"`
	Panic     int            `json:"panic"`
	Skip      int            `json:"skip"`
	NA        int            `json:"na"`
	Errors    map[string]int `json:"errors"`
	NAReasons map[string]int `json:"naReasons"`
	Passed    []string       `json:"passed"`
	Slowest   float64        `json:"slowest"` // seconds of the slowest case
}

// key returns the baseline key of a test case in this set.
func (s surveySetStats) key(testCase string) string {
	return s.Category + "/" + s.Dir + "/" + testCase
}

// runSurveySet runs one test-set file in a subprocess of testBinary. An error
// means the catalog could not be read, so the set's tests went uncounted.
func runSurveySet(testBinary, tsFile string) (surveySetStats, error) {
	rel, _ := filepath.Rel(filepath.Join(w3cTestSuiteDir, "tests"), tsFile)
	parts := strings.Split(rel, string(filepath.Separator))
	stats := surveySetStats{File: tsFile}
	if len(parts) >= 2 {
		stats.Category, stats.Dir = parts[0], parts[1]
	}
	stats.Name = strings.TrimSuffix(strings.TrimPrefix(filepath.Base(tsFile), "_"), "-test-set.xml")
	stats.Errors = map[string]int{}
	stats.NAReasons = map[string]int{}

	data, err := os.ReadFile(tsFile)
	if err != nil {
		return stats, err
	}
	var ts w3cTestSet
	if err := w3cDecodeCatalog(data, &ts); err != nil {
		return stats, fmt.Errorf("reading catalog: %w", err)
	}
	for _, tc := range ts.TestCases {
		stats.Cases = append(stats.Cases, tc.Name)
	}

	if stats.Category+"/"+stats.Dir != w3cSlowSet {
		stats.surveySetResult = runSurveyCases(testBinary, tsFile, ts, 0, len(ts.TestCases))
		return stats, nil
	}

	// One worker starts with the blocks that have the largest documents, the
	// others with the smallest. So the two largest ones, which need more than
	// 3 GB of memory each, do not run at the same time.
	blocks := sourceBlocks(ts.TestCases)
	size := func(b [2]int) int64 {
		info, err := os.Stat(filepath.Join(filepath.Dir(tsFile), sourceFile(ts.TestCases[b[0]])))
		if err != nil {
			return 0
		}
		return info.Size()
	}
	slices.SortStableFunc(blocks, func(a, b [2]int) int { return cmp.Compare(size(a), size(b)) })
	results := make([]surveySetResult, len(blocks))
	var wg sync.WaitGroup
	var mu sync.Mutex
	first, last := 0, len(blocks)-1
	for worker := range slowSetWorkers {
		wg.Go(func() {
			for {
				mu.Lock()
				if first > last {
					mu.Unlock()
					return
				}
				i := first
				if worker == 0 {
					i = last
					last--
				} else {
					first++
				}
				mu.Unlock()
				results[i] = runSurveyCases(testBinary, tsFile, ts, blocks[i][0], blocks[i][1], slowSetEnv...)
			}
		})
	}
	wg.Wait()
	for _, r := range results {
		stats.add(r)
	}
	return stats, nil
}

// sourceFile returns the source document that the test case names itself, or "".
func sourceFile(tc w3cTestCase) string {
	if len(tc.Environment.Sources) == 0 {
		return ""
	}
	return tc.Environment.Sources[0].File
}

// sourceBlocks divides test cases into blocks of consecutive cases with the
// same source document. A block goes from its first (inclusive) to its second
// index (exclusive).
func sourceBlocks(cases []w3cTestCase) [][2]int {
	var blocks [][2]int
	for i, tc := range cases {
		if i == 0 || sourceFile(tc) != sourceFile(cases[i-1]) {
			blocks = append(blocks, [2]int{i, i})
		}
		blocks[len(blocks)-1][1] = i + 1
	}
	return blocks
}

// add adds the numbers of another part of the same test set.
func (r *surveySetResult) add(other surveySetResult) {
	r.Total += other.Total
	r.Pass += other.Pass
	r.Fail += other.Fail
	r.Panic += other.Panic
	r.Skip += other.Skip
	r.NA += other.NA
	for k, n := range other.Errors {
		r.Errors[k] += n
	}
	for k, n := range other.NAReasons {
		r.NAReasons[k] += n
	}
	r.Passed = append(r.Passed, other.Passed...)
	r.Slowest = max(r.Slowest, other.Slowest)
}

// runSurveyCases runs the test cases from (inclusive) to (exclusive) of the
// test set ts in a subprocess of testBinary with additional environment
// variables.
func runSurveyCases(testBinary, tsFile string, ts w3cTestSet, from, to int, env ...string) surveySetResult {
	cases := ts.TestCases[from:to]

	// Subprocess timeout: scale with the number of test cases. We allow
	// ~1s/test plus 30s headroom, capped at 15 minutes so a single
	// pathological set can't stall the survey. The tests of a block of
	// w3cSlowSet can take several seconds each.
	secs := len(cases) + 30
	if len(cases) < len(ts.TestCases) {
		secs = 10*len(cases) + 30
	}
	secs = min(secs, 900)

	cmd := exec.Command(testBinary, "-test.v", "-test.run", "TestW3CSurveyOneSet",
		"-test.timeout", fmt.Sprintf("%ds", secs))
	// A fixed zone keeps tests that serialise the current date and time from
	// passing on one machine and failing on another.
	cmd.Env = append(os.Environ(), "W3C_SURVEY_SET_FILE="+tsFile, fmt.Sprintf("W3C_SURVEY_CASES=%d-%d", from, to), "TZ=UTC")
	cmd.Env = append(cmd.Env, env...)
	cmd.Dir = "."
	output, _ := cmd.CombinedOutput()

	for line := range strings.SplitSeq(string(output), "\n") {
		if jsonData, ok := strings.CutPrefix(line, "SURVEY_RESULT:"); ok {
			var result surveySetResult
			if err := json.Unmarshal([]byte(jsonData), &result); err == nil {
				return result
			}
		}
	}

	// No result: the subprocess crashed or timed out. Count the applicable
	// tests as panics.
	result := surveySetResult{Total: len(cases), Errors: map[string]int{}, NAReasons: map[string]int{}}
	for _, tc := range cases {
		if reason := w3cNotApplicable(ts.Dependencies, tc.Dependencies); reason != "" {
			result.NA++
			result.NAReasons[reason]++
		}
	}
	result.Panic = result.Total - result.NA
	result.Errors["process crash/timeout"] = result.Panic
	return result
}

func printSurveyReport(allStats []surveySetStats) {
	// Sort by category, then set name.
	sort.Slice(allStats, func(i, j int) bool {
		if allStats[i].Category != allStats[j].Category {
			return allStats[i].Category < allStats[j].Category
		}
		return allStats[i].Name < allStats[j].Name
	})

	var sum surveySetResult
	fmt.Println("\n=== W3C XSLT 3.0 TEST SURVEY ===")
	fmt.Println()
	fmt.Printf("%-10s %-40s %6s %6s %6s %6s %6s %6s\n", "Category", "Test Set", "Total", "Pass", "Fail", "Panic", "Skip", "N/A")
	fmt.Println(strings.Repeat("-", 96))
	for _, s := range allStats {
		fmt.Printf("%-10s %-40s %6d %6d %6d %6d %6d %6d\n",
			s.Category, s.Name, s.Total, s.Pass, s.Fail, s.Panic, s.Skip, s.NA)
		sum.Total += s.Total
		sum.Pass += s.Pass
		sum.Fail += s.Fail
		sum.Panic += s.Panic
		sum.Skip += s.Skip
		sum.NA += s.NA
	}
	fmt.Println(strings.Repeat("-", 96))
	fmt.Printf("%-10s %-40s %6d %6d %6d %6d %6d %6d\n",
		"", "TOTAL", sum.Total, sum.Pass, sum.Fail, sum.Panic, sum.Skip, sum.NA)
	if sum.Total > 0 {
		fmt.Printf("\nPass rate: %.1f%% (%d/%d)\n", float64(sum.Pass)/float64(sum.Total)*100, sum.Pass, sum.Total)
	}
	if applicable := sum.Total - sum.NA; applicable > 0 {
		fmt.Printf("Pass rate of applicable tests: %.1f%% (%d/%d)\n", float64(sum.Pass)/float64(applicable)*100, sum.Pass, applicable)
	}

	printCounts := func(title string, counts func(surveySetStats) map[string]int, limit int) {
		totals := make(map[string]int)
		for _, s := range allStats {
			for k, n := range counts(s) {
				totals[k] += n
			}
		}
		keys := make([]string, 0, len(totals))
		for k := range totals {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if totals[keys[i]] != totals[keys[j]] {
				return totals[keys[i]] > totals[keys[j]]
			}
			return keys[i] < keys[j]
		})
		fmt.Printf("\n=== %s ===\n", title)
		for i, k := range keys {
			if i >= limit {
				break
			}
			fmt.Printf("  %5d  %s\n", totals[k], k)
		}
	}
	printCounts("NOT APPLICABLE (first unmet dependency)", func(s surveySetStats) map[string]int { return s.NAReasons }, 40)
	printCounts("TOP ERROR CATEGORIES", func(s surveySetStats) map[string]int { return s.Errors }, 40)

	// Sets with most progress.
	fmt.Println("\n=== SETS SORTED BY PASS COUNT ===")
	sort.Slice(allStats, func(i, j int) bool { return allStats[i].Pass > allStats[j].Pass })
	for _, s := range allStats {
		if s.Pass > 0 {
			fmt.Printf("  %s/%s: %d pass, %d fail, %d panic, %d skip, %d n/a (of %d)\n",
				s.Category, s.Name, s.Pass, s.Fail, s.Panic, s.Skip, s.NA, s.Total)
		}
	}

	// Sets with 0 pass among their applicable tests.
	fmt.Println("\n=== SETS WITH 0 PASS ===")
	sort.Slice(allStats, func(i, j int) bool { return allStats[i].Total-allStats[i].NA > allStats[j].Total-allStats[j].NA })
	for _, s := range allStats {
		if s.Pass == 0 && s.Total > s.NA {
			topErr := ""
			maxCount := 0
			for cat, count := range s.Errors {
				if count > maxCount {
					maxCount = count
					topErr = cat
				}
			}
			fmt.Printf("  %s/%s: %d applicable tests, top error: %s (%d)\n",
				s.Category, s.Name, s.Total-s.NA, topErr, maxCount)
		}
	}
}

// compareSurveyBaseline checks the survey's passing tests against
// w3cBaselineFile, or rewrites it when W3C_UPDATE_BASELINE is set. Sets with
// regressions are run once more before they count or are removed: the 5s
// per-test timeout lets a test or two fail under load. Unless full is set,
// the entries of w3cSlowSet are not compared and stay in the baseline as
// they are.
func compareSurveyBaseline(t *testing.T, testBinary string, allStats []surveySetStats, full bool) {
	t.Helper()
	data, readErr := os.ReadFile(w3cBaselineFile)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	baseline := make(map[string]bool)
	var leftOut []string // baseline entries of w3cSlowSet if it did not run
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case !full && strings.HasPrefix(line, w3cSlowSet+"/"):
			leftOut = append(leftOut, line)
		default:
			baseline[line] = true
		}
	}

	passed := make(map[string]bool)
	setOf := make(map[string]int) // test key → index into allStats
	for i, s := range allStats {
		for _, name := range s.Cases {
			setOf[s.key(name)] = i
		}
		for _, name := range s.Passed {
			passed[s.key(name)] = true
		}
	}

	update := os.Getenv("W3C_UPDATE_BASELINE") != ""
	if readErr != nil && !update {
		t.Logf("No baseline file found (%s) — run with W3C_UPDATE_BASELINE=1 to create", w3cBaselineFile)
		return
	}
	if len(leftOut) > 0 && !update {
		t.Logf("%d baseline entries of %s not compared", len(leftOut), w3cSlowSet)
	}

	regressedSets := make(map[int]bool)
	var unknown []string
	for name := range baseline {
		if passed[name] {
			continue
		}
		if i, ok := setOf[name]; ok {
			regressedSets[i] = true
		} else {
			unknown = append(unknown, name)
		}
	}
	for i := range regressedSets {
		again, err := runSurveySet(testBinary, allStats[i].File)
		if err != nil {
			continue
		}
		for _, name := range again.Passed {
			if !passed[again.key(name)] {
				passed[again.key(name)] = true
				t.Logf("passed on second run: %s", again.key(name))
			}
		}
	}

	if update {
		names := slices.Clone(leftOut)
		for name := range passed {
			names = append(names, name)
		}
		sort.Strings(names)
		if err := os.WriteFile(w3cBaselineFile, []byte(strings.Join(names, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("Baseline updated: %d passing tests written to %s, %d of them kept from %s, which did not run",
			len(names), w3cBaselineFile, len(leftOut), w3cSlowSet)
		return
	}

	var regressions, improvements []string
	for name := range baseline {
		if !passed[name] {
			regressions = append(regressions, name)
		}
	}
	for name := range passed {
		if !baseline[name] {
			improvements = append(improvements, name)
		}
	}
	sort.Strings(regressions)
	sort.Strings(improvements)

	if len(improvements) > 0 {
		t.Logf("%d new passing tests (update baseline with W3C_UPDATE_BASELINE=1)", len(improvements))
		if len(improvements) <= 50 {
			for _, name := range improvements {
				t.Logf("  + %s", name)
			}
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		t.Logf("%d baseline entries name no test in the suite (moved or renamed?), e.g. %s", len(unknown), unknown[0])
	}
	if len(regressions) > 0 {
		t.Errorf("%d regressions against %s:", len(regressions), w3cBaselineFile)
		for _, name := range regressions {
			t.Errorf("  - %s", name)
		}
	}
}

// TestW3CSurveyOneSet is called by TestW3CSurvey as a subprocess.
// It reads W3C_SURVEY_SET_FILE env var and runs all tests in that set.
func TestW3CSurveyOneSet(t *testing.T) {
	tsFile := os.Getenv("W3C_SURVEY_SET_FILE")
	if tsFile == "" {
		t.Skip("W3C_SURVEY_SET_FILE not set")
	}

	data, err := os.ReadFile(tsFile)
	if err != nil {
		t.Fatal(err)
	}

	var ts w3cTestSet
	if err := w3cDecodeCatalog(data, &ts); err != nil {
		t.Fatal(err)
	}

	testSetDir := filepath.Dir(tsFile)

	envMap := make(map[string]*w3cEnvironment)
	for i := range ts.Environments {
		envMap[ts.Environments[i].Name] = &ts.Environments[i]
	}

	result := surveySetResult{
		Errors:    make(map[string]int),
		NAReasons: make(map[string]int),
		Passed:    []string{},
	}
	// With W3C_SURVEY_DETAIL=1, additionally print one DETAIL:STATUS:name
	// line per test case to see which individual tests pass or fail. A
	// failing case appends ":message" with its error on a single line.
	detail := os.Getenv("W3C_SURVEY_DETAIL") != ""

	// W3C_SURVEY_CASES=from-to selects a part of the test cases.
	cases := ts.TestCases
	if s := os.Getenv("W3C_SURVEY_CASES"); s != "" {
		var from, to int
		if _, err := fmt.Sscanf(s, "%d-%d", &from, &to); err != nil || from < 0 || from > to || to > len(cases) {
			t.Fatalf("invalid W3C_SURVEY_CASES=%s", s)
		}
		cases = cases[from:to]
	}

	timeout := surveyCaseTimeout
	if strings.HasSuffix(filepath.ToSlash(testSetDir), "/"+w3cSlowSet) {
		timeout = slowSetCaseTimeout
	}

	for _, tc := range cases {
		result.Total++
		if reason := w3cNotApplicable(ts.Dependencies, tc.Dependencies); reason != "" {
			result.NA++
			result.NAReasons[reason]++
			if detail {
				fmt.Printf("DETAIL:N/A:%s:%s\n", tc.Name, reason)
			}
			continue
		}
		start := time.Now()
		res := runSurveyTestCaseWithTimeout(tc, envMap, testSetDir, timeout)
		result.Slowest = max(result.Slowest, time.Since(start).Seconds())
		if detail {
			if res.Error == "" {
				fmt.Printf("DETAIL:%s:%s\n", res.Status, tc.Name)
			} else {
				msg := strings.Join(strings.Fields(res.Error), " ")
				if len(msg) > 300 {
					msg = msg[:300]
				}
				fmt.Printf("DETAIL:%s:%s:%s\n", res.Status, tc.Name, msg)
			}
		}
		switch res.Status {
		case "PASS":
			result.Pass++
			result.Passed = append(result.Passed, tc.Name)
		case "FAIL":
			result.Fail++
			result.Errors[categorizeError(res.Error)]++
		case "PANIC":
			result.Panic++
			result.Errors["PANIC: "+categorizeError(res.Error)]++
		case "SKIP":
			result.Skip++
		}
	}

	jsonData, _ := json.Marshal(result)
	fmt.Printf("SURVEY_RESULT:%s\n", jsonData)
}

type surveyResult struct {
	Status string
	Error  string
}

func runSurveyTestCaseWithTimeout(tc w3cTestCase, envMap map[string]*w3cEnvironment, baseDir string, timeout time.Duration) surveyResult {
	ch := make(chan surveyResult, 1)
	go func() {
		ch <- runSurveyTestCase(tc, envMap, baseDir)
	}()
	select {
	case res := <-ch:
		return res
	case <-time.After(timeout):
		return surveyResult{Status: "PANIC", Error: "timeout after " + timeout.String()}
	}
}

func runSurveyTestCase(tc w3cTestCase, envMap map[string]*w3cEnvironment, baseDir string) (result surveyResult) {
	defer func() {
		if r := recover(); r != nil {
			result = surveyResult{Status: "PANIC", Error: fmt.Sprintf("%v", r)}
		}
	}()

	acceptError := w3cAcceptsError(tc.Result)
	requireError := w3cRequiresError(tc.Result)

	sourceXML, err := w3cResolveSource(tc, envMap, baseDir)
	hasSource := err == nil
	if err != nil {
		sourceXML = "<empty/>"
	}

	sourceDoc, err := goxml.Parse(strings.NewReader(sourceXML))
	if err != nil {
		if acceptError {
			return surveyResult{Status: "PASS"}
		}
		return surveyResult{Status: "FAIL", Error: "source parse: " + err.Error()}
	}
	sourceDoc.DocumentURI = w3cSourceURI(tc, envMap, baseDir)

	var xsltPath string
	if len(tc.Test.Stylesheets) > 0 {
		xsltPath = filepath.Join(baseDir, tc.Test.Stylesheets[0].File)
	} else if tc.Environment.Ref != "" {
		if env, ok := envMap[tc.Environment.Ref]; ok && len(env.Stylesheets) > 0 {
			xsltPath = filepath.Join(baseDir, env.Stylesheets[0].File)
		}
	}
	if xsltPath == "" {
		return surveyResult{Status: "SKIP", Error: "no stylesheet"}
	}

	// Static parameters are needed for the compilation.
	var params map[string]goxpath.Sequence
	if len(tc.Test.Params) > 0 {
		params = make(map[string]goxpath.Sequence)
		for _, p := range tc.Test.Params {
			np := &goxpath.Parser{Ctx: goxpath.NewContext(sourceDoc)}
			seq, evalErr := np.Evaluate(p.Select)
			if evalErr != nil {
				return surveyResult{Status: "FAIL", Error: "param eval: " + evalErr.Error()}
			}
			params[p.Name] = seq
		}
	}
	ss, err := CompileFileWithOptions(xsltPath, CompileOptions{StaticParameters: params})
	if err != nil {
		if acceptError {
			return surveyResult{Status: "PASS"}
		}
		return surveyResult{Status: "FAIL", Error: "compile: " + err.Error()}
	}

	opts := TransformOptions{Parameters: params}
	if err := w3cInitialOptions(&opts, tc.Test, sourceDoc, hasSource, ss); err != nil {
		return surveyResult{Status: "FAIL", Error: "initial-mode: " + err.Error()}
	}

	resultDoc, err := TransformWithOptions(ss, sourceDoc, opts)
	if err != nil {
		if acceptError {
			return surveyResult{Status: "PASS"}
		}
		return surveyResult{Status: "FAIL", Error: "transform: " + err.Error()}
	}

	if requireError {
		return surveyResult{Status: "FAIL", Error: "expected error but succeeded"}
	}

	got := SerializeWithOutput(resultDoc.Document, resultDoc.Output)

	w3cMarkWhitespaceInsensitive(tc.Name, &tc.Result)
	ok, reason := surveyAssertResult(tc.Result, got, baseDir)
	if ok {
		return surveyResult{Status: "PASS"}
	}
	return surveyResult{Status: "FAIL", Error: reason}
}

func surveyAssertResult(result w3cResult, got string, baseDir string) (bool, string) {
	if len(result.AssertXML) > 0 {
		return surveyCheckAssertXML(result.AssertXML[0], got, baseDir)
	}

	if len(result.Assert) > 0 {
		return surveyCheckAssert(result.Assert[0], got)
	}

	if len(result.AssertStringValue) > 0 {
		return surveyCheckAssertStringValue(result.AssertStringValue[0], got)
	}

	if len(result.SerializationMatch) > 0 {
		return surveyCheckSerializationMatch(result.SerializationMatch[0], got)
	}

	if result.AllOf != nil && w3cAllOfHasAssertions(result.AllOf) {
		for _, ax := range result.AllOf.AssertXML {
			ok, reason := surveyCheckAssertXML(ax, got, baseDir)
			if !ok {
				return false, reason
			}
		}
		for _, a := range result.AllOf.Assert {
			ok, reason := surveyCheckAssert(a, got)
			if !ok {
				return false, reason
			}
		}
		for _, ao := range result.AllOf.AnyOf {
			ok, reason := surveyCheckAnyOf(ao, got, baseDir)
			if !ok {
				return false, reason
			}
		}
		for _, sv := range result.AllOf.AssertStringValue {
			ok, reason := surveyCheckAssertStringValue(sv, got)
			if !ok {
				return false, reason
			}
		}
		for _, sm := range result.AllOf.SerializationMatch {
			ok, reason := surveyCheckSerializationMatch(sm, got)
			if !ok {
				return false, reason
			}
		}
		return true, ""
	}

	if result.AnyOf != nil && w3cAnyOfHasAssertions(result.AnyOf) {
		return surveyCheckAnyOf(*result.AnyOf, got, baseDir)
	}

	return false, "unsupported assertion type"
}

func surveyCheckAssertStringValue(sv w3cAssertString, got string) (bool, string) {
	gotStr := w3cExtractStringValue(got)
	expected := sv.Value
	if sv.Normalize == "yes" {
		gotStr = strings.Join(strings.Fields(gotStr), " ")
		expected = strings.Join(strings.Fields(expected), " ")
	}
	if gotStr == expected {
		return true, ""
	}
	return false, "string value mismatch"
}

func surveyCheckSerializationMatch(sm w3cSerializationMatch, got string) (bool, string) {
	re, err := regexp.Compile(sm.Pattern)
	if err != nil {
		return false, "invalid regex: " + err.Error()
	}
	if re.MatchString(got) {
		return true, ""
	}
	return false, "serialization mismatch"
}

func surveyCheckAssertXML(ax w3cAssertXML, got string, baseDir string) (bool, string) {
	expected, err := w3cResolveAssertXML(ax, baseDir)
	if err != nil {
		return false, "resolve expected: " + err.Error()
	}
	if w3cXMLEqual(got, expected, ax) {
		return true, ""
	}
	return false, "xml mismatch"
}

func surveyCheckAssert(a w3cAssert, got string) (bool, string) {
	doc, err := goxml.Parse(strings.NewReader(w3cStripXMLDecl(got)))
	if err != nil {
		return false, "assert parse: " + err.Error()
	}
	np := &goxpath.Parser{Ctx: goxpath.NewContext(doc)}
	np.Ctx.SetContextSequence(goxpath.Sequence{doc})
	np.Ctx.Namespaces["j"] = "http://www.w3.org/2005/xpath-functions"
	np.SetVariable("result", goxpath.Sequence{doc})
	seq, err := np.Evaluate(a.XPath)
	if err != nil {
		return false, "assert eval: " + err.Error()
	}
	boolVal, err := goxpath.BooleanValue(seq)
	if err != nil {
		return false, "assert bool: " + err.Error()
	}
	if boolVal {
		return true, ""
	}
	return false, "assert false: " + a.XPath
}

func surveyCheckAnyOf(ao w3cAnyOf, got string, baseDir string) (bool, string) {
	for _, ax := range ao.AssertXML {
		expected, err := w3cResolveAssertXML(ax, baseDir)
		if err != nil {
			continue
		}
		if w3cXMLEqual(got, expected, ax) {
			return true, ""
		}
	}
	for _, a := range ao.Assert {
		doc, err := goxml.Parse(strings.NewReader(w3cStripXMLDecl(got)))
		if err != nil {
			continue
		}
		np := &goxpath.Parser{Ctx: goxpath.NewContext(doc)}
		np.Ctx.SetContextSequence(goxpath.Sequence{doc})
		np.Ctx.Namespaces["j"] = "http://www.w3.org/2005/xpath-functions"
		np.SetVariable("result", goxpath.Sequence{doc})
		seq, err := np.Evaluate(a.XPath)
		if err != nil {
			continue
		}
		boolVal, err := goxpath.BooleanValue(seq)
		if err != nil {
			continue
		}
		if boolVal {
			return true, ""
		}
	}
	for _, sv := range ao.AssertStringValue {
		gotStr := w3cExtractStringValue(got)
		expected := sv.Value
		if sv.Normalize == "yes" {
			gotStr = strings.Join(strings.Fields(gotStr), " ")
			expected = strings.Join(strings.Fields(expected), " ")
		}
		if gotStr == expected {
			return true, ""
		}
	}
	for _, sm := range ao.SerializationMatch {
		re, err := regexp.Compile(sm.Pattern)
		if err != nil {
			continue
		}
		if re.MatchString(got) {
			return true, ""
		}
	}
	if len(ao.Error) > 0 {
		return true, ""
	}
	return false, "any-of: no match"
}

func categorizeError(errMsg string) string {
	if strings.Contains(errMsg, "unsupported assertion") {
		return "unsupported assertion type"
	}
	if strings.Contains(errMsg, "expected error but succeeded") {
		return "expected error but succeeded"
	}
	if strings.Contains(errMsg, "no stylesheet") {
		return "no stylesheet"
	}
	if strings.Contains(errMsg, "timeout after") {
		return "timeout (infinite recursion/hang)"
	}

	if strings.HasPrefix(errMsg, "compile:") {
		msg := strings.TrimPrefix(errMsg, "compile: ")
		if strings.Contains(msg, "unsupported XSLT element") {
			if idx := strings.Index(msg, "unsupported XSLT element"); idx >= 0 {
				return "compile: " + msg[idx:]
			}
		}
		if strings.Contains(msg, "unknown instruction") {
			if idx := strings.Index(msg, "unknown instruction"); idx >= 0 {
				rest := msg[idx:]
				if nl := strings.Index(rest, "\n"); nl > 0 {
					rest = rest[:nl]
				}
				return "compile: " + rest
			}
		}
		if len(msg) > 100 {
			msg = msg[:100]
		}
		return "compile: " + msg
	}

	if strings.HasPrefix(errMsg, "transform:") {
		msg := strings.TrimPrefix(errMsg, "transform: ")
		if len(msg) > 100 {
			msg = msg[:100]
		}
		return "transform: " + msg
	}

	if strings.HasPrefix(errMsg, "source parse:") {
		return "source parse error"
	}
	if strings.HasPrefix(errMsg, "xml mismatch") {
		return "xml mismatch (wrong output)"
	}
	if strings.HasPrefix(errMsg, "assert false:") {
		return "assertion failed"
	}
	if strings.HasPrefix(errMsg, "assert eval:") || strings.HasPrefix(errMsg, "assert parse:") {
		return "assertion evaluation error"
	}
	if strings.HasPrefix(errMsg, "any-of:") {
		return "any-of: no match"
	}
	if strings.HasPrefix(errMsg, "param eval:") {
		return "parameter evaluation error"
	}

	if len(errMsg) > 100 {
		errMsg = errMsg[:100]
	}
	return errMsg
}
