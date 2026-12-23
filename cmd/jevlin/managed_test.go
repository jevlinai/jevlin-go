package main

// Managed rollout calls: search and fetch --stdin with rollout_handle and
// tool_id. Each test is held to what a loopback router receives.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	testHandle = "rh_0123456789abcdef0123456789abcdef"
	testToolID = "step-1.search:1"
	managedKey = "sr-SENTINELMANAGED-7a2e"
)

// managedEnv leaves the trace on: a managed call must send none all the same.
var managedEnv = map[string]string{"JEVLIN_API_KEY": managedKey}

const managedPair = `"rollout_handle":"` + testHandle + `","tool_id":"` + testToolID + `"`

const managedSearchRequest = `{"version":1,"query":"q","as_of":"2026-03-01T12:00:00Z","providers":["keenable"],` + managedPair + `}`

const managedFetchRequest = `{"version":1,"pages":[{"url":"https://a.test/1"}],"as_of":"2026-03-01T12:00:00Z",` + managedPair + `}`

const managedFetchAnswer = `{"request_id":"r1","pages":[{"url":"https://a.test/1","status":"ok","content":"text"}]}`

// wantManagedHeaders holds a request to the two headers and to none of the
// trace's.
func wantManagedHeaders(t *testing.T, req *http.Request, path string) {
	t.Helper()
	if req.Method != http.MethodPost || req.URL.Path != path || req.URL.RawQuery != "" {
		t.Errorf("%s %s?%s, want POST %s", req.Method, req.URL.Path, req.URL.RawQuery, path)
	}
	if got := req.Header.Get("Jevlin-Rollout"); got != testHandle {
		t.Errorf("Jevlin-Rollout %q", got)
	}
	if got := req.Header.Get("Jevlin-Tool-Id"); got != testToolID {
		t.Errorf("Jevlin-Tool-Id %q", got)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer "+managedKey {
		t.Errorf("Authorization %q", got)
	}
	for _, h := range []string{"X-Session-Id", "Idempotency-Key"} {
		if got := req.Header.Get(h); got != "" {
			t.Errorf("%s %q on a managed call", h, got)
		}
	}
}

