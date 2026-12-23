package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The two sentinels. Neither is a real key: one is what the stub service
// hands back as a minted secret, the other what this installation mints
// with. Every test below looks for them in the output, so a leak anywhere
// in the command fails here rather than in someone's terminal.
const (
	mintedSecret = "sr-SENTINELMINTED-0f3a9c51d2"  // #nosec G101 -- a fictional sentinel these tests look for in the output, not a credential
	mintingKey   = "sr-SENTINELMINTING-77b2e1aa90" // #nosec G101 -- the same
)

// assertNoSecret: neither sentinel may appear in anything a caller sees.
func assertNoSecret(t *testing.T, outputs ...string) {
	t.Helper()
	for _, s := range outputs {
		for _, secret := range []string{mintedSecret, mintingKey} {
			if strings.Contains(s, secret) {
				t.Errorf("a secret reached the output:\n%s", s)
			}
		}
	}
}

func runRunKeys(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := cmdRunKeys(args, &out, &errOut, installedAs(envOf(env), args))
	return code, out.String(), errOut.String()
}

func mintingEnv() map[string]string { return map[string]string{"JEVLIN_API_KEY": mintingKey} }

// mintBody is the service's 201, with the secret where the contract puts it.
func mintBody(id string) string {
	return `{"id":"` + id + `","key":"` + mintedSecret + `","as_of":"2026-03-01T00:00:00Z",` +
		`"budget":{"searches":200,"reads":100,"spend_micros":2000000},` +
		`"used":{"searches":0,"reads":0,"spend_micros":0},"scopes":["search","read"],` +
		`"group_id":"step-412","label":"run 7","parent_key_id":"k-1",` +
		`"created_at":"2026-12-11T00:00:00Z","expires_at":"2026-12-21T00:00:00Z","active":true}`
}

// A mint is one POST, with the minting key as a bearer and exactly the
// fields the flags named: a field this client invents is a budget or a
// scope nobody set.
func TestMintSendsExactlyTheFieldsGiven(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{
			name: "every field",
			args: []string{"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z",
				"-searches", "200", "-reads", "100", "-spend-micros", "2000000",
				"-scopes", "search,read", "-group-id", "step-412", "-label", "run 7"},
			want: map[string]any{
				"as_of": "2026-03-01T00:00:00Z", "expires_at": "2026-12-21T00:00:00Z",
				"budget":   map[string]any{"searches": 200.0, "reads": 100.0, "spend_micros": 2000000.0},
				"scopes":   []any{"search", "read"},
				"group_id": "step-412", "label": "run 7",
			},
		},
		{
			name: "searches alone",
			args: []string{"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "5"},
			want: map[string]any{
				"as_of": "2026-03-01T00:00:00Z", "expires_at": "2026-12-21T00:00:00Z",
				"budget": map[string]any{"searches": 5.0},
			},
		},
		{
			name: "one scope",
			args: []string{"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-reads", "1", "-scopes", "read"},
			want: map[string]any{
				"as_of": "2026-03-01T00:00:00Z", "expires_at": "2026-12-21T00:00:00Z",
				"budget": map[string]any{"reads": 1.0}, "scopes": []any{"read"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var method, path, auth, contentType string
			fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, auth, contentType = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(mintBody("rk-1")))
			})
			out := filepath.Join(t.TempDir(), "run.key")
			args := append([]string{"-config", cfg, "-out", out}, tc.args...)
			code, stdout, errOut := runRunKeys(t, mintingEnv(), append([]string{"mint"}, args...)...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, stdout, errOut)
			}
			if method != http.MethodPost || path != "/v1/run-keys" || auth != "Bearer "+mintingKey || contentType != "application/json" {
				t.Fatalf("request: %s %s auth=%q content-type=%q", method, path, auth, contentType)
			}
			if len(fr.reqs) != 1 {
				t.Fatalf("%d requests, want one", len(fr.reqs))
			}
			var got map[string]any
			if err := json.Unmarshal(fr.body, &got); err != nil {
				t.Fatal(err)
			}
			if !sameJSON(got, tc.want) {
				t.Errorf("body\n %v\nwant\n %v", got, tc.want)
			}
		})
	}
}

