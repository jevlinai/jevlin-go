package main

import (
	"os"
	"path/filepath"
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
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("the output changed:\n--- got ---\n%s\n--- want ---\n%s", got, want)
			}
		})
	}
}
