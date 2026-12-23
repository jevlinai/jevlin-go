package main

// jevlin account, fast-sets and rollouts — the router's read and rollout
// routes (openapi: GET /v1/account, GET /v1/fast-sets, GET
// /v1/rollouts/summary, GET /v1/rollouts/export, POST and DELETE
// /v1/rollouts/outcome, POST and DELETE /v1/rollouts). Each is one bounded call through runKeysSender, so
// the key is held to the configured origin exactly as every other sender
// holds it. The answers are the router's product API and are passed on as
// the router sent them, never rebuilt.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// exportMaxBody is the ceiling on one export page. A page grows until its
// rollouts pass 32 MiB and one line holds up to 64 MiB, so it can approach 96
// MiB. A variable so a test can lower it.
var exportMaxBody int64 = 128 << 20

// exportTimeout holds one export page from the request to its last byte. The
// other calls' 30 seconds would need a page near 96 MiB to arrive at over 3
// MiB a second. A variable so a test can lower it.
var exportTimeout = 5 * time.Minute

const exportSmallerPage = "export one rollout with -rollout-id, or ask for a smaller -limit"

// jsonNumber is a number as JSON writes one. ParseFloat alone also reads hex,
// underscores, infinity, NaN and a leading plus.
var jsonNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// flagGiven reports whether the command line named a flag.
func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}

// printable is NDJSON with nothing in it a terminal acts on, and every valid
// line still the same JSON. What JSON allows raw inside a string and
// unsafeForTerminal names (DEL, the C1 controls, bidi and invisible
// characters) becomes its own \u escape, which means the same there. What no
// valid line holds (another control character, a byte that is not UTF-8)
// becomes U+FFFD: replaced and not dropped, so a broken line never reads as a
// whole one. JSON's own white space is kept.
func printable(body []byte) []byte {
	out := make([]byte, 0, len(body))
	for i := 0; i < len(body); {
		r, n := utf8.DecodeRune(body[i:])
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			out = append(out, body[i:i+n]...)
		case r < 0x20 || r == utf8.RuneError:
			out = utf8.AppendRune(out, utf8.RuneError)
		case !unsafeForTerminal(r):
			out = append(out, body[i:i+n]...)
		case r > 0xffff:
			hi, lo := utf16.EncodeRune(r)
			out = fmt.Appendf(out, `\u%04x\u%04x`, hi, lo)
		default:
			out = fmt.Appendf(out, `\u%04x`, r)
		}
		i += n
	}
	return out
}