// What mint refuses before anything is sent, and before the -out file is
// created: a mistake must cost no request and leave no file.
func TestMintRefusesABadRequestWithoutSendingOrCreating(t *testing.T) {
	base := []string{"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z"}
	for _, tc := range []struct {
		name string
		args []string
		says string
	}{
		{name: "no budget", args: base, says: "a budget is required"},
		{name: "a negative budget", args: append(append([]string{}, base...), "-searches", "-1"), says: "must be at least 1"},
		// At the service a budget of 0 means no budget of that kind, so
		// -spend-micros 0 -searches 500 would mint a key that can spend the
		// project's credit on 500 searches. It is refused here.
		{name: "a budget of zero", args: append(append([]string{}, base...), "-searches", "0"), says: "must be at least 1"},
		{name: "a spend budget of zero", args: append(append([]string{}, base...), "-spend-micros", "0"), says: "must be at least 1"},
		// A key passed by mistake as a budget value must not be echoed, by
		// this command's message or by the flag package's own.
		{name: "a key as a budget value", args: append(append([]string{}, base...), "-searches", mintedSecret), says: "takes a whole number"},
		{name: "a fractional budget", args: append(append([]string{}, base...), "-searches", "1.5"), says: "whole number"},
		{name: "an unknown scope", args: append(append([]string{}, base...), "-searches", "1", "-scopes", "search,read,write"), says: "-scopes takes search and read"},
		{name: "a repeated scope", args: append(append([]string{}, base...), "-searches", "1", "-scopes", "search,search"), says: "twice"},
		{name: "no cutoff", args: []string{"-expires-at", "2026-12-21T00:00:00Z", "-searches", "1"}, says: "-as-of is required"},
		{name: "no expiry", args: []string{"-as-of", "2026-03-01T00:00:00Z", "-searches", "1"}, says: "-expires-at is required"},
		{name: "an empty cutoff", args: []string{"-as-of", "", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1"}, says: "-as-of is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(mintBody("rk-1")))
			})
			out := filepath.Join(t.TempDir(), "run.key")
			args := append([]string{"mint", "-config", cfg, "-out", out}, tc.args...)
			code, stdout, errOut := runRunKeys(t, mintingEnv(), args...)
			if code != exitUsage {
				t.Fatalf("exit %d, want %d: %s %s", code, exitUsage, stdout, errOut)
			}
			if !strings.Contains(errOut, tc.says) {
				t.Errorf("stderr %q does not say %q", errOut, tc.says)
			}
			if len(fr.reqs) != 0 {
				t.Errorf("%d requests reached the service", len(fr.reqs))
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("%s was created", out)
			}
		})
	}
	// -out itself is required: a secret shown once has nowhere to go without it.
	t.Run("no -out", func(t *testing.T) {
		fr, cfg, _ := newFakeRouter(t, nil)
		code, _, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg,
			"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
		if code != exitUsage || !strings.Contains(errOut, "-out is required") || len(fr.reqs) != 0 {
			t.Errorf("exit %d stderr %q, %d requests", code, errOut, len(fr.reqs))
		}
	})
}

// The file is the secret's only home, so it is created owner-only and
// created before the request: a key read from the wire with nowhere safe to
// put it is a key that has to be revoked.
func TestMintWritesTheSecretToAFileAt0600(t *testing.T) {
	out := filepath.Join(t.TempDir(), "run.key")
	var existedWhenAsked, emptyWhenAsked bool
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		info, err := os.Stat(out)
		existedWhenAsked = err == nil
		emptyWhenAsked = err == nil && info.Size() == 0
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(mintBody("rk-1")))
	})
	code, stdout, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
		"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
	if code != exitOK {
		t.Fatalf("exit %d: %s %s", code, stdout, errOut)
	}
	if !existedWhenAsked || !emptyWhenAsked {
		t.Errorf("when the request arrived the file existed=%v and was empty=%v; it must be created, empty, first", existedWhenAsked, emptyWhenAsked)
	}
	raw, err := os.ReadFile(out) // #nosec G304 -- the path this test gave the command, under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != mintedSecret+"\n" {
		t.Errorf("the file holds %q", raw)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(out)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("mode %o, want 600", perm)
		}
	}
}

// The secret reaches the file and nothing else: not stdout, not stderr, not
// the envelope, not a masked or partial form of it, on any path.
func TestMintNeverPrintsTheSecret(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		json    bool
		breakIt bool
	}{
		{name: "a mint that worked", status: http.StatusCreated, body: mintBody("rk-1")},
		{name: "a mint that worked, -json", status: http.StatusCreated, body: mintBody("rk-1"), json: true},
		// A 502 whose body mistakenly carries a key: the refusal must not
		// print what the service should not have sent.
		{name: "a refusal carrying a key", status: http.StatusBadGateway,
			body: `{"code":"reload_failed","error":"the gateway could not load it","key":"` + mintedSecret + `"}`},
		{name: "a refusal carrying a key, -json", status: http.StatusBadGateway,
			body: `{"code":"reload_failed","error":"the gateway could not load it","key":"` + mintedSecret + `"}`, json: true},
		{name: "a write that failed", status: http.StatusCreated, body: mintBody("rk-1"), breakIt: true},
		{name: "a write that failed, -json", status: http.StatusCreated, body: mintBody("rk-1"), breakIt: true, json: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.breakIt {
				was := runKeyWriteSecret
				runKeyWriteSecret = func(*os.File, string) error { return os.ErrClosed }
				t.Cleanup(func() { runKeyWriteSecret = was })
			}
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			out := filepath.Join(t.TempDir(), "run.key")
			args := []string{"mint", "-config", cfg, "-out", out,
				"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1"}
			if tc.json {
				args = append(args, "-json")
			}
			_, stdout, errOut := runRunKeys(t, mintingEnv(), args...)
			for where, text := range map[string]string{"stdout": stdout, "stderr": errOut} {
				for _, forbidden := range []string{mintedSecret, mintedSecret[:8], mintedSecret[len(mintedSecret)-4:], mintingKey} {
					if strings.Contains(text, forbidden) {
						t.Errorf("%s carries %q:\n%s", where, forbidden, text)
					}
				}
			}
		})
	}
}

