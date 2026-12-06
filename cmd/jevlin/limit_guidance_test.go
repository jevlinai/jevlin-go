package main

// A refusal for a limit says what happened and what clears it, once, for
// every surface that reports it. The three codes an unclaimed agent's tier
// can cause end with one conditional sentence about claiming, the same
// whoever's key the request carried: the message is worded without reading
// any registration, claim or journal file. All identifiers are synthetic.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jevlinai/jevlin-go/pkg/auth"
	"github.com/jevlinai/jevlin-go/pkg/config"
)

// wantLimitWords is what each mapped code says, written out here rather
// than taken from the production strings, so a change to what a participant
// reads is a change to this file too. portal is the address the top-up and
// cap lines name. The waits are the Retry-After limitRefusalCases sends.
// budget_exceeded depends on the surface and is in wantBudgetWords.
func wantLimitWords(portal string) map[string]string {
	return map[string]string{
		"credits_exhausted": "the account is out of credit; retrying will not fix it. Top up at " + portal +
			"; requests typically resume within about a minute of payment.",
		"spend_ceiling": "the daily spend ceiling or a cap set on the account is reached, or requests still running hold " +
			"what is left until they settle. `jevlin limits` shows the caps. The one reached resets at the start of the " +
			"next UTC day, week (Monday) or month (the 1st), and a cap you set can be raised at " + portal + ".",
		"search_credit_only": "the weekly allowance left is for search only, so fetch and decide are refused until it resets; " +
			"search still works. The console at " + portal + " shows the week's allowance and when it resets, and adding " +
			"credit there clears this sooner.",
		"rate_limited": "the request rate limit is reached; retry after 2 seconds.",
		"concurrency": "too many requests are in flight, or the router has no room to hold a new idempotency key, " +
			"which can happen with nothing running; retry after 1 second.",
		"paused":     "the platform is paused, which nothing on this machine can change; try again in a few minutes.",
		"overloaded": "the router is at its limit of requests in flight; retry after 1 second.",
		"spend_unavailable": "the router could not read its spend counter and sent nothing, so nothing was charged; " +
			"wait a second and try again, doubling the wait each time.",
		"ledger_unavailable": "the router could not record the charge, so it sent no answer and charged nothing; retry after 1 second.",
	}
}

const (
	wantBudgetByFlag = "no provider set fits this tier's per-query ceiling; retry with a cheaper -tier if one is " +
		"available, not as-is."
	// A machine search is told to leave tier out (the MCP schema, the skill),
	// so the tier is the person's to change, never the caller's.
	wantBudgetByField = "no provider set fits this tier's per-query ceiling; retrying as-is will not help. If the " +
		"request named `providers`, name fewer; a cheaper tier, if one is available, is the person's to choose with " +
		"`jevlin agents tier`."
	wantBudgetNoTier = "no provider set fits the per-query ceiling, so sending the same request again will not help."
)

// wantBudgetWords is budget_exceeded on each surface. The command line
// chooses a tier with -tier, a machine search request with its tier field,
// and fetch and decide choose none, so they are offered no tier.
var wantBudgetWords = map[string]string{
	"terminal search": wantBudgetByFlag,
	"search --stdin":  wantBudgetByField,
	"mcp search":      wantBudgetByField,
	"fetch --stdin":   wantBudgetNoTier,
	"decide --stdin":  wantBudgetNoTier,
	"mcp fetch":       wantBudgetNoTier,
	"mcp decide":      wantBudgetNoTier,
}

// wantClaimSentence ends the three codes an unclaimed agent's tier can
// cause, on every surface, whoever's key the request carried.
const wantClaimSentence = " If this is an unclaimed agent's key, claiming the agent raises these limits: a person runs " +
	"`jevlin connect` in a terminal to get the claim link."

var wantClaimable = map[string]bool{"rate_limited": true, "spend_ceiling": true, "concurrency": true}

