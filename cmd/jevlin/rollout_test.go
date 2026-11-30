package main

// The rollout tag: {"question_id", "group_id"?, "rollout_id"} on a search,
// on the command line, through --stdin and through the MCP search tool.
// Each test is held to the bytes the router receives, from a loopback stub.

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// rolloutEnv is a key and no trace, so a body is the same bytes on every run.
var rolloutEnv = map[string]string{"JEVLIN_API_KEY": "sr-fictional", "JEVLIN_TRACE": "off"}

// rolloutBackslash is one backslash, built from its code point, so that a
// JSON escape in a test (a backslash, u and four hex digits) reaches the
// file as written: an earlier version of an escaped case here lost its
// escape on the way, and tested a plain duplicate under the escaped name.
var rolloutBackslash = string(rune(92))

// rolloutBodyCase is one search through one path, with or without a group,
// and the body the router receives for it untagged.
type rolloutBodyCase struct {
	name     string
	untagged string
	// send runs the search tagged with question q1, rollout r1 and, when
	// group is not empty, that group, and returns the body the router got.
	send func(t *testing.T, group string) string
}

func rolloutBodyCases() []rolloutBodyCase {
	via := func(run func(t *testing.T, cfg, root, group string)) func(*testing.T, string) string {
		return func(t *testing.T, group string) string {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			run(t, cfg, root, group)
			_, body := fr.last(t)
			return string(body)
		}
	}
	withTag := func(request, group string) string {
		tag := `{"question_id":"q1",`
		if group != "" {
			tag += `"group_id":"` + group + `",`
		}
		tag += `"rollout_id":"r1"}`
		return strings.TrimSuffix(request, "}") + `,"rollout":` + tag + `}`
	}
	return []rolloutBodyCase{
		{
			name:     "search --stdin",
			untagged: `{"max_results":5,"page_chars":500,"query":"go release notes","tier":"balanced","view":"merged"}`,
			send: via(func(t *testing.T, cfg, root, group string) {
				code, out, _ := runSearchStdin(t, fixedSearchOps(root), rolloutEnv, withTag(
					`{"version":1,"query":"go release notes","tier":"balanced","max_results":5}`, group),
					"-config", cfg)
				if code != exitOK {
					t.Fatalf("exit %d: %s", code, out)
				}
			}),
		},
		{
			name:     "search on the command line",
			untagged: `{"query":"go release notes","tier":"balanced"}`,
			send: via(func(t *testing.T, cfg, root, group string) {
				args := []string{"-config", cfg, "-tier", "balanced", "-rollout-question", "q1", "-rollout-id", "r1"}
				if group != "" {
					args = append(args, "-rollout-group", group)
				}
				code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, append(args, "go", "release", "notes")...)
				if code != exitOK {
					t.Fatalf("exit %d: %s", code, errOut)
				}
			}),
		},
		{
			name:     "search on the command line, with --",
			untagged: `{"query":"go release notes","tier":"balanced"}`,
			send: via(func(t *testing.T, cfg, root, group string) {
				args := []string{"-config", cfg, "-tier", "balanced", "--rollout-question=q1", "--rollout-id=r1"}
				if group != "" {
					args = append(args, "--rollout-group="+group)
				}
				code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, append(args, "go", "release", "notes")...)
				if code != exitOK {
					t.Fatalf("exit %d: %s", code, errOut)
				}
			}),
		},
		{
			name:     "the MCP search tool",
			untagged: `{"page_chars":500,"query":"go release notes","tier":"balanced","view":"merged"}`,
			send: via(func(t *testing.T, cfg, _, group string) {
				_, msgs, _ := runMCP(t, rolloutEnv, []string{mcpInitialize,
					toolCall(2, "search", withTag(`{"query":"go release notes","tier":"balanced"}`, group))}, "-config", cfg)
				if env, isError := toolEnvelope(t, msgs[1]); isError {
					t.Fatalf("the tool answered an error: %v", env)
				}
			}),
		},
	}
}