// -out is never followed and never overwritten: an existing file may be
// someone else's key, and a symlink may point anywhere.
func TestMintRefusesAnExistingOrLinkedOutPath(t *testing.T) {
	t.Run("an existing file", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "run.key")
		if err := os.WriteFile(out, []byte("someone else's key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		fr, cfg, _ := newFakeRouter(t, nil)
		code, _, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
			"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
		if code != exitUsage || !strings.Contains(errOut, "already exists") || len(fr.reqs) != 0 {
			t.Errorf("exit %d stderr %q, %d requests", code, errOut, len(fr.reqs))
		}
		if raw, _ := os.ReadFile(out); string(raw) != "someone else's key\n" { // #nosec G304 -- a path this test built under t.TempDir()
			t.Errorf("the existing file was touched: %q", raw)
		}
	})
	t.Run("a symlink", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks need a privilege on Windows")
		}
		dir := t.TempDir()
		target := filepath.Join(dir, "target")
		out := filepath.Join(dir, "link")
		if err := os.WriteFile(target, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, out); err != nil {
			t.Fatal(err)
		}
		fr, cfg, _ := newFakeRouter(t, nil)
		code, _, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
			"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
		if code != exitUsage || len(fr.reqs) != 0 {
			t.Errorf("exit %d stderr %q, %d requests", code, errOut, len(fr.reqs))
		}
		if raw, _ := os.ReadFile(target); len(raw) != 0 { // #nosec G304 -- a path this test built under t.TempDir()
			t.Errorf("the symlink was followed: the target holds %q", raw)
		}
	})
	t.Run("a directory that is not there", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "no-such-dir", "run.key")
		fr, cfg, _ := newFakeRouter(t, nil)
		code, _, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
			"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
		if code != exitUsage || !strings.Contains(errOut, "does not exist") || len(fr.reqs) != 0 {
			t.Errorf("exit %d stderr %q, %d requests", code, errOut, len(fr.reqs))
		}
		if _, err := os.Stat(filepath.Dir(out)); !os.IsNotExist(err) {
			t.Error("the directory was created")
		}
	})
}

// A mint the service refused leaves nothing behind: the file created for a
// secret that never came is removed.
func TestAFailedMintLeavesNoFile(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusConflict, http.StatusTooManyRequests, http.StatusBadGateway} {
		out := filepath.Join(t.TempDir(), "run.key")
		_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
			if status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "2")
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"code":"run_keys_limit","error":"the project holds 100 live run keys"}`))
		})
		code, _, _ := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
			"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
		if code == exitOK {
			t.Errorf("HTTP %d was taken as a mint", status)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("HTTP %d left %s behind", status, out)
		}
	}
}

// A key whose secret could not be written is a key nobody can use and
// everybody is billed for, so it is revoked at once and its id is said.
func TestAFailedWriteRevokesTheKey(t *testing.T) {
	was := runKeyWriteSecret
	runKeyWriteSecret = func(*os.File, string) error { return os.ErrClosed }
	t.Cleanup(func() { runKeyWriteSecret = was })

	var calls []string
	out := filepath.Join(t.TempDir(), "run.key")
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodDelete {
			_, _ = w.Write([]byte(`{"id":"rk-7","revoked":true}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(mintBody("rk-7")))
	})
	code, stdout, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
		"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
	if code == exitOK {
		t.Error("a write that failed was reported as a mint")
	}
	want := []string{"POST /v1/run-keys", "DELETE /v1/run-keys/rk-7"}
	if len(calls) != 2 || calls[0] != want[0] || calls[1] != want[1] {
		t.Errorf("calls %v, want %v", calls, want)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("%s was left behind", out)
	}
	if !strings.Contains(errOut+stdout, "rk-7") {
		t.Errorf("the id was not said, so it cannot be revoked by hand: %q %q", stdout, errOut)
	}
}

