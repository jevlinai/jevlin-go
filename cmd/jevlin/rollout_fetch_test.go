package main

// The rollout tag on a page read: "rollout" on fetch --stdin and on the MCP
// fetch tool, held to the search's rule by the search's own code. Each test
// is held to the bytes the router receives, from a loopback stub.

import (
	"net/http"
	"strings"
	"testing"
)

const rolloutFetchPage = `{"source_id":"s_0123456789abcdef0123456789abcdef"}`

// A tagged read is the untagged body with "rollout" and nothing else added,
// through fetch --stdin and the MCP fetch tool, with and without a group.
func TestARolloutTagGoesOutOnAReadAsGiven(t *testing.T) {
	answer := okHandler(`{"request_id":"r","pages":[]}`)
	for _, tc := range []struct {
		name, untagged string
		send           func(t *testing.T, cfg, tag string)
	}{
		{
			name:     "fetch --stdin",
			untagged: `{"max_chars":2000,"pages":[` + rolloutFetchPage + `],"query":"retry"}`,
			send: func(t *testing.T, cfg, tag string) {
				code, out, _ := runFetchStdin(t, rolloutEnv,
					`{"version":1,"pages":[`+rolloutFetchPage+`],"max_chars":2000,"query":"retry","rollout":`+tag+`}`, "-config", cfg)
				if code != exitOK {
					t.Fatalf("exit %d: %s", code, out)
				}
			},
		},
		{
			name:     "the MCP fetch tool",
			untagged: `{"pages":[` + rolloutFetchPage + `]}`,
			send: func(t *testing.T, cfg, tag string) {
				_, msgs, _ := runMCP(t, rolloutEnv, []string{mcpInitialize,
					toolCall(2, "fetch", `{"pages":[`+rolloutFetchPage+`],"rollout":`+tag+`}`)}, "-config", cfg)
				if env, isError := toolEnvelope(t, msgs[1]); isError {
					t.Fatalf("the tool answered an error: %v", env)
				}
			},
		},
	} {
		for _, tag := range []string{
			`{"question_id":"q1","rollout_id":"r1"}`,
			`{"question_id":"fed-march-2026","group_id":"step-412","rollout_id":"step-412.r3"}`,
		} {
			t.Run(tc.name+" "+tag, func(t *testing.T) {
				fr, cfg, _ := newFakeRouter(t, answer)
				tc.send(t, cfg, tag)
				// "rollout" sorts after every key these bodies carry.
				want := strings.TrimSuffix(tc.untagged, "}") + `,"rollout":` + tag + `}`
				if _, body := fr.last(t); string(body) != want {
					t.Errorf("body\n got %s\nwant %s", body, want)
				}
			})
		}
	}
}

// Every tag a search refuses, a read refuses too, before anything is sent,
// with the same code, exit status and action: one rule, one parser. So is a
// read whose "rollout" is named twice, an escaped spelling included.
func TestARolloutTagOnAReadThatCannotBeSentIsRefusedHere(t *testing.T) {
	check := func(t *testing.T, fr *fakeRouter, code int, env map[string]any, says string) {
		t.Helper()
		if code != exitUsage || env["code"] != "rollout_invalid" || env["action"] != actionFixInput || env["retryable"] != false {
			t.Errorf("exit %d envelope %v, want exit 2, rollout_invalid, fix_input", code, env)
		}
		if msg := envelopeMessage(env); !strings.Contains(msg, says) {
			t.Errorf("the message %q does not name %q", msg, says)
		}
		if len(fr.reqs) != 0 {
			_, body := fr.last(t)
			t.Errorf("%d requests reached the router: %s", len(fr.reqs), body)
		}
	}
	for _, tc := range rolloutRefusalCases() {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Contains(tc.name, "escaped") && !strings.Contains(tc.rollout, rolloutBackslash) {
				t.Fatalf("the escaped case carries no escape: %s", tc.rollout)
			}
			fr, cfg, _ := newFakeRouter(t, okHandler(`{"request_id":"r","pages":[]}`))
			code, out, _ := runFetchStdin(t, rolloutEnv, `{"version":1,"pages":[`+rolloutFetchPage+`],"rollout":`+tc.rollout+`}`, "-config", cfg)
			check(t, fr, code, decodeEnvelope(t, out), tc.says)
		})
	}
	for _, tc := range []struct{ name, second string }{
		{"rollout named twice", `"rollout"`},
		{"rollout named twice, once escaped", `"rol` + rolloutBackslash + `u006cout"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, _ := newFakeRouter(t, okHandler(`{"request_id":"r","pages":[]}`))
			code, out, _ := runFetchStdin(t, rolloutEnv,
				`{"version":1,"pages":[`+rolloutFetchPage+`],"rollout":{"question_id":"q1","rollout_id":"r1"},`+tc.second+`:{"question_id":"q2","rollout_id":"r2"}}`,
				"-config", cfg)
			check(t, fr, code, decodeEnvelope(t, out), "rollout")
		})
	}
	t.Run("through MCP", func(t *testing.T) {
		fr, cfg, _ := newFakeRouter(t, okHandler(`{"request_id":"r","pages":[]}`))
		_, msgs, _ := runMCP(t, rolloutEnv, []string{mcpInitialize,
			toolCall(2, "fetch", `{"pages":[`+rolloutFetchPage+`],"rollout":{"question_id":"q1"}}`),
			toolCall(3, "fetch", `{"pages":[`+rolloutFetchPage+`],"rollout":null}`)},
			"-config", cfg)
		for _, m := range msgs[1:] {
			if env, isError := toolEnvelope(t, m); !isError || env["code"] != "rollout_invalid" || env["exit_code"] != float64(exitUsage) {
				t.Errorf("isError %v envelope %v", isError, env)
			}
		}
		if len(fr.reqs) != 0 {
			t.Errorf("%d requests reached the router", len(fr.reqs))
		}
	})
}

// The router's own refusal of a read's tag keeps its code and message under
// its HTTP class, and the read is sent once: a fetch is never retried.
func TestTheRoutersRolloutInvalidOnAReadIsItsAnswer(t *testing.T) {
	const message = "rollout: a fictional refusal"
	env, code, fr := fetchServingWith(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"` + message + `","code":"rollout_invalid"}`))
	}, `{"version":1,"pages":[`+rolloutFetchPage+`],"rollout":{"question_id":"q1","rollout_id":"r1"}}`)
	if code != exitClientErr || env["code"] != "rollout_invalid" || env["action"] != actionFixInput || env["retryable"] != false ||
		envelopeMessage(env) != message {
		t.Errorf("exit %d envelope %v, want exit 3, rollout_invalid, fix_input and the router's message", code, env)
	}
	if len(fr.reqs) != 1 {
		t.Errorf("%d requests, want exactly 1", len(fr.reqs))
	}
}

// jevlin help fetch names the request's "rollout", its shape, the code a
// refusal carries, and what the router keeps of a tagged read.
func TestTheFetchHelpTeachesTheRolloutTag(t *testing.T) {
	h := helpOf(t, "fetch")
	for _, want := range []string{"as_of and rollout", `{"question_id": "...", "group_id": "..." (optional), "rollout_id": "..."}`,
		"rollout_invalid", `"read"`, "no page content"} {
		if !strings.Contains(h, want) {
			t.Errorf("jevlin help fetch does not say %q", want)
		}
	}
}
