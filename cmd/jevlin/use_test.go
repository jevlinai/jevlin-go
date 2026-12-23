package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// "use" is the request field of the router's openapi (SearchRequest.use,
// FetchRequest.use): training, evaluation or serving, case included. The
// client sends it exactly as given, only when given, and refuses any other
// value with the router's own code, before anything is sent.
func TestUseGoesOutAsGivenOnASearch(t *testing.T) {
	const cut = "2026-03-01T12:00:00Z"
	for _, tc := range []struct {
		name   string
		args   []string
		stdin  string
		want   string // "" means the key must be absent
		exit   int
		reqs   int
		stderr string
		code   string
	}{
		{name: "evaluation", args: []string{"-as-of", cut, "-use", "evaluation", "q"}, want: "evaluation", reqs: 1},
		{name: "training", args: []string{"-as-of", cut, "-use", "training", "q"}, want: "training", reqs: 1},
		{name: "serving", args: []string{"-as-of", cut, "-use", "serving", "q"}, want: "serving", reqs: 1},
		{name: "absent", args: []string{"-as-of", cut, "q"}, reqs: 1},
		{name: "case matters", args: []string{"-as-of", cut, "-use", "Evaluation", "q"}, exit: exitUsage, stderr: "-use must be training, evaluation or serving"},
		{name: "empty", args: []string{"-as-of", cut, "-use", "", "q"}, exit: exitUsage, stderr: "-use must be training, evaluation or serving"},
		{name: "after the query words", args: []string{"-as-of", cut, "q", "-use", "evaluation"}, exit: exitUsage, stderr: "after the query words"},
		{name: "--stdin evaluation", want: "evaluation", reqs: 1,
			stdin: `{"version":1,"query":"q","as_of":"` + cut + `","use":"evaluation"}`},
		{name: "--stdin without a cutoff is the router's to refuse", want: "serving", reqs: 1,
			stdin: `{"version":1,"query":"q","use":"serving"}`},
		{name: "--stdin wrong value", exit: exitUsage, code: "use_invalid",
			stdin: `{"version":1,"query":"q","as_of":"` + cut + `","use":"Training"}`},
		{name: "--stdin null", exit: exitUsage, code: "use_invalid",
			stdin: `{"version":1,"query":"q","as_of":"` + cut + `","use":null}`},
		{name: "--stdin not a string", exit: exitUsage, code: "use_invalid",
			stdin: `{"version":1,"query":"q","as_of":"` + cut + `","use":3}`},
		{name: "--stdin named twice", exit: exitUsage, code: "use_invalid",
			stdin: `{"version":1,"query":"q","as_of":"` + cut + `","use":"training","use":"evaluation"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			var code int
			var out, errOut string
			if tc.stdin != "" {
				code, out, errOut = runSearchStdin(t, fixedSearchOps(root), asOfEnv, tc.stdin, "-config", cfg)
			} else {
				code, out, errOut = runSearch(t, fixedSearchOps(root), asOfEnv, append([]string{"-config", cfg}, tc.args...)...)
			}
			if code != tc.exit {
				t.Fatalf("exit %d, want %d: %s %s", code, tc.exit, out, errOut)
			}
			if tc.code != "" {
				var env struct {
					Code string `json:"code"`
				}
				if err := json.Unmarshal([]byte(out), &env); err != nil || env.Code != tc.code {
					t.Errorf("code %q (%v), want %q: %s", env.Code, err, tc.code, out)
				}
			}
			if len(fr.reqs) != tc.reqs {
				t.Fatalf("%d requests, want %d", len(fr.reqs), tc.reqs)
			}
			if tc.stderr != "" && !strings.Contains(errOut, tc.stderr) {
				t.Errorf("stderr %q does not say %q", errOut, tc.stderr)
			}
			if tc.reqs == 0 {
				return
			}
			var body map[string]any
			if err := json.Unmarshal(fr.body, &body); err != nil {
				t.Fatal(err)
			}
			got, has := body["use"]
			if tc.want == "" && has {
				t.Errorf("the body carried use=%v and should not: %s", got, fr.body)
			}
			if tc.want != "" && got != tc.want {
				t.Errorf("use=%v, want %q: %s", got, tc.want, fr.body)
			}
		})
	}
}

func TestUseOnAFetchGoesOutAsGivenAndIsRefusedOtherwise(t *testing.T) {
	const page = `{"url":"https://example.com/a"}`
	for _, tc := range []struct {
		name, use string
		exit      int
		code      string
	}{
		{name: "evaluation", use: `"evaluation"`},
		{name: "wrong case", use: `"Evaluation"`, exit: exitUsage, code: "use_invalid"},
		{name: "null", use: `null`, exit: exitUsage, code: "use_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, _ := newFakeRouter(t, okHandler(`{"request_id":"r","pages":[]}`))
			code, out, _ := runFetchStdin(t, rolloutEnv,
				`{"version":1,"pages":[`+page+`],"as_of":"2026-03-01T12:00:00Z","use":`+tc.use+`}`, "-config", cfg)
			if code != tc.exit {
				t.Fatalf("exit %d, want %d: %s", code, tc.exit, out)
			}
			if tc.exit != 0 {
				if !strings.Contains(out, tc.code) || len(fr.reqs) != 0 {
					t.Errorf("want %s and no request, got %d requests: %s", tc.code, len(fr.reqs), out)
				}
				return
			}
			_, body := fr.last(t)
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil || got["use"] != "evaluation" || got["as_of"] != "2026-03-01T12:00:00Z" {
				t.Errorf("body %s", body)
			}
		})
	}
}
