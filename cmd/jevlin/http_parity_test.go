package main

// traces, feedback, limits set and the managed rollout commands, each held to
// what a loopback router receives and to what the command prints.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func runTraces(t *testing.T, args ...string) (int, string, string) {
	return runClientCmd(t, func(a []string, o, e *bytes.Buffer, g func(string) string) int { return cmdTraces(a, o, e, g) }, args...)
}

func runFeedback(t *testing.T, args ...string) (int, string, string) {
	return runClientCmd(t, func(a []string, o, e *bytes.Buffer, g func(string) string) int { return cmdFeedback(a, o, e, g) }, args...)
}

func runLimitsCmd(t *testing.T, args ...string) (int, string, string) {
	return runClientCmd(t, func(a []string, o, e *bytes.Buffer, g func(string) string) int { return cmdLimits(a, o, e, g) }, args...)
}

// wire is one request as the router received it.
type wireSeen struct {
	method, path, query, auth, handle, contentType, body string
}

// recordingBody answers every request with status and answer, and keeps what
// came. The body is newFakeRouter's own record, which it reads before the
// handler runs.
func recordingBody(t *testing.T, status int, answer string) (*[]wireSeen, string) {
	t.Helper()
	seen := &[]wireSeen{}
	var fr *fakeRouter
	fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		fr.mu.Lock()
		body := string(fr.body)
		fr.mu.Unlock()
		*seen = append(*seen, wireSeen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"),
			r.Header.Get("Jevlin-Rollout"), r.Header.Get("Content-Type"), body})
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	})
	return seen, cfg
}

func wantWire(t *testing.T, seen []wireSeen, want wireSeen) {
	t.Helper()
	want.auth = "Bearer " + rolloutsKey
	if want.body != "" {
		want.contentType = "application/json"
	}
	if len(seen) != 1 || seen[0] != want {
		t.Errorf("sent %+v\nwant %+v", seen, want)
	}
}

// insertConfig puts -config after the first n words, where the flags begin.
func insertConfig(args []string, n int, cfg string) []string {
	return append(append(append([]string{}, args[:n]...), "-config", cfg), args[n:]...)
}

func TestTracesCommandsSendTheContractsRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		n    int
		want wireSeen
	}{
		{"list, every filter", []string{"list", "-limit", "5", "-before", "0197-aa", "-since", "2026-03-01T00:00:00Z", "-until", "2026-03-02T00:00:00Z"}, 1,
			wireSeen{method: "GET", path: "/v1/traces", query: "before=0197-aa&limit=5&since=2026-03-01T00%3A00%3A00Z&until=2026-03-02T00%3A00%3A00Z"}},
		{"list, none", []string{"list"}, 1, wireSeen{method: "GET", path: "/v1/traces"}},
		{"get", []string{"get", "0197f3a2-7c1e_A"}, 1, wireSeen{method: "GET", path: "/v1/traces/0197f3a2-7c1e_A"}},
		{"get, id before the flags", []string{"get", "abc", "-json"}, 1, wireSeen{method: "GET", path: "/v1/traces/abc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen, cfg := recordingBody(t, 200, `{"trace_id":"t1","count":0}`)
			// -config goes after the subcommand and, for get, may follow the id.
			args := insertConfig(tc.args, tc.n, cfg)
			code, out, errOut := runTraces(t, args...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			wantWire(t, *seen, tc.want)
			if strings.Contains(out+errOut, rolloutsKey) || !strings.Contains(out, "t1") {
				t.Errorf("output %s %s", out, errOut)
			}
		})
	}
	_, cfg := recordingBody(t, 200, `{"trace_id":"t1"}`)
	if _, out, _ := runTraces(t, "get", "-config", cfg, "-json", "t1"); !strings.Contains(out, `"data":{"trace_id":"t1"}`) || !strings.Contains(out, `"command":"traces"`) {
		t.Errorf("machine output %s", out)
	}
	if _, out, _ := runTraces(t, "get", "-config", cfg, "t1"); out != "{\n  \"trace_id\": \"t1\"\n}\n" {
		t.Errorf("plain output %q", out)
	}
}

