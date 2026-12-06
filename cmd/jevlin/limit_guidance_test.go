package main

// A refusal for a limit says what happened and what clears it, once, for
// every surface that reports it, and says that claiming the agent raises
// its limits only when the refused request carried this installation's
// registered agent's own key. All identifiers are synthetic.

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jevlinai/jevlin-go/pkg/auth"
	"github.com/jevlinai/jevlin-go/pkg/config"
)

const hintConsole = "https://console.example.test"

// The sentence for each code under each thing the installation can add to
// it: a portal or none, a Retry-After or none, and the claim hint, which
// only the three codes an unclaimed agent's tier can cause ever carry.
func TestLimitMessageNamesWhatClearsEachCode(t *testing.T) {
	none := limitHints{}
	withURL := limitHints{PlatformURL: hintConsole}
	unclaimed := limitHints{PlatformURL: hintConsole, Unclaimed: true}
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
		{"out of credit, a portal", 402, "credits_exhausted", 0, withURL, words["credits_exhausted"]},
		{"out of credit, unclaimed: a claim adds no credit", 402, "credits_exhausted", 0, unclaimed, words["credits_exhausted"]},

		{"spend cap, no portal", 402, "spend_ceiling", 0, none,
			"the daily spend ceiling or a cap set on the account is reached, or requests still running hold what is left " +
				"until they settle. `jevlin limits` shows the caps and spend; a cap you set can be raised in the platform " +
				"console, and the day resets at UTC midnight."},
		{"spend cap, a portal", 402, "spend_ceiling", 0, withURL, words["spend_ceiling"]},
		{"spend cap, unclaimed", 402, "spend_ceiling", 0, unclaimed, words["spend_ceiling"] + wantClaimHint["spend_ceiling"]},

		{"credit kept for search, no portal", 402, "search_credit_only", 0, none,
			"the weekly allowance left is for search only, so fetch and decide are refused until it resets; search still " +
				"works. `jevlin limits` shows the week's spend, and adding credit clears it sooner."},
		{"credit kept for search, unclaimed: a claim leaves the allowance as it is", 402, "search_credit_only", 0, unclaimed,
			words["search_credit_only"]},

		{"budget exceeded, unclaimed", 402, "budget_exceeded", 0, unclaimed, words["budget_exceeded"]},

		{"rate limited, Retry-After", 429, "rate_limited", 2000, none, words["rate_limited"]},
		{"rate limited, no Retry-After", 429, "rate_limited", 0, none,
			"the request rate limit is reached; wait about a minute, then try again."},
		{"rate limited, unclaimed", 429, "rate_limited", 2000, unclaimed, words["rate_limited"] + wantClaimHint["rate_limited"]},

		{"concurrency, Retry-After", 429, "concurrency", 1000, none, words["concurrency"]},
		{"concurrency, no Retry-After", 429, "concurrency", 0, none,
			"too many requests are in flight, or the router has no room to hold a new idempotency key, which can happen " +
				"with nothing running; wait a second, then try again."},
		{"concurrency, unclaimed", 429, "concurrency", 1000, unclaimed, words["concurrency"] + wantClaimHint["concurrency"]},

		{"paused, no Retry-After, unclaimed", 503, "paused", 0, unclaimed, words["paused"]},
		{"paused, Retry-After", 503, "paused", 30000, none,
			"the platform is paused, which nothing on this machine can change; retry after 30 seconds."},
		{"overloaded, Retry-After, unclaimed: waiting clears it, not a claim", 503, "overloaded", 1000, unclaimed, words["overloaded"]},
		{"overloaded, no Retry-After", 503, "overloaded", 0, none,
			"the router is at its limit of requests in flight; try again in a few seconds."},
		{"spend unavailable, unclaimed", 503, "spend_unavailable", 0, unclaimed, words["spend_unavailable"]},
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
			if got, ok := limitMessage(tc.status, tc.code, 2000, true, unclaimed); ok {
				t.Errorf("limitMessage guessed %q for %d %q", got, tc.status, tc.code)
			}
		})
	}
}