// cmdSimpleGet is jevlin account and jevlin fast-sets: one GET, no
// arguments, the router's JSON as the data.
func cmdSimpleGet(name, path string, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	machine := jsonRequested(args)
	if machine {
		stderr = io.Discard
	}
	fs := newFlagSet(name, stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the JSON")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			fmt.Errorf("%s takes no arguments", name))
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(http.MethodGet, path, nil)
	if reply.err != nil {
		return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	return printRouterJSON(name, reply.body, machine, stdout, stderr)
}

// printRouterJSON answers with the router's JSON object: in the envelope's
// data in machine mode, indented otherwise.
func printRouterJSON(name string, body []byte, machine bool, stdout, stderr io.Writer) int {
	if !json.Valid(body) {
		return failCmd(name, stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("the %s answer is not JSON", name))
	}
	if machine {
		emitMachine(stdout, runKeysEnvelope{
			machineHeader: newMachineHeader(name, exitOK, "ok", false, actionNone),
			Data:          json.RawMessage(body),
		})
		return exitOK
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, body, "", "  "); err != nil {
		buf.Reset()
		buf.Write(body)
	}
	fmt.Fprintln(stdout, buf.String())
	return exitOK
}

func cmdAccount(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	return cmdSimpleGet("account", "/v1/account", args, stdout, stderr, getenv)
}

func cmdFastSets(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	return cmdSimpleGet("fast-sets", "/v1/fast-sets", args, stdout, stderr, getenv)
}

const rolloutsSubcommands = "summary, export, outcome set|delete or managed create|delete"

func cmdRollouts(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	machine := jsonRequested(args)
	if machine {
		stderr = io.Discard
	}
	if len(args) == 0 {
		return failCmd("rollouts", stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("rollouts takes a subcommand: "+rolloutsSubcommands))
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "summary", "export":
		return rolloutsRead(sub, rest, stdout, stderr, machine, getenv)
	case "outcome":
		if len(rest) == 0 || (rest[0] != "set" && rest[0] != "delete") {
			return failCmd("rollouts", stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
				errors.New("rollouts outcome takes set or delete"))
		}
		if rest[0] == "set" {
			return rolloutsOutcomeSet(rest[1:], stdout, stderr, machine, getenv)
		}
		return rolloutsOutcomeDelete(rest[1:], stdout, stderr, machine, getenv)
	case "managed":
		if len(rest) == 0 || (rest[0] != "create" && rest[0] != "delete") {
			return failCmd("rollouts", stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
				errors.New("rollouts managed takes create or delete"))
		}
		if rest[0] == "create" {
			return rolloutsManagedCreate(rest[1:], stdout, stderr, machine, getenv)
		}
		return rolloutsManagedDelete(rest[1:], stdout, stderr, machine, getenv)
	default:
		return failCmd("rollouts", stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			fmt.Errorf("rollouts has no subcommand %q; it takes %s", oneLine(looksLikeAKey(sub), 24), rolloutsSubcommands))
	}
}

// rolloutsID checks an id flag against the router's shape before anything is
// sent; an unset flag is fine.
func rolloutsID(name, v string) error {
	if v == "" {
		return nil
	}
	if ierr := checkRolloutID(name, v); ierr != nil {
		return errors.New(ierr.Msg)
	}
	return nil
}

// rolloutHandle checks a -rollout-handle value against the contract's shape.
// The value is not repeated.
func rolloutHandle(v string) error {
	if !rolloutHandlePattern.MatchString(v) {
		return errors.New(`-rollout-handle must be "rh_" and 32 lowercase hex digits`)
	}
	return nil
}

// handleHeader is the Jevlin-Rollout header for a handle already checked.
func handleHeader(v string) http.Header {
	h := http.Header{}
	h.Set(headerRollout, v)
	return h
}

// rolloutsTime holds -since and -until to RFC 3339 with a zone, as the
// router's parameters are.
func rolloutsTime(name, v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, v); err != nil {
		return fmt.Errorf("%s must be an RFC 3339 time with a zone, such as 2026-03-01T12:00:00Z", name)
	}
	return nil
}

// rolloutsRead is summary and export: the same filters, one GET. Summary's
// answer is JSON; export's is NDJSON, written as the router sent it.
func rolloutsRead(sub string, args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	name := "rollouts"
	fs := newFlagSet("rollouts "+sub, stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	question := fs.String("question-id", "", "only rollouts of this question")
	group := fs.String("group-id", "", "only rollouts in this group")
	since := fs.String("since", "", "only rollouts with activity at or after this RFC 3339 time")
	until := fs.String("until", "", "only rollouts with activity before this RFC 3339 time")
	limit := fs.Int("limit", 0, "rollouts per page; the router's default when left out")
	cursor := fs.String("cursor", "", "the next_cursor of the previous page")
	rollout := fs.String("rollout-id", "", "export only: only rollouts with this id")
	runKey := fs.String("run-key", "", "summary only: the id of a run key (not its secret)")
	view, handle := &givenString{}, &givenString{}
	fs.Var(view, "view", `"managed": the managed rollouts`)
	fs.Var(handle, "rollout-handle", "with -view managed: this rollout only")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			fmt.Errorf("rollouts %s takes no arguments", sub))
	}
	if flagGiven(fs, "limit") && *limit <= 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-limit must be positive"))
	}
	if sub == "summary" && *rollout != "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-rollout-id is for export; summary has no such filter"))
	}
	if sub == "export" && *runKey != "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-run-key is for summary; export has no such filter"))
	}
	if view.given && view.value != "managed" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-view takes managed, or is left out"))
	}
	if handle.given {
		if !view.given {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-rollout-handle needs -view managed"))
		}
		if err := rolloutHandle(handle.value); err != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
		}
	}
	if view.given && *runKey != "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-run-key does not go with -view managed"))
	}
	for _, e := range []error{
		rolloutsID("-question-id", *question), rolloutsID("-group-id", *group), rolloutsID("-rollout-id", *rollout),
		rolloutsTime("-since", *since), rolloutsTime("-until", *until),
	} {
		if e != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, e)
		}
	}
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("question_id", *question)
	set("group_id", *group)
	set("rollout_id", *rollout)
	set("since", *since)
	set("until", *until)
	set("cursor", *cursor)
	set("run_key", *runKey)
	set("view", view.value)
	set("rollout_handle", handle.value)
	if *limit > 0 {
		q.Set("limit", strconv.Itoa(*limit))
	}
	path := "/v1/rollouts/" + sub
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	limitBytes, timeout := searchMaxBody, runKeysTimeout
	if sub == "export" {
		limitBytes, timeout = exportMaxBody, exportTimeout
	}
	reply := sender.callLimited(http.MethodGet, path, nil, nil, limitBytes, timeout)
	switch {
	case sub != "export":
	case errors.Is(reply.err, errBodyOversized):
		reply.err = errors.New("this export page is larger than this client reads: " + exportSmallerPage)
	case reply.timedOut:
		reply.err = fmt.Errorf("this export page was still arriving after %s: %s", timeout, exportSmallerPage)
	}
	if reply.err != nil {
		return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	if sub == "export" {
		// An export ends with its end line, so nothing at all is no export.
		if len(reply.body) == 0 {
			return failCmd(name, stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
				errors.New("the export answer is empty"))
		}
		// NDJSON, line by line as the router wrote it: nothing is rebuilt,
		// so a line kind this client does not know passes through. The
		// envelope would hide the cursor line from a pipe.
		_, _ = stdout.Write(printable(reply.body))
		return exitOK
	}
	return printRouterJSON(name, reply.body, machine, stdout, stderr)
}

