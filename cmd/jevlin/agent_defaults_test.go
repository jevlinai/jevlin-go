package main

// What a `search --stdin` request gets when its caller sized nothing, the
// fast preset the user stored, and the bound that makes an agent search
// cheap to read.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// servingWith runs one --stdin search against a fake router that answers
// with answer(sent), after files are written beside the config.
func servingWith(t *testing.T, files map[string]string, stdin string, answer func(sent map[string]any) []byte) (out string, sent map[string]any) {
	t.Helper()
	return servingWithSets(t, realFastSets, files, stdin, answer)
}

// realFastSets is the body GET /v1/fast-sets answers with.
const realFastSets = `{"default":"economy","sets":[{"name":"economy","providers":["serper","parallel-fast"],"estimated_cost_micros":1300},{"name":"standard","providers":["exa-lite","serper","parallel-fast"],"estimated_cost_micros":5300}]}`

// servingWithSets is servingWith with the router's answer to the preset
// list chosen by the test.
func servingWithSets(t *testing.T, sets string, files map[string]string, stdin string, answer func(sent map[string]any) []byte) (out string, sent map[string]any) {
	t.Helper()
	var fr *fakeRouter
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/fast-sets" {
			_, _ = w.Write([]byte(sets))
			return
		}
		// The fake has already read the request body and kept it.
		fr.mu.Lock()
		raw := fr.body
		fr.mu.Unlock()
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write(answer(body))
	})
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := fixedSearchOps(root)
	code, stdout, errOut := runSearchStdin(t, h, map[string]string{"JEVLIN_API_KEY": "k"}, stdin, "-config", cfg)
	if code != exitOK {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout, errOut)
	}
	_, body := fr.last(t)
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatalf("router body: %v", err)
	}
	return stdout, sent
}

func TestAnAgentSearchSizesWhatTheCallerDidNot(t *testing.T) {
	raw := readSearchTestdata(t, filepath.Join("router", "merged-view-success.merge-v2.json"))
	answer := func(map[string]any) []byte { return raw }
	for _, tc := range []struct {
		name, stdin     string
		page, limit, mc any
	}{
		{"nothing sized", `{"version":1,"query":"q"}`, float64(500), nil, nil},
		{"the caller's page cap", `{"version":1,"query":"q","page_chars":1200}`, float64(1200), nil, nil},
		{"the lower bound", `{"version":1,"query":"q","page_chars":200}`, float64(200), nil, nil},
		{"the upper bound", `{"version":1,"query":"q","page_chars":4000}`, float64(4000), nil, nil},
		{"rewordings widen the window", `{"version":1,"query":"q","search_queries":["a","b"]}`, float64(500), float64(defaultAgentLimit), nil},
		{"the caller's window", `{"version":1,"query":"q","search_queries":["a"],"merged_limit":16}`, float64(500), float64(16), nil},
		{"a whole-list budget is the caller's choice", `{"version":1,"query":"q","max_chars":3000}`, nil, nil, float64(3000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sent := servingWith(t, nil, tc.stdin, answer)
			for key, want := range map[string]any{"page_chars": tc.page, "merged_limit": tc.limit, "max_chars": tc.mc} {
				got, has := sent[key]
				if want == nil && has {
					t.Errorf("the router was sent %s %v, which nobody asked for", key, got)
				}
				if want != nil && got != want {
					t.Errorf("the router was sent %s %v, want %v", key, got, want)
				}
			}
		})
	}
}

func TestAPageCharsTheRouterWouldRefuseNeverLeaves(t *testing.T) {
	for _, stdin := range []string{
		`{"version":1,"query":"q","page_chars":199}`,
		`{"version":1,"query":"q","page_chars":4001}`,
		`{"version":1,"query":"q","page_chars":null}`,
		`{"version":1,"query":"q","page_chars":"500"}`,
		`{"version":1,"query":"q","page_chars":500.5}`,
	} {
		fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) { t.Error("the router was called") })
		_ = fr
		code, out, _ := runSearchStdin(t, fixedSearchOps(root), map[string]string{"JEVLIN_API_KEY": "k"}, stdin, "-config", cfg)
		env := decodeEnvelope(t, out)
		if code != exitUsage || env["code"] != codeInvalidPageChars || env["action"] != actionFixInput {
			t.Errorf("%s: exit %d code %v action %v", stdin, code, env["code"], env["action"])
		}
	}
}