// A tagged search is the untagged body with "rollout" and nothing else
// added, and the tag goes out exactly as the caller gave it: the two
// required ids, and the group only when one was given.
func TestARolloutTagGoesOutAsGiven(t *testing.T) {
	for _, tc := range rolloutBodyCases() {
		for _, group := range []string{"", "step-412"} {
			name := tc.name + ", no group"
			tag := `{"question_id":"q1","rollout_id":"r1"}`
			if group != "" {
				name = tc.name + ", a group"
				tag = `{"question_id":"q1","group_id":"` + group + `","rollout_id":"r1"}`
			}
			t.Run(name, func(t *testing.T) {
				// "rollout" sorts after every key these bodies carry but
				// "tier" and "view".
				want := strings.Replace(tc.untagged, `,"tier":`, `,"rollout":`+tag+`,"tier":`, 1)
				if got := tc.send(t, group); got != want {
					t.Errorf("body\n got %s\nwant %s", got, want)
				}
			})
		}
	}
}

// tools/list offers rollout on the search tool and the fetch tool alike,
// optional, as an object of exactly the router's three ids, two of them
// required, each held to the router's shape; each tool's own description
// says what it is for. Until the router took a tag on a read, this test held
// fetch to offering none; it now holds fetch to search's schema.
func TestTheSearchAndFetchToolsOfferARolloutTag(t *testing.T) {
	_, msgs, _ := runMCP(t, rolloutEnv, []string{mcpInitialize, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`})
	tools, _ := msgs[1]["result"].(map[string]any)["tools"].([]any)
	byName := map[string]map[string]any{}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		byName[tool["name"].(string)] = tool
	}
	for _, name := range []string{"search", "fetch"} {
		t.Run(name, func(t *testing.T) {
			tool := byName[name]
			if tool == nil {
				t.Fatalf("tools/list lacks %s: %v", name, tools)
			}
			if desc, _ := tool["description"].(string); !strings.Contains(desc, "rollout") {
				t.Errorf("the %s tool's description does not mention the rollout tag: %s", name, desc)
			}
			schema := tool["inputSchema"].(map[string]any)
			for _, r := range schema["required"].([]any) {
				if r == "rollout" {
					t.Errorf("%s requires rollout", name)
				}
			}
			prop, _ := schema["properties"].(map[string]any)["rollout"].(map[string]any)
			if prop == nil {
				t.Fatalf("%s's schema has no rollout", name)
			}
			checkRolloutSchema(t, prop)
		})
	}
	// The same tag on both: only the words that name what it tags differ.
	shape := func(name string) map[string]any {
		schema, _ := byName[name]["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		prop, _ := props["rollout"].(map[string]any)
		out := map[string]any{}
		for k, v := range prop {
			if k != "description" {
				out[k] = v
			}
		}
		return out
	}
	if a, b := shape("search"), shape("fetch"); !jsonEqual(a, b) {
		t.Errorf("search's rollout %v and fetch's %v differ", a, b)
	}
}

// checkRolloutSchema holds one tool's rollout property to the router's tag.
func checkRolloutSchema(t *testing.T, prop map[string]any) {
	t.Helper()
	if desc, _ := prop["description"].(string); prop["type"] != "object" || prop["additionalProperties"] != false ||
		!strings.Contains(desc, "question_id") || !strings.Contains(desc, "rollout_id") {
		t.Errorf("rollout is %v", prop)
	}
	if req, _ := prop["required"].([]any); len(req) != 2 || req[0] != "question_id" || req[1] != "rollout_id" {
		t.Errorf("rollout requires %v, want question_id and rollout_id", prop["required"])
	}
	ids, _ := prop["properties"].(map[string]any)
	if len(ids) != 3 {
		t.Errorf("rollout has properties %v, want question_id, group_id and rollout_id", ids)
	}
	for _, name := range []string{"question_id", "group_id", "rollout_id"} {
		id, _ := ids[name].(map[string]any)
		pattern, _ := id["pattern"].(string)
		if id["type"] != "string" || id["minLength"] != float64(1) || id["maxLength"] != float64(128) || pattern == "" {
			t.Errorf("rollout.%s is %v", name, id)
			continue
		}
		re := regexp.MustCompile(pattern)
		for _, ok := range []string{"fed-march-2026", "step-412.r3", "a:b_c", "Z9", strings.Repeat("x", 128)} {
			if !re.MatchString(ok) {
				t.Errorf("rollout.%s's pattern refuses %q", name, ok)
			}
		}
		for _, bad := range []string{"", "a b", "a/b", "é", "a\n", strings.Repeat("x", 129)} {
			if re.MatchString(bad) {
				t.Errorf("rollout.%s's pattern admits %q", name, bad)
			}
		}
	}
}

// Every id of the router's shape goes out exactly as written: each of the
// characters it allows, one character, and 128.
func TestEveryIDOfTheRoutersShapeGoesOutAsWritten(t *testing.T) {
	long := strings.Repeat("g", 128)
	tag := `{"question_id":"Fed.March_2026:q-1","group_id":"` + long + `","rollout_id":"0"}`
	fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
	code, out, _ := runSearchStdin(t, fixedSearchOps(root), rolloutEnv, `{"version":1,"query":"q","rollout":`+tag+`}`, "-config", cfg)
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, body := fr.last(t); !strings.Contains(string(body), `"rollout":`+tag) {
		t.Errorf("body %s does not carry the tag %s", body, tag)
	}
}

// rolloutRefusalCase is one tag this client refuses before sending, and a
// word its message must name. The cases are the same for a search and for a
// read: one rule, one parser.
type rolloutRefusalCase struct{ name, rollout, says string }

func rolloutRefusalCases() []rolloutRefusalCase {
	long := strings.Repeat("x", 129)
	return []rolloutRefusalCase{
		{"null", `null`, "null"},
		{"a string", `"q1/r1"`, "object"},
		{"an array", `["q1","r1"]`, "object"},
		{"empty", `{}`, "question_id"},
		{"no question_id", `{"rollout_id":"r1"}`, "question_id"},
		{"no rollout_id", `{"question_id":"q1"}`, "rollout_id"},
		{"a group alone", `{"group_id":"g1"}`, "question_id"},
		{"an empty question_id", `{"question_id":"","rollout_id":"r1"}`, "question_id"},
		{"an empty rollout_id", `{"question_id":"q1","rollout_id":""}`, "rollout_id"},
		{"an empty group_id", `{"question_id":"q1","group_id":"","rollout_id":"r1"}`, "group_id"},
		{"a null group_id", `{"question_id":"q1","group_id":null,"rollout_id":"r1"}`, "group_id"},
		{"a null rollout_id", `{"question_id":"q1","rollout_id":null}`, "rollout_id"},
		{"a number", `{"question_id":7,"rollout_id":"r1"}`, "question_id"},
		{"a space", `{"question_id":"q 1","rollout_id":"r1"}`, "question_id"},
		{"a slash", `{"question_id":"q1","rollout_id":"r/1"}`, "rollout_id"},
		{"a letter outside ASCII", `{"question_id":"q1","group_id":"é","rollout_id":"r1"}`, "group_id"},
		{"a newline", `{"question_id":"q1\n","rollout_id":"r1"}`, "question_id"},
		{"129 characters", `{"question_id":"` + long + `","rollout_id":"r1"}`, "question_id"},
		{"another key", `{"question_id":"q1","rollout_id":"r1","reward":1}`, "reward"},
		{"a key in another case", `{"Question_ID":"q1","rollout_id":"r1"}`, "Question_ID"},
		{"a key named twice", `{"question_id":"q1","question_id":"q2","rollout_id":"r1"}`, "question_id"},
		{"a key named twice, once escaped", `{"question_id":"q1","rollout_id":"r1","rollout` + rolloutBackslash + `u005fid":"r2"}`, "rollout_id"},
	}
}

// A tag that is not of the router's shape is refused here, before anything
// is sent, with the router's own code and a message that names what is
// wrong; never dropped, and never sent changed.
func TestARolloutTagThatCannotBeSentIsRefusedHere(t *testing.T) {
	for _, tc := range rolloutRefusalCases() {
		t.Run(tc.name, func(t *testing.T) {
			if strings.Contains(tc.name, "escaped") && !strings.Contains(tc.rollout, rolloutBackslash) {
				t.Fatalf("the escaped case carries no escape: %s", tc.rollout)
			}
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			code, out, _ := runSearchStdin(t, fixedSearchOps(root), rolloutEnv,
				`{"version":1,"query":"q","rollout":`+tc.rollout+`}`, "-config", cfg)
			env := decodeEnvelope(t, out)
			msg := envelopeMessage(env)
			if code != exitUsage || env["code"] != "rollout_invalid" || env["action"] != actionFixInput || env["retryable"] != false {
				t.Errorf("exit %d envelope %v, want exit 2, rollout_invalid, fix_input", code, env)
			}
			if !strings.Contains(msg, tc.says) {
				t.Errorf("the message %q does not name %q", msg, tc.says)
			}
			if len(fr.reqs) != 0 {
				t.Errorf("%d requests reached the router", len(fr.reqs))
			}
		})
	}
	for _, tc := range []struct{ name, second string }{
		{"rollout named twice", `"rollout"`},
		{"rollout named twice, once escaped", `"rol` + rolloutBackslash + `u006cout"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			code, out, _ := runSearchStdin(t, fixedSearchOps(root), rolloutEnv,
				`{"version":1,"query":"q","rollout":{"question_id":"q1","rollout_id":"r1"},`+tc.second+`:{"question_id":"q2","rollout_id":"r2"}}`,
				"-config", cfg)
			if env := decodeEnvelope(t, out); code != exitUsage || env["code"] != "rollout_invalid" || len(fr.reqs) != 0 {
				t.Errorf("exit %d envelope %v, %d requests", code, env, len(fr.reqs))
			}
		})
	}
	t.Run("through MCP", func(t *testing.T) {
		fr, cfg, _ := newFakeRouter(t, okHandler(routerBody))
		_, msgs, _ := runMCP(t, rolloutEnv, []string{mcpInitialize,
			toolCall(2, "search", `{"query":"q","rollout":{"question_id":"q1"}}`),
			toolCall(3, "search", `{"query":"q","rollout":{"question_id":"q 1","rollout_id":"r1"}}`)},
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

// On the command line the same rule holds, flag by flag: the two required
// ids together, every given value of the router's shape, each flag once,
// and none of them beside --stdin, whose request carries "rollout" itself.
func TestARolloutTagOnTheCommandLineIsHeldToTheSameRule(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		says string
	}{
		{"a group alone", []string{"-rollout-group", "g1"}, "-rollout-question"},
		{"no -rollout-id", []string{"-rollout-question", "q1"}, "-rollout-id"},
		{"no -rollout-question", []string{"-rollout-id", "r1"}, "-rollout-question"},
		{"an empty -rollout-id", []string{"-rollout-question", "q1", "-rollout-id", ""}, "-rollout-id"},
		{"an empty -rollout-group", []string{"-rollout-question", "q1", "-rollout-group", "", "-rollout-id", "r1"}, "-rollout-group"},
		{"a space", []string{"-rollout-question", "q 1", "-rollout-id", "r1"}, "-rollout-question"},
		{"a leading space", []string{"-rollout-question", " q1", "-rollout-id", "r1"}, "-rollout-question"},
		{"a trailing space", []string{"-rollout-question", "q1", "-rollout-id", "r1 "}, "-rollout-id"},
		{"a tab", []string{"-rollout-question", "q1", "-rollout-group", "g1\t", "-rollout-id", "r1"}, "-rollout-group"},
		{"a carriage return", []string{"-rollout-question", "q1\r", "-rollout-id", "r1"}, "-rollout-question"},
		{"a line feed", []string{"-rollout-question", "q1", "-rollout-id", "r1\n"}, "-rollout-id"},
		{"a semicolon", []string{"-rollout-question", "q1", "-rollout-id", "r1;x"}, "-rollout-id"},
		{"129 characters", []string{"-rollout-question", "q1", "-rollout-group", strings.Repeat("g", 129), "-rollout-id", "r1"}, "-rollout-group"},
		{"a flag given twice", []string{"-rollout-question", "q1", "-rollout-id", "r1", "-rollout-id", "r2"}, "only once"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, append(append([]string{"-config", cfg}, tc.args...), "q")...)
			if code != exitUsage || !strings.Contains(errOut, tc.says) {
				t.Errorf("exit %d, stderr %q; want exit 2 naming %q", code, errOut, tc.says)
			}
			if len(fr.reqs) != 0 {
				t.Errorf("%d requests reached the router", len(fr.reqs))
			}
		})
	}
	t.Run("beside --stdin", func(t *testing.T) {
		for _, flag := range []string{"-rollout-question", "-rollout-group", "-rollout-id"} {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			code, out, _ := runSearchStdin(t, fixedSearchOps(root), rolloutEnv, `{"version":1,"query":"q"}`, "-config", cfg, flag, "x1")
			env := decodeEnvelope(t, out)
			msg := envelopeMessage(env)
			if code != exitUsage || env["code"] != codeInvalidFlags || !strings.Contains(msg, `"rollout"`) || len(fr.reqs) != 0 {
				t.Errorf("%s: exit %d envelope %v, %d requests", flag, code, env, len(fr.reqs))
			}
		}
	})
}