func TestFeedbackSendsOneEvent(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		body string
	}{
		{"every field", []string{"-trace-id", "t1", "-type", "result.cited", "-url", "https://a.test/1", "-provider", "keenable"},
			`{"trace_id":"t1","events":[{"type":"result.cited","url":"https://a.test/1","provider":"keenable"}]}`},
		{"a session event", []string{"-trace-id", "t1", "-type", "session.abandoned"},
			`{"trace_id":"t1","events":[{"type":"session.abandoned"}]}`},
		{"a type the router judges", []string{"-trace-id", "t1", "-type", "new.kind"}, `{"trace_id":"t1","events":[{"type":"new.kind"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen, cfg := recordingBody(t, 202, "")
			code, out, errOut := runFeedback(t, append([]string{"-config", cfg}, tc.args...)...)
			if code != exitOK || out != "accepted\n" {
				t.Fatalf("exit %d: %q %s", code, out, errOut)
			}
			wantWire(t, *seen, wireSeen{method: "POST", path: "/v1/feedback", body: tc.body})
		})
	}
}

// 202 is success whatever its body; another 2xx is not the answer.
func TestFeedbackTakes202Only(t *testing.T) {
	for _, answer := range []string{"", "not json", `{"ok":true}`} {
		_, cfg := recordingBody(t, 202, answer)
		code, out, errOut := runFeedback(t, "-config", cfg, "-json", "-trace-id", "t1", "-type", "answer.accepted")
		env := decodeEnvelope(t, out)
		if code != exitOK || env["ok"] != true || env["command"] != "feedback" {
			t.Errorf("body %q: exit %d: %s %s", answer, code, out, errOut)
		}
	}
	_, cfg := recordingBody(t, 200, `{}`)
	code, out, _ := runFeedback(t, "-config", cfg, "-json", "-trace-id", "t1", "-type", "answer.accepted")
	if code != exitServerErr || !strings.Contains(out, "invalid_router_response") {
		t.Errorf("a 200: exit %d: %s", code, out)
	}
}

func TestLimitsSetSendsOnlyTheWindowsNamed(t *testing.T) {
	const answer = `{"tenant_id":"t","limits":{"daily_micros":5000000,"weekly_micros":0,"monthly_micros":50000000},"today":{"spent_micros":1000000,"ceiling_micros":5000000,"remaining_micros":4000000}}`
	for _, tc := range []struct {
		name string
		args []string
		body string
	}{
		{"one window", []string{"-daily-micros", "5000000"}, `{"daily_micros":5000000}`},
		{"0 clears", []string{"-weekly-micros", "0"}, `{"weekly_micros":0}`},
		{"every window", []string{"-daily-micros", "1", "-weekly-micros", "2", "-monthly-micros", "3"},
			`{"daily_micros":1,"monthly_micros":3,"weekly_micros":2}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen, cfg := recordingBody(t, 200, answer)
			code, out, errOut := runLimitsCmd(t, append([]string{"set", "-config", cfg}, tc.args...)...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			wantWire(t, *seen, wireSeen{method: "POST", path: "/v1/limits", body: tc.body})
			// It prints as limits does.
			var want bytes.Buffer
			five, zero, fifty, one, four := int64(5000000), int64(0), int64(50000000), int64(1000000), int64(4000000)
			printLimits(&want, limitsReport{limitsCaps{&five, &zero, &fifty}, &limitsToday{&one, &five, &four}})
			if out != want.String() {
				t.Errorf("plain output\n%s\nwant\n%s", out, want.String())
			}
		})
	}
	_, cfg := recordingBody(t, 200, answer)
	_, out, _ := runLimitsCmd(t, "set", "-config", cfg, "-json", "-daily-micros", "5000000")
	env := decodeEnvelope(t, out)
	data, _ := env["data"].(map[string]any)
	if env["command"] != "limits" || data["daily_micros"] != float64(5000000) || data["weekly_micros"] != float64(0) {
		t.Errorf("machine output %s", out)
	}
}