// A portal's address is said whole or not at all. Every message, the claim
// hint included, fits the envelope's bound under the compiled portal, so an
// agent reads exactly what the terminal says; a portal long enough to be
// cut is not named, and the console is.
func TestALimitMessageNamesThePortalWholeOrNotAtAll(t *testing.T) {
	for _, r := range limitRefusalCases {
		for _, unclaimed := range []bool{false, true} {
			for _, hasRetry := range []bool{false, true} {
				h := limitHints{PlatformURL: config.DefaultPlatformBaseURL, Unclaimed: unclaimed}
				msg, ok := limitMessage(r.status, r.code, 1000, hasRetry, h)
				if !ok || boundMessage(msg) != msg {
					t.Errorf("%s (unclaimed %v, Retry-After %v): %q does not reach an envelope whole", r.code, unclaimed, hasRetry, msg)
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

// The key and the journal are read again after the registration, so a
// registration replaced between the first look and the records is seen:
// unclaimedCheckedHook replaces it at exactly that moment.
func TestTheClaimHintReadsTheKeyAgainAfterTheRecords(t *testing.T) {
	li := newLimitInstall(t, 429, "rate_limited", "1", false)
	must(t, li.publish(limitKeyOne, "agent-1"))
	if !registeredAgentUnclaimed(li.conf.Search, limitKeyOne, keyFromFile) {
		t.Fatal("the registered agent's own key, unclaimed, is not recognized")
	}
	unclaimedCheckedHook = func() {
		if err := li.publish(limitKeyTwo, "agent-2"); err != nil {
			t.Errorf("replacing the registration between the reads: %v", err)
		}
	}
	t.Cleanup(func() { unclaimedCheckedHook = nil })
	if registeredAgentUnclaimed(li.conf.Search, limitKeyOne, keyFromFile) {
		t.Error("a registration replaced between the reads still earned the old key the claim hint")
	}
}

// wantLimitWords is what each mapped code says, written out here rather
// than taken from the production strings, so a change to what a participant
// reads is a change to this file too. portal is the address the top-up and
// cap lines name. The waits are the Retry-After limitRefusalCases sends.
func wantLimitWords(portal string) map[string]string {
	return map[string]string{
		"credits_exhausted": "the account is out of credit; retrying will not fix it. Top up at " + portal +
			"; requests resume within a minute of payment.",
		"spend_ceiling": "the daily spend ceiling or a cap set on the account is reached, or requests still running hold " +
			"what is left until they settle. `jevlin limits` shows the caps and spend; a cap you set can be raised at " +
			portal + ", and the day resets at UTC midnight.",
		"search_credit_only": "the weekly allowance left is for search only, so fetch and decide are refused until it resets; " +
			"search still works. `jevlin limits` shows the week's spend, and adding credit at " + portal + " clears it sooner.",
		"budget_exceeded": "no provider set fits this tier's per-query ceiling; retry with a cheaper -tier, not as-is.",
		"rate_limited":    "the request rate limit is reached; retry after 2 seconds.",
		"concurrency": "too many requests are in flight, or the router has no room to hold a new idempotency key, " +
			"which can happen with nothing running; retry after 1 second.",
		"paused":     "the platform is paused, which nothing on this machine can change; try again in a few minutes.",
		"overloaded": "the router is at its limit of requests in flight; retry after 1 second.",
		"spend_unavailable": "the router could not read its spend counter and sent nothing, so nothing was charged; " +
			"wait a second and try again, doubling the wait each time.",
		"ledger_unavailable": "the router could not record the charge, so it sent no answer and charged nothing; retry after 1 second.",
	}
}

// wantClaimHintTail is how every claim hint ends: the link comes from a
// person's own `jevlin connect`, never from the refusal.
const wantClaimHintTail = " To get or refresh the claim link, a person runs `jevlin connect` in a terminal."

// wantClaimHint is what the three codes an unclaimed agent's tier can cause
// add when the hint applies. Relief is conditional where the code has
// another cause: a cap set on the account or requests still settling for
// spend_ceiling, and the router's idempotency store for concurrency.
var wantClaimHint = map[string]string{
	"rate_limited": " This agent appears to be unclaimed, and an unclaimed agent's request rate limit is lower; " +
		"claiming the agent raises it." + wantClaimHintTail,
	"spend_ceiling": " This agent appears to be unclaimed, and an unclaimed agent's daily ceiling is lower; " +
		"if that is the cap reached, claiming the agent raises it." + wantClaimHintTail,
	"concurrency": " This agent appears to be unclaimed, and an unclaimed agent's limit on requests in flight is lower; " +
		"if that is the limit reached, claiming the agent raises it." + wantClaimHintTail,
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

const (
	limitKeyOne = "sr-fictional-agent-one-key" // #nosec G101 -- a fictional key
	limitKeyTwo = "sr-fictional-agent-two-key" // #nosec G101 -- a fictional key
	limitClaim  = "AB12CD34"
)

// limitInstall is an installation whose router refuses every search, fetch
// and decision with one status and code. Its config is the shape setup
// writes, with no [platform] url, unless namePortal asks for one.
type limitInstall struct {
	cfg  string
	fr   *fakeRouter
	conf *config.Config

	mu sync.Mutex
	// during runs while the router holds a request, before it answers: the
	// moment another run could replace the registration under it.
	during func()
}

func newLimitInstall(t *testing.T, status int, code, retryAfter string, namePortal bool) *limitInstall {
	t.Helper()
	li := &limitInstall{}
	li.fr, li.cfg, _ = newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/search", "/v1/fetch", "/v1/decisions":
			li.mu.Lock()
			during := li.during
			li.mu.Unlock()
			if during != nil {
				during()
			}
		}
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

func (li *limitInstall) setDuring(f func()) {
	li.mu.Lock()
	defer li.mu.Unlock()
	li.during = f
}

// storeKey writes credentials.json as connect publishes a registration's
// key, bound to the router and the agents API; asLogin writes it as
// `jevlin login` does, bound to the router alone.
func (li *limitInstall) storeKey(key string, asLogin bool) error {
	c := keyBindingOf(li.conf)
	c.APIKey = key
	if asLogin {
		c.AgentsAPI = ""
	}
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

// claimLink is the link the claim record holds: on the configured portal,
// so it is one `jevlin connect` would print, and a refusal that printed the
// stored link would print it.
func (li *limitInstall) claimLink() string {
	return strings.TrimRight(li.conf.Platform.BaseURL, "/") + "/claim/" + limitClaim
}

func (li *limitInstall) claimRecord(agentID string) error {
	return saveClaim(li.conf.Search, auth.ClaimBootstrap{AgentID: agentID, ClaimURL: li.claimLink(), ClaimCode: limitClaim})
}

// publish leaves a finished, unclaimed registration as connect does: the
// key, the claim record beside it, and the agent record.
func (li *limitInstall) publish(key, agentID string) error {
	if err := li.storeKey(key, false); err != nil {
		return err
	}
	if err := li.claimRecord(agentID); err != nil {
		return err
	}
	return li.register(agentID, "unclaimed")
}

// swap replaces whichever registration is on file with the other one, as a
// connect replacing it would leave it.
func (li *limitInstall) swap() error {
	c, err := readCredentials(credentialsPath(li.conf.Search))
	if err != nil {
		return err
	}
	if c.APIKey == limitKeyTwo {
		return li.publish(limitKeyOne, "agent-1")
	}
	return li.publish(limitKeyTwo, "agent-2")
}

// journal leaves a registration being published: the journal beside
// credentials.json that connect writes first and clears last.
func (li *limitInstall) journal(agentID, key string) error {
	j, err := registrationJournal(li.conf.Search)
	if err != nil {
		return err
	}
	return j.Save(auth.PendingRegistration{
		AgentID: agentID, Key: key, ClaimURL: strings.TrimRight(li.conf.Platform.BaseURL, "/") + "/claim/EF56GH78", ClaimCode: "EF56GH78",
		ClaimExpiresAt: "2026-12-13T00:00:00Z", Status: "unclaimed",
	})
}

func (li *limitInstall) corruptRegistration() error {
	return os.WriteFile(filepath.Join(li.conf.Search.StateDir, "agent.json"), []byte("{not a record"), 0o600) // #nosec G703 -- the state dir in this test's own temp dir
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

// heard holds every surface to one sentence: the terminal says the status
// and then exactly want, and every envelope's message is want. No surface
// carries anything of the claim record.
func heard(t *testing.T, said map[string]string, status int, want string) {
	t.Helper()
	if len(said) != 7 {
		t.Errorf("heard from %d surfaces, want 7: %v", len(said), said)
	}
	for surface, got := range said {
		w := want
		if surface == "terminal search" {
			w = "\njevlin: HTTP " + strconv.Itoa(status) + " — " + want + "\n"
		}
		if got != w {
			t.Errorf("%s said\n  %q\nwant\n  %q", surface, got, w)
		}
		for _, claim := range []string{"/claim/", limitClaim, "AB12-CD34", "EF56GH78"} {
			if strings.Contains(got, claim) {
				t.Errorf("%s carries the claim record's %q: %q", surface, claim, got)
			}
		}
	}
}

// Every code the client maps says one sentence, the same on every surface
// that reports a refusal: the terminal, search, fetch and decide on
// --stdin, and the three MCP tools.
func TestEveryLimitCodeSaysOneSentenceOnEverySurface(t *testing.T) {
	words := wantLimitWords(config.DefaultPlatformBaseURL)
	for _, r := range limitRefusalCases {
		t.Run(r.code, func(t *testing.T) {
			li := newLimitInstall(t, r.status, r.code, r.retryAfter, false)
			heard(t, li.say(t, limitEnvKey), r.status, words[r.code])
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
		heard(t, li.say(t, limitEnvKey), 402, wantLimitWords(config.DefaultPlatformBaseURL)["credits_exhausted"])
	})
	for _, code := range []string{"credits_exhausted", "spend_ceiling", "search_credit_only"} {
		t.Run("a configured portal, "+code, func(t *testing.T) {
			li := newLimitInstall(t, 402, code, "", true)
			heard(t, li.say(t, limitEnvKey), 402, wantLimitWords(li.fr.srv.URL)[code])
		})
	}
}

// The claim hint is said only for a request that carried this
// installation's registered agent's own key, with that agent's
// registration saying unclaimed, and only from local files. Each case after
// the first differs from it in one thing, so the one guard that thing
// trips is what keeps the hint out.
func TestTheClaimHintNeedsTheRegisteredAgentsOwnKey(t *testing.T) {
	publishOne := func(_ *testing.T, li *limitInstall) error { return li.publish(limitKeyOne, "agent-1") }
	for _, tc := range []struct {
		name  string
		env   map[string]string
		setup func(t *testing.T, li *limitInstall) error
		hint  bool
	}{
		{"the registered agent's own key, unclaimed", nil, publishOne, true},
		{"the same key from JEVLIN_API_KEY", map[string]string{"JEVLIN_API_KEY": limitKeyOne}, publishOne, false},
		{"a key jevlin login stored", nil, func(t *testing.T, li *limitInstall) error {
			if err := publishOne(t, li); err != nil {
				return err
			}
			return li.storeKey(limitKeyOne, true)
		}, false},
		{"agent.json names another agent than the claim record", nil, func(t *testing.T, li *limitInstall) error {
			if err := publishOne(t, li); err != nil {
				return err
			}
			return li.register("agent-2", "unclaimed")
		}, false},
		{"a registration being published", nil, func(t *testing.T, li *limitInstall) error {
			if err := publishOne(t, li); err != nil {
				return err
			}
			return li.journal("agent-2", limitKeyTwo)
		}, false},
		{"the registration replaced while the request was in flight", nil, func(t *testing.T, li *limitInstall) error {
			if err := publishOne(t, li); err != nil {
				return err
			}
			li.setDuring(func() {
				if err := li.swap(); err != nil {
					t.Errorf("replacing the registration mid-request: %v", err)
				}
			})
			return nil
		}, false},
		{"a claimed agent", nil, func(t *testing.T, li *limitInstall) error {
			if err := publishOne(t, li); err != nil {
				return err
			}
			return li.register("agent-1", "claimed")
		}, false},
		{"no agent record", nil, func(_ *testing.T, li *limitInstall) error {
			if err := li.storeKey(limitKeyOne, false); err != nil {
				return err
			}
			return li.claimRecord("agent-1")
		}, false},
		{"an unreadable agent record", nil, func(t *testing.T, li *limitInstall) error {
			if err := publishOne(t, li); err != nil {
				return err
			}
			return li.corruptRegistration()
		}, false},
		{"no claim record", nil, func(_ *testing.T, li *limitInstall) error {
			if err := li.storeKey(limitKeyOne, false); err != nil {
				return err
			}
			return li.register("agent-1", "unclaimed")
		}, false},
	} {
		for _, code := range []string{"rate_limited", "spend_ceiling", "concurrency"} {
			t.Run(tc.name+"/"+code, func(t *testing.T) {
				status, retryAfter := limitRefusalCase(t, code)
				li := newLimitInstall(t, status, code, retryAfter, false)
				if printableClaimURL(li.claimLink(), li.conf.Platform.BaseURL, nil) == "" {
					t.Fatalf("the fixture's claim link %q is not one connect would print, so its absence proves nothing", li.claimLink())
				}
				must(t, tc.setup(t, li))
				want := wantLimitWords(config.DefaultPlatformBaseURL)[code]
				if tc.hint {
					want += wantClaimHint[code]
				}
				heard(t, li.say(t, tc.env), status, want)
			})
		}
	}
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
			must(t, li.publish(limitKeyOne, "agent-1"))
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