// The body is the contract's tool body and nothing else: no trace, session,
// view, sizing, stored tier or stored preset.
func TestManagedSearchSendsOnlyTheContractsBody(t *testing.T) {
	const plain = `{"as_of":"2026-03-01T12:00:00Z","max_results":10,"providers":["keenable"],"query":"q","tier":"balanced"}`
	for _, tc := range []struct{ name, request, body string }{
		{"the least", managedSearchRequest, plain},
		{"the fixed values said", strings.TrimSuffix(managedSearchRequest, "}") + `,"tier":"balanced","max_results":10,"view":"full"}`, plain},
		{"with its rollout tag", strings.TrimSuffix(managedSearchRequest, "}") + `,"rollout":{"question_id":"q1","rollout_id":"r1"}}`,
			`{"as_of":"2026-03-01T12:00:00Z","max_results":10,"providers":["keenable"],"query":"q",` +
				`"rollout":{"question_id":"q1","rollout_id":"r1"},"tier":"balanced"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			// A stored tier and preset, which a live search would send.
			for name, v := range map[string]string{"search-tier": "fast\n", "search-fast-set": "economy\n"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(v), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			h := fixedSearchOps(root)
			code, out, errOut := runSearchStdin(t, h, managedEnv, tc.request, "-config", cfg)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			req, body := fr.last(t)
			wantManagedHeaders(t, req, "/v1/search")
			if string(body) != tc.body {
				t.Errorf("body\n%s\nwant\n%s", body, tc.body)
			}
			if len(fr.reqs) != 1 {
				t.Errorf("%d requests", len(fr.reqs))
			}
			// No merged view was asked for, so the envelope carries the
			// candidates.
			if !strings.Contains(out, `"candidates":[`) || !strings.Contains(out, "Ports number the endpoints.") {
				t.Errorf("the answer is not in the envelope: %s", out)
			}
			if strings.Contains(out+errOut, managedKey) {
				t.Error("the key reached the output")
			}
		})
	}
}

// The answers that license a second POST for a live search license none
// here: the operation is sent once, as it was built. The last case hands
// performSearch a trace beside the headers, which the command never does, so
// that the retry itself is held too.
func TestAManagedSearchIsSentOnce(t *testing.T) {
	t.Run("even holding a trace", func(t *testing.T) {
		fr, _, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"no","code":"trace_unsupported"}`))
		})
		out := performSearch(context.Background(), time.Now, searchCall{
			Endpoint: fr.srv.URL + "/v1/search", Key: managedKey, Query: "q",
			Trace: &traceEnvelope{V: traceVersion, SessionID: "s"}, Managed: &managedCall{testHandle, testToolID},
		})
		if len(fr.reqs) != 1 || out.Retried {
			t.Errorf("%d requests, retried=%v", len(fr.reqs), out.Retried)
		}
	})
	for _, code := range []string{"trace_unsupported", "malformed_json"} {
		t.Run(code, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"no","code":"` + code + `"}`))
			})
			exit, out, _ := runSearchStdin(t, fixedSearchOps(root), managedEnv, managedSearchRequest, "-config", cfg)
			if exit != exitClientErr || len(fr.reqs) != 1 || !strings.Contains(out, `"code":"`+code+`"`) {
				t.Errorf("exit %d after %d requests: %s", exit, len(fr.reqs), out)
			}
		})
	}
}

func TestManagedReadSendsOnlyTheContractsBody(t *testing.T) {
	const plain = `{"as_of":"2026-03-01T12:00:00Z","max_chars":6000,"pages":[{"url":"https://a.test/1"}]}`
	for _, tc := range []struct{ name, request, body string }{
		{"the least", managedFetchRequest, plain},
		{"the fixed size said", strings.TrimSuffix(managedFetchRequest, "}") + `,"max_chars":6000}`, plain},
		{"with its rollout tag", strings.TrimSuffix(managedFetchRequest, "}") + `,"rollout":{"question_id":"q1","rollout_id":"r1"}}`,
			`{"as_of":"2026-03-01T12:00:00Z","max_chars":6000,"pages":[{"url":"https://a.test/1"}],"rollout":{"question_id":"q1","rollout_id":"r1"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, _ := newFakeRouter(t, okHandler(managedFetchAnswer))
			code, out, errOut := runFetchStdin(t, managedEnv, tc.request, "-config", cfg)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			req, body := fr.last(t)
			wantManagedHeaders(t, req, "/v1/fetch")
			if string(body) != tc.body {
				t.Errorf("body\n%s\nwant\n%s", body, tc.body)
			}
			if !strings.Contains(out, `"content":"text"`) {
				t.Errorf("answer %s", out)
			}
		})
	}
}