// A rollout flag written after the query words would be read by the flag
// package as one more word to search for: the search would go out untagged,
// with the ids in its query. It is refused instead, before anything is sent,
// with one dash or two and with or without "=value". A word that names no
// flag, such as one without the dash, is searched as written.
func TestARolloutFlagAfterTheQueryWordsIsRefused(t *testing.T) {
	for _, words := range [][]string{
		{"-rollout-question", "q1", "-rollout-id", "r1"},
		{"--rollout-question", "q1"},
		{"-rollout-group", "g1"},
		{"--rollout-group", "g1"},
		{"-rollout-id", "r1"},
		{"--rollout-id", "r1"},
		{"--rollout-id=r1"},
		{"-rollout-question=q1"},
	} {
		name := strings.Join(words, " ")
		t.Run(name, func(t *testing.T) {
			fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
			code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, append([]string{"-config", cfg, "go", "release", "notes"}, words...)...)
			flag, _, _ := strings.Cut(words[0], "=")
			if code != exitUsage || !strings.Contains(errOut, "before the query") || !strings.Contains(errOut, strings.TrimLeft(flag, "-")) {
				t.Errorf("exit %d, stderr %q; want exit 2 naming %s and saying flags go before the query", code, errOut, flag)
			}
			if !strings.Contains(errOut, "put -- before the words to search for them as text") {
				t.Errorf("stderr %q does not name -- as the way to search for the word", errOut)
			}
			if len(fr.reqs) != 0 {
				_, body := fr.last(t)
				t.Errorf("%d requests reached the router: %s", len(fr.reqs), body)
			}
		})
	}
	// After an explicit "--" every word is query text, a word naming a
	// rollout flag included, in every form: searched as written, as before
	// the refusal existed. That holds after a boolean flag too.
	for _, word := range []string{
		"-rollout-question", "--rollout-question", "-rollout-question=q1", "--rollout-question=q1",
		"-rollout-group", "--rollout-group", "-rollout-group=g1", "--rollout-group=g1",
		"-rollout-id", "--rollout-id", "-rollout-id=r1", "--rollout-id=r1",
	} {
		for _, before := range [][]string{{"--"}, {"-fresh", "--"}} {
			name := strings.Join(before, " ") + " " + word
			t.Run(name, func(t *testing.T) {
				fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
				code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv,
					append(append([]string{"-config", cfg}, before...), word, "semantics")...)
				if code != exitOK || len(fr.reqs) != 1 {
					t.Fatalf("exit %d, %d requests: %s", code, len(fr.reqs), errOut)
				}
				if _, body := fr.last(t); !strings.Contains(string(body), `"query":"`+word+` semantics"`) {
					t.Errorf("body %s does not search the words as written", body)
				}
			})
		}
	}
	// A "--" among the query words is a query word itself, as it always was,
	// and the words after it are searched as written too.
	t.Run("a -- among the query words", func(t *testing.T) {
		fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
		code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, "-config", cfg, "go", "--", "-rollout-id", "x")
		if code != exitOK || len(fr.reqs) != 1 {
			t.Fatalf("exit %d, %d requests: %s", code, len(fr.reqs), errOut)
		}
		if _, body := fr.last(t); !strings.Contains(string(body), `"query":"go -- -rollout-id x"`) {
			t.Errorf("body %s does not search the words as written", body)
		}
	})
	// A "--" that is a flag's value does not end the flags: parsing stops at
	// the first query word after it, and a rollout flag later is refused.
	t.Run("a -- that is a flag's value", func(t *testing.T) {
		fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
		code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, "-config", cfg, "-tier", "--", "go", "-rollout-id", "r1")
		if code != exitUsage || !strings.Contains(errOut, "before the query") || len(fr.reqs) != 0 {
			t.Errorf("exit %d, %d requests, stderr %q; want exit 2 and nothing sent", code, len(fr.reqs), errOut)
		}
	})
	t.Run("a word that names no flag", func(t *testing.T) {
		fr, cfg, root := newFakeRouter(t, okHandler(routerBody))
		code, _, errOut := runSearch(t, fixedSearchOps(root), rolloutEnv, "-config", cfg, "rollout-id", "semantics")
		if code != exitOK {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if _, body := fr.last(t); !strings.Contains(string(body), `"query":"rollout-id semantics"`) {
			t.Errorf("body %s does not search the words as written", body)
		}
	})
}