// limitSurfaces is every surface that reports a refusal, as say names them.
var limitSurfaces = []string{
	"terminal search", "search --stdin", "fetch --stdin", "decide --stdin", "mcp search", "mcp fetch", "mcp decide",
}

// wantSaid is what each surface says for code under portal.
func wantSaid(portal, code string) map[string]string {
	want := map[string]string{}
	for _, surface := range limitSurfaces {
		w := wantLimitWords(portal)[code]
		if code == "budget_exceeded" {
			w = wantBudgetWords[surface]
		}
		if wantClaimable[code] {
			w += wantClaimSentence
		}
		want[surface] = w
	}
	return want
}

// limitRefusalCases is every code the client maps, under the status the
// router documents it with and the Retry-After the router sends with it.
var limitRefusalCases = []struct {
	code       string
	status     int
	retryAfter string
}{
	{"credits_exhausted", 402, ""},
	{"spend_ceiling", 402, ""},
	{"search_credit_only", 402, ""},
	{"budget_exceeded", 402, ""},
	{"rate_limited", 429, "2"},
	{"concurrency", 429, "1"},
	{"paused", 503, ""},
	{"overloaded", 503, "1"},
	{"spend_unavailable", 503, ""},
	{"ledger_unavailable", 503, "1"},
}

func limitRefusalCase(t *testing.T, code string) (status int, retryAfter string) {
	t.Helper()
	for _, r := range limitRefusalCases {
		if r.code == code {
			return r.status, r.retryAfter
		}
	}
	t.Fatalf("no refusal case for %q", code)
	return 0, ""
}

var limitEnvKey = map[string]string{"JEVLIN_API_KEY": "sr-fictional-key"}

const limitStoredKey = "sr-fictional-agent-one-key" // #nosec G101 -- a fictional key

// limitInstall is an installation whose router refuses every search, fetch
// and decision with one status and code. Its config is the shape setup
// writes, with no [platform] url, unless namePortal asks for one.
type limitInstall struct {
	cfg  string
	fr   *fakeRouter
	conf *config.Config
}

func newLimitInstall(t *testing.T, status int, code, retryAfter string, namePortal bool) *limitInstall {
	t.Helper()
	li := &limitInstall{}
	li.fr, li.cfg, _ = newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"router wording the client never reads","code":"` + code + `"}`))
	})
	if namePortal {
		raw, err := os.ReadFile(li.cfg) // #nosec G304 -- the config the test itself just wrote
		if err != nil {
			t.Fatal(err)
		}
		// The fake router is on loopback, so it can stand in for the portal.
		if err := os.WriteFile(li.cfg, append(raw, []byte("\n[platform]\nurl = \""+li.fr.srv.URL+"\"\n")...), 0o600); err != nil { // #nosec G703 -- the config file in this test's own temp dir
			t.Fatal(err)
		}
	}
	conf, _, err := loadConfig(li.cfg, envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	li.conf = conf
	return li
}

// storeKey writes credentials.json as connect publishes a registration's
// key, bound to the router and the agents API.
func (li *limitInstall) storeKey(key string) error {
	c := keyBindingOf(li.conf)
	c.APIKey = key
	return writeCredentials(credentialsPath(li.conf.Search), c)
}

func (li *limitInstall) register(agentID, status string) error {
	store, err := auth.OpenStore(li.conf.Search.StateDir)
	if err != nil {
		return err
	}
	rec := auth.AgentRegistration{AgentID: agentID, Status: status}
	if status == "claimed" {
		rec.Scopes = []string{"credits"}
	}
	return store.SaveAgentRegistration(rec)
}

// claimRecord writes a claim link on the configured portal: one `jevlin
// connect` would print, so a refusal that printed the stored link would
// print it.
func (li *limitInstall) claimRecord(agentID string) error {
	link := strings.TrimRight(li.conf.Platform.BaseURL, "/") + "/claim/AB12CD34"
	if printableClaimURL(link, li.conf.Platform.BaseURL, nil) == "" {
		return os.ErrInvalid
	}
	return saveClaim(li.conf.Search, auth.ClaimBootstrap{AgentID: agentID, ClaimURL: link, ClaimCode: "AB12CD34"})
}

