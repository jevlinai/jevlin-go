package main

// jevlin traces and feedback: the router's stored searches, read back (GET
// /v1/traces and /v1/traces/{id}), and one feedback event about one of them
// (POST /v1/feedback). One bounded call each, through runKeysSender.
//
// traces reads the whole project's searches, queries and results included,
// so it is for a person: no skill, agent guidance or MCP tool names it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// traceIDPattern is what a trace id sent in a path may hold.
var traceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func cmdTraces(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	const name = "traces"
	machine := jsonRequested(args)
	if machine {
		stderr = io.Discard
	}
	if len(args) == 0 || (args[0] != "list" && args[0] != "get") {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("traces takes a subcommand: list or get"))
	}
	if args[0] == "get" {
		return tracesGet(args[1:], stdout, stderr, machine, getenv)
	}
	return tracesList(args[1:], stdout, stderr, machine, getenv)
}

func tracesList(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	const name = "traces"
	fs := newFlagSet("traces list", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	limit := fs.Int("limit", 0, "traces on a page; the router's default when left out")
	before := fs.String("before", "", "the next_before of the previous page, or an RFC 3339 time")
	since := fs.String("since", "", "only searches at or after this RFC 3339 time")
	until := fs.String("until", "", "only searches before this RFC 3339 time")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("traces list takes no arguments"))
	}
	if flagGiven(fs, "limit") && *limit <= 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, errors.New("-limit must be positive"))
	}
	for _, e := range []error{rolloutsTime("-since", *since), rolloutsTime("-until", *until)} {
		if e != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, e)
		}
	}
	q := url.Values{}
	for k, v := range map[string]string{"before": *before, "since": *since, "until": *until} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *limit > 0 {
		q.Set("limit", strconv.Itoa(*limit))
	}
	path := "/v1/traces"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return tracesRead(*cfgPath, path, machine, stdout, stderr, getenv)
}

func tracesGet(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	const name = "traces"
	fs := newFlagSet("traces get", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	// The id may come before the flags or after them: the flag package stops
	// at it, so what follows is parsed again.
	var ids []string
	for rest := args; ; {
		if err := fs.Parse(rest); err != nil {
			return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
		}
		if fs.NArg() == 0 {
			break
		}
		ids = append(ids, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(ids) != 1 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("traces get takes one trace id, the request_id of a search"))
	}
	// Never echoed: it may be a key pasted by mistake.
	if !traceIDPattern.MatchString(ids[0]) || strings.HasPrefix(ids[0], "sr-") {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("a trace id is 1 to 128 characters of A-Z, a-z, 0-9, '_' and '-', and never a key"))
	}
	return tracesRead(*cfgPath, "/v1/traces/"+url.PathEscape(ids[0]), machine, stdout, stderr, getenv)
}

func tracesRead(cfgPath, path string, machine bool, stdout, stderr io.Writer, getenv func(string) string) int {
	const name = "traces"
	sender, exitCode, code, action, err := newRunKeysSender(cfgPath, getenv)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(http.MethodGet, path, nil)
	if reply.err != nil {
		return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	return printRouterJSON(name, reply.body, machine, stdout, stderr)
}

type feedbackEvent struct {
	Type     string `json:"type"`
	URL      string `json:"url,omitempty"`
	Provider string `json:"provider,omitempty"`
}

func cmdFeedback(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	const name = "feedback"
	machine := jsonRequested(args)
	if machine {
		stderr = io.Discard
	}
	fs := newFlagSet(name, stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope")
	trace := fs.String("trace-id", "", "the search's request_id; required")
	var event feedbackEvent
	fs.StringVar(&event.Type, "type", "", "what happened; required")
	fs.StringVar(&event.URL, "url", "", "the result's URL; required for the result.* types")
	fs.StringVar(&event.Provider, "provider", "", "the provider the result came from")
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("feedback takes no arguments"))
	}
	if *trace == "" || event.Type == "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("-trace-id and -type are required"))
	}
	// The types are the router's to know; the one rule held here is that an
	// event about a result names it.
	if strings.HasPrefix(event.Type, "result.") && event.URL == "" {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("the result.* types need -url, the result's URL"))
	}
	raw, err := json.Marshal(struct {
		TraceID string          `json:"trace_id"`
		Events  []feedbackEvent `json:"events"`
	}{*trace, []feedbackEvent{event}})
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(http.MethodPost, "/v1/feedback", raw)
	// 202 is the whole answer: the event is taken, whatever the body says.
	if reply.status != http.StatusAccepted || reply.redirectedAway {
		if reply.err != nil {
			return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
		}
		return failCmd(name, stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("feedback answered HTTP %d, not 202", reply.status))
	}
	if machine {
		okCmd(name, stdout)
		return exitOK
	}
	fmt.Fprintln(stdout, "accepted")
	return exitOK
}