func TestTheFastPresetRidesOnlyWithTheFastTier(t *testing.T) {
	raw := readSearchTestdata(t, filepath.Join("router", "merged-view-success.merge-v2.json"))
	answer := func(map[string]any) []byte { return raw }
	for _, tc := range []struct {
		name  string
		files map[string]string
		stdin string
		want  any
	}{
		{"the stored tier is fast", map[string]string{"search-tier": "fast\n", "search-fast-set": "standard\n"}, `{"version":1,"query":"q"}`, "standard"},
		{"the caller asked fast", map[string]string{"search-fast-set": "economy\n"}, `{"version":1,"query":"q","tier":"fast"}`, "economy"},
		{"another tier carries none", map[string]string{"search-tier": "balanced\n", "search-fast-set": "standard\n"}, `{"version":1,"query":"q"}`, nil},
		{"no tier carries none", map[string]string{"search-fast-set": "standard\n"}, `{"version":1,"query":"q"}`, nil},
		{"fast with no preset stored", map[string]string{"search-tier": "fast\n"}, `{"version":1,"query":"q"}`, nil},
		{"a planted line is not a name", map[string]string{"search-tier": "fast\n", "search-fast-set": "x\" ,\"y\n"}, `{"version":1,"query":"q"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sent := servingWith(t, tc.files, tc.stdin, answer)
			got, has := sent["fast_set"]
			if tc.want == nil && has {
				t.Errorf("fast_set %v was sent", got)
			}
			if tc.want != nil && got != tc.want {
				t.Errorf("fast_set %v, want %v", got, tc.want)
			}
		})
	}
}

// A preset the router listed and then refuses (withdrawn between the list
// and the search) is the router's 400 with its own code, and the caller has
// something to fix.
func TestAnUnknownFastPresetIsFixInput(t *testing.T) {
	var searched bool
	_, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/fast-sets" {
			_, _ = w.Write([]byte(realFastSets))
			return
		}
		searched = true
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"unknown fast set; valid: economy, standard","code":"invalid_fast_set"}`))
	})
	if err := os.WriteFile(filepath.Join(root, "search-fast-set"), []byte("economy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ := runSearchStdin(t, fixedSearchOps(root), map[string]string{"JEVLIN_API_KEY": "k"}, `{"version":1,"query":"q","tier":"fast"}`, "-config", cfg)
	env := decodeEnvelope(t, out)
	if !searched || env["code"] != "invalid_fast_set" || env["action"] != actionFixInput || env["retryable"] != false {
		t.Errorf("searched %v code %v action %v retryable %v", searched, env["code"], env["action"], env["retryable"])
	}
}

// The router lists presets, and the stored name must be one of them: a typo,
// a renamed preset or a 200 that is not the list would fail every fast
// search with a code the agent cannot act on.
func TestAFastPresetTheRouterDoesNotListIsNotSent(t *testing.T) {
	raw := readSearchTestdata(t, filepath.Join("router", "merged-view-success.merge-v2.json"))
	answer := func(map[string]any) []byte { return raw }
	files := map[string]string{"search-tier": "fast\n", "search-fast-set": "economy\n"}
	for _, tc := range []struct {
		name, sets string
		want       any
	}{
		{"listed", realFastSets, "economy"},
		{"another name is listed", `{"default":"standard","sets":[{"name":"standard"}]}`, nil},
		{"no sets", `{"default":"economy","sets":[]}`, nil},
		{"an empty object", `{}`, nil},
		{"a search body", string(raw), nil},
		{"not JSON", `<html>ok</html>`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, sent := servingWithSets(t, tc.sets, files, `{"version":1,"query":"q"}`, answer)
			if got := sent["fast_set"]; got != tc.want {
				t.Errorf("fast_set %v, want %v", got, tc.want)
			}
		})
	}
}

// routerHonoring answers the way the router's merged view does: merged_limit
// pages, else the router's own window (12 per form, 24 on max, times one plus
// the search_queries forms, within 50), each excerpt cut at page_chars. The
// page shape is the recorded fixture's, repeated, so every field a page
// carries is counted.
func routerHonoring(t *testing.T) func(map[string]any) []byte {
	raw := readSearchTestdata(t, filepath.Join("router", "merged-view-success.merge-v2.json"))
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	proto := doc["merged"].([]any)[0].(map[string]any)
	return func(sent map[string]any) []byte {
		limit := 12
		if sent["tier"] == "max" {
			limit = 24
		}
		if forms, ok := sent["search_queries"].([]any); ok {
			limit = min(limit*(1+len(forms)), 50)
		}
		if n, ok := sent["merged_limit"].(float64); ok {
			limit = int(n)
		}
		cap := 4000
		if n, ok := sent["page_chars"].(float64); ok {
			cap = int(n)
		}
		var pages []any
		for i := 0; i < limit; i++ {
			p := map[string]any{}
			for k, v := range proto {
				p[k] = v
			}
			p["url"] = fmt.Sprintf("https://example.org/page/%d", i)
			p["title"] = fmt.Sprintf("Title of page %d", i)
			p["excerpt"] = strings.Repeat("x", cap)
			delete(p, "excerpts")
			p["source_id"] = fmt.Sprintf("s_%032x", i)
			pages = append(pages, p)
		}
		doc["merged"] = pages
		doc["merged_limit"] = limit
		doc["merged_total"] = limit
		out, _ := json.Marshal(doc)
		return out
	}
}