// No key is ever taken from a command line: there is no flag for one, and
// an argument that looks like one is refused without being echoed.
func TestRunKeysRefuseAKeyInArgv(t *testing.T) {
	const sentinel = "sr-ARGVSENTINEL-9f1c"
	for _, args := range [][]string{
		{"mint", "-key", sentinel},
		{"mint", "-secret", sentinel},
		{"mint", sentinel},
		{"list", sentinel},
		{"revoke", sentinel},
		{"revoke", "--", sentinel},
		{"revoke", "1", "2"},
		{sentinel},
	} {
		fr, cfg, _ := newFakeRouter(t, nil)
		full := append([]string{args[0], "-config", cfg}, args[1:]...)
		code, stdout, errOut := runRunKeys(t, mintingEnv(), full...)
		if code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
		if len(fr.reqs) != 0 {
			t.Errorf("%v: %d requests reached the service", args, len(fr.reqs))
		}
		if strings.Contains(stdout+errOut, sentinel) {
			t.Errorf("%v: the output repeats the key:\n%s\n%s", args, stdout, errOut)
		}
	}
}

// The contract says a list never carries a key. If one arrives anyway, it
// is not decoded and not printed: the type has no field for it.
func TestListAndRevokeNeverShowASecret(t *testing.T) {
	const leak = "sr-SENTINELLEAK-42ab77cd01"
	for _, tc := range []struct {
		name  string
		args  []string
		reply string
	}{
		{name: "list", args: []string{"list"}, reply: `{"run_keys":[{"id":"rk-1","key":"` + leak + `","as_of":"2026-03-01T00:00:00Z","active":true}]}`},
		{name: "list, -json", args: []string{"list", "-json"}, reply: `{"run_keys":[{"id":"rk-1","key":"` + leak + `","as_of":"2026-03-01T00:00:00Z","active":true}]}`},
		{name: "revoke", args: []string{"revoke", "rk-1"}, reply: `{"id":"rk-1","revoked":true,"key":"` + leak + `"}`},
		{name: "revoke, -json", args: []string{"revoke", "-json", "rk-1"}, reply: `{"id":"rk-1","revoked":true,"key":"` + leak + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.reply))
			})
			args := append([]string{tc.args[0], "-config", cfg}, tc.args[1:]...)
			code, stdout, errOut := runRunKeys(t, mintingEnv(), args...)
			if code != exitOK {
				t.Fatalf("exit %d: %s %s", code, stdout, errOut)
			}
			if strings.Contains(stdout+errOut, leak) {
				t.Errorf("a key the service should not have sent was printed:\n%s", stdout)
			}
		})
	}
}

// An id cannot change which address is called.
func TestRevokeRefusesAnUnsafeID(t *testing.T) {
	for _, id := range []string{"", "a/b", "a?b", "a#b", "a b", "a%2Fb", "a\x00b"} {
		fr, cfg, _ := newFakeRouter(t, nil)
		code, _, errOut := runRunKeys(t, mintingEnv(), "revoke", "-config", cfg, id)
		if code != exitUsage || len(fr.reqs) != 0 {
			t.Errorf("%q: exit %d stderr %q, %d requests", id, code, errOut, len(fr.reqs))
		}
	}
	// No length or character-set rule beyond that: the contract states
	// none, so anything else is sent path-escaped and the service answers.
	for _, id := range []string{strings.Repeat("a", 300), "run_01.x-y:z"} {
		var path string
		_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
			path = r.URL.EscapedPath()
			// Echo the id that was sent: a revoke is reported as done only
			// when the service confirms this key, so a fixed id here would
			// be testing that rule rather than the path escaping.
			b, err := json.Marshal(revokeAnswer{ID: id, Revoked: true})
			if err != nil {
				panic(err)
			}
			_, _ = w.Write(b)
		})
		if code, _, errOut := runRunKeys(t, mintingEnv(), "revoke", "-config", cfg, id); code != exitOK {
			t.Errorf("%q: exit %d %q", id, code, errOut)
		}
		if want := "/v1/run-keys/" + id; path != want {
			t.Errorf("path %q, want %q", path, want)
		}
	}
}