// What a managed call cannot carry is refused, and nothing is sent.
func TestManagedCallsRefuseBeforeSending(t *testing.T) {
	with := func(request, extra string) string { return strings.TrimSuffix(request, "}") + `,` + extra + `}` }
	without := func(request, part string) string {
		out := strings.Replace(request, part, "", 1)
		if out == request {
			t.Fatalf("%q is not in %s", part, request)
		}
		return out
	}
	const asOf = `"as_of":"2026-03-01T12:00:00Z",`
	for _, tc := range []struct {
		name, command, request, code string
		args                         []string
	}{
		{"search: a handle of another shape", "search", strings.Replace(managedSearchRequest, testHandle, "rh_01", 1), "invalid_rollout_handle", nil},
		{"search: an upper-case handle", "search", strings.Replace(managedSearchRequest, "abcdef", "ABCDEF", 1), "invalid_rollout_handle", nil},
		{"search: a null handle", "search", strings.Replace(managedSearchRequest, `"`+testHandle+`"`, "null", 1), "invalid_rollout_handle", nil},
		{"search: a bad tool id", "search", strings.Replace(managedSearchRequest, testToolID, "a b", 1), "invalid_tool_id", nil},
		{"search: a tool id too long", "search", strings.Replace(managedSearchRequest, testToolID, strings.Repeat("a", 129), 1), "invalid_tool_id", nil},
		{"search: a handle alone", "search", without(managedSearchRequest, `,"tool_id":"`+testToolID+`"`), "tool_id_required", nil},
		{"search: a tool id alone", "search", without(managedSearchRequest, `,"rollout_handle":"`+testHandle+`"`), "rollout_handle_required", nil},
		{"search: the handle twice", "search", with(managedSearchRequest, `"rollout_handle":"`+testHandle+`"`), "invalid_request", nil},
		{"search: no cutoff", "search", without(managedSearchRequest, asOf), "rollout_cutoff_required", nil},
		{"search: no provider", "search", without(managedSearchRequest, `"providers":["keenable"],`), "invalid_request", nil},
		{"search: two providers", "search", strings.Replace(managedSearchRequest, `["keenable"]`, `["keenable","perplexity-search"]`, 1), "invalid_request", nil},
		{"search: another tier", "search", with(managedSearchRequest, `"tier":"max"`), "invalid_request", nil},
		{"search: another size", "search", with(managedSearchRequest, `"max_results":5`), "invalid_request", nil},
		{"search: the merged view", "search", with(managedSearchRequest, `"view":"merged"`), "invalid_request", nil},
		{"search: a filter", "search", with(managedSearchRequest, `"domain_filter":["a.test"]`), "invalid_request", nil},
		{"search: an objective", "search", with(managedSearchRequest, `"objective":"o"`), "invalid_request", nil},
		{"search: a merged size", "search", with(managedSearchRequest, `"merged_limit":3`), "invalid_request", nil},
		{"search: the default cache said", "search", with(managedSearchRequest, `"cache":"default"`), "invalid_request", nil},
		{"search: a use", "search", with(managedSearchRequest, `"use":"training"`), "invalid_request", nil},
		{"search: undated", "search", with(managedSearchRequest, `"undated":"drop"`), "invalid_request", nil},
		{"search: --tier", "search", managedSearchRequest, "invalid_flags", []string{"-tier", "max"}},
		{"search: --view merged", "search", managedSearchRequest, "invalid_flags", []string{"-view", "merged"}},
		{"search: --fresh", "search", managedSearchRequest, "invalid_flags", []string{"-fresh"}},
		{"read: a handle alone", "fetch", without(managedFetchRequest, `,"tool_id":"`+testToolID+`"`), "tool_id_required", nil},
		{"read: a tool id alone", "fetch", without(managedFetchRequest, `,"rollout_handle":"`+testHandle+`"`), "rollout_handle_required", nil},
		{"read: a handle of another shape", "fetch", strings.Replace(managedFetchRequest, testHandle, "h", 1), "invalid_rollout_handle", nil},
		{"read: no cutoff", "fetch", without(managedFetchRequest, asOf), "rollout_cutoff_required", nil},
		{"read: a source id", "fetch", strings.Replace(managedFetchRequest, `{"url":"https://a.test/1"}`, `{"source_id":"s_0123456789abcdef0123456789abcdef"}`, 1), "invalid_request", nil},
		{"read: two pages", "fetch", strings.Replace(managedFetchRequest, `{"url":"https://a.test/1"}`, `{"url":"https://a.test/1"},{"url":"https://a.test/2"}`, 1), "invalid_request", nil},
		{"read: another size", "fetch", with(managedFetchRequest, `"max_chars":10000`), "invalid_request", nil},
		{"read: an offset", "fetch", with(managedFetchRequest, `"offset":0`), "invalid_request", nil},
		{"read: a query", "fetch", with(managedFetchRequest, `"query":"q"`), "invalid_request", nil},
		{"read: a use", "fetch", with(managedFetchRequest, `"use":"training"`), "invalid_request", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			args := append([]string{"-config", cfg}, tc.args...)
			var code int
			var out, errOut string
			if tc.command == "search" {
				code, out, errOut = runSearchStdin(t, fixedSearchOps(root), managedEnv, tc.request, args...)
			} else {
				code, out, errOut = runFetchStdin(t, managedEnv, tc.request, args...)
			}
			if code != exitUsage || len(fr.reqs) != 0 {
				t.Fatalf("exit %d with %d requests: %s %s", code, len(fr.reqs), out, errOut)
			}
			if !strings.Contains(out, `"code":"`+tc.code+`"`) || !strings.Contains(out, `"action":"fix_input"`) {
				t.Errorf("want %s: %s", tc.code, out)
			}
		})
	}
}