func TestManagedCreateSendsTheContractsBody(t *testing.T) {
	const answer = `{"rollout_handle":"` + testHandle + `","state":"open"}`
	base := []string{"managed", "create", "-question-id", "q1", "-rollout-id", "r1", "-arm", "tools", "-as-of", "2026-03-01T12:00:00Z",
		"-max-searches", "2", "-max-reads", "1"}
	for _, tc := range []struct {
		name   string
		status int
		args   []string
		body   string
	}{
		{"created", 201, base, `{"arm":"tools","as_of":"2026-03-01T12:00:00Z","budgets":{"max_reads":1,"max_searches":2},` +
			`"contract":"jevlin-env/0","question_id":"q1","rollout_id":"r1"}`},
		{"a retry, with group and provider", 200, append(append([]string{}, base...), "-group-id", "g1", "-search-provider", "keenable"),
			`{"arm":"tools","as_of":"2026-03-01T12:00:00Z","budgets":{"max_reads":1,"max_searches":2},"contract":"jevlin-env/0",` +
				`"group_id":"g1","question_id":"q1","rollout_id":"r1","search_provider":"keenable"}`},
		{"closed book", 201, []string{"managed", "create", "-question-id", "q1", "-rollout-id", "r1", "-arm", "closed_book",
			"-as-of", "2026-03-01T12:00:00Z", "-max-searches", "0", "-max-reads", "0"},
			`{"arm":"closed_book","as_of":"2026-03-01T12:00:00Z","budgets":{"max_reads":0,"max_searches":0},` +
				`"contract":"jevlin-env/0","question_id":"q1","rollout_id":"r1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen, cfg := recordingBody(t, tc.status, answer)
			code, out, errOut := runRollouts(t, insertConfig(tc.args, 2, cfg)...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			wantWire(t, *seen, wireSeen{method: "POST", path: "/v1/rollouts", body: tc.body})
			if !strings.Contains(out, `"rollout_handle": "`+testHandle+`"`) {
				t.Errorf("plain output %s", out)
			}
		})
	}
	_, cfg := recordingBody(t, 201, answer)
	_, out, _ := runRollouts(t, append(insertConfig(base, 2, cfg), "-json")...)
	if !strings.Contains(out, `"data":`+answer) || !strings.Contains(out, `"command":"rollouts"`) {
		t.Errorf("machine output %s", out)
	}
}

func TestManagedDeleteSendsTheHandleAndTakes204(t *testing.T) {
	seen, cfg := recordingBody(t, 204, "")
	code, out, errOut := runRollouts(t, "managed", "delete", "-config", cfg, "-rollout-handle", testHandle)
	if code != exitOK || out != "deleted\n" {
		t.Fatalf("exit %d: %q %s", code, out, errOut)
	}
	wantWire(t, *seen, wireSeen{method: "DELETE", path: "/v1/rollouts", handle: testHandle})
	_, out, _ = runRollouts(t, "managed", "delete", "-config", cfg, "-json", "-rollout-handle", testHandle)
	if env := decodeEnvelope(t, out); env["ok"] != true || env["command"] != "rollouts" {
		t.Errorf("machine output %s", out)
	}
	_, cfg = recordingBody(t, 200, `{}`)
	code, out, _ = runRollouts(t, "managed", "delete", "-config", cfg, "-json", "-rollout-handle", testHandle)
	if code != exitServerErr || !strings.Contains(out, "invalid_router_response") {
		t.Errorf("a 200: exit %d: %s", code, out)
	}
}

func TestManagedViewAndClose(t *testing.T) {
	for _, sub := range []string{"summary", "export"} {
		seen, cfg := recordingBody(t, 200, `{}`)
		code, out, errOut := runRollouts(t, sub, "-config", cfg, "-view", "managed", "-rollout-handle", testHandle)
		if code != exitOK {
			t.Fatalf("%s: exit %d: %s %s", sub, code, out, errOut)
		}
		wantWire(t, *seen, wireSeen{method: "GET", path: "/v1/rollouts/" + sub, query: "rollout_handle=" + testHandle + "&view=managed"})
		seen, cfg = recordingBody(t, 200, `{}`)
		runRollouts(t, sub, "-config", cfg, "-view", "managed")
		wantWire(t, *seen, wireSeen{method: "GET", path: "/v1/rollouts/" + sub, query: "view=managed"})
	}
	const body = `{"answer":1,"outcome":2,"question_id":"q1","rollout_id":"r1"}`
	set := []string{"outcome", "set", "-question-id", "q1", "-rollout-id", "r1", "-answer", "1", "-outcome", "2"}
	seen, cfg := recordingBody(t, 200, `{"stored":true,"state":"closed"}`)
	code, out, errOut := runRollouts(t, append(insertConfig(set, 2, cfg), "-rollout-handle", testHandle)...)
	if code != exitOK || !strings.Contains(out, `"state": "closed"`) {
		t.Fatalf("exit %d: %s %s", code, out, errOut)
	}
	wantWire(t, *seen, wireSeen{method: "POST", path: "/v1/rollouts/outcome", handle: testHandle, body: body})
	seen, cfg = recordingBody(t, 200, `{}`)
	runRollouts(t, insertConfig(set, 2, cfg)...)
	wantWire(t, *seen, wireSeen{method: "POST", path: "/v1/rollouts/outcome", body: body})
}

// Every usage error of the new commands and flags sends nothing.
func TestNewCommandsRefuseBeforeSending(t *testing.T) {
	create := func(change ...string) []string {
		args := map[string]string{"-question-id": "q1", "-rollout-id": "r1", "-arm": "a", "-as-of": "2026-03-01T12:00:00Z",
			"-max-searches": "1", "-max-reads": "1"}
		for i := 0; i+1 < len(change); i += 2 {
			args[change[i]] = change[i+1]
		}
		out := []string{"managed", "create"}
		for k, v := range args {
			if v != "(leave out)" {
				out = append(out, k, v)
			}
		}
		return out
	}
	set := []string{"outcome", "set", "-question-id", "q1", "-rollout-id", "r1", "-answer", "1", "-outcome", "2"}
	type run = func(*testing.T, ...string) (int, string, string)
	for _, tc := range []struct {
		name string
		run  run
		args []string
		n    int
		says string
	}{
		{"traces: no subcommand word", runTraces, []string{"show"}, 1, "list or get"},
		{"traces list: an argument", runTraces, []string{"list", "x"}, 1, "no arguments"},
		{"traces list: a negative limit", runTraces, []string{"list", "-limit", "-1"}, 1, "positive"},
		{"traces list: a bad since", runTraces, []string{"list", "-since", "monday"}, 1, "RFC 3339"},
		{"traces list: a bad until", runTraces, []string{"list", "-until", "monday"}, 1, "RFC 3339"},
		{"traces get: no id", runTraces, []string{"get"}, 1, "one trace id"},
		{"traces get: two ids", runTraces, []string{"get", "a", "b"}, 1, "one trace id"},
		{"traces get: a path", runTraces, []string{"get", "../limits"}, 1, "a trace id is"},
		{"traces get: a query", runTraces, []string{"get", "a?x=1"}, 1, "a trace id is"},
		{"traces get: too long", runTraces, []string{"get", strings.Repeat("a", 129)}, 1, "a trace id is"},
		{"traces get: a key", runTraces, []string{"get", "sr-abc"}, 1, "never a key"},
		{"feedback: no trace", runFeedback, []string{"-type", "answer.accepted"}, 0, "required"},
		{"feedback: no type", runFeedback, []string{"-trace-id", "t"}, 0, "required"},
		{"feedback: a result without its url", runFeedback, []string{"-trace-id", "t", "-type", "result.fetched"}, 0, "-url"},
		{"feedback: an argument", runFeedback, []string{"-trace-id", "t", "-type", "judge.agree", "x"}, 0, "no arguments"},
		{"limits set: nothing", runLimitsCmd, []string{"set"}, 1, "needs"},
		{"limits set: negative", runLimitsCmd, []string{"set", "-daily-micros", "-1"}, 1, "0 or more"},
		{"limits set: not a number", runLimitsCmd, []string{"set", "-weekly-micros", "5usd"}, 1, "0 or more"},
		{"limits set: twice", runLimitsCmd, []string{"set", "-daily-micros", "1", "-daily-micros", "2"}, 1, "only once"},
		{"limits set: an argument", runLimitsCmd, []string{"set", "-daily-micros", "1", "x"}, 1, "no arguments"},
		{"reward: hex", runRollouts, append(append([]string{}, set...), "-reward", "0x1p4"), 2, "-reward"},
		{"reward: an underscore", runRollouts, append(append([]string{}, set...), "-reward", "1_000"), 2, "-reward"},
		{"reward: infinity", runRollouts, append(append([]string{}, set...), "-reward", "Inf"), 2, "-reward"},
		{"reward: not a number", runRollouts, append(append([]string{}, set...), "-reward", "NaN"), 2, "-reward"},
		{"reward: a plus", runRollouts, append(append([]string{}, set...), "-reward", "+1"), 2, "-reward"},
		{"reward: too big", runRollouts, append(append([]string{}, set...), "-reward", "1e999"), 2, "-reward"},
		{"reward: empty", runRollouts, append(append([]string{}, set...), "-reward", ""), 2, "-reward"},
		{"reward: a space", runRollouts, append(append([]string{}, set...), "-reward", " 1"), 2, "-reward"},
		{"reward: a leading zero", runRollouts, append(append([]string{}, set...), "-reward", "01"), 2, "-reward"},
		{"reward: no leading digit", runRollouts, append(append([]string{}, set...), "-reward", ".5"), 2, "-reward"},
		{"reward: a word", runRollouts, append(append([]string{}, set...), "-reward", "high"), 2, "-reward"},
		{"summary: -limit 0", runRollouts, []string{"summary", "-limit", "0"}, 1, "positive"},
		{"summary: -limit -1", runRollouts, []string{"summary", "-limit", "-1"}, 1, "positive"},
		{"export: -limit 0", runRollouts, []string{"export", "-limit", "0"}, 1, "positive"},
		{"export: -limit -1", runRollouts, []string{"export", "-limit", "-1"}, 1, "positive"},
		{"traces list: -limit 0", runTraces, []string{"list", "-limit", "0"}, 1, "positive"},
		{"limits set: a cap of -0", runLimitsCmd, []string{"set", "-daily-micros", "-0"}, 1, "0 or more"},
		{"limits set: a cap of +1", runLimitsCmd, []string{"set", "-daily-micros", "+1"}, 1, "0 or more"},
		{"limits set: a cap of -5", runLimitsCmd, []string{"set", "-daily-micros", "-5"}, 1, "0 or more"},
		{"limits set: a cap of nothing", runLimitsCmd, []string{"set", "-daily-micros", ""}, 1, "0 or more"},
		{"export: a run key", runRollouts, []string{"export", "-run-key", "rk"}, 1, "-run-key"},
		{"managed: no verb", runRollouts, []string{"managed", "list"}, 2, "create or delete"},
		{"create: no question", runRollouts, create("-question-id", "(leave out)"), 2, "required"},
		{"create: no rollout", runRollouts, create("-rollout-id", "(leave out)"), 2, "required"},
		{"create: no arm", runRollouts, create("-arm", "(leave out)"), 2, "required"},
		{"create: no cutoff", runRollouts, create("-as-of", "(leave out)"), 2, "required"},
		{"create: no search budget", runRollouts, create("-max-searches", "(leave out)"), 2, "required"},
		{"create: no read budget", runRollouts, create("-max-reads", "(leave out)"), 2, "required"},
		{"create: too many searches", runRollouts, create("-max-searches", "6"), 2, "0 to 5"},
		{"create: too many reads", runRollouts, create("-max-reads", "4"), 2, "0 to 3"},
		{"create: a negative budget", runRollouts, create("-max-reads", "-1"), 2, "0 to 3"},
		{"create: a bad id", runRollouts, create("-rollout-id", "r 1"), 2, "-rollout-id"},
		{"create: a bad group", runRollouts, create("-group-id", "g/1"), 2, "-group-id"},
		{"create: a bad cutoff", runRollouts, create("-as-of", "2026-03-01"), 2, "RFC 3339"},
		{"create: an empty provider", runRollouts, create("-search-provider", ""), 2, "-search-provider"},
		{"delete: no handle", runRollouts, []string{"managed", "delete"}, 2, "-rollout-handle"},
		{"delete: a bad handle", runRollouts, []string{"managed", "delete", "-rollout-handle", "rh_1"}, 2, "-rollout-handle"},
		{"summary: another view", runRollouts, []string{"summary", "-view", "all"}, 1, "managed"},
		{"summary: an empty view", runRollouts, []string{"summary", "-view", ""}, 1, "managed"},
		{"export: a handle without the view", runRollouts, []string{"export", "-rollout-handle", testHandle}, 1, "-view managed"},
		{"export: a bad handle", runRollouts, []string{"export", "-view", "managed", "-rollout-handle", "x"}, 1, "-rollout-handle"},
		{"summary: a run key with the view", runRollouts, []string{"summary", "-view", "managed", "-run-key", "rk"}, 1, "-run-key"},
		{"outcome set: a bad handle", runRollouts, append(append([]string{}, set...), "-rollout-handle", ""), 2, "-rollout-handle"},
		{"outcome delete: a handle", runRollouts, []string{"outcome", "delete", "-question-id", "q", "-rollout-handle", testHandle}, 2, "rollout-handle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, _ := newFakeRouter(t, okHandler(`{}`))
			code, out, errOut := tc.run(t, insertConfig(tc.args, tc.n, cfg)...)
			if code != exitUsage || len(fr.reqs) != 0 {
				t.Fatalf("exit %d with %d requests: %s %s", code, len(fr.reqs), out, errOut)
			}
			if !strings.Contains(out+errOut, tc.says) {
				t.Errorf("output does not say %q: %s %s", tc.says, out, errOut)
			}
		})
	}
}

// Each command keeps the router's code and takes its action from the status.
func TestNewCommandsKeepTheRoutersRefusals(t *testing.T) {
	get := []string{"get", "t1"}
	feedback := []string{"-trace-id", "t1", "-type", "judge.agree"}
	set := []string{"set", "-daily-micros", "1"}
	create := []string{"managed", "create", "-question-id", "q", "-rollout-id", "r", "-arm", "a", "-as-of", "2026-03-01T12:00:00Z",
		"-max-searches", "1", "-max-reads", "1"}
	del := []string{"managed", "delete", "-rollout-handle", testHandle}
	type run = func(*testing.T, ...string) (int, string, string)
	for _, tc := range []struct {
		run    run
		args   []string
		n      int
		status int
		code   string
		exit   int
		action string
	}{
		{runTraces, []string{"list"}, 1, 400, "invalid_request", exitClientErr, actionFixInput},
		{runTraces, []string{"list"}, 1, 403, "scope", exitClientErr, actionCheckAccess},
		{runTraces, get, 1, 404, "trace_not_found", exitClientErr, actionFixInput},
		{runTraces, get, 1, 401, "unauthorized", exitClientErr, actionLogin},
		{runFeedback, feedback, 0, 404, "trace_not_found", exitClientErr, actionFixInput},
		{runFeedback, feedback, 0, 400, "invalid_request", exitClientErr, actionFixInput},
		{runFeedback, feedback, 0, 403, "pinned_key_dated_only", exitClientErr, actionCheckAccess},
		{runFeedback, feedback, 0, 408, "body_timeout", exitClientErr, actionFixInput},
		{runLimitsCmd, set, 1, 403, "scope", exitClientErr, actionCheckAccess},
		{runLimitsCmd, set, 1, 400, "invalid_request", exitClientErr, actionFixInput},
		{runLimitsCmd, set, 1, 502, "reload_failed", exitServerErr, actionRetry},
		{runRollouts, create, 2, 403, "managed_rollouts_disabled", exitClientErr, actionCheckAccess},
		{runRollouts, create, 2, 403, "rollouts_require_retention", exitClientErr, actionCheckAccess},
		{runRollouts, create, 2, 409, "rollout_conflict", exitClientErr, actionFixInput},
		{runRollouts, create, 2, 429, "rollout_quota_exceeded", exitClientErr, actionRetry},
		{runRollouts, del, 2, 404, "rollout_not_found", exitClientErr, actionFixInput},
		{runRollouts, del, 2, 503, "rollout_rebuilding", exitServerErr, actionRetry},
	} {
		t.Run(tc.args[0]+" "+tc.code, func(t *testing.T) {
			_, cfg := recordingBody(t, tc.status, `{"error":"no","code":"`+tc.code+`"}`)
			args := append(insertConfig(tc.args, tc.n, cfg), "-json")
			code, out, _ := tc.run(t, args...)
			env := map[string]any{}
			if err := json.Unmarshal([]byte(out), &env); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if code != tc.exit || env["code"] != tc.code || env["action"] != tc.action {
				t.Errorf("exit %d code %v action %v: %s", code, env["code"], env["action"], out)
			}
		})
	}
}

// limits set and traces change money controls and read back a project's
// searches: no agent-facing text names them.
func TestAgentsAreNotToldOfLimitsSetOrTraces(t *testing.T) {
	texts := map[string]string{"skill.md": skillMD, "skill_reference.md": skillReferenceMD}
	tools, err := json.Marshal(mcpTools())
	if err != nil {
		t.Fatal(err)
	}
	texts["mcp tools"] = string(tools)
	for name, text := range texts {
		if len(text) < 100 {
			t.Fatalf("%s is empty", name)
		}
		for _, banned := range []string{"limits set", "jevlin traces", "/v1/traces", "-daily-micros"} {
			if strings.Contains(text, banned) {
				t.Errorf("%s names %q", name, banned)
			}
		}
	}
}

// A 5xx is to be sent again when its code says so or the answer carries a
// Retry-After that can be read; any other is reported.
func TestA5xxIsRetriedByItsCodeOrItsRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		status           int
		code, retryAfter string
		action           string
	}{
		{502, "reload_failed", "", actionRetry},
		{502, "reload_failed", "1", actionRetry},
		{503, "rollout_rebuilding", "", actionRetry},
		{503, "rollout_rebuilding", "5", actionRetry},
		{503, "rollout_in_progress", "", actionRetry},
		{503, "rollout_in_progress", "5", actionRetry},
		{503, "rollouts_store_failed", "", actionRetry},
		{503, "rollouts_store_failed", "5", actionRetry},
		{503, "paused", "", actionRetry},
		{503, "overloaded", "5", actionRetry},
		{503, "overloaded", "soon", actionReport},
		{500, "internal", "", actionReport},
		// Another mint would leave another key nobody holds.
		{500, "run_key_not_revoked", "3", actionReport},
	} {
		t.Run(tc.code+" "+tc.retryAfter, func(t *testing.T) {
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"no","code":"` + tc.code + `"}`))
			})
			code, out, _ := runRollouts(t, "summary", "-config", cfg, "-json")
			env := decodeEnvelope(t, out)
			if code != exitServerErr || env["action"] != tc.action || env["retryable"] != (tc.action == actionRetry) {
				t.Errorf("exit %d, want %s: %s", code, tc.action, out)
			}
		})
	}
}