// The target: no agent search above about 20,000 characters, on any tier,
// for a plain request and for the largest one an agent is taught to send, a
// query with three wordings. On fast and balanced a plain request keeps the
// router's 12-page window; anywhere the router's window is larger, the
// agent window is sent.
func TestAgentSearchOutputStaysBounded(t *testing.T) {
	const bound = 20000
	plain := `{"version":1,"query":"q","objective":"o"}`
	reworded := `{"version":1,"query":"q","objective":"o","search_queries":["second wording","third wording"]}`
	for _, tc := range []struct {
		tier, stdin string
		limit       any
	}{
		{"fast", plain, nil},
		{"balanced", plain, nil},
		{"max", plain, float64(defaultAgentLimit)},
		{"fast", reworded, float64(defaultAgentLimit)},
		{"balanced", reworded, float64(defaultAgentLimit)},
		{"max", reworded, float64(defaultAgentLimit)},
	} {
		out, sent := servingWith(t, map[string]string{"search-tier": tc.tier + "\n"}, tc.stdin, routerHonoring(t))
		if sent["tier"] != tc.tier || sent["merged_limit"] != tc.limit || sent["page_chars"] != float64(defaultPageChars) {
			t.Fatalf("%s %s: sent tier %v merged_limit %v page_chars %v", tc.tier, tc.stdin, sent["tier"], sent["merged_limit"], sent["page_chars"])
		}
		t.Logf("%s, %d wordings: %d characters (bound %d)", tc.tier, strings.Count(tc.stdin, "wording"), len(out), bound)
		if len(out) > bound {
			t.Errorf("%s %s: the envelope is %d characters, over %d", tc.tier, tc.stdin, len(out), bound)
		}
	}
}

// A router that predates presets refuses a field it does not know, so the
// preset is sent only when the router lists them.
func TestNoFastSetGoesToARouterThatDoesNotListPresets(t *testing.T) {
	raw := readSearchTestdata(t, filepath.Join("router", "merged-view-success.merge-v2.json"))
	fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/fast-sets" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(raw)
	})
	if err := os.WriteFile(filepath.Join(root, "search-fast-set"), []byte("standard\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runSearchStdin(t, fixedSearchOps(root), map[string]string{"JEVLIN_API_KEY": "k"}, `{"version":1,"query":"q","tier":"fast"}`, "-config", cfg)
	if code != exitOK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	_, body := fr.last(t)
	if strings.Contains(string(body), "fast_set") {
		t.Errorf("the router was sent %s", body)
	}
}

// A preset the search cannot send never blocks it: whatever the preset list
// answers, or if it never answers, the search runs on the router's default
// preset. Machine mode says nothing on stderr (everything is in the
// envelope), and `agents tier status` is where a stored preset the router
// does not list is reported.
func TestAPresetThatCannotBeSentNeverBlocksTheSearch(t *testing.T) {
	raw := readSearchTestdata(t, filepath.Join("router", "merged-view-success.merge-v2.json"))
	for _, tc := range []struct {
		name string
		sets func(w http.ResponseWriter, r *http.Request)
		sent any
	}{
		{"listed", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(realFastSets)) }, "economy"},
		{"429", func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Retry-After", "5"); w.WriteHeader(429) }, nil},
		{"500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, nil},
		{"malformed", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"sets":[{"name":`)) }, nil},
		{"no presets", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }, nil},
		{"empty list", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"default":"economy","sets":[]}`))
		}, nil},
		// Answers only when the client gives the request up. The timer is
		// for a client that never does.
		{"hangs past the probe's deadline", func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(fastSetsProbeTimeout + time.Second):
			}
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/fast-sets" {
					tc.sets(w, r)
					return
				}
				_, _ = w.Write(raw)
			})
			for name, body := range map[string]string{"search-tier": "fast\n", "search-fast-set": "economy\n"} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code, out, errOut := runSearchStdin(t, fixedSearchOps(root), map[string]string{"JEVLIN_API_KEY": "k"}, `{"version":1,"query":"q"}`, "-config", cfg)
			if env := decodeEnvelope(t, out); code != exitOK || env["ok"] != true {
				t.Fatalf("the search did not run: exit %d\n%s\n%s", code, out, errOut)
			}
			_, body := fr.last(t)
			var sent map[string]any
			_ = json.Unmarshal(body, &sent)
			if sent["fast_set"] != tc.sent {
				t.Errorf("fast_set %v, want %v", sent["fast_set"], tc.sent)
			}
		})
	}
}