// envelopeMessage is an envelope's error.message, or "" when it has none.
func envelopeMessage(env map[string]any) string {
	e, _ := env["error"].(map[string]any)
	msg, _ := e["message"].(string)
	return msg
}

// The one retry a search may make keeps the tag: the trace's retry and the
// query forms' retry leave out what they exist to leave out, and the tag
// goes again exactly as it went first. And the router's own refusal of a
// tag is its answer, once: nothing sends the search again without it.
func TestEveryRetryKeepsTheTag(t *testing.T) {
	raw, _ := readRouterFixture(t, "merged-view-success.main.json")
	const tag = `{"question_id":"q1","group_id":"g1","rollout_id":"r1"}`
	for _, tc := range []struct{ name, refusal, request string }{
		{"the trace's retry", "trace_unsupported", `{"version":1,"query":"q","rollout":` + tag + `}`},
		{"the forms' retry", "malformed_json", `{"version":1,"query":"q","search_queries":["q2"],"rollout":` + tag + `}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sr, cfg, root := newSequencedRouter(t, routerRefuses(tc.refusal), routerAnswers(raw))
			code, out, _ := runSearchStdin(t, fixedSearchOps(root), map[string]string{"JEVLIN_API_KEY": "k"}, tc.request, "-config", cfg)
			if code != exitOK {
				t.Fatalf("exit %d: %s", code, out)
			}
			bodies := sr.sent()
			if len(bodies) != 2 {
				t.Fatalf("%d requests, want the first and one retry", len(bodies))
			}
			var want any
			if err := json.Unmarshal([]byte(tag), &want); err != nil {
				t.Fatal(err)
			}
			for i, b := range bodies {
				if !jsonEqual(b["rollout"], want) {
					t.Errorf("request %d carries rollout %v, want %s", i+1, b["rollout"], tag)
				}
			}
		})
	}
	t.Run("the router's rollout_invalid", func(t *testing.T) {
		sr, cfg, root := newSequencedRouter(t, routerRefuses("rollout_invalid"), routerAnswers(raw))
		code, out, _ := runSearchStdin(t, fixedSearchOps(root), map[string]string{"JEVLIN_API_KEY": "k"},
			`{"version":1,"query":"q","search_queries":["q2"],"rollout":`+tag+`}`, "-config", cfg)
		env := decodeEnvelope(t, out)
		if code != exitClientErr || env["code"] != "rollout_invalid" || env["action"] != actionFixInput || env["retryable"] != false {
			t.Errorf("exit %d envelope %v, want exit 3, rollout_invalid, fix_input", code, env)
		}
		if n := len(sr.sent()); n != 1 {
			t.Errorf("%d requests, want exactly 1", n)
		}
	})
}

// jevlin help search names the three flags, the request's "rollout" and
// the shape both take, and shows a tagged search.
func TestTheSearchHelpTeachesTheRolloutTag(t *testing.T) {
	h := helpOf(t, "search")
	for _, want := range []string{
		"\n  -rollout-question id\n", "\n  -rollout-group id\n", "\n  -rollout-id id ",
		"as_of and rollout.", `{"question_id": "...", "group_id": "..." (optional), "rollout_id": "..."}`,
		"rollout_invalid", "\n  jevlin search -rollout-question ",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("jevlin help search does not say %q", want)
		}
	}
}
