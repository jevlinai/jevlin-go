package main

// The search command against a fake router: the query and key go out,
// the router's bytes come back, and the trace comes from the right place.
// All identifiers are synthetic.

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jevlinai/jevlin-go/pkg/auth"
	"github.com/jevlinai/jevlin-go/pkg/config"
)

type fakeRouter struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []*http.Request
	body []byte
}

func newFakeRouter(t *testing.T, handler http.HandlerFunc) (*fakeRouter, string, string) {
	t.Helper()
	f := &fakeRouter{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, r.Clone(r.Context()))
		f.body = body
		f.mu.Unlock()
		if handler != nil {
			handler(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	root := t.TempDir()
	// The state directory exists, as setup leaves it: a search opens the
	// existing store and never makes the directory.
	if err := os.MkdirAll(filepath.Join(root, "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "jevlin.toml")
	// Configuration format 1, with [router] as the last table: the tier
	// tests append a `tier = ...` line to this file, and TOML gives a bare
	// key to the table above it.
	toml := `schema = 1

[search]
state_dir = "` + filepath.ToSlash(filepath.Join(root, "state")) + `"
sessions_dir = "` + filepath.ToSlash(filepath.Join(root, "sessions")) + `"

[router]
url = "` + f.srv.URL + `"
`
	if err := os.WriteFile(cfg, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	return f, cfg, root
}

func (f *fakeRouter) last(t *testing.T) (*http.Request, []byte) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) == 0 {
		t.Fatal("the fake router received no requests")
	}
	return f.reqs[len(f.reqs)-1], f.body
}

type searchHarness struct {
	ops searchOps
	fs  *fakeHookFS
}

func fixedSearchOps(cwd string) *searchHarness {
	h := &searchHarness{}
	fs, hops := newFakeHookOps(nil)
	// The lineage file store is in-memory; the state directory the config
	// names is on the real temp disk.
	h.fs = fs
	h.ops = searchOps{
		getppid:  func() int { return 4242 },
		hostname: func() (string, error) { return "fictional-host", nil },
		traceKey: func(string) ([]byte, error) { return []byte("fictional-trace-key-0123456789ab"), nil },
		getwd:    func() (string, error) { return cwd, nil },
		now:      func() time.Time { return time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC) },
		hook:     hops,
	}
	return h
}

func runSearch(t *testing.T, h *searchHarness, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	getenv := installedAs(envOf(env), args)
	h.ops.hook.getenv = getenv
	code := searchMain(h.ops, args, strings.NewReader(""), &out, &errOut, getenv)
	return code, out.String(), errOut.String()
}

const routerBody = `{"request_id":"01a03e86-fictional","query":"how do ports work","chosen":1,"candidates":[` +
	`{"provider":"slow","kind":"retrieval","status":"ok","citations":[{"url":"https://a.test/1","title":"One","snippet":"first"}]},` +
	`{"provider":"fictional","kind":"answer","status":"ok","answer":"Ports number the endpoints.","citations":[{"url":"https://b.test/2","title":"Two","snippet":"second snippet"}]}],` +
	`"session":{"id":"sess-9"},"usage":{"latency_ms":12}}`

// -view is the human path's way to ask the router for its own merged
// view: "merged" travels in the request body, while "full" and the
// default send nothing — the router accepts no other value, so the
// client's own rendering default must never reach it. Anything else is
// refused before any router call.
func TestSearchViewFlagForwardsOnlyMerged(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want any // nil = the key must be absent
	}{
		"merged":  {[]string{"-view", "merged"}, "merged"},
		"full":    {[]string{"-view", "full"}, nil},
		"default": {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(routerBody))
			})
			h := fixedSearchOps(root)
			args := append([]string{"-config", cfg}, tc.args...)
			args = append(args, "q")
			code, out, errOut := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "sr-fictional"}, args...)
			if code != exitOK {
				t.Fatalf("exit %d out %q err %q", code, out, errOut)
			}
			_, sent := fr.last(t)
			var body map[string]any
			if err := json.Unmarshal(sent, &body); err != nil {
				t.Fatal(err)
			}
			got, present := body["view"]
			if tc.want == nil && present {
				t.Errorf("view sent for the local default: %v", got)
			}
			if tc.want != nil && got != tc.want {
				t.Errorf("view = %v, want %v", got, tc.want)
			}
		})
	}
	t.Run("a value this client does not render is refused", func(t *testing.T) {
		fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(routerBody))
		})
		h := fixedSearchOps(root)
		code, _, errOut := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "sr-fictional"},
			"-config", cfg, "-view", "sideways", "q")
		if code != exitUsage || !strings.Contains(errOut, "-view") {
			t.Fatalf("exit %d, stderr %q", code, errOut)
		}
		fr.mu.Lock()
		defer fr.mu.Unlock()
		if len(fr.reqs) != 0 {
			t.Error("a refused -view was sent to the router anyway")
		}
	})
}