// A printed error names no URL's query, in text and in the envelope: not on a
// transport failure and not on a refused redirect.
func TestAPrintedErrorHasNoQuery(t *testing.T) {
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	away := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound) // #nosec G710 -- the off-origin redirect under test, to this test's own server
	}
	args := []string{"-view", "managed", "-rollout-handle", testHandle, "-cursor", "SENTINELCURSOR", "-question-id", "SENTINELQUESTION"}
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		closed  bool
	}{
		{"the router is not there", nil, true},
		{"an off-origin redirect", away, false},
	} {
		for _, mode := range []string{"text", "-json"} {
			t.Run(tc.name+" "+mode, func(t *testing.T) {
				fr, cfg, _ := newFakeRouter(t, tc.handler)
				if tc.closed {
					fr.srv.Close()
				}
				a := append([]string{"summary", "-config", cfg}, args...)
				if mode == "-json" {
					a = append(a, mode)
				}
				code, out, errOut := runRollouts(t, a...)
				both := out + errOut
				if code != exitTransport || !strings.Contains(both, "/v1/rollouts/summary") && !strings.Contains(both, "off-origin") {
					t.Fatalf("exit %d: %s", code, both)
				}
				for _, secret := range []string{testHandle, "SENTINELCURSOR", "SENTINELQUESTION", "rollout_handle="} {
					if strings.Contains(both, secret) {
						t.Errorf("the error carries %q: %s", secret, both)
					}
				}
			})
		}
	}
}

