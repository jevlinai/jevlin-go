package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const rolloutsKey = "sr-SENTINELROLLOUTS-5d1c"

func runClientCmd(t *testing.T, fn func([]string, *bytes.Buffer, *bytes.Buffer, func(string) string) int, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := fn(args, &out, &errOut, installedAs(envOf(map[string]string{"JEVLIN_API_KEY": rolloutsKey, "JEVLIN_TRACE": "off"}), args))
	return code, out.String(), errOut.String()
}

func runRollouts(t *testing.T, args ...string) (int, string, string) {
	return runClientCmd(t, func(a []string, o, e *bytes.Buffer, g func(string) string) int { return cmdRollouts(a, o, e, g) }, args...)
}

// Each read goes to the spec's route with the spec's query names, and only
// the filters given are sent.
func TestRolloutsReadsSendTheSpecsQuery(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		path string
		want map[string]string
	}{
		{"summary, every filter", []string{"summary", "-question-id", "q1", "-group-id", "g1", "-since", "2026-03-01T00:00:00Z",
			"-until", "2026-03-02T00:00:00Z", "-limit", "50", "-cursor", "abc", "-run-key", "rk-1"},
			"/v1/rollouts/summary", map[string]string{"question_id": "q1", "group_id": "g1", "since": "2026-03-01T00:00:00Z",
				"until": "2026-03-02T00:00:00Z", "limit": "50", "cursor": "abc", "run_key": "rk-1"}},
		{"summary, none", []string{"summary"}, "/v1/rollouts/summary", map[string]string{}},
		{"export", []string{"export", "-question-id", "q1", "-rollout-id", "r1", "-limit", "5"}, "/v1/rollouts/export",
			map[string]string{"question_id": "q1", "rollout_id": "r1", "limit": "5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var method, auth string
			var query map[string][]string
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				method, auth, query = r.Method, r.Header.Get("Authorization"), r.URL.Query()
				if r.URL.Path != tc.path {
					t.Errorf("path %s, want %s", r.URL.Path, tc.path)
				}
				_, _ = w.Write([]byte(`{"kind":"end"}` + "\n"))
			})
			args := append([]string{tc.args[0], "-config", cfg}, tc.args[1:]...)
			code, out, errOut := runRollouts(t, args...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			if method != http.MethodGet || auth != "Bearer "+rolloutsKey {
				t.Errorf("%s auth=%q", method, auth)
			}
			if len(query) != len(tc.want) {
				t.Errorf("query %v, want %v", query, tc.want)
			}
			for k, v := range tc.want {
				if got := query[k]; len(got) != 1 || got[0] != v {
					t.Errorf("query %s=%v, want %s", k, got, v)
				}
			}
			if strings.Contains(out+errOut, rolloutsKey) {
				t.Error("the key reached the output")
			}
			if tc.args[0] == "export" && out != `{"kind":"end"}`+"\n" {
				t.Errorf("export is the router's bytes, got %q", out)
			}
		})
	}
}

// outcome set sends exactly the spec's OutcomeRequest fields, those given.
func TestOutcomeSetSendsTheSpecsBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{"every field", []string{"-question-id", "q1", "-rollout-id", "r1", "-group-id", "g1", "-answer", `{"p":0.7}`, "-outcome", `"yes"`,
			"-reward", "0.5", "-resolved-at", "2026-03-02T00:00:00Z"},
			map[string]any{"question_id": "q1", "rollout_id": "r1", "group_id": "g1", "answer": map[string]any{"p": 0.7}, "outcome": "yes",
				"reward": 0.5, "resolved_at": "2026-03-02T00:00:00Z"}},
		{"nulls are values", []string{"-question-id", "q1", "-rollout-id", "r1", "-answer", `null`, "-outcome", `null`},
			map[string]any{"question_id": "q1", "rollout_id": "r1", "answer": nil, "outcome": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var method, path string
			fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.Path
				_, _ = w.Write([]byte(`{"stored":true,"question_id":"q1","rollout_id":"r1","stored_at":"2026-03-02T00:00:00Z","expires_at":"2026-04-01T00:00:00Z"}`))
			})
			code, out, errOut := runRollouts(t, append([]string{"outcome", "set", "-config", cfg, "-json"}, tc.args...)...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			if method != http.MethodPost || path != "/v1/rollouts/outcome" {
				t.Errorf("%s %s", method, path)
			}
			var got map[string]any
			if err := json.Unmarshal(fr.body, &got); err != nil {
				t.Fatal(err)
			}
			if !sameJSON(got, tc.want) {
				t.Errorf("body %v, want %v", got, tc.want)
			}
			if !strings.Contains(out, `"stored":true`) {
				t.Errorf("the router's answer is not in the envelope: %s", out)
			}
		})
	}
}