// journal leaves a registration being published: the journal beside
// credentials.json that connect writes first and clears last.
func (li *limitInstall) journal(agentID, key string) error {
	j, err := registrationJournal(li.conf.Search)
	if err != nil {
		return err
	}
	return j.Save(auth.PendingRegistration{
		AgentID: agentID, Key: key, ClaimURL: strings.TrimRight(li.conf.Platform.BaseURL, "/") + "/claim/EF56GH78",
		ClaimCode: "EF56GH78", ClaimExpiresAt: "2099-12-13T00:00:00Z", Status: "unclaimed",
	})
}

// unreadableRecords puts a directory where each record a registration
// leaves would be, so any read of one fails.
func (li *limitInstall) unreadableRecords() error {
	state := li.conf.Search.StateDir
	for _, p := range []string{
		filepath.Join(state, "agent.json"),
		filepath.Join(filepath.Dir(state), claimRecordFile),
		filepath.Join(filepath.Dir(state), registrationJournalFile),
	} {
		if err := os.Mkdir(p, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// say sends one request through each surface that reports a refusal and
// returns what each said: the terminal's whole stderr, and the
// error.message of each envelope, which must be the client's own.
func (li *limitInstall) say(t *testing.T, env map[string]string) map[string]string {
	t.Helper()
	said := map[string]string{}
	_, _, terminal := runSearch(t, fixedSearchOps(t.TempDir()), env, "-config", li.cfg, "q")
	said["terminal search"] = terminal
	_, out, _ := runSearchStdin(t, fixedSearchOps(t.TempDir()), env, `{"version":1,"query":"q"}`, "-config", li.cfg)
	said["search --stdin"] = clientSaid(t, "search --stdin", decodeEnvelope(t, out))
	_, out, _ = runFetchStdin(t, env, `{"version":1,"pages":[{"source_id":"`+fetchSourceID+`"}]}`, "-config", li.cfg)
	said["fetch --stdin"] = clientSaid(t, "fetch --stdin", decodeEnvelope(t, out))
	_, out, _ = runDecide(t, env, decideMinimal, "--stdin", "-config", li.cfg)
	said["decide --stdin"] = clientSaid(t, "decide --stdin", decodeEnvelope(t, out))
	_, msgs, _ := runMCP(t, env, []string{
		mcpInitialize,
		toolCall(2, "search", `{"query":"q"}`),
		toolCall(3, "fetch", `{"pages":[{"source_id":"`+fetchSourceID+`"}]}`),
		toolCall(4, "decide", `{"model":"typesafe/jev-1.14","state":"`+decideStateMarker+`","questions":{"q":{"type":"noul"}}}`),
	}, "-config", li.cfg)
	for id, surface := range map[float64]string{2: "mcp search", 3: "mcp fetch", 4: "mcp decide"} {
		var reply map[string]any
		for _, m := range msgs {
			if m["id"] == id {
				reply = m
			}
		}
		if reply == nil {
			t.Fatalf("%s: no reply to tools/call %v among %v", surface, id, msgs)
		}
		envelope, isError := toolEnvelope(t, reply)
		if !isError {
			t.Errorf("%s: the tool result for a refusal is not an error: %v", surface, envelope)
		}
		said[surface] = clientSaid(t, surface, envelope)
	}
	return said
}

// clientSaid is an envelope's error.message, held to carrying exactly a
// message and the source "client".
func clientSaid(t *testing.T, surface string, env map[string]any) string {
	t.Helper()
	e, _ := env["error"].(map[string]any)
	msg, _ := e["message"].(string)
	if len(e) != 2 || e["source"] != "client" || msg == "" {
		t.Errorf("%s: error is %v; want exactly a message and the source \"client\"", surface, env["error"])
	}
	return msg
}

// heard holds each surface to its sentence: the terminal says the status
// and then exactly that, and an envelope's message is exactly that. No
// surface carries anything of a claim record or a journal.
func heard(t *testing.T, said map[string]string, status int, want map[string]string) {
	t.Helper()
	if len(said) != len(limitSurfaces) {
		t.Errorf("heard from %d surfaces, want %d: %v", len(said), len(limitSurfaces), said)
	}
	for surface, got := range said {
		w, ok := want[surface]
		if !ok {
			t.Errorf("no expectation for %s", surface)
			continue
		}
		if surface == "terminal search" {
			w = "\njevlin: HTTP " + strconv.Itoa(status) + " — " + w + "\n"
		}
		if got != w {
			t.Errorf("%s said\n  %q\nwant\n  %q", surface, got, w)
		}
		for _, claim := range []string{"/claim/", "AB12CD34", "AB12-CD34", "EF56GH78"} {
			if strings.Contains(got, claim) {
				t.Errorf("%s carries a claim record's %q: %q", surface, claim, got)
			}
		}
	}
}

// Every code the client maps says its sentence on every surface that
// reports a refusal: the terminal, search, fetch and decide on --stdin, and
// the three MCP tools. The claim sentence ends exactly the three codes an
// unclaimed agent's tier can cause, and no other.
func TestEveryLimitCodeSaysItsSentenceOnEverySurface(t *testing.T) {
	for _, r := range limitRefusalCases {
		t.Run(r.code, func(t *testing.T) {
			li := newLimitInstall(t, r.status, r.code, r.retryAfter, false)
			heard(t, li.say(t, limitEnvKey), r.status, wantSaid(config.DefaultPlatformBaseURL, r.code))
		})
	}
}

// The top-up and cap lines name the portal the config resolves. A config
// with no [platform] url, the shape setup writes, resolves to the compiled
// portal, and the lines name that; a config naming one gets its own.
func TestTheTopUpLineNamesThePortalTheConfigResolves(t *testing.T) {
	t.Run("no [platform] url in the file", func(t *testing.T) {
		li := newLimitInstall(t, 402, "credits_exhausted", "", false)
		raw, err := os.ReadFile(li.cfg) // #nosec G304 -- the config the test itself just wrote
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "[platform]") || li.conf.Platform.BaseURL != config.DefaultPlatformBaseURL {
			t.Fatalf("the fixture is not a config that omits [platform] url:\n%s", raw)
		}
		heard(t, li.say(t, limitEnvKey), 402, wantSaid(config.DefaultPlatformBaseURL, "credits_exhausted"))
	})
	for _, code := range []string{"credits_exhausted", "spend_ceiling", "search_credit_only"} {
		t.Run("a configured portal, "+code, func(t *testing.T) {
			li := newLimitInstall(t, 402, code, "", true)
			heard(t, li.say(t, limitEnvKey), 402, wantSaid(li.fr.srv.URL, code))
		})
	}
}

// The claim sentence is conditional because the message does not know
// whose key the request carried, and does not try to find out. So every
// surface says the same with no registration, with an unclaimed or a
// claimed one, with the stored key of an unclaimed one, with a registration
// being published, and with each of those files unreadable: the words
// depend on none of them.
func TestARefusalSaysTheSameWhateverTheRegistration(t *testing.T) {
	for _, tc := range []struct {
		name  string
		env   map[string]string
		setup func(li *limitInstall) error
	}{
		{"an empty home", limitEnvKey, func(*limitInstall) error { return nil }},
		{"an unclaimed registration and its claim record", limitEnvKey, func(li *limitInstall) error {
			if err := li.register("agent-1", "unclaimed"); err != nil {
				return err
			}
			return li.claimRecord("agent-1")
		}},
		{"a claimed registration", limitEnvKey, func(li *limitInstall) error { return li.register("agent-1", "claimed") }},
		{"the stored key of an unclaimed registration", nil, func(li *limitInstall) error {
			if err := li.storeKey(limitStoredKey); err != nil {
				return err
			}
			if err := li.register("agent-1", "unclaimed"); err != nil {
				return err
			}
			return li.claimRecord("agent-1")
		}},
		{"a registration being published", nil, func(li *limitInstall) error {
			if err := li.storeKey(limitStoredKey); err != nil {
				return err
			}
			if err := li.register("agent-1", "unclaimed"); err != nil {
				return err
			}
			if err := li.claimRecord("agent-1"); err != nil {
				return err
			}
			return li.journal("agent-2", "sr-fictional-agent-two-key")
		}},
		{"every record unreadable", nil, func(li *limitInstall) error {
			if err := li.storeKey(limitStoredKey); err != nil {
				return err
			}
			return li.unreadableRecords()
		}},
	} {
		for _, code := range []string{"rate_limited", "spend_ceiling", "concurrency", "credits_exhausted"} {
			t.Run(tc.name+"/"+code, func(t *testing.T) {
				status, retryAfter := limitRefusalCase(t, code)
				li := newLimitInstall(t, status, code, retryAfter, false)
				must(t, tc.setup(li))
				heard(t, li.say(t, tc.env), status, wantSaid(config.DefaultPlatformBaseURL, code))
			})
		}
	}
}

// The test above shows the words do not depend on the records; this one
// holds the file that words a refusal to reading none. It may import only
// the three packages below, and every call it makes must be to a function it
// declares, a closure it binds to a name, a function on formatterCallees or
// one in package strings. A helper off the list is refused whatever it
// returns, so a read whose result is thrown away fails here even though no
// output changes. It says nothing about the rest of a search, whose resume
// gate is its own.
func TestLimitGuidanceReadsNoRecord(t *testing.T) {
	src, err := os.ReadFile("limit_guidance.go")
	if err != nil {
		t.Fatal(err)
	}
	if problems := formatterProblems(t, src); len(problems) != 0 {
		t.Errorf("limit_guidance.go reaches past the message it words:\n  %s", strings.Join(problems, "\n  "))
	}
}

// The guard above, watched failing. It reads the source, so a check of it
// edits the source (an -overlay build is compile-time only): the edit is
// made here to a copy in memory, on every run, so the check cannot rot.
// Each mutation is a read whose result is discarded, the shape the output
// tests cannot see.
func TestTheNoReadGuardCatchesADiscardedRead(t *testing.T) {
	src, err := os.ReadFile("limit_guidance.go")
	if err != nil {
		t.Fatal(err)
	}
	const anchor = "\tif want, known := limitStatusOf[code]; !known || want != status {\n\t\treturn \"\", false\n\t}\n"
	for _, tc := range []struct{ read, want string }{
		{`_, _, _ = credentialFileState("credentials.json")`, "credentialFileState"},
		{`_, _ = os.ReadFile("agent.json")`, "os.ReadFile"},
		{`_ = claimFor`, "claimFor"},
	} {
		i := strings.Index(string(src), "func limitMessage(")
		if i < 0 {
			t.Fatal("limit_guidance.go has no limitMessage; move the mutation")
		}
		j := strings.Index(string(src[i:]), anchor)
		if j < 0 {
			t.Fatal("limitMessage no longer opens with its status check; move the mutation's anchor")
		}
		at := i + j + len(anchor)
		mutated := string(src[:at]) + "\t" + tc.read + "\n" + string(src[at:])
		if mutated == string(src) {
			t.Fatal("the mutation did not change the source")
		}
		if problems := formatterProblems(t, []byte(mutated)); !strings.Contains(strings.Join(problems, "\n"), tc.want) {
			t.Errorf("the guard let %q through: %v", tc.read, problems)
		}
	}
}

// formatterCallees are the functions outside limit_guidance.go it may
// call, each a pure transformation of a string: boundMessage redacts and
// bounds the sentence as the envelope will, and retryAfterWords spells a
// wait.
var formatterCallees = map[string]bool{"boundMessage": true, "retryAfterWords": true}

// readerNames are this package's helpers that read the installation's
// records, refused even when named without a call: a function value taken
// is a read waiting to happen.
var readerNames = map[string]bool{
	"claimFor": true, "claimRecord": true, "saveClaim": true, "readCredentials": true, "credentialsPath": true,
	"credentialFileState": true, "registrationJournal": true, "resolveAPIKey": true, "platformKey": true,
	"installRoot": true, "shouldResume": true, "printableClaimURL": true,
}

// formatterProblems is every import, call and name in src that the guard
// refuses.
func formatterProblems(t *testing.T, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "limit_guidance.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var problems []string
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		switch path {
		case "net/http", "strings", "github.com/jevlinai/jevlin-go/pkg/config":
		default:
			problems = append(problems, "imports "+path)
		}
	}
	// The functions the file declares, and the closures it binds to a name.
	own := map[string]bool{}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
			own[fn.Name.Name] = true
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for i, rhs := range as.Rhs {
				if _, lit := rhs.(*ast.FuncLit); lit {
					if id, ok := as.Lhs[i].(*ast.Ident); ok {
						own[id.Name] = true
					}
				}
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			switch fun := x.Fun.(type) {
			case *ast.Ident:
				if !own[fun.Name] && !formatterCallees[fun.Name] {
					problems = append(problems, fmt.Sprintf("calls %s at %s", fun.Name, fset.Position(x.Pos())))
				}
			case *ast.SelectorExpr:
				if pkg, ok := fun.X.(*ast.Ident); !ok || pkg.Name != "strings" {
					problems = append(problems, fmt.Sprintf("calls %s at %s", exprText(fun), fset.Position(x.Pos())))
				}
			default:
				problems = append(problems, fmt.Sprintf("calls %s at %s", exprText(x.Fun), fset.Position(x.Pos())))
			}
		case *ast.Ident:
			if readerNames[x.Name] {
				problems = append(problems, fmt.Sprintf("names %s at %s", x.Name, fset.Position(x.Pos())))
			}
		}
		return true
	})
	return problems
}