// A write a redirect turned into a GET is not a success, whatever the GET
// answered: nobody can say it was made. One repeated as it was is made.
func TestAWriteFollowedAsAReadIsNotASuccess(t *testing.T) {
	const caps = `{"limits":{"daily_micros":1},"today":{}}`
	for _, tc := range []struct {
		name   string
		run    func(*testing.T, ...string) (int, string, string)
		args   []string
		n      int
		method string
		status int
		answer string
	}{
		{"limits set", runLimitsCmd, []string{"set", "-daily-micros", "1"}, 1, http.MethodPost, 200, caps},
		{"managed delete", runRollouts, []string{"managed", "delete", "-rollout-handle", testHandle}, 2, http.MethodDelete, 204, ""},
		{"feedback", runFeedback, []string{"-trace-id", "t", "-type", "judge.agree"}, 0, http.MethodPost, 202, ""},
	} {
		for _, redirect := range []int{301, 302, 303, 307, 308} {
			t.Run(fmt.Sprintf("%s %d", tc.name, redirect), func(t *testing.T) {
				var methods []string
				_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
					methods = append(methods, r.Method)
					if r.URL.Path != "/moved" {
						http.Redirect(w, r, "/moved", redirect)
						return
					}
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.answer))
				})
				code, out, _ := tc.run(t, append(insertConfig(tc.args, tc.n, cfg), "-json")...)
				env := decodeEnvelope(t, out)
				if redirect >= 307 {
					if code != exitOK || env["ok"] != true || len(methods) != 2 || methods[1] != tc.method {
						t.Errorf("exit %d after %v: %s", code, methods, out)
					}
					return
				}
				if code != exitServerErr || env["ok"] != false || env["code"] != "invalid_router_response" ||
					env["action"] != actionReport || !strings.Contains(out, "whether the change was made is not known") {
					t.Errorf("exit %d after %v: %s", code, methods, out)
				}
			})
		}
	}
}

