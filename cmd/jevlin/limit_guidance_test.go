package main

// A refusal for a limit says what happened and what clears it, once, for
// every surface that reports it. All identifiers are synthetic.

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jevlinai/jevlin-go/pkg/auth"
)

const (
	hintConsole = "https://console.example.test"
	hintClaim   = "https://console.example.test/claim/AB12CD34"
)

func TestLimitMessageNamesWhatClearsEachCode(t *testing.T) {
	none := limitHints{}
	withURL := limitHints{PlatformURL: hintConsole}
	unclaimedNoLink := limitHints{PlatformURL: hintConsole, Unclaimed: true}
	unclaimedLink := limitHints{PlatformURL: hintConsole, Unclaimed: true, ClaimURL: hintClaim}
	claimedWithStaleLink := limitHints{PlatformURL: hintConsole, ClaimURL: hintClaim}

	const (
		noLinkLine = " This agent is unclaimed. Claiming it lifts the limits: run `jevlin connect` for a claim link."
		linkLine   = " This agent is unclaimed. Claiming it lifts the limits: open " + hintClaim + " in a browser."
		spendCap   = "a spend cap is reached. `jevlin limits` shows the caps and today's spend; the day resets at UTC midnight, " +
			"the week on Monday, the month on the 1st."
		rateNoWait = "the request rate limit is reached; wait about a minute, then try again."
		inFlight   = "too many requests are in flight at once; wait for the running ones to finish, then try again."
	)
	for _, tc := range []struct {
		name   string
		status int
		code   string
		retry  int64 // Retry-After in ms; 0 = none sent
		hints  limitHints
		want   string
	}{
		{"out of credit, no platform url keeps today's words", 402, "credits_exhausted", 0, none,
			"the account is out of credit; retrying will not fix it. Top up at the platform console."},
		{"out of credit, platform url configured", 402, "credits_exhausted", 0, withURL,
			"the account is out of credit; retrying will not fix it. Top up at " + hintConsole + "; requests resume within a minute of payment."},
		{"out of credit, unclaimed: a claim does not add credit", 402, "credits_exhausted", 0, unclaimedLink,
			"the account is out of credit; retrying will not fix it. Top up at " + hintConsole + "; requests resume within a minute of payment."},

		{"spend ceiling", 402, "spend_ceiling", 0, none, spendCap},
		{"spend ceiling, claimed agent with a stale link on file", 402, "spend_ceiling", 0, claimedWithStaleLink, spendCap},
		{"spend ceiling, unclaimed, no link on file", 402, "spend_ceiling", 0, unclaimedNoLink, spendCap + noLinkLine},
		{"spend ceiling, unclaimed, link on file", 402, "spend_ceiling", 0, unclaimedLink, spendCap + linkLine},

		{"credit kept for search, no platform url", 402, "search_credit_only", 0, none,
			"the weekly allowance left is for search only, so fetch and decide are refused until it resets; search still works. " +
				"`jevlin limits` shows the week's spend, and adding credit clears it sooner."},
		{"credit kept for search, platform url configured", 402, "search_credit_only", 0, withURL,
			"the weekly allowance left is for search only, so fetch and decide are refused until it resets; search still works. " +
				"`jevlin limits` shows the week's spend, and adding credit at " + hintConsole + " clears it sooner."},

		{"budget exceeded", 402, "budget_exceeded", 0, none,
			"no provider set fits this tier's per-query ceiling; retry with a cheaper -tier, not as-is."},

		{"rate limited, no Retry-After", 429, "rate_limited", 0, none, rateNoWait},
		{"rate limited, Retry-After", 429, "rate_limited", 2000, none, "the request rate limit is reached; retry after 2 seconds."},
		{"rate limited, unclaimed", 429, "rate_limited", 0, unclaimedLink, rateNoWait + linkLine},
		{"concurrency, no Retry-After", 429, "concurrency", 0, none, inFlight},
		{"concurrency, Retry-After", 429, "concurrency", 1000, none, "too many requests are in flight at once; retry after 1 second."},
		{"concurrency, unclaimed, no link", 429, "concurrency", 0, unclaimedNoLink, inFlight + noLinkLine},

		{"paused, no Retry-After", 503, "paused", 0, none,
			"the platform is paused, which nothing on this machine can change; try again in a few minutes."},
		{"paused, Retry-After", 503, "paused", 30000, none,
			"the platform is paused, which nothing on this machine can change; retry after 30 seconds."},
		{"overloaded, no Retry-After", 503, "overloaded", 0, none,
			"the router is at its limit of requests in flight; try again in a few seconds."},
		{"overloaded, unclaimed: waiting clears it, not a claim", 503, "overloaded", 0, unclaimedLink,
			"the router is at its limit of requests in flight; try again in a few seconds."},
		{"spend unavailable", 503, "spend_unavailable", 0, none,
			"the router could not read its spend counter and sent nothing, so nothing was charged; wait a second and try again, " +
				"doubling the wait each time."},
		{"ledger unavailable", 503, "ledger_unavailable", 1000, none,
			"the router could not record the charge, so it sent no answer and charged nothing; retry after 1 second."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := limitMessage(tc.status, tc.code, tc.retry, tc.retry > 0, tc.hints)
			if !ok || got != tc.want {
				t.Errorf("limitMessage = %q, %v\nwant %q", got, ok, tc.want)
			}
		})
	}

	// Anything else keeps the bare status line: an unknown code, no code,
	// a documented code with its own wording elsewhere, and a known code on
	// a status the router does not give it.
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
			if got, ok := limitMessage(tc.status, tc.code, 0, false, unclaimedLink); ok {
				t.Errorf("limitMessage guessed %q for %d %q", got, tc.status, tc.code)
			}
		})
	}
}