// What is refused before anything is sent.
func TestRolloutsRefusesBeforeSending(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		says string
	}{
		{"a write must state every field", []string{"outcome", "set", "-question-id", "q1", "-rollout-id", "r1", "-answer", `1`}, "required"},
		{"answer must be JSON", []string{"outcome", "set", "-question-id", "q1", "-rollout-id", "r1", "-answer", `{`, "-outcome", `1`}, "not valid JSON"},
		{"a bad id", []string{"outcome", "set", "-question-id", "q 1", "-rollout-id", "r1", "-answer", `1`, "-outcome", `1`}, "-question-id"},
		{"a bad time", []string{"summary", "-since", "yesterday"}, "RFC 3339"},
		{"delete: a rollout alone", []string{"outcome", "delete", "-rollout-id", "r1"}, "one way"},
		{"delete: group with question", []string{"outcome", "delete", "-group-id", "g", "-question-id", "q"}, "one way"},
		{"delete: nothing", []string{"outcome", "delete"}, "one way"},
		{"summary has no rollout filter", []string{"summary", "-rollout-id", "r1"}, "export"},
		{"an unknown subcommand", []string{"bogus"}, "no subcommand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, _ := newFakeRouter(t, okHandler(`{}`))
			a := tc.args
			n := 1
			if a[0] == "outcome" && len(a) > 1 {
				n = 2
			}
			args := append(append(append([]string{}, a[:n]...), "-config", cfg), a[n:]...)
			code, out, errOut := runRollouts(t, args...)
			if code != exitUsage || len(fr.reqs) != 0 {
				t.Fatalf("exit %d with %d requests: %s %s", code, len(fr.reqs), out, errOut)
			}
			if !strings.Contains(out+errOut, tc.says) {
				t.Errorf("output does not say %q: %s %s", tc.says, out, errOut)
			}
		})
	}
}

// delete takes the selector in the query, no body, and the router's
// {"deleted": n} comes back.
func TestOutcomeDeleteSelectors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-question-id", "q1", "-rollout-id", "r1"}, "question_id=q1&rollout_id=r1"},
		{[]string{"-question-id", "q1"}, "question_id=q1"},
		{[]string{"-group-id", "g1"}, "group_id=g1"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var method, rawQuery string
			fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				method, rawQuery = r.Method, r.URL.RawQuery
				_, _ = w.Write([]byte(`{"deleted":2}`))
			})
			code, out, errOut := runRollouts(t, append([]string{"outcome", "delete", "-config", cfg}, tc.args...)...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			if method != http.MethodDelete || rawQuery != tc.want || len(fr.body) != 0 {
				t.Errorf("%s ?%s body %q", method, rawQuery, fr.body)
			}
			if !strings.Contains(out, `"deleted": 2`) {
				t.Errorf("answer %s", out)
			}
		})
	}
}

// The router's code is kept, and an unknown route on a rollouts call is not
// described as a run-keys problem.
func TestRolloutsKeepTheRoutersCode(t *testing.T) {
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"no retention","code":"rollouts_require_retention"}`))
	})
	code, out, _ := runRollouts(t, "outcome", "set", "-config", cfg, "-json", "-question-id", "q", "-rollout-id", "r", "-answer", "1", "-outcome", "1")
	if code != exitClientErr || !strings.Contains(out, "rollouts_require_retention") || !strings.Contains(out, `"command":"rollouts"`) {
		t.Errorf("exit %d: %s", code, out)
	}
	_, cfg2, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"x","code":"unknown_route"}`))
	})
	_, out, errOut := runRollouts(t, "summary", "-config", cfg2)
	if strings.Contains(out+errOut, "run keys") {
		t.Errorf("a rollouts answer talks about run keys: %s %s", out, errOut)
	}
}

func TestAccountAndFastSetsAreOneGet(t *testing.T) {
	for _, tc := range []struct {
		name, path, answer string
		fn                 func([]string, *bytes.Buffer, *bytes.Buffer, func(string) string) int
	}{
		{"account", "/v1/account", `{"key":{"id":"k1"}}`, func(a []string, o, e *bytes.Buffer, g func(string) string) int { return cmdAccount(a, o, e, g) }},
		{"fast-sets", "/v1/fast-sets", `{"default":"economy","sets":[]}`, func(a []string, o, e *bytes.Buffer, g func(string) string) int { return cmdFastSets(a, o, e, g) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var method, path string
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.Path
				_, _ = w.Write([]byte(tc.answer))
			})
			code, out, errOut := runClientCmd(t, tc.fn, "-config", cfg, "-json")
			if code != exitOK || method != http.MethodGet || path != tc.path {
				t.Fatalf("exit %d %s %s: %s %s", code, method, path, out, errOut)
			}
			if !strings.Contains(out, `"data":`+tc.answer) || !strings.Contains(out, `"command":"`+tc.name+`"`) {
				t.Errorf("the router's JSON is not the data: %s", out)
			}
			if code, _, _ := runClientCmd(t, tc.fn, "-config", cfg, "extra"); code != exitUsage {
				t.Errorf("an argument was accepted, exit %d", code)
			}
		})
	}
}
