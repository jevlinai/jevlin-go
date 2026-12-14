package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A search the service answers without date evidence — every live search,
// and a dated one from a service before contract 2026-12-21 — prints what
// it has always printed. The goldens were recorded on the commit before
// any of this existed, so they are a statement about the old code, not a
// transcript of the new.
//
// Regenerate deliberately only: GOLDEN=1 go test ./cmd/jevlin/ -run TestAnUndatedResponsePrintsByteForByte
func TestAnUndatedResponsePrintsByteForByte(t *testing.T) {
	dated, err := os.ReadFile(filepath.Join("testdata", "search", "router", "dated-search-merged.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, golden string
		run          func(t *testing.T, cfg, root string) (int, string, string)
	}{
		{
			name: "live, -format model", golden: "live-model.golden",
			run: func(t *testing.T, cfg, root string) (int, string, string) {
				return runSearch(t, fixedSearchOps(root), asOfEnv, "-config", cfg, "-format", "model", "how do ports work")
			},
		},
		{
			name: "dated with no evidence, -format model", golden: "predated-model.golden",
			run: func(t *testing.T, cfg, root string) (int, string, string) {
				return runSearch(t, fixedSearchOps(root), asOfEnv, "-config", cfg, "-format", "model",
					"-as-of", "2026-03-01T12:00:00Z", "how do ports work")
			},
		},
		{
			name: "live, the --stdin envelope", golden: "live-envelope.golden",
			run: func(t *testing.T, cfg, root string) (int, string, string) {
				return runSearchStdin(t, fixedSearchOps(root), asOfEnv, `{"version":1,"query":"how do ports work"}`, "-config", cfg)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := routerBody
			if tc.golden == "predated-model.golden" {
				body = string(dated)
			}
			_, cfg, root := newFakeRouter(t, okHandler(body))
			code, out, errOut := tc.run(t, cfg, root)
			got := out + "\n--- stderr ---\n" + errOut
			path := filepath.Join("testdata", "search", "render", tc.golden)
			if os.Getenv("GOLDEN") == "1" {
				if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Logf("golden written (exit %d)", code)
				return
			}
			want, err := os.ReadFile(path) // #nosec G304 -- a testdata path this test builds from a fixed name, not an external one
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("the output changed:\n--- got ---\n%s\n--- want ---\n%s", got, want)
			}
		})
	}
}