// jsonFlag is a flag holding one JSON value, kept as given once it parses.
type jsonFlag struct {
	raw   json.RawMessage
	given bool
}

func (f *jsonFlag) String() string { return string(f.raw) }
func (f *jsonFlag) Set(s string) error {
	if !json.Valid([]byte(s)) {
		return errors.New("not valid JSON")
	}
	f.raw, f.given = json.RawMessage(s), true
	return nil
}

func rolloutsOutcomeSet(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	name := "rollouts"
	fs := newFlagSet("rollouts outcome set", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	question := fs.String("question-id", "", "the question's id; required")
	rollout := fs.String("rollout-id", "", "the rollout's id; required")
	group := fs.String("group-id", "", "the rollout's group id")
	answer, outcome := &jsonFlag{}, &jsonFlag{}
	fs.Var(answer, "answer", "what the rollout answered, as one JSON value (null is allowed); required")
	fs.Var(outcome, "outcome", "what it is scored against, as one JSON value (null is allowed); required")
	reward := &givenString{}
	fs.Var(reward, "reward", "the rollout's score, a number")
	resolved := fs.String("resolved-at", "", "when the outcome became known, RFC 3339 with a zone")
	handle := &givenString{}
	fs.Var(handle, "rollout-handle", "a managed rollout's handle: the write closes it")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("rollouts outcome set takes no arguments"))
	}
	if *question == "" || *rollout == "" || !answer.given || !outcome.given {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("-question-id, -rollout-id, -answer and -outcome are required: a write states every field"))
	}
	for _, e := range []error{rolloutsID("-question-id", *question), rolloutsID("-rollout-id", *rollout),
		rolloutsID("-group-id", *group), rolloutsTime("-resolved-at", *resolved)} {
		if e != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, e)
		}
	}
	var headers http.Header
	if handle.given {
		if err := rolloutHandle(handle.value); err != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
		}
		headers = handleHeader(handle.value)
	}
	// A later write replaces the earlier one whole, so the body carries
	// exactly the fields given: reward and resolved_at only when set.
	body := map[string]any{"question_id": *question, "rollout_id": *rollout, "answer": answer.raw, "outcome": outcome.raw}
	if *group != "" {
		body["group_id"] = *group
	}
	if reward.given {
		n, err := strconv.ParseFloat(reward.value, 64)
		if err != nil || !jsonNumber.MatchString(reward.value) {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
				errors.New("-reward must be a JSON number, such as 1, -0.5 or 2e-1"))
		}
		body["reward"] = n
	}
	if *resolved != "" {
		body["resolved_at"] = *resolved
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	return rolloutsSend(*cfgPath, http.MethodPost, "/v1/rollouts/outcome", raw, headers, getenv, stdout, stderr, machine)
}

func rolloutsOutcomeDelete(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	name := "rollouts"
	fs := newFlagSet("rollouts outcome delete", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	question := fs.String("question-id", "", "delete the outcomes of this question (with -rollout-id, one rollout's)")
	rollout := fs.String("rollout-id", "", "with -question-id: one rollout's outcome")
	group := fs.String("group-id", "", "delete the outcome of every rollout in this group")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("rollouts outcome delete takes no arguments"))
	}
	// The router's three selectors and no other: rollout and question, a
	// question alone, or a group alone.
	byRollout := *question != "" && *rollout != "" && *group == ""
	byQuestion := *question != "" && *rollout == "" && *group == ""
	byGroup := *group != "" && *question == "" && *rollout == ""
	if !byRollout && !byQuestion && !byGroup {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("name outcomes one way: -question-id with -rollout-id, -question-id alone, or -group-id alone"))
	}
	for _, e := range []error{rolloutsID("-question-id", *question), rolloutsID("-rollout-id", *rollout), rolloutsID("-group-id", *group)} {
		if e != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, e)
		}
	}
	q := url.Values{}
	for k, v := range map[string]string{"question_id": *question, "rollout_id": *rollout, "group_id": *group} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return rolloutsSend(*cfgPath, http.MethodDelete, "/v1/rollouts/outcome?"+q.Encode(), nil, nil, getenv, stdout, stderr, machine)
}

