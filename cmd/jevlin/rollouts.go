package main

// jevlin account, fast-sets and rollouts — the router's read and rollout
// routes (openapi: GET /v1/account, GET /v1/fast-sets, GET
// /v1/rollouts/summary, GET /v1/rollouts/export, POST and DELETE
// /v1/rollouts/outcome). Each is one bounded call through runKeysSender, so
// the key is held to the configured origin exactly as every other sender
// holds it. The answers are the router's product API and are passed on as
// the router sent them, never rebuilt.
//
// Managed rollouts (POST and DELETE /v1/rollouts, view=managed) are not
// here: they need the Jevlin-Rollout handle on search and fetch as well,
// which is a change of its own.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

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

const rolloutsSubcommands = "summary, export or outcome set|delete"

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
	limit := fs.Int("limit", 0, "rollouts per page; the router's default when 0")
	cursor := fs.String("cursor", "", "the next_cursor of the previous page")
	rollout := fs.String("rollout-id", "", "export only: only rollouts with this id")
	runKey := fs.String("run-key", "", "summary only: the id of a run key (not its secret)")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			fmt.Errorf("rollouts %s takes no arguments", sub))
	}
	if *limit < 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-limit must be positive"))
	}
	if sub == "summary" && *rollout != "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-rollout-id is for export; summary has no such filter"))
	}
	if sub == "export" && *runKey != "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-run-key is for summary; export has no such filter"))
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
	reply := sender.call(http.MethodGet, path, nil)
	if reply.err != nil {
		return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	if sub == "export" {
		// NDJSON, line by line as the router wrote it: nothing is rebuilt,
		// so a line kind this client does not know passes through. The
		// envelope would hide the cursor line from a pipe.
		_, _ = stdout.Write(reply.body)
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
	reward := fs.String("reward", "", "the rollout's score, a number")
	resolved := fs.String("resolved-at", "", "when the outcome became known, RFC 3339 with a zone")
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
	// A later write replaces the earlier one whole, so the body carries
	// exactly the fields given: reward and resolved_at only when set.
	body := map[string]any{"question_id": *question, "rollout_id": *rollout, "answer": answer.raw, "outcome": outcome.raw}
	if *group != "" {
		body["group_id"] = *group
	}
	if *reward != "" {
		n, err := strconv.ParseFloat(*reward, 64)
		if err != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-reward must be a number"))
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
	return rolloutsSend(*cfgPath, http.MethodPost, "/v1/rollouts/outcome", raw, getenv, stdout, stderr, machine)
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
	return rolloutsSend(*cfgPath, http.MethodDelete, "/v1/rollouts/outcome?"+q.Encode(), nil, getenv, stdout, stderr, machine)
}

func rolloutsSend(cfgPath, method, path string, body []byte, getenv func(string) string, stdout, stderr io.Writer, machine bool) int {
	sender, exitCode, code, action, err := newRunKeysSender(cfgPath, getenv)
	if err != nil {
		return failCmd("rollouts", stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(method, path, body)
	if reply.err != nil {
		return failCmd("rollouts", stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	return printRouterJSON("rollouts", reply.body, machine, stdout, stderr)
}