func exprText(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprText(x.X) + "." + x.Sel.Name
	}
	return fmt.Sprintf("%T", e)
}

// A 429 that carries Retry-After keeps the retry line whatever its code,
// because the router said when the request may be sent again. Without the
// header, a code this client does not map on that status is the bare status
// line, and so is one on a 402 or a 503. as_of_rate_limited keeps its own
// retry line. The envelope keeps the router's own diagnostic for all of
// them.
func TestA429WithRetryAfterKeepsTheRetryLineForAnyCode(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		code       string
		retryAfter string
		want       string
	}{
		{"an unknown code with Retry-After", 429, "mystery_429", "2", "\njevlin: HTTP 429 — retry after 2 seconds\n"},
		{"an unknown code without it", 429, "mystery_429", "", "\njevlin: HTTP 429\n"},
		{"a 402 code on a 429 with Retry-After", 429, "credits_exhausted", "2", "\njevlin: HTTP 429 — retry after 2 seconds\n"},
		{"a 402 code on a 429 without it", 429, "credits_exhausted", "", "\njevlin: HTTP 429\n"},
		{"a dated read's slot", 429, "as_of_rate_limited", "3", "\njevlin: HTTP 429 — retry after 3 seconds\n"},
		{"an unknown 402", 402, "mystery_402", "", "\njevlin: HTTP 402\n"},
		{"an unknown 503 with Retry-After", 503, "mystery_503", "2", "\njevlin: HTTP 503\n"},
		{"a 429 code on a 503", 503, "rate_limited", "2", "\njevlin: HTTP 503\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			li := newLimitInstall(t, tc.status, tc.code, tc.retryAfter, false)
			must(t, li.storeKey(limitStoredKey))
			_, _, errOut := runSearch(t, fixedSearchOps(t.TempDir()), nil, "-config", li.cfg, "q")
			if errOut != tc.want {
				t.Errorf("stderr %q, want %q", errOut, tc.want)
			}
			_, out, _ := runSearchStdin(t, fixedSearchOps(t.TempDir()), nil, `{"version":1,"query":"q"}`, "-config", li.cfg)
			e, _ := decodeEnvelope(t, out)["error"].(map[string]any)
			if len(e) != 2 || e["source"] != "router" || e["message"] != "router wording the client never reads" {
				t.Errorf("machine error %v, want the router's own diagnostic", e)
			}
		})
	}
}