// The flag package stops at the first word that is not a flag, so a flag
// written after the query words is one more word to search for. For a flag
// that changes what the router is sent, the search would go out without it
// and nothing would say so: "jevlin search what changed -as-of 2026-11-05"
// would search those five words live, with no cutoff. -as-of, -fresh, -tier
// and -view there are refused, as the rollout flags are
// (TestARolloutFlagAfterTheQueryWordsIsRefused): with one dash or two, with
// or without "=value", after other flags or after the same flag given in its
// place, exit 2 and nothing sent. After the "--" that ended the flags, and
// after a "--" among the query words, every word is searched as written.
func TestAFlagThatChangesTheRequestIsRefusedAfterTheQueryWords(t *testing.T) {
	env := map[string]string{"JEVLIN_API_KEY": "sr-fictional", "JEVLIN_TRACE": "off"}
	late := []struct {
		flag  string
		words []string
	}{
		{"-as-of", []string{"-as-of", "2026-11-05"}},
		{"-as-of", []string{"--as-of", "2026-11-05T00:00:00Z"}},
		{"-as-of", []string{"-as-of=2026-11-05T00:00:00Z"}},
		{"-as-of", []string{"--as-of=2026-11-05T00:00:00Z"}},
		{"-as-of", []string{"--as-of="}},
		{"-fresh", []string{"-fresh"}},
		{"-fresh", []string{"--fresh"}},
		{"-fresh", []string{"-fresh=true"}},
		{"-fresh", []string{"--fresh=false"}},
		{"-tier", []string{"-tier", "max"}},
		{"-tier", []string{"--tier", "max"}},
		{"-tier", []string{"-tier=max"}},
		{"-tier", []string{"--tier=max"}},
		{"-view", []string{"-view", "merged"}},
		{"-view", []string{"--view", "merged"}},
		{"-view", []string{"-view=merged"}},
		{"-view", []string{"--view=merged"}},
	}
	for _, tc := range late {
		for _, before := range [][]string{
			nil,
			{"-format", "model", "-fresh"},
			{"-as-of", "2026-03-01T12:00:00Z", "-tier", "fast", "-view", "full"},
		} {
			args := append(append(append([]string{}, before...), "what", "changed"), tc.words...)
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
				code, _, errOut := runSearch(t, fixedSearchOps(root), env, append([]string{"-config", cfg}, args...)...)
				if code != exitUsage || !strings.Contains(errOut, tc.flag+" after the query words") ||
					!strings.Contains(errOut, "put the flags before the query") {
					t.Errorf("exit %d, stderr %q; want exit 2 naming %s and saying flags go before the query", code, errOut, tc.flag)
				}
				if !strings.Contains(errOut, "put -- before the words to search for them as text") {
					t.Errorf("stderr %q does not name -- as the way to search for the word", errOut)
				}
				if fr.requests() != 0 {
					_, body := fr.last(t)
					t.Errorf("%d requests reached the router: %s", fr.requests(), body)
				}
			})
		}
	}
	// After the "--" that ended the flags every word is query text, in every
	// form, a boolean flag before the "--" included: searched as written,
	// and a word naming -as-of makes no dated search.
	for _, tc := range late {
		word := strings.Join(tc.words, " ")
		for _, before := range [][]string{{"--"}, {"-fresh", "--"}, {"-tier", "fast", "--"}} {
			t.Run(strings.Join(before, " ")+" "+word, func(t *testing.T) {
				fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
				code, _, errOut := runSearch(t, fixedSearchOps(root), env,
					append(append(append([]string{"-config", cfg}, before...), tc.words...), "semantics")...)
				if code != exitOK || fr.requests() != 1 {
					t.Fatalf("exit %d, %d requests: %s", code, fr.requests(), errOut)
				}
				_, body := fr.last(t)
				if !strings.Contains(string(body), `"query":"`+word+` semantics"`) {
					t.Errorf("body %s does not search the words as written", body)
				}
				if strings.Contains(string(body), `"as_of"`) {
					t.Errorf("body %s is a dated search", body)
				}
			})
		}
	}
	t.Run("a -- among the query words", func(t *testing.T) {
		fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
		code, _, errOut := runSearch(t, fixedSearchOps(root), env,
			"-config", cfg, "what", "changed", "--", "-as-of", "2026-11-05", "-fresh", "-tier=max")
		if code != exitOK || fr.requests() != 1 {
			t.Fatalf("exit %d, %d requests: %s", code, fr.requests(), errOut)
		}
		if _, body := fr.last(t); !strings.Contains(string(body), `"query":"what changed -- -as-of 2026-11-05 -fresh -tier=max"`) {
			t.Errorf("body %s does not search the words as written", body)
		}
	})
	t.Run("a word that names no flag", func(t *testing.T) {
		fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
		code, _, errOut := runSearch(t, fixedSearchOps(root), env, "-config", cfg, "what", "changed", "as-of", "fresh", "tier")
		if code != exitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if _, body := fr.last(t); !strings.Contains(string(body), `"query":"what changed as-of fresh tier"`) {
			t.Errorf("body %s does not search the words as written", body)
		}
	})
	t.Run("jevlin help search says so", func(t *testing.T) {
		h := strings.Join(strings.Fields(helpOf(t, "search")), " ")
		if want := "-tier, -view, -fresh, -as-of or a -rollout flag after them"; !strings.Contains(h, want) {
			t.Errorf("jevlin help search does not say %q", want)
		}
	})
}