// A dated search says, for each result, how sure the service is that the
// page predates the cutoff. Without it a reader cannot tell a page
// published before the cutoff from one no engine dated, and the two are not
// the same answer to "what was known on date X".
func TestADatedSearchShowsEachResultsDateEvidence(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "search", "router", "dated-search-evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, cfg, root := newFakeRouter(t, okHandler(string(body)))
	code, out, errOut := runSearch(t, fixedSearchOps(root), asOfEnv, "-config", cfg, "-format", "model",
		"-as-of", "2026-03-01T12:00:00Z", "q")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errOut)
	}
	for _, want := range []string{
		"     date: published_before (listed as published 2026-02-27T00:00:00Z)",
		"     date: same_day (listed as published 2026-03-01T23:00:00Z)",
		"     date: undated",
	} {
		if !containsLine(out, want) {
			t.Errorf("no line is exactly %q\n%s", want, out)
		}
	}
	assertTerminalSafe(t, out)

	// The envelope carries the service's own strings. The full view is the
	// one that has candidates, so both carriers are checked: the citations
	// there and the merged pages in either view.
	for _, view := range []string{"full", "merged"} {
		_, out, _ := runSearchStdin(t, fixedSearchOps(root), asOfEnv,
			`{"version":1,"query":"q","as_of":"2026-03-01T12:00:00Z","view":"`+view+`"}`, "-config", cfg)
		var env struct {
			Result struct {
				Candidates *[]struct {
					Citations []struct {
						URL          string `json:"url"`
						DateEvidence string `json:"date_evidence"`
						Published    string `json:"published"`
					} `json:"citations"`
				} `json:"candidates"`
				Merged []struct {
					URL          string `json:"url"`
					DateEvidence string `json:"date_evidence"`
				} `json:"merged"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("%s: %v: %s", view, err, out)
		}
		want := map[string]string{
			"https://a.example/before":         "published_before",
			"https://a.example/same-day-later": "same_day",
			"https://a.example/undated":        "undated",
		}
		if len(env.Result.Merged) != len(want) {
			t.Fatalf("%s: %d merged pages, want %d: %s", view, len(env.Result.Merged), len(want), out)
		}
		for _, m := range env.Result.Merged {
			if m.DateEvidence != want[m.URL] {
				t.Errorf("%s: merged %s has date_evidence %q, want %q", view, m.URL, m.DateEvidence, want[m.URL])
			}
		}
		if view == "merged" {
			// The merged view omits the candidates; nothing to check there.
			if env.Result.Candidates != nil {
				t.Errorf("the merged view carried candidates")
			}
			continue
		}
		if env.Result.Candidates == nil || len(*env.Result.Candidates) == 0 {
			t.Fatalf("the full view carried no candidates: %s", out)
		}
		seen := 0
		for _, c := range *env.Result.Candidates {
			for _, cit := range c.Citations {
				seen++
				if cit.DateEvidence != want[cit.URL] {
					t.Errorf("citation %s has date_evidence %q, want %q", cit.URL, cit.DateEvidence, want[cit.URL])
				}
				// The date the evidence rests on travels with it.
				if cit.URL != "https://a.example/undated" && cit.Published == "" {
					t.Errorf("citation %s lost its published date", cit.URL)
				}
			}
		}
		if seen != len(want) {
			t.Fatalf("%d citations carried, want %d", seen, len(want))
		}
	}
}

// An evidence value this client does not know is shown as the service sent
// it, sanitized, and never dropped: a later contract's value is still the
// service's answer. An empty one prints no line.
func TestAnUnknownOrEmptyEvidenceValueIsHandledAsTheServiceSentIt(t *testing.T) {
	for _, tc := range []struct {
		name, evidence, published, want string
	}{
		{name: "a value from a later contract", evidence: "future_value", want: "     date: future_value"},
		{name: "with a date too", evidence: "future_value", published: "2026-02-27T00:00:00Z", want: "     date: future_value (listed as published 2026-02-27T00:00:00Z)"},
		// The date is remote text as much as the evidence is, and nothing
		// else sanitizes it on the way to a terminal.
		{name: "a published date carrying an escape and a newline", evidence: "same_day", published: "2026\\u001b[31m\\nx",
			want: "     date: same_day (listed as published " + oneLine("2026\u001b[31m\nx", renderProviderCap) + ")"},
		// The expectation is oneLine's own answer, so the test pins the
		// call and not a guess at what the sanitizer writes.
		{name: "a value carrying an escape and a newline", evidence: "a\\u001b[31m\\nb", want: "     date: " + oneLine("a\u001b[31m\nb", renderProviderCap)},
		{name: "empty, with a date", evidence: "", published: "2026-02-27T00:00:00Z", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			published := ""
			if tc.published != "" {
				published = `,"published":"` + tc.published + `"`
			}
			body := `{"request_id":"01a21938-fictional","query":"q","chosen":0,"as_of":"2026-03-01T12:00:00Z","candidates":[` +
				`{"provider":"perplexity-search","kind":"retrieval","status":"ok","citations":[` +
				`{"url":"https://a.example/one","title":"One","snippet":"text","rank":1,"date_evidence":"` + tc.evidence + `"` + published + `}]}],` +
				`"usage":{"cost_micros":5000}}`
			_, cfg, root := newFakeRouter(t, okHandler(body))
			code, out, errOut := runSearch(t, fixedSearchOps(root), asOfEnv, "-config", cfg, "-format", "model",
				"-as-of", "2026-03-01T12:00:00Z", "q")
			if code != 0 {
				t.Fatalf("exit %d: %s %s", code, out, errOut)
			}
			assertTerminalSafe(t, out)
			if tc.want == "" {
				if strings.Contains(out, "date: ") {
					t.Errorf("an empty value printed a date line:\n%s", out)
				}
				return
			}
			if !containsLine(out, tc.want) {
				t.Errorf("no line is exactly %q\n%s", tc.want, out)
			}
		})
	}
}

// -format json prints the service's own bytes, so the new fields are there
// without this client touching them.
func TestFormatJSONPrintsDateEvidenceVerbatim(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "search", "router", "dated-search-evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, cfg, root := newFakeRouter(t, okHandler(string(body)))
	code, out, errOut := runSearch(t, fixedSearchOps(root), asOfEnv, "-config", cfg, "-format", "json",
		"-as-of", "2026-03-01T12:00:00Z", "q")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.TrimRight(out, "\n") != strings.TrimRight(string(body), "\n") {
		t.Errorf("-format json did not print the service's bytes:\n%s", out)
	}
}

// A live search's citations carry no date_evidence, but the service does send
// a citation's own published date on a live search where it has one, and the
// full view copies it. So a live full-view envelope can carry a key it did
// not carry before this field existed. That is the one change to a live
// search's output, and the CHANGELOG says so; this holds it to that.
func TestALiveFullViewCitationCarriesPublishedAndNoEvidence(t *testing.T) {
	body := `{"request_id":"01a21939-fictional","query":"q","chosen":0,"candidates":[` +
		`{"provider":"perplexity-search","kind":"retrieval","status":"ok","citations":[` +
		`{"url":"https://a.example/one","title":"One","snippet":"text","rank":1,"published":"2026-02-27T00:00:00Z"}]}],` +
		`"usage":{"cost_micros":5000}}`
	_, cfg, root := newFakeRouter(t, okHandler(body))
	code, out, errOut := runSearchStdin(t, fixedSearchOps(root), asOfEnv,
		`{"version":1,"query":"q","view":"full"}`, "-config", cfg)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errOut)
	}
	var env struct {
		Result struct {
			Candidates []struct {
				Citations []struct {
					Published    string `json:"published"`
					DateEvidence string `json:"date_evidence"`
				} `json:"citations"`
			} `json:"candidates"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("the envelope did not decode: %v\n%s", err, out)
	}
	seen := 0
	for _, c := range env.Result.Candidates {
		for _, cit := range c.Citations {
			seen++
			if cit.Published != "2026-02-27T00:00:00Z" {
				t.Errorf("a live full-view citation lost its published date: %q", cit.Published)
			}
			if cit.DateEvidence != "" {
				t.Errorf("a live search carried date evidence: %q", cit.DateEvidence)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("expected one citation in the full view, saw %d:\n%s", seen, out)
	}
}

func containsLine(out, want string) bool {
	for _, l := range strings.Split(out, "\n") {
		if l == want {
			return true
		}
	}
	return false
}