// Export reads a page under its own ceiling, which no other call has.
func TestExportHasItsOwnCeiling(t *testing.T) {
	lower := func(t *testing.T, other, export int64) {
		saved, savedExport := searchMaxBody, exportMaxBody
		searchMaxBody, exportMaxBody = other, export
		t.Cleanup(func() { searchMaxBody, exportMaxBody = saved, savedExport })
	}
	line := `{"kind":"end","pad":"` + strings.Repeat("a", 200) + `"}` + "\n"
	t.Run("a page over every other call's ceiling", func(t *testing.T) {
		lower(t, 64, 1024)
		_, cfg := recordingBody(t, 200, line)
		if code, out, errOut := runRollouts(t, "export", "-config", cfg); code != exitOK || out != line {
			t.Errorf("exit %d: %q %s", code, out, errOut)
		}
		if code, out, _ := runRollouts(t, "summary", "-config", cfg, "-json"); code != exitServerErr {
			t.Errorf("summary read past its ceiling: %d %s", code, out)
		}
	})
	t.Run("a page over export's", func(t *testing.T) {
		lower(t, searchMaxBody, 64)
		_, cfg := recordingBody(t, 200, line)
		code, out, errOut := runRollouts(t, "export", "-config", cfg)
		if code != exitServerErr || out != "" || !strings.Contains(errOut, "-rollout-id") || !strings.Contains(errOut, "-limit") {
			t.Errorf("exit %d: %q %s", code, out, errOut)
		}
	})
}