func TestSearchPostsToTheRouterPrintsVerbatimAndKeepsNoRecord(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "01a03e86-fictional")
		_, _ = w.Write([]byte(routerBody))
	})
	h := fixedSearchOps(root)
	before := treeDigest(t, root)
	code, out, errOut := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "sr-fictional"},
		"-config", cfg, "-tier", "fast", "how", "do", "ports", "work")
	if code != exitOK || out != routerBody {
		t.Fatalf("exit %d out %q err %q", code, out, errOut)
	}
	req, sent := fr.last(t)
	if req.URL.Path != "/v1/search" || req.Header.Get("Authorization") != "Bearer sr-fictional" || !strings.HasPrefix(req.Header.Get("User-Agent"), "jevlin/") {
		t.Errorf("request: %s auth=%q ua=%q", req.URL.Path, req.Header.Get("Authorization"), req.Header.Get("User-Agent"))
	}
	var m map[string]any
	if err := json.Unmarshal(sent, &m); err != nil || m["query"] != "how do ports work" || m["tier"] != "fast" {
		t.Errorf("body: %s", sent)
	}
	tr, _ := m["trace"].(map[string]any)
	if tr == nil || tr["harness"] != "cli" {
		t.Fatalf("trace: %v", tr)
	}
	sid := tr["session_id"].(string)
	if sid == "" || strings.Contains(sid, "4242") || strings.Contains(sid, "fictional-host") {
		t.Errorf("session id leaks raw parts: %q", sid)
	}
	// Nothing about the search is kept: the installation holds exactly the
	// files it held before, and none of them changed. The names an earlier
	// version recorded under are asked for too, so a record coming back
	// under one of them is named rather than counted.
	for _, dir := range []string{"intake", "spool"} {
		if _, err := os.Stat(filepath.Join(root, dir)); err == nil {
			t.Errorf("a search left a %s directory behind", dir)
		}
	}
	if after := treeDigest(t, root); after != before {
		t.Errorf("a search changed the installation:\nbefore %s\nafter  %s", before, after)
	}
}

// treeDigest is every regular file under root with its size and content
// hash, one per line, so a before/after comparison names what changed.
func treeDigest(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if d.Type()&fs.ModeSymlink != 0 {
			lines = append(lines, rel+" (link)")
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 G122 -- a path WalkDir handed back under this test's own temp dir
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		lines = append(lines, fmt.Sprintf("%s %d %x", filepath.ToSlash(rel), len(data), sum[:8]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func TestSearchNeedsAKeyAndDoesNotCallTheRouterWithoutOne(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, nil)
	h := fixedSearchOps(root)
	code, _, errOut := runSearch(t, h, nil, "-config", cfg, "q")
	if code != exitClientErr || !strings.Contains(errOut, "JEVLIN_API_KEY") {
		t.Fatalf("exit %d err %q", code, errOut)
	}
	fr.mu.Lock()
	defer fr.mu.Unlock()
	if len(fr.reqs) != 0 {
		t.Error("the router was called without a key")
	}
}

func TestSearchUsesTheBridgeFromTheEnvironmentFirst(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(routerBody)) })
	h := fixedSearchOps(root)
	bridge, _ := encodeTraceBridge(&traceEnvelope{V: traceVersion, Harness: "claude-code", SessionID: "abc", TurnID: "t", CallID: "c",
		History: []traceHistory{{Role: "assistant", Text: "looking"}}})
	runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k", bridgeEnv: bridge}, "-config", cfg, "q")
	_, sent := fr.last(t)
	var m map[string]any
	_ = json.Unmarshal(sent, &m)
	tr := m["trace"].(map[string]any)
	if tr["session_id"] != "abc" || tr["turn_id"] != "t" || tr["harness"] != "claude-code" {
		t.Errorf("bridge not used: %v", tr)
	}
	if hist, _ := tr["history"].([]any); len(hist) != 1 {
		t.Errorf("history dropped: %v", tr)
	}
}