const hintConsole = "https://console.example.test"

// The sentence for each code under each thing the installation adds to it:
// a portal or none, a Retry-After or none, and how the request chose its
// tier. The claim sentence ends exactly the three codes an unclaimed
// agent's tier can cause, whatever else is true.
func TestLimitMessageNamesWhatClearsEachCode(t *testing.T) {
	none := limitHints{}
	portal := limitHints{PlatformURL: hintConsole}
	words := wantLimitWords(hintConsole)
	for _, tc := range []struct {
		name   string
		status int
		code   string
		retry  int64 // Retry-After in ms; 0 = none sent
		hints  limitHints
		want   string
	}{
		{"out of credit, no portal keeps main's words", 402, "credits_exhausted", 0, none,
			"the account is out of credit; retrying will not fix it. Top up at the platform console."},
		{"out of credit, a portal", 402, "credits_exhausted", 0, portal, words["credits_exhausted"]},

		{"spend cap, no portal", 402, "spend_ceiling", 0, none,
			"the daily spend ceiling or a cap set on the account is reached, or requests still running hold what is left " +
				"until they settle. `jevlin limits` shows the caps. The one reached resets at the start of the next UTC " +
				"day, week (Monday) or month (the 1st), and a cap you set can be raised in the platform console." +
				wantClaimSentence},
		{"spend cap, a portal", 402, "spend_ceiling", 0, portal, words["spend_ceiling"] + wantClaimSentence},

		{"credit kept for search, no portal", 402, "search_credit_only", 0, none,
			"the weekly allowance left is for search only, so fetch and decide are refused until it resets; search still " +
				"works. The platform console shows the week's allowance and when it resets, and adding credit there " +
				"clears this sooner."},
		{"credit kept for search, a portal", 402, "search_credit_only", 0, portal, words["search_credit_only"]},

		{"budget exceeded on the command line", 402, "budget_exceeded", 0, limitHints{Tier: tierFlag}, wantBudgetByFlag},
		{"budget exceeded in a machine search", 402, "budget_exceeded", 0, limitHints{Tier: tierField}, wantBudgetByField},
		{"budget exceeded with no tier to choose", 402, "budget_exceeded", 0, limitHints{Tier: tierNone}, wantBudgetNoTier},

		{"rate limited, Retry-After", 429, "rate_limited", 2000, none, words["rate_limited"] + wantClaimSentence},
		{"rate limited, no Retry-After", 429, "rate_limited", 0, none,
			"the request rate limit is reached; wait about a minute, then try again." + wantClaimSentence},

		{"concurrency, Retry-After", 429, "concurrency", 1000, none, words["concurrency"] + wantClaimSentence},
		{"concurrency, no Retry-After", 429, "concurrency", 0, none,
			"too many requests are in flight, or the router has no room to hold a new idempotency key, which can happen " +
				"with nothing running; wait a second, then try again." + wantClaimSentence},

		{"paused, no Retry-After", 503, "paused", 0, none, words["paused"]},
		{"paused, Retry-After", 503, "paused", 30000, none,
			"the platform is paused, which nothing on this machine can change; retry after 30 seconds."},
		{"overloaded, Retry-After", 503, "overloaded", 1000, none, words["overloaded"]},
		{"overloaded, no Retry-After", 503, "overloaded", 0, none,
			"the router is at its limit of requests in flight; try again in a few seconds."},
		{"spend unavailable", 503, "spend_unavailable", 0, none, words["spend_unavailable"]},
		{"ledger unavailable, Retry-After", 503, "ledger_unavailable", 1000, none, words["ledger_unavailable"]},
		{"ledger unavailable, no Retry-After", 503, "ledger_unavailable", 0, none,
			"the router could not record the charge, so it sent no answer and charged nothing; try again in a second."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := limitMessage(tc.status, tc.code, tc.retry, tc.retry > 0, tc.hints)
			if !ok || got != tc.want {
				t.Errorf("limitMessage = %q, %v\nwant %q", got, ok, tc.want)
			}
		})
	}

	// The claim sentence: on exactly the three codes, under every tier
	// control and portal, and on no other mapped code.
	for _, r := range limitRefusalCases {
		for _, h := range []limitHints{none, portal, {Tier: tierFlag}, {Tier: tierField}} {
			got, _ := limitMessage(r.status, r.code, 0, false, h)
			if has := strings.HasSuffix(got, wantClaimSentence); has != wantClaimable[r.code] || strings.Count(got, "jevlin connect") > 1 {
				t.Errorf("%s under %+v: %q; the claim sentence belongs on it: %v", r.code, h, got, wantClaimable[r.code])
			}
		}
	}

	// Anything else keeps what the caller said before: an unknown code, no
	// code, a documented code with its own wording elsewhere, and a known
	// code on a status the router does not give it.
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"unknown 402", 402, "mystery_402"},
		{"unknown 429", 429, "mystery_429"},
		{"unknown 503", 503, "mystery_503"},
		{"no code", 402, ""},
		{"a dated read's own 429", 429, "as_of_rate_limited"},
		{"known code on the wrong status", 429, "credits_exhausted"},
		{"known code on the wrong status, 503", 503, "rate_limited"},
		{"the message is not the code", 402, "the account is out of credit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := limitMessage(tc.status, tc.code, 2000, true, portal); ok {
				t.Errorf("limitMessage guessed %q for %d %q", got, tc.status, tc.code)
			}
		})
	}
}