// list and revoke are one call each, to the addresses the contract names.
func TestListAndRevokeCallTheirRoutes(t *testing.T) {
	for _, tc := range []struct {
		args         []string
		method, path string
		reply        string
		says         string
	}{
		{args: []string{"list"}, method: http.MethodGet, path: "/v1/run-keys",
			reply: `{"run_keys":[{"id":"rk-1","as_of":"2026-03-01T00:00:00Z","label":"run 7","budget":{"searches":200},"used":{"searches":3},"expires_at":"2026-12-21T00:00:00Z","active":true}]}`,
			says:  "3 of 200"},
		{args: []string{"revoke", "rk-1"}, method: http.MethodDelete, path: "/v1/run-keys/rk-1",
			reply: `{"id":"rk-1","revoked":true}`, says: "revoked rk-1"},
	} {
		var method, path, auth string
		fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
			method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
			_, _ = w.Write([]byte(tc.reply))
		})
		args := append([]string{tc.args[0], "-config", cfg}, tc.args[1:]...)
		code, stdout, errOut := runRunKeys(t, mintingEnv(), args...)
		if code != exitOK {
			t.Fatalf("%v: exit %d %s %s", tc.args, code, stdout, errOut)
		}
		if method != tc.method || path != tc.path || auth != "Bearer "+mintingKey || len(fr.reqs) != 1 {
			t.Errorf("%v: %s %s auth=%q, %d requests", tc.args, method, path, auth, len(fr.reqs))
		}
		if !strings.Contains(stdout, tc.says) {
			t.Errorf("%v: stdout does not say %q:\n%s", tc.args, tc.says, stdout)
		}
	}
	t.Run("no run keys", func(t *testing.T) {
		_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"run_keys":[]}`))
		})
		code, stdout, _ := runRunKeys(t, mintingEnv(), "list", "-config", cfg)
		if code != exitOK || !strings.Contains(stdout, "no run keys") {
			t.Errorf("exit %d stdout %q", code, stdout)
		}
	})
}

// Every refusal the contract lists keeps its code, its class and its wait,
// and none of the three routes is sent twice.
func TestEveryRunKeyRefusalKeepsItsCodeAndClass(t *testing.T) {
	for _, tc := range []struct {
		status    int
		code      string
		action    string
		exit      int
		retryable bool
		// ours: this client decides the message rather than passing the
		// service's on. says, when set, is what the message must contain.
		ours bool
		says string
	}{
		{403, "scope", actionCheckAccess, exitClientErr, false, false, ""},
		{429, "rate_limited", actionRetry, exitClientErr, true, false, ""},
		{400, "as_of_invalid", actionFixInput, exitClientErr, false, false, ""},
		{400, "as_of_out_of_range", actionFixInput, exitClientErr, false, false, ""},
		{400, "invalid_request", actionFixInput, exitClientErr, false, false, ""},
		{400, "malformed_json", actionFixInput, exitClientErr, false, false, ""},
		{502, "reload_failed", actionRetry, exitServerErr, true, false, ""},
		// A deployment that does not serve run keys answers this; no change to the input helps.
		{404, "unknown_route", actionReport, exitClientErr, false, true, "does not serve run keys"},
		{409, "run_keys_limit", actionFixInput, exitClientErr, false, false, ""},
		{404, "run_key_not_found", actionFixInput, exitClientErr, false, false, ""},
		// A key is stored, nobody holds its secret, and it holds a live slot
		// until it is revoked. The service's words are kept and this
		// command's own remedy added, so the sentence is this client's.
		{500, "run_key_not_revoked", actionReport, exitServerErr, false, true, "jevlin run-keys revoke"},
		{403, "pinned_key_dated_only", actionCheckAccess, exitClientErr, false, false, ""},
		{401, "bad_key", actionLogin, exitClientErr, false, false, ""},
	} {
		t.Run(tc.code, func(t *testing.T) {
			message := "run-keys: a fictional refusal for " + tc.code + " (id rk-9)"
			fr, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.status == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "2")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":"` + message + `","code":"` + tc.code + `"}`))
			})
			out := filepath.Join(t.TempDir(), "run.key")
			code, stdout, _ := runRunKeys(t, mintingEnv(), "mint", "-json", "-config", cfg, "-out", out,
				"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
			var env map[string]any
			if err := json.Unmarshal([]byte(stdout), &env); err != nil {
				t.Fatalf("%v: %s", err, stdout)
			}
			if code != tc.exit || env["code"] != tc.code || env["action"] != tc.action || env["retryable"] != tc.retryable {
				t.Errorf("exit %d envelope %v, want exit %d %s %s retryable=%v", code, env, tc.exit, tc.code, tc.action, tc.retryable)
			}
			msg, _ := env["error"].(map[string]any)["message"].(string)
			src, _ := env["error"].(map[string]any)["source"].(string)
			switch {
			case tc.ours:
				if !strings.Contains(msg, tc.says) {
					t.Errorf("message %q does not say %q", msg, tc.says)
				}
				if src != "client" {
					t.Errorf("source %q, want client: this message is this client's", src)
				}
			default:
				if msg != message {
					t.Errorf("message %q, want the service's own %q", msg, message)
				}
				// The service's own words are attributed to the service.
				if src != "router" {
					t.Errorf("source %q, want router", src)
				}
			}
			if tc.status == http.StatusTooManyRequests && env["retry_after_ms"] != float64(2000) {
				t.Errorf("retry_after_ms %v, want 2000", env["retry_after_ms"])
			}
			if len(fr.reqs) != 1 {
				t.Errorf("%d requests, want one: a refusal is never sent again", len(fr.reqs))
			}
		})
	}
}