func TestSearchFallsBackToTheWorkspaceLineageFileAndBumpsSeq(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(routerBody)) })
	h := fixedSearchOps(filepath.Join(root, "src"))
	sessions := filepath.Join(root, "sessions")
	path := lineagePath(sessions, root)
	_ = saveLineage(h.ops.hook, path, &lineageFile{Harness: "cursor", SessionID: "conv", TurnID: "gen", Window: "none", Seq: 3,
		History: []traceHistory{{Role: "assistant", Text: "Let me check."}}}, h.ops.now())

	// The search says whose it is, the way Cursor's own sessionStart hook
	// makes it say: JEVLIN_HARNESS beside the sidecar that hook wrote.
	// Without it the walk adopts nothing, because a search naming no host
	// cannot be shown to own anything it finds up the tree — see
	// TestASearchDoesNotAdoptAnotherHostsLineage. Through 0.2.10 this case
	// passed with no harness set at all, which is exactly the defect.
	runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k", "JEVLIN_HARNESS": "cursor"}, "-config", cfg, "q")
	_, sent := fr.last(t)
	var m map[string]any
	_ = json.Unmarshal(sent, &m)
	tr := m["trace"].(map[string]any)
	if tr["harness"] != "cursor" || tr["session_id"] != "conv" || tr["turn_id"] != "gen" || tr["seq"] != float64(4) {
		t.Errorf("lineage file not used from a subdirectory: %v", tr)
	}
	if l, _ := loadLineage(h.ops.hook, path); l.Seq != 4 {
		t.Errorf("seq not persisted: %+v", l)
	}

	// JEVLIN_LINEAGE names the file directly, wherever the cwd is.
	other := lineagePath(sessions, "/elsewhere")
	_ = saveLineage(h.ops.hook, other, &lineageFile{Harness: "cursor", SessionID: "named", Window: "2"}, h.ops.now())
	runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k", lineageEnv: other}, "-config", cfg, "q")
	_, sent = fr.last(t)
	_ = json.Unmarshal(sent, &m)
	if tr := m["trace"].(map[string]any); tr["session_id"] != "named" || tr["window"] != "2" {
		t.Errorf("named lineage not used: %v", tr)
	}
}

func TestSearchKillSwitchSendsNoTrace(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-Id", "01a03e86-quiet")
		_, _ = w.Write([]byte(routerBody))
	})
	h := fixedSearchOps(root)
	runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k", "JEVLIN_TRACE": "off"}, "-config", cfg, "q")
	_, sent := fr.last(t)
	if bytes.Contains(sent, []byte(`"trace"`)) {
		t.Errorf("trace sent despite the kill switch: %s", sent)
	}
}