func rolloutsSend(cfgPath, method, path string, body []byte, headers http.Header, getenv func(string) string, stdout, stderr io.Writer, machine bool) int {
	sender, exitCode, code, action, err := newRunKeysSender(cfgPath, getenv)
	if err != nil {
		return failCmd("rollouts", stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.callWith(method, path, body, headers)
	if reply.err != nil {
		return failCmd("rollouts", stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	return printRouterJSON("rollouts", reply.body, machine, stdout, stderr)
}

// managedContract is the create's contract field.
const managedContract = "jevlin-env/0"

// boundedInt is a flag holding a whole number from 0 to max, which remembers
// whether it was given: a budget of 0 is a budget.
type boundedInt struct {
	name       string
	max, value int
	given      bool
}

func (f *boundedInt) String() string { return strconv.Itoa(f.value) }

func (f *boundedInt) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > f.max {
		return fmt.Errorf("-%s takes a whole number from 0 to %d", f.name, f.max)
	}
	f.value, f.given = n, true
	return nil
}

func rolloutsManagedCreate(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	name := "rollouts"
	fs := newFlagSet("rollouts managed create", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	question := fs.String("question-id", "", "the question's id; required")
	rollout := fs.String("rollout-id", "", "the rollout's id; required")
	group := fs.String("group-id", "", "the rollout's group id")
	arm := fs.String("arm", "", "the run's arm; required")
	asOf := fs.String("as-of", "", "the cutoff every call is pinned to, RFC 3339 with a zone; required")
	searches, reads := &boundedInt{name: "max-searches", max: 5}, &boundedInt{name: "max-reads", max: 3}
	fs.Var(searches, searches.name, "the search budget, 0 to 5; required")
	fs.Var(reads, reads.name, "the read budget, 0 to 3; required")
	provider := &givenString{}
	fs.Var(provider, "search-provider", "the provider the rollout's searches are bound to")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("rollouts managed create takes no arguments"))
	}
	if *question == "" || *rollout == "" || *arm == "" || *asOf == "" || !searches.given || !reads.given {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("-question-id, -rollout-id, -arm, -as-of, -max-searches and -max-reads are required"))
	}
	if provider.given && provider.value == "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("-search-provider needs a name, or is left out"))
	}
	for _, e := range []error{rolloutsID("-question-id", *question), rolloutsID("-rollout-id", *rollout),
		rolloutsID("-group-id", *group), rolloutsTime("-as-of", *asOf)} {
		if e != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, e)
		}
	}
	body := map[string]any{
		"contract": managedContract, "question_id": *question, "rollout_id": *rollout, "arm": *arm, "as_of": *asOf,
		"budgets": map[string]int{"max_searches": searches.value, "max_reads": reads.value},
	}
	if *group != "" {
		body["group_id"] = *group
	}
	if provider.given {
		body["search_provider"] = provider.value
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	// 201 for a new rollout, 200 for an exact retry of one: both carry it.
	return rolloutsSend(*cfgPath, http.MethodPost, "/v1/rollouts", raw, nil, getenv, stdout, stderr, machine)
}

func rolloutsManagedDelete(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	name := "rollouts"
	fs := newFlagSet("rollouts managed delete", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	handle := fs.String("rollout-handle", "", "the rollout's handle; required")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("rollouts managed delete takes no arguments"))
	}
	if err := rolloutHandle(*handle); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.callWith(http.MethodDelete, "/v1/rollouts", nil, handleHeader(*handle))
	if reply.err != nil {
		return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	// Only 204 says the rollout is gone.
	if reply.status != http.StatusNoContent {
		return failCmd(name, stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("the delete answered HTTP %d, not 204", reply.status))
	}
	if machine {
		okCmd(name, stdout)
		return exitOK
	}
	fmt.Fprintln(stdout, "deleted")
	return exitOK
}

// okCmd is the envelope of a success that has nothing to carry.
func okCmd(name string, stdout io.Writer) {
	emitMachine(stdout, runKeysEnvelope{machineHeader: newMachineHeader(name, exitOK, "ok", false, actionNone)})
}