// limitFixture is a fake router that refuses every request with one status
// and code, and a config that names its own platform url, with an agent
// registration and claim link on file as asked.
type limitFixture struct {
	cfg string
	fr  *fakeRouter
}

func newLimitFixture(t *testing.T, status int, code, retryAfter string, registration string, link bool) limitFixture {
	t.Helper()
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"router wording the client never reads","code":"` + code + `"}`))
	})
	raw, err := os.ReadFile(cfg) // #nosec G304 -- the config the test itself just wrote
	if err != nil {
		t.Fatal(err)
	}
	// The fake router is on loopback, so it can stand in for the platform too.
	if err := os.WriteFile(cfg, append(raw, []byte("\n[platform]\nurl = \""+fr.srv.URL+"\"\n")...), 0o600); err != nil { // #nosec G703 -- the config file in this test's own temp dir
		t.Fatal(err)
	}
	if registration != "" {
		store, err := auth.OpenStore(filepath.Join(root, "state"))
		if err != nil {
			t.Fatal(err)
		}
		rec := auth.AgentRegistration{AgentID: "agent-1", Status: registration}
		if registration == "claimed" {
			rec.Scopes = []string{"credits"}
		}
		if err := store.SaveAgentRegistration(rec); err != nil {
			t.Fatal(err)
		}
	}
	if link {
		c, _, err := loadConfig(cfg, envOf(nil))
		if err != nil {
			t.Fatal(err)
		}
		if err := saveClaim(c.Search, auth.ClaimBootstrap{
			AgentID: "agent-1", ClaimURL: fr.srv.URL + "/claim/AB12CD34", ClaimCode: "AB12CD34",
		}); err != nil {
			t.Fatal(err)
		}
	}
	return limitFixture{cfg: cfg, fr: fr}
}

// surfaces is what each surface said for the same refusal.
type limitSurfaces struct {
	human, search, fetch, decide, mcpSearch string
}

var limitKey = map[string]string{"JEVLIN_API_KEY": "sr-fictional-key"}

func (f limitFixture) run(t *testing.T) limitSurfaces {
	t.Helper()
	var s limitSurfaces
	h := fixedSearchOps(t.TempDir())
	_, _, humanErr := runSearch(t, h, limitKey, "-config", f.cfg, "q")
	s.human = humanErr

	messageOf := func(env map[string]any) string {
		e, _ := env["error"].(map[string]any)
		if len(e) != 2 {
			t.Errorf("error carries %v, want exactly message and source", e)
		}
		msg, _ := e["message"].(string)
		return msg
	}
	_, out, _ := runSearchStdin(t, h, limitKey, `{"version":1,"query":"q"}`, "-config", f.cfg)
	s.search = messageOf(decodeEnvelope(t, out))
	_, out, _ = runFetchStdin(t, limitKey, `{"version":1,"pages":[{"source_id":"`+fetchSourceID+`"}]}`, "-config", f.cfg)
	s.fetch = messageOf(decodeEnvelope(t, out))
	_, out, _ = runDecide(t, limitKey, decideMinimal, "--stdin", "-config", f.cfg)
	s.decide = messageOf(decodeEnvelope(t, out))
	_, msgs, _ := runMCP(t, limitKey, []string{mcpInitialize, toolCall(2, "search", `{"query":"q"}`)}, "-config", f.cfg)
	env, isError := toolEnvelope(t, msgs[1])
	if !isError {
		t.Errorf("the MCP tool result for a refusal is not an error: %v", env)
	}
	s.mcpSearch = messageOf(env)
	return s
}

// Every surface that reports a refusal says the same words, because they
// are said in one place: the terminal, the three machine commands and the
// MCP tool, whose result is the machine envelope.
func TestEverySurfaceSaysTheSameLimitMessage(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		code         string
		retryAfter   string
		registration string
		link         bool
		contains     []string
		absent       []string
	}{
		{"out of credit names the configured console", 402, "credits_exhausted", "", "", false,
			[]string{"out of credit", "Top up at "}, []string{"unclaimed"}},
		{"unclaimed at its daily ceiling, link on file", 402, "spend_ceiling", "", "unclaimed", true,
			[]string{"a spend cap is reached", "This agent is unclaimed", "Claiming it lifts the limits", "/claim/AB12CD34"}, []string{"jevlin connect"}},
		{"unclaimed at its daily ceiling, no link on file", 402, "spend_ceiling", "", "unclaimed", false,
			[]string{"a spend cap is reached", "This agent is unclaimed", "run `jevlin connect` for a claim link"}, []string{"/claim/"}},
		{"claimed agent at its ceiling is not told to claim", 402, "spend_ceiling", "", "claimed", true,
			[]string{"a spend cap is reached"}, []string{"unclaimed", "/claim/"}},
		{"no registration at all is not told to claim", 402, "spend_ceiling", "", "", false,
			[]string{"a spend cap is reached"}, []string{"unclaimed"}},
		{"unclaimed rate limit with no Retry-After", 429, "rate_limited", "", "unclaimed", true,
			[]string{"wait about a minute", "Claiming it lifts the limits", "/claim/AB12CD34"}, nil},
		{"credit kept for search", 402, "search_credit_only", "", "", false,
			[]string{"for search only", "`jevlin limits`", "adding credit at "}, nil},
		{"concurrency", 429, "concurrency", "", "", false,
			[]string{"in flight at once", "wait for the running ones to finish"}, nil},
		{"paused", 503, "paused", "", "", false,
			[]string{"the platform is paused", "try again in a few minutes"}, nil},
		{"overloaded", 503, "overloaded", "", "", false,
			[]string{"limit of requests in flight"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLimitFixture(t, tc.status, tc.code, tc.retryAfter, tc.registration, tc.link)
			s := f.run(t)
			// The terminal line is the shared sentence behind the status.
			line := strings.TrimSpace(s.human)
			i := strings.Index(line, " — ")
			if !strings.HasPrefix(line, "jevlin: HTTP ") || i < 0 {
				t.Fatalf("stderr %q is not a status line with guidance", s.human)
			}
			shared := line[i+len(" — "):]
			for name, got := range map[string]string{"search --stdin": s.search, "fetch": s.fetch, "decide": s.decide, "mcp search": s.mcpSearch} {
				if got != shared {
					t.Errorf("%s says %q, the terminal says %q", name, got, shared)
				}
			}
			for _, want := range tc.contains {
				if !strings.Contains(shared, want) {
					t.Errorf("message %q lacks %q", shared, want)
				}
			}
			for _, bad := range tc.absent {
				if strings.Contains(shared, bad) {
					t.Errorf("message %q holds %q", shared, bad)
				}
			}
			if strings.Contains(shared, "router wording the client never reads") {
				t.Errorf("message %q repeats the router's text", shared)
			}
			if strings.Contains(tc.name, "console") && !strings.Contains(shared, f.fr.srv.URL) {
				t.Errorf("message %q lacks the configured platform url %s", shared, f.fr.srv.URL)
			}
		})
	}
}

// An unknown code is not guessed at: the terminal keeps the bare status line
// and the machine paths keep the router's own diagnostic as theirs.
func TestAnUnknownLimitCodeKeepsTheBareStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
	}{{402, "mystery_402"}, {429, "mystery_429"}, {503, "mystery_503"}} {
		f := newLimitFixture(t, tc.status, tc.code, "", "unclaimed", true)
		_, _, errOut := runSearch(t, fixedSearchOps(t.TempDir()), limitKey, "-config", f.cfg, "q")
		if errOut != "\njevlin: HTTP "+strconv.Itoa(tc.status)+"\n" {
			t.Errorf("%d %s: stderr %q is not the bare status line", tc.status, tc.code, errOut)
		}
		_, out, _ := runSearchStdin(t, fixedSearchOps(t.TempDir()), limitKey, `{"version":1,"query":"q"}`, "-config", f.cfg)
		e, _ := decodeEnvelope(t, out)["error"].(map[string]any)
		if e["source"] != "router" || e["message"] != "router wording the client never reads" {
			t.Errorf("%d %s: machine error %v, want the router's own", tc.status, tc.code, e)
		}
	}
}