// The router's documented refusals of a managed call keep their code, and
// the action follows the status.
func TestManagedRefusalsKeepTheRoutersCode(t *testing.T) {
	for _, tc := range []struct {
		status int
		code   string
		exit   int
		action string
	}{
		{400, "rollout_cutoff_mismatch", exitClientErr, actionFixInput},
		{403, "managed_rollouts_disabled", exitClientErr, actionCheckAccess},
		{404, "rollout_not_found", exitClientErr, actionReport},
		{409, "rollout_budget_exhausted", exitClientErr, actionReport},
		{409, "rollout_conflict", exitClientErr, actionReport},
		{409, "rollout_tool_finished", exitClientErr, actionReport},
		{429, "rollout_quota_exceeded", exitClientErr, actionRetry},
		{503, "rollout_rebuilding", exitServerErr, actionRetry},
		{503, "rollout_in_progress", exitServerErr, actionRetry},
	} {
		t.Run(tc.code, func(t *testing.T) {
			handler := func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"no","code":"` + tc.code + `"}`))
			}
			check := func(command string, exit int, out string) {
				if exit != tc.exit || !strings.Contains(out, `"code":"`+tc.code+`"`) || !strings.Contains(out, `"action":"`+tc.action+`"`) {
					t.Errorf("%s: exit %d: %s", command, exit, out)
				}
			}
			_, cfg, root := newFakeRouter(t, handler)
			exit, out, _ := runSearchStdin(t, fixedSearchOps(root), managedEnv, managedSearchRequest, "-config", cfg)
			check("search", exit, out)
			_, cfg, _ = newFakeRouter(t, handler)
			exit, out, _ = runFetchStdin(t, managedEnv, managedFetchRequest, "-config", cfg)
			check("fetch", exit, out)
		})
	}
}

// A router that redirects to another origin gets the call followed nowhere:
// neither the key nor the rollout's handle leaves the configured origin.
func TestManagedCallsStayOnTheConfiguredOrigin(t *testing.T) {
	var reached []string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reached = append(reached, r.Method+" "+r.URL.Path)
	}))
	defer other.Close()
	redirect := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect) // #nosec G710 -- the off-origin redirect under test, to this test's own server
	}
	_, cfg, root := newFakeRouter(t, redirect)
	if code, out, _ := runSearchStdin(t, fixedSearchOps(root), managedEnv, managedSearchRequest, "-config", cfg); code == exitOK {
		t.Errorf("search followed: %s", out)
	}
	if code, out, _ := runFetchStdin(t, managedEnv, managedFetchRequest, "-config", cfg); code == exitOK {
		t.Errorf("fetch followed: %s", out)
	}
	if code, out, _ := runRollouts(t, "managed", "delete", "-config", cfg, "-rollout-handle", testHandle); code == exitOK {
		t.Errorf("delete followed: %s", out)
	}
	if len(reached) != 0 {
		t.Errorf("the other origin was reached: %v", reached)
	}
}