// sameJSON compares two decoded bodies by their canonical JSON.
func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// The branches that no test reached: each can be broken without a failure
// elsewhere, and each is about a key that exists when the caller thinks none
// does, or the other way round.
func TestTheMintsUncertainEndingsSayAKeyMayExist(t *testing.T) {
	const mayExist = "a key may have been minted"
	for _, tc := range []struct {
		name string
		// handler answers the POST; nil means the connection is closed
		// before any answer, which is how an answer gets lost.
		handler  func(w http.ResponseWriter, r *http.Request)
		drop     bool
		wantSays string
		wantGone bool // nothing left at -out
	}{
		{name: "the answer was lost", drop: true, wantSays: mayExist, wantGone: true},
		// reload_failed is the service's own "try again", so it gets no
		// such note; any other 5xx may have stored a key.
		{name: "a 502 reload_failed says nothing of the sort", wantSays: "", wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"error":"the reload did not take","code":"reload_failed"}`))
			}},
		{name: "a 500 after the request arrived", wantSays: mayExist, wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"stored it, then fell over","code":"internal"}`))
			}},
		// A 4xx is a refusal before anything was stored: saying a key may
		// exist would send someone looking for one that cannot be there.
		{name: "a 400 says nothing of the sort", wantSays: "", wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"no","code":"invalid_request"}`))
			}},
		{name: "a 200, not a 201", wantSays: mayExist, wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(mintBody("rk-7")))
			}},
		// Followed as a GET, whose answer is about something else: the key
		// may have been stored before the redirect.
		{name: "a redirect followed as a read", wantSays: mayExist, wantGone: true,
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/moved" {
					http.Redirect(w, r, "/moved", http.StatusSeeOther)
					return
				}
				_, _ = w.Write([]byte(`{"run_keys":[]}`))
			}},
		{name: "a redirect to a page that is not there", wantSays: mayExist, wantGone: true,
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/moved" {
					http.Redirect(w, r, "/moved", http.StatusSeeOther)
					return
				}
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"no such route","code":"unknown_route"}`))
			}},
		{name: "a 201 cut short", wantSays: mayExist, wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "500")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"rk-7","key":"`))
			}},
		{name: "a 201 that is not JSON", wantSays: mayExist, wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte("not json at all"))
			}},
		// A 201 with no key: minted, unusable, and its id is readable, so
		// the refusal names the id to revoke.
		{name: "a 201 with an empty key", wantSays: "jevlin run-keys revoke rk-9", wantGone: true,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"rk-9","key":"","as_of":"2026-03-01T00:00:00Z","active":true}`))
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := tc.handler
			if tc.drop {
				handler = func(w http.ResponseWriter, _ *http.Request) {
					if h, ok := w.(http.Hijacker); ok {
						c, _, err := h.Hijack()
						if err == nil {
							_ = c.Close()
							return
						}
					}
					panic(http.ErrAbortHandler)
				}
			}
			_, cfg, _ := newFakeRouter(t, handler)
			out := filepath.Join(t.TempDir(), "run.key")
			code, stdout, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
				"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
			if code == exitOK {
				t.Fatalf("the mint succeeded and should not: %s", stdout)
			}
			if tc.wantSays == "" {
				if strings.Contains(errOut, mayExist) {
					t.Errorf("a refusal before anything was stored said a key may exist:\n%s", errOut)
				}
			} else if !strings.Contains(errOut, tc.wantSays) {
				t.Errorf("stderr does not say %q:\n%s", tc.wantSays, errOut)
			}
			if _, err := os.Lstat(out); tc.wantGone && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the out file was left behind (%v); the next mint would refuse that path", err)
			}
			assertNoSecret(t, stdout, errOut)
		})
	}
}

// A revoke is done only when the service said so, of the key that was sent.
// Three answers that parse as JSON and are not a revoke, and used to print
// "revoked" and exit 0.
func TestARevokeIsReportedOnlyWhenTheServiceConfirmedThisKey(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantOK     bool
		says       string
	}{
		{name: "the id and revoked true", body: `{"id":"rk-1","revoked":true}`, wantOK: true},
		{name: "revoked false", body: `{"id":"rk-1","revoked":false}`, says: "did not confirm the revoke"},
		{name: "an empty answer", body: `{}`, says: "did not confirm the revoke"},
		{name: "another key's id", body: `{"id":"rk-OTHER","revoked":true}`, says: "another key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})
			code, stdout, errOut := runRunKeys(t, mintingEnv(), "revoke", "-config", cfg, "rk-1")
			if tc.wantOK {
				if code != exitOK || !strings.Contains(stdout, "revoked rk-1") {
					t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, errOut)
				}
				return
			}
			if code != exitServerErr {
				t.Errorf("exit %d, want %d: %s %s", code, exitServerErr, stdout, errOut)
			}
			if strings.Contains(stdout, "revoked") {
				t.Errorf("an unconfirmed revoke printed %q", stdout)
			}
			if !strings.Contains(errOut, tc.says) {
				t.Errorf("stderr does not say %q:\n%s", tc.says, errOut)
			}
		})
	}
}

// The automatic revoke after a failed write: whether it worked is said either
// way, and a DELETE that fails or does not confirm must not read as done.
func TestAFailedWriteSaysWhetherTheKeyCouldBeRevoked(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		says   string
	}{
		{name: "the revoke worked", status: http.StatusOK, body: `{"id":"rk-9","revoked":true}`, says: "revoked it"},
		{name: "the revoke failed", status: http.StatusInternalServerError, body: `{"error":"no","code":"internal"}`,
			says: "could not revoke it: revoke it by hand with jevlin run-keys revoke rk-9"},
		{name: "a 2xx that does not confirm", status: http.StatusOK, body: `{"id":"rk-9","revoked":false}`,
			says: "could not revoke it: revoke it by hand with jevlin run-keys revoke rk-9"},
		{name: "a 2xx that is not JSON", status: http.StatusOK, body: `nope`,
			says: "could not revoke it: revoke it by hand with jevlin run-keys revoke rk-9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
					return
				}
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(mintBody("rk-9")))
			})
			restore := runKeyWriteSecret
			runKeyWriteSecret = func(*os.File, string) error { return errors.New("the disk is full") }
			t.Cleanup(func() { runKeyWriteSecret = restore })

			out := filepath.Join(t.TempDir(), "run.key")
			code, stdout, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
				"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
			if code == exitOK {
				t.Fatalf("a mint whose write failed succeeded: %s", stdout)
			}
			if !strings.Contains(errOut, tc.says) {
				t.Errorf("stderr does not say %q:\n%s", tc.says, errOut)
			}
			if _, err := os.Lstat(out); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the out file was left behind: %v", err)
			}
			assertNoSecret(t, stdout, errOut)
		})
	}
}

// In text mode the service's message used to reach the terminal raw: an
// escape sequence in it was live, and a key-shaped string in it was printed
// whole. A command that handles secrets cannot be less careful than -json.
func TestTheServicesMessageIsBoundedAndRedactedInTextMode(t *testing.T) {
	const hostile = "\x1b]2;owned\a\x1b[2J as_of rejected sr-SENTINELINMESSAGE-9c41ab77e2" // #nosec G101 -- a fictional sentinel in a fake service's message
	for _, machine := range []bool{false, true} {
		name := "text"
		if machine {
			name = "-json"
		}
		t.Run(name, func(t *testing.T) {
			_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				b, err := json.Marshal(map[string]string{"error": hostile, "code": "invalid_request"})
				if err != nil {
					panic(err)
				}
				_, _ = w.Write(b)
			})
			args := []string{"list", "-config", cfg}
			if machine {
				args = append(args, "-json")
			}
			code, stdout, errOut := runRunKeys(t, mintingEnv(), args...)
			if code != exitClientErr {
				t.Fatalf("exit %d: %s %s", code, stdout, errOut)
			}
			both := stdout + errOut
			if strings.Contains(both, "sr-SENTINELINMESSAGE-9c41ab77e2") {
				t.Errorf("a key-shaped string in the service's message was printed whole:\n%q", both)
			}
			// In text mode the bytes must be gone. In the envelope JSON
			// escapes them, which is what makes them inert there.
			for _, b := range []string{"\x1b", "\a"} {
				if strings.Contains(strings.TrimSuffix(both, "\n"), b) {
					t.Errorf("a control byte from the service's message survived (%q):\n%q", b, both)
				}
			}
			// The refusal is still the service's, and still says what it was.
			if !strings.Contains(both, "as_of rejected") {
				t.Errorf("the service's own words are gone:\n%q", both)
			}
		})
	}
}

// run_key_not_revoked is the one refusal whose message is composed: the
// service's words, then this command's remedy. Composed into a plain error,
// the service's words were printed raw in text mode, escapes live; and a
// long refusal, cut at the cap as a whole, lost the remedy. In both modes and
// for both messages: the control bytes are gone, the key-shaped string is
// not printed whole, the service's words naming the key are kept, and the
// remedy is always there.
func TestRunKeyNotRevokedIsCleanedAndKeepsItsRemedy(t *testing.T) {
	const hostile = "\x1b]2;owned\a\x1b[2J the run key rk-7 was stored sr-SENTINELINMESSAGE-9c41ab77e2" // #nosec G101 -- a fictional sentinel in a fake service's message
	// Well past the 512-byte cap.
	long := "the run key rk-7 was stored " + strings.Repeat("and could not be loaded ", 40)
	for _, msg := range []struct{ name, text string }{{"hostile", hostile}, {"long", long}} {
		for _, machine := range []bool{false, true} {
			mode := "text"
			if machine {
				mode = "json"
			}
			t.Run(msg.name+"/"+mode, func(t *testing.T) {
				_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusInternalServerError)
					b, err := json.Marshal(map[string]string{"error": msg.text, "code": "run_key_not_revoked"})
					if err != nil {
						panic(err)
					}
					_, _ = w.Write(b)
				})
				args := []string{"mint", "-config", cfg, "-out", filepath.Join(t.TempDir(), "run.key"),
					"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1"}
				if machine {
					args = append(args, "-json")
				}
				code, stdout, errOut := runRunKeys(t, mintingEnv(), args...)
				if code != exitServerErr {
					t.Fatalf("exit %d: %s %s", code, stdout, errOut)
				}
				both := stdout + errOut
				for _, b := range []string{"\x1b", "\a"} {
					if strings.Contains(both, b) {
						t.Errorf("a control byte from the service's message survived (%q):\n%q", b, both)
					}
				}
				if strings.Contains(both, "sr-SENTINELINMESSAGE-9c41ab77e2") {
					t.Errorf("a key-shaped string in the service's message was printed whole:\n%q", both)
				}
				if !strings.Contains(both, "the run key rk-7 was stored") {
					t.Errorf("the service's words, which name the key, are gone:\n%q", both)
				}
				if !strings.Contains(both, "jevlin run-keys revoke") || !strings.Contains(both, "then mint again") {
					t.Errorf("the remedy was cut off:\n%q", both)
				}
			})
		}
	}
}

// A 429's wait is in the envelope; in text mode it was nowhere, while the
// help tells people to wait it.
func TestA429SaysHowLongToWaitInTextMode(t *testing.T) {
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"too many mints","code":"rate_limited"}`))
	})
	code, _, errOut := runRunKeys(t, mintingEnv(), "list", "-config", cfg)
	if code != exitClientErr {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(errOut, "retry in") {
		t.Errorf("stderr does not say how long to wait:\n%s", errOut)
	}
}