func TestAnEmptyExportIsNotAnExport(t *testing.T) {
	_, cfg := recordingBody(t, 200, "")
	code, out, _ := runRollouts(t, "export", "-config", cfg, "-json")
	env := decodeEnvelope(t, out)
	if code != exitServerErr || env["code"] != "invalid_router_response" {
		t.Errorf("exit %d: %s", code, out)
	}
}

// Export prints the same JSON with nothing in it a terminal acts on, and a
// broken line stays broken.
func TestExportPrintsNothingATerminalActsOn(t *testing.T) {
	export := func(page string) string {
		_, cfg := recordingBody(t, 200, page)
		_, out, _ := runRollouts(t, "export", "-config", cfg)
		return out
	}
	const plain = "{\"kind\":\"rollout\",\"q\":\"caf\u00e9 \\u001b \ufffd\"}\r\n\t{\"kind\": \r\"end\"}\n"
	if out := export(plain); out != plain {
		t.Errorf("a page with nothing unsafe in it changed: %q", out)
	}
	unsafe := "{\"q\":\"a\u009bb\x7fc\u202ed\u200be\U000e0041f\"}"
	out := export(unsafe + "\n")
	if out != `{"q":"a\u009bb\u007fc\u202ed\u200be\udb40\udc41f"}`+"\n" {
		t.Errorf("printed %q", out)
	}
	var was, is map[string]string
	if json.Unmarshal([]byte(unsafe), &was) != nil || json.Unmarshal([]byte(out), &is) != nil || was["q"] != is["q"] {
		t.Errorf("the line no longer says the same: %q, was %q", is, was)
	}
	if out := export("{\"n\":1\x002}\n"); json.Valid([]byte(out)) || out != "{\"n\":1\ufffd2}\n" {
		t.Errorf("a broken line reads as a whole one: %q", out)
	}
	if out := export("a\x1b]0;title\ab\x9bc\n"); out != "a\ufffd]0;title\ufffdb\ufffdc\n" {
		t.Errorf("control characters printed: %q", out)
	}
}