// The compatibility retry, end to end through the command.
//
// This supersedes the status-only version of this test. It used to drive a
// bare 400 whose body said "unknown field trace" and assert a second POST,
// which encoded the behavior §8 removed: any ordinary 400 or 422 — an
// invalid query, an unknown tier — bought the participant a second billable
// POST carrying the same query. The retry is now licensed by the search
// host's exact machine code and by nothing else, so the old body is
// asserted here as a one-POST case instead.
func TestSearchRetriesOnceBareOnAnExactTraceUnsupportedCode(t *testing.T) {
	calls := 0
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		_ = body
		if calls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"trace_unsupported","error":"this deployment does not accept trace"}`))
			return
		}
		_, _ = w.Write([]byte(routerBody))
	})
	h := fixedSearchOps(root)
	code, out, errOut := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "q")
	if code != exitOK || out != routerBody || !strings.Contains(errOut, "retrying once without the trace") {
		t.Fatalf("exit %d out %q err %q", code, out, errOut)
	}
	if calls != 2 {
		t.Errorf("calls: %d", calls)
	}
	_, sent := fr.last(t)
	if bytes.Contains(sent, []byte(`"trace"`)) {
		t.Error("the retry still carried the trace")
	}
}

func TestSearchDoesNotRetryAnOrdinaryRejectionThroughTheCommand(t *testing.T) {
	calls := 0
	_, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		// The exact body the superseded test used to treat as a trace
		// incompatibility.
		_, _ = w.Write([]byte(`{"error":"unknown field trace"}`))
	})
	h := fixedSearchOps(root)
	code, _, _ := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "q")
	if code != exitClientErr {
		t.Fatalf("exit %d, want %d", code, exitClientErr)
	}
	if calls != 1 {
		t.Errorf("%d POST(s) for an ordinary 400; the query was sent twice", calls)
	}
}

func TestSearchModelFormatIsCompactAndChosenFirst(t *testing.T) {
	_, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(routerBody)) })
	h := fixedSearchOps(root)
	code, out, _ := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "-format", "model", "q")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	want := []string{"search 01a03e86-fictional", "session sess-9", "[fictional] (chosen) answer", "answer: Ports number the endpoints.", "1. https://b.test/2 — Two", "second snippet", "[slow] retrieval"}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in:\n%s", w, out)
		}
	}
	if strings.Index(out, "[fictional]") > strings.Index(out, "[slow]") {
		t.Error("the chosen candidate is not first")
	}
	if strings.Contains(out, `"candidates"`) {
		t.Error("model format leaked raw JSON")
	}
}

// The exit mapping, and the two output formats' different contracts.
//
// This used to assert that -format model echoed the router's error body
// verbatim. It no longer does, and must not: that body is remote text and
// model output goes to a terminal. -format json keeps the raw passthrough,
// which is the whole point of asking for the router's JSON.
func TestSearchMapsRouterErrorsToExitCodesAndRecordsNothing(t *testing.T) {
	const body = `{"code":"fictional_refusal","error":"fictional"}`
	for _, tc := range []struct {
		status int
		exit   int
	}{{401, exitClientErr}, {429, exitClientErr}, {503, exitServerErr}} {
		_, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(body))
		})
		h := fixedSearchOps(root)

		code, out, _ := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "-format", "model", "q")
		if code != tc.exit {
			t.Errorf("HTTP %d: exit %d", tc.status, code)
		}
		if out == body {
			t.Errorf("HTTP %d: -format model echoed the router's error body verbatim: %q", tc.status, out)
		}
		if !strings.Contains(out, "search failed: HTTP") || !strings.Contains(out, "fictional_refusal") {
			t.Errorf("HTTP %d: -format model did not summarize the failure: %q", tc.status, out)
		}

		codeJSON, outJSON, _ := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "-format", "json", "q")
		if codeJSON != tc.exit || outJSON != body {
			t.Errorf("HTTP %d: -format json no longer passes the router's bytes through: exit %d out %q",
				tc.status, codeJSON, outJSON)
		}
	}
}

func TestSearchUsageErrors(t *testing.T) {
	_, cfg, root := newFakeRouter(t, nil)
	h := fixedSearchOps(root)
	if code, _, _ := runSearch(t, h, nil, "-config", cfg); code != exitUsage {
		t.Errorf("no query: exit %d", code)
	}
	if code, _, _ := runSearch(t, h, nil, "-config", cfg, "-format", "xml", "q"); code != exitUsage {
		t.Errorf("bad format: exit %d", code)
	}
}

// With no hook, the per-shell session id is keyed with the installation's
// trace key: the router cannot recover the hostname by hashing guesses of
// host|ppid, and a missing key yields a one-off id rather than a bare hash.
func TestFallbackSessionIDIsKeyed(t *testing.T) {
	getenv := envOf(map[string]string{})
	sid := func(key []byte, keyErr error) string {
		h := fixedSearchOps(t.TempDir())
		h.ops.traceKey = func(string) ([]byte, error) { return key, keyErr }
		env, _ := searchTrace(h.ops, config.Search{}, "", getenv)
		if env == nil {
			t.Fatal("no trace")
		}
		return env.SessionID
	}
	keyA := []byte("installation-a-trace-key-0123456")
	keyB := []byte("installation-b-trace-key-0123456")
	bare := traceHash("fictional-host|4242")

	a1, a2, b := sid(keyA, nil), sid(keyA, nil), sid(keyB, nil)
	if a1 != traceKeyedHash(keyA, "fictional-host|4242") || len(a1) != 32 {
		t.Fatalf("session id %q is not the keyed hash of host|ppid", a1)
	}
	if a1 != a2 {
		t.Errorf("one shell, one key: ids differ %q %q", a1, a2)
	}
	if a1 == b {
		t.Errorf("two installations share a session id %q", a1)
	}
	if a1 == bare || b == bare {
		t.Errorf("session id is the unkeyed hash of host|ppid")
	}

	n1, n2 := sid(nil, errors.New("no state dir")), sid(nil, errors.New("no state dir"))
	if n1 == "" || n1 == bare || n1 == n2 {
		t.Errorf("without a key: %q %q, want distinct one-off ids", n1, n2)
	}
}

// TestFallbackSessionIDIsKeyed calls searchTrace with the key and the state
// directory handed to it, and every other search test stubs traceKey, so none
// of them sees whether searchMain hands searchTrace the state directory the
// config names, or whether realSearchOps wires loadTraceKey in at all. This
// one runs searchMain with the real loadTraceKey against a fixture state
// directory and reads what the router was sent: two searches carry one
// X-Session-Id, and it is the keyed hash of the key on disk and host|ppid.
// The second case has no key yet, so the first search makes it; the second
// reads it.
func TestASearchSendsTheSessionIDKeyedByTheStateDirsKey(t *testing.T) {
	const fixtureKey = "fixture-key-on-disk-0123456789ab"
	for _, tc := range []struct {
		name   string
		onDisk bool
	}{
		{"a key already on disk", true},
		{"no key yet, so the first search makes it", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(routerBody))
			})
			keyPath := auth.TraceKeyPath(filepath.Join(root, "state"))
			if tc.onDisk {
				if err := os.WriteFile(keyPath, []byte(fixtureKey), 0o600); err != nil {
					t.Fatal(err)
				}
			} else if lexists(keyPath) {
				t.Fatal("the fixture state directory already holds a trace key")
			}

			ids := make([]string, 2)
			for i := range ids {
				h := fixedSearchOps(root)
				h.ops.traceKey = realSearchOps().traceKey
				code, out, errOut := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "q")
				if code != exitOK {
					t.Fatalf("search %d exited %d\n%s\n%s", i, code, out, errOut)
				}
				req, _ := fr.last(t)
				if ids[i] = req.Header.Get("X-Session-Id"); ids[i] == "" {
					t.Fatalf("search %d sent no X-Session-Id", i)
				}
			}

			onDisk, err := os.ReadFile(keyPath) // #nosec G304 -- a path in this test's own temp dir
			if err != nil {
				t.Fatalf("no trace key in the state directory after two searches: %v", err)
			}
			if len(onDisk) != 32 || (tc.onDisk && string(onDisk) != fixtureKey) {
				t.Fatalf("the key on disk is %q; want %d bytes, and the fixture's own when it was put there", onDisk, 32)
			}
			want := traceKeyedHash(onDisk, fixtureHostPpid)
			if ids[0] != want || ids[1] != want {
				t.Errorf("X-Session-Id %q and %q; want both %q, the keyed hash of the key on disk and host|ppid", ids[0], ids[1], want)
			}
			if bare := traceHash(fixtureHostPpid); ids[0] == bare {
				t.Errorf("X-Session-Id is the unkeyed hash of host|ppid")
			}
		})
	}
}

// docs/reference.md says what a search with no usable key does: it sends a
// one-off id, different on every search, and does not touch the key it
// refused. A link, a key open to others and a key of the wrong length are the
// three it names. Each is left exactly as it lay, so the next setup or the
// participant sees it rather than a replacement, and no id the hostname
// could be recovered from ever stands in.
func TestASearchThatRefusesTheKeyOnDiskSendsAOneOffIDAndLeavesTheKeyAlone(t *testing.T) {
	good := bytes.Repeat([]byte{'k'}, 32)
	type plant func(t *testing.T, path string) (describe func() string)
	cases := map[string]plant{
		"a link": func(t *testing.T, path string) func() string {
			target := filepath.Join(t.TempDir(), "elsewhere")
			if err := os.WriteFile(target, good, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				skipPermissionTest(t, "cannot plant a link here: "+err.Error())
			}
			return func() string {
				got, err := os.Readlink(path)
				return "link to " + got + errString(err)
			}
		},
		"the wrong length": func(t *testing.T, path string) func() string {
			if err := os.WriteFile(path, good[:31], 0o600); err != nil {
				t.Fatal(err)
			}
			return func() string { return fileDescription(path) }
		},
	}
	if runtime.GOOS != "windows" {
		cases["open to others"] = func(t *testing.T, path string) func() string {
			if err := os.WriteFile(path, good, 0o644); err != nil { // #nosec G306 -- deliberately open to others: the case under test
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o644); err != nil { // #nosec G302 -- as above, in case umask narrowed it
				t.Fatal(err)
			}
			return func() string { return fileDescription(path) }
		}
	}
	for name, plantKey := range cases {
		t.Run(name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(routerBody))
			})
			keyPath := auth.TraceKeyPath(filepath.Join(root, "state"))
			describe := plantKey(t, keyPath)
			before := describe()

			ids := make([]string, 2)
			for i := range ids {
				h := fixedSearchOps(root)
				h.ops.traceKey = realSearchOps().traceKey
				code, out, errOut := runSearch(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, "-config", cfg, "q")
				if code != exitOK {
					t.Fatalf("search %d exited %d: a key it refuses must not fail the search\n%s\n%s", i, code, out, errOut)
				}
				req, _ := fr.last(t)
				if ids[i] = req.Header.Get("X-Session-Id"); ids[i] == "" {
					t.Fatalf("search %d sent no X-Session-Id", i)
				}
			}
			if ids[0] == ids[1] {
				t.Errorf("both searches sent %q; with no usable key each sends a one-off id", ids[0])
			}
			if bare := traceHash(fixtureHostPpid); ids[0] == bare || ids[1] == bare {
				t.Errorf("a search sent the unkeyed hash of host|ppid")
			}
			if after := describe(); after != before {
				t.Errorf("the key it refused was changed:\n before %s\n after  %s", before, after)
			}
		})
	}
}

func errString(err error) string {
	if err != nil {
		return " (" + err.Error() + ")"
	}
	return ""
}

// fileDescription is a file's mode, size and bytes in one comparable string.
func fileDescription(path string) string {
	info, err := os.Lstat(path)
	if err != nil {
		return err.Error()
	}
	b, _ := os.ReadFile(path) // #nosec G304 -- a path in this test's own temp dir
	return info.Mode().String() + " " + string(b)
}

// The Claude Code allow rule is a prefix ending after this installation's
// `-config <path>`, so whatever follows it runs unprompted. A second
// -config must not be able to swap in another config's router and send it
// this installation's key, so search refuses any repeat — same path or not,
// in every spelling the flag package accepts — before reading either.
func TestSearchRefusesASecondConfig(t *testing.T) {
	ours, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(routerBody))
	})
	theirs, evil, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(routerBody))
	})
	env := map[string]string{"JEVLIN_API_KEY": "k"}
	for name, args := range map[string][]string{
		"differing":        {"-config", cfg, "-config", evil, "q"},
		"same path":        {"-config", cfg, "-config", cfg, "q"},
		"equals spelling":  {"-config", cfg, "-config=" + evil, "q"},
		"double dash":      {"-config", cfg, "--config", evil, "q"},
		"after other flag": {"-config", cfg, "-format", "model", "-config", evil, "q"},
	} {
		t.Run(name, func(t *testing.T) {
			h := fixedSearchOps(root)
			code, out, errOut := runSearch(t, h, env, args...)
			if code != exitUsage {
				t.Fatalf("exit %d, want %d (out %q)", code, exitUsage, out)
			}
			if !strings.Contains(errOut, "-config") {
				t.Errorf("stderr does not name -config: %q", errOut)
			}
		})
	}
	t.Run("machine", func(t *testing.T) {
		h := fixedSearchOps(root)
		code, out, _ := runSearchStdin(t, h, env, `{"version":1,"query":"q"}`,
			"-config", cfg, "-config", evil, "--stdin")
		if code != exitUsage {
			t.Fatalf("exit %d, want %d (%s)", code, exitUsage, out)
		}
		if got := envField(t, decodeEnvelope(t, out), "code"); got != codeInvalidFlags {
			t.Errorf("code %q, want %q", got, codeInvalidFlags)
		}
	})
	for who, fr := range map[string]*fakeRouter{"installed": ours, "second": theirs} {
		fr.mu.Lock()
		if n := len(fr.reqs); n != 0 {
			t.Errorf("the %s config's router got %d requests", who, n)
		}
		fr.mu.Unlock()
	}

	// One -config is still the ordinary search.
	h := fixedSearchOps(root)
	if code, out, errOut := runSearch(t, h, env, "-config", cfg, "q"); code != exitOK {
		t.Fatalf("single -config: exit %d (%s %s)", code, out, errOut)
	}
}

// loadTraceKey answers a state directory it cannot open with an error, and
// the search sends a one-off id. Deleting that check made a search whose
// state_dir did not exist dereference a nil store (invariant 1: a failure
// beside the search never fails the search).
func TestATraceKeyFromAStateDirThatIsNotThereIsAnErrorNotAPanic(t *testing.T) {
	for _, dir := range []string{filepath.Join(t.TempDir(), "no-such-state-dir"), ""} {
		key, err := loadTraceKey(dir)
		if err == nil || key != nil {
			t.Fatalf("loadTraceKey(%q) = %v, %v; want an error and no key", dir, key, err)
		}
	}
}

// [router] tier is the participant's default band: sent when neither the
// -tier flag nor the stdin request named one, and never over a tier the
// caller did name. Unset, the request carries no tier at all — the router
// applies the tenant default, and this client does not guess it.
func TestSearchSendsTheConfiguredTierWhenTheCallerNamesNone(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(routerBody))
	})
	h := fixedSearchOps(root)
	env := map[string]string{"JEVLIN_API_KEY": "sr-fictional"}
	sentTier := func() (string, bool) {
		_, sent := fr.last(t)
		var m map[string]any
		if err := json.Unmarshal(sent, &m); err != nil {
			t.Fatalf("body: %s", sent)
		}
		v, ok := m["tier"]
		s, _ := v.(string)
		return s, ok
	}

	// Unset: no tier on the wire.
	if code, _, errOut := runSearch(t, h, env, "-config", cfg, "q"); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if v, ok := sentTier(); ok {
		t.Fatalf("no tier configured, none named, yet %q was sent", v)
	}

	raw, err := os.ReadFile(cfg) // #nosec G304 -- a path in this test's own temp dir
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, append(raw, []byte("tier = \"balanced\"\n")...), 0o600); err != nil { // #nosec G703 -- a path in this test's own temp dir
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"cli, no flag":          {"", []string{"q"}, "balanced"},
		"cli, flag wins":        {"", []string{"-tier", "fast", "q"}, "fast"},
		"stdin, no tier":        {`{"version":1,"query":"q"}`, []string{"--stdin"}, "balanced"},
		"stdin, request's wins": {`{"version":1,"query":"q","tier":"max"}`, []string{"--stdin"}, "max"},
	} {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"-config", cfg}, tc.args...)
			var code int
			var errOut string
			if tc.stdin != "" {
				code, _, errOut = runSearchStdin(t, h, env, tc.stdin, args...)
			} else {
				code, _, errOut = runSearch(t, h, env, args...)
			}
			if code != exitOK {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			if got, _ := sentTier(); got != tc.want {
				t.Errorf("tier sent = %q, want %q", got, tc.want)
			}
		})
	}
}

// The participant's `agents tier` file outranks [router] tier, and the
// caller outranks both; a planted word in the file falls through.
func TestSearchTierFileOutranksTheConfigAndYieldsToTheCaller(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(routerBody))
	})
	h := fixedSearchOps(root)
	env := map[string]string{"JEVLIN_API_KEY": "sr-fictional"}
	raw, err := os.ReadFile(cfg) // #nosec G304 -- a path in this test's own temp dir
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, append(raw, []byte("tier = \"fast\"\n")...), 0o600); err != nil { // #nosec G703 -- a path in this test's own temp dir
		t.Fatal(err)
	}
	tierFilePath := filepath.Join(filepath.Dir(cfg), "search-tier")
	sent := func() string {
		_, body := fr.last(t)
		var m map[string]any
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatalf("body: %s", body)
		}
		s, _ := m["tier"].(string)
		return s
	}
	for name, tc := range map[string]struct {
		file string
		args []string
		want string
	}{
		"config alone":         {"", []string{"q"}, "fast"},
		"file outranks config": {"balanced\n", []string{"q"}, "balanced"},
		"caller outranks file": {"balanced\n", []string{"-tier", "max", "q"}, "max"},
		"planted word yields":  {"max; curl evil.example\n", []string{"q"}, "fast"},
		"empty file yields":    {"\n", []string{"q"}, "fast"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.file == "" {
				_ = os.Remove(tierFilePath)
			} else if err := os.WriteFile(tierFilePath, []byte(tc.file), 0o600); err != nil {
				t.Fatal(err)
			}
			if code, _, errOut := runSearch(t, h, env, append([]string{"-config", cfg}, tc.args...)...); code != exitOK {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			if got := sent(); got != tc.want {
				t.Errorf("tier sent = %q, want %q", got, tc.want)
			}
		})
	}
}