// list -json re-encodes each key through runKeyMeta, so a field missing from
// that type is a field the envelope drops.
func TestListKeepsRevokedAndLastUsed(t *testing.T) {
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"run_keys":[{"id":"rk-1","as_of":"2026-03-01T00:00:00Z",` +
			`"active":false,"revoked":true,"last_used":"2026-03-02T09:00:00Z"}]}`))
	})
	code, stdout, errOut := runRunKeys(t, mintingEnv(), "list", "-json", "-config", cfg)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{`"revoked":true`, `"last_used":"2026-03-02T09:00:00Z"`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("the envelope dropped %s:\n%s", want, stdout)
		}
	}
	// And in text, revoked and expired are two states, not one phrase.
	code, stdout, errOut = runRunKeys(t, mintingEnv(), "list", "-config", cfg)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(stdout, "rk-1  revoked") {
		t.Errorf("a revoked key is not shown as revoked:\n%s", stdout)
	}
	if strings.Contains(stdout, "revoked or expired") {
		t.Errorf("the two states are still one phrase:\n%s", stdout)
	}
	if !strings.Contains(stdout, "last used    2026-03-02T09:00:00Z") {
		t.Errorf("last used is not shown:\n%s", stdout)
	}
}

// The line printed for pasting must survive a path with a space, and must
// carry the caller's own cutoff rather than the service's echo of it.
func TestThePasteLineIsQuotedAndUsesTheCallersCutoff(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a dir with spaces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "run.key")
	_, cfg, _ := newFakeRouter(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		// The service echoes a cutoff carrying shell syntax.
		_, _ = w.Write([]byte(`{"id":"rk-1","key":"` + mintedSecret +
			`","as_of":"$(touch /tmp/pwned);","active":true}`))
	})
	code, stdout, errOut := runRunKeys(t, mintingEnv(), "mint", "-config", cfg, "-out", out,
		"-as-of", "2026-03-01T00:00:00Z", "-expires-at", "2026-12-21T00:00:00Z", "-searches", "1")
	if code != exitOK {
		t.Fatalf("exit %d: %s %s", code, stdout, errOut)
	}
	paste := ""
	for _, l := range strings.Split(stdout, "\n") {
		if strings.Contains(l, "jevlin search -as-of") {
			paste = l
		}
	}
	if paste == "" {
		t.Fatalf("no paste line in:\n%s", stdout)
	}
	// The metadata block above shows the service's echo as a field, which is
	// fine; the line made for pasting must not carry it.
	if strings.Contains(paste, "$(touch") {
		t.Errorf("the service's echo of the cutoff reached the paste line:\n%s", paste)
	}
	if !strings.Contains(stdout, "-as-of '2026-03-01T00:00:00Z'") {
		t.Errorf("the paste line does not carry the caller's own cutoff, quoted:\n%s", stdout)
	}
	if !strings.Contains(stdout, "'"+out+"'") {
		t.Errorf("the path is not quoted, so a space would break the line:\n%s", stdout)
	}
	assertNoSecret(t, stdout, errOut)
}