// A page still arriving when its time runs out is not the router's fault: it
// can be asked for again, in smaller pieces. Export's time is its own.
func TestASlowExportIsATimeoutThatSaysWhatHelps(t *testing.T) {
	if exportTimeout <= runKeysTimeout {
		t.Fatalf("export has %s, the small calls %s", exportTimeout, runKeysTimeout)
	}
	saved := exportTimeout
	exportTimeout = 150 * time.Millisecond
	t.Cleanup(func() { exportTimeout = saved })
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"kind":"rollout"}` + "\n"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	code, out, _ := runRollouts(t, "export", "-config", cfg, "-json")
	env := decodeEnvelope(t, out)
	if code != exitTransport || env["code"] != "transport_error" || env["action"] != actionRetry ||
		!strings.Contains(out, "still arriving after 150ms") || !strings.Contains(out, "-rollout-id") {
		t.Errorf("exit %d: %s", code, out)
	}
}

// -use is a command-line flag; a --stdin request carries "use" itself.
func TestUseBesideStdinIsRefused(t *testing.T) {
	fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
	code, out, _ := runSearchStdin(t, fixedSearchOps(root), rolloutEnv,
		`{"version":1,"query":"q","as_of":"2026-03-01T12:00:00Z"}`, "-config", cfg, "-use", "evaluation")
	if code != exitUsage || len(fr.reqs) != 0 || !strings.Contains(out, `"code":"invalid_flags"`) {
		t.Errorf("exit %d with %d requests: %s", code, len(fr.reqs), out)
	}
}

// A JSON number is a reward, sent as the number it is.
func TestRewardTakesAJSONNumber(t *testing.T) {
	for given, sent := range map[string]string{"0": "0", "-0.5": "-0.5", "1e2": "100", "2.5E-1": "0.25"} {
		seen, cfg := recordingBody(t, 200, `{}`)
		code, out, errOut := runRollouts(t, "outcome", "set", "-config", cfg, "-question-id", "q", "-rollout-id", "r",
			"-answer", "1", "-outcome", "1", "-reward", given)
		if code != exitOK || len(*seen) != 1 || !strings.Contains((*seen)[0].body, `"reward":`+sent+`}`) &&
			!strings.Contains((*seen)[0].body, `"reward":`+sent+`,`) {
			t.Errorf("-reward %s: exit %d %s %s %+v", given, code, out, errOut, *seen)
		}
	}
}