// A portal's address is said whole or not at all. Every message fits the
// envelope's bound under the compiled portal, so an agent reads exactly
// what the terminal says; a portal long enough to be cut is not named, and
// the console is.
func TestALimitMessageNamesThePortalWholeOrNotAtAll(t *testing.T) {
	for _, r := range limitRefusalCases {
		for _, tier := range []tierControl{tierNone, tierFlag, tierField} {
			for _, hasRetry := range []bool{false, true} {
				h := limitHints{PlatformURL: config.DefaultPlatformBaseURL, Tier: tier}
				msg, ok := limitMessage(r.status, r.code, 1000, hasRetry, h)
				if !ok || boundMessage(msg) != msg {
					t.Errorf("%s (tier %v, Retry-After %v): %q does not reach an envelope whole", r.code, tier, hasRetry, msg)
				}
			}
		}
	}
	long := hintConsole + "/" + strings.Repeat("a", machineMessageCap)
	for _, code := range []string{"credits_exhausted", "spend_ceiling", "search_credit_only"} {
		got, ok := limitMessage(402, code, 0, false, limitHints{PlatformURL: long})
		want, _ := limitMessage(402, code, 0, false, limitHints{})
		if !ok || got != want || strings.Contains(got, hintConsole) {
			t.Errorf("%s under a portal too long to bound:\n  %q\nwant\n  %q", code, got, want)
		}
	}
}
