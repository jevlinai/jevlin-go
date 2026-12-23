package main

// Pinned run keys: a key one key of the project mints for one run, whose
// every call is a dated search or page read at one cutoff, inside budgets,
// until it expires. `jevlin run-keys mint | list | revoke`.
//
// The secret is shown once, by the service, and this command is the only
// place in the client that holds one. Three rules follow, and every branch
// below is written to keep them:
//
//   - it goes to the file named by -out and nowhere else: not to stdout, not
//     to stderr, not into the -json envelope, not into credentials.json
//     (which holds the user's own key, and would bind the run key to this
//     installation and replace the minting key);
//   - the file is created 0600 with O_EXCL before the request is sent, so a
//     secret is never read from the wire with nowhere safe to put it, and it
//     is removed again on any answer that is not a 201;
//   - a key the file could not take is revoked at once, and its id is
//     printed so an operator can finish the job by hand if that fails.
//
// No key is ever accepted in argv either: there is no key flag, and an
// argument that looks like one is refused without being echoed back.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jevlinai/jevlin-go/pkg/auth"
)

// runKeysTimeout bounds each of the three calls. They are small reads and
// one small write; the service spends nothing on them.
const runKeysTimeout = 30 * time.Second

// runKeyBudget is what a run key may spend before it refuses. A field the
// service left out is absent here too: a budget this client invented is a
// budget nobody set.
type runKeyBudget struct {
	Searches    *int64 `json:"searches,omitempty"`
	Reads       *int64 `json:"reads,omitempty"`
	SpendMicros *int64 `json:"spend_micros,omitempty"`
}

// runKeyMeta is a run key as this command prints it. It has no key field,
// so a secret the service sends — on a mint, where it belongs, or on a list,
// where the contract says it never does — cannot reach the output through
// this type at all.
type runKeyMeta struct {
	ID          string        `json:"id"`
	AsOf        string        `json:"as_of,omitempty"`
	Budget      *runKeyBudget `json:"budget,omitempty"`
	Used        *runKeyBudget `json:"used,omitempty"`
	Scopes      []string      `json:"scopes,omitempty"`
	GroupID     string        `json:"group_id,omitempty"`
	Label       string        `json:"label,omitempty"`
	ParentKeyID string        `json:"parent_key_id,omitempty"`
	CreatedAt   string        `json:"created_at,omitempty"`
	ExpiresAt   string        `json:"expires_at,omitempty"`
	Active      bool          `json:"active"`
	// Revoked and LastUsed are the service's, and list -json re-encodes
	// each key through this type: a field missing here is a field the
	// envelope drops. Revoked also tells a revoked key from an expired one,
	// which "not active" alone does not.
	Revoked  bool   `json:"revoked,omitempty"`
	LastUsed string `json:"last_used,omitempty"`
}

// mintAnswer is the 201: the metadata, and the secret this once. Key is
// read into the local variable that writes the file and is then cleared, so
// what is printed is the embedded metadata alone.
type mintAnswer struct {
	Key string `json:"key"`
	runKeyMeta
}

type runKeysListAnswer struct {
	RunKeys []runKeyMeta `json:"run_keys"`
}

type revokeAnswer struct {
	ID      string `json:"id"`
	Revoked bool   `json:"revoked"`
}

// runKeysEnvelope is the -json answer. commandEnvelope has no retry hint,
// and a 429 here carries one the caller should honor.
type runKeysEnvelope struct {
	machineHeader
	RetryAfterMS *int64        `json:"retry_after_ms,omitempty"`
	Data         any           `json:"data,omitempty"`
	Error        *machineError `json:"error,omitempty"`
}

// givenInt64 is a positive integer flag that remembers whether it was given.
//
// 0 is refused. At the service a budget field of 0 means *no budget of that
// kind*, bounded only by the other budgets and the project's own limits — so
// -spend-micros 0 -searches 500 would mint a key that can spend the
// project's credit on 500 searches, the opposite of what passing 0 looks
// like. Leaving a budget out is how to say "no budget of that kind", and
// -scopes is how to forbid a kind of call.
type givenInt64 struct {
	value int64
	given bool
	name  string
}

func (f *givenInt64) String() string { return strconv.FormatInt(f.value, 10) }

func (f *givenInt64) Set(s string) error {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return fmt.Errorf("-%s takes a whole number, not %s", f.name, looksLikeAKey(oneLine(s, 40)))
	}
	if n < 1 {
		return fmt.Errorf("-%s must be at least 1; leave it out for no budget of that kind, or use -scopes to forbid a kind of call", f.name)
	}
	f.value, f.given = n, true
	return nil
}

func cmdRunKeys(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	machine := jsonRequested(args)
	if machine {
		stderr = io.Discard
	}
	if len(args) == 0 {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("run-keys takes a subcommand: mint, list or revoke"))
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "mint":
		return runKeysMint(rest, stdout, stderr, machine, getenv)
	case "list":
		return runKeysList(rest, stdout, stderr, machine, getenv)
	case "revoke":
		return runKeysRevoke(rest, stdout, stderr, machine, getenv)
	default:
		// The subcommand is echoed, cut and sanitized: it is a word the
		// user typed, and a key typed here is refused by the same path as
		// any other unknown subcommand, without being repeated whole.
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			fmt.Errorf("run-keys has no subcommand %q; it takes mint, list or revoke", oneLine(looksLikeAKey(sub), 24)))
	}
}

// looksLikeAKey replaces an argument that could be a credential with a
// fixed word, so no refusal ever echoes a secret back to a terminal, a log
// or a shell's history file.
func looksLikeAKey(s string) string {
	if strings.HasPrefix(s, "sr-") {
		return "(a key)"
	}
	return s
}

// runKeysParseErr turns a flag failure into this command's own refusal. The
// flag package prints "invalid value \"…\" for flag -searches: …" to its
// output, which echoes the value whole — a key passed by mistake as a budget
// would reach the terminal and the shell history. Every run-keys flag set
// has its output discarded, so this is the only line, and it goes through
// boundMessage, which redacts anything key-shaped.
func runKeysParseErr(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return errors.New("the flags could not be parsed")
	}
	return errors.New("the flags could not be parsed: " + boundMessage(err.Error()))
}

// runKeysSender is the part every subcommand shares: the configured router,
// the minting key held to that router's origin, and one bounded call.
type runKeysSender struct {
	base string
	key  string
}

func newRunKeysSender(cfgPath string, getenv func(string) string) (runKeysSender, int, string, string, error) {
	cfg, cfgSource, err := loadConfig(cfgPath, getenv)
	if err != nil {
		return runKeysSender{}, exitTransport, "config_unreadable", actionFixInput, errors.New(configProblem(cfgSource, err))
	}
	if cfg.Search.RouterURL == nil {
		return runKeysSender{}, exitTransport, "no_router_configured", actionFixInput, errors.New("no router configured ([router] url)")
	}
	key, keySrc, err := resolveAPIKey(getenv, cfg.Search)
	if err == nil && keySrc == keyFromEnv {
		// A key from the environment is held to this installation's router,
		// exactly as every other sender holds it: a minting key must not be
		// sent to an origin it was not verified against.
		err = envKeyRefusedFor(cfgPath, cfg, getenv)
	}
	if err != nil {
		if keyRefusedForOrigin(err) {
			return runKeysSender{}, exitUsage, keyOriginCode, actionFixInput, err
		}
		return runKeysSender{}, exitClientErr, "credential_unreadable", actionConnect, err
	}
	if key == "" {
		return runKeysSender{}, exitClientErr, "no_credential", actionConnect,
			errors.New("this installation holds no search credential; run jevlin connect")
	}
	return runKeysSender{base: strings.TrimRight(cfg.Search.RouterURL.String(), "/"), key: key}, exitOK, "", "", nil
}

// urlQuery is a URL's query as it sits in an error's text.
var urlQuery = regexp.MustCompile(`\?[^\s"']*`)

// withoutQueries is err for printing, with the query of every URL in it left
// out: a transport or redirect error quotes the URL it was about, and a query
// holds what the caller asked about, such as a rollout's handle, a cursor or a
// question's id.
func withoutQueries(err error) error {
	return errors.New(urlQuery.ReplaceAllString(err.Error(), ""))
}

// retryable5xxCodes are the service's 5xx codes whose documented answer is to
// send the same request again.
var retryable5xxCodes = map[string]bool{
	"reload_failed": true, "rollout_rebuilding": true, "rollout_in_progress": true, "rollouts_store_failed": true,
	"paused": true,
}

// runKeysReply is one answer from the service: its body, or the refusal
// already classified the way every other sender classifies one.
type runKeysReply struct {
	status     int
	body       []byte
	code       string
	action     string
	exitCode   int
	retryAfter *int64
	err        error
	// redirectedAway: a write was answered by another method's request, so
	// status is not the write's.
	redirectedAway bool
	// timedOut: a read whose answer was still arriving when its time ran out.
	timedOut bool
}

func (s runKeysSender) call(method, path string, body []byte) runKeysReply {
	return s.callWith(method, path, body, nil)
}

// callWith is call with the headers one route adds, set when headers is not
// nil. They never replace the key's.
func (s runKeysSender) callWith(method, path string, body []byte, headers http.Header) runKeysReply {
	return s.callLimited(method, path, body, headers, searchMaxBody, runKeysTimeout)
}

// callLimited is callWith reading an answer of at most limit bytes, the whole
// exchange held to timeout.
func (s runKeysSender) callLimited(method, path string, body []byte, headers http.Header, limit int64, timeout time.Duration) runKeysReply {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, s.base+path, reader) // #nosec G704 -- the origin is the configured router; path is one of this client's own /v1/ routes, any id in it checked and any query encoded
	if err != nil {
		return runKeysReply{exitCode: exitTransport, code: "transport_error", action: actionRetry, err: withoutQueries(err)}
	}
	for name, values := range headers {
		req.Header[name] = values
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", searchUserAgent+"/"+strings.TrimPrefix(buildVersion(), "v"))
	req.Header.Set("Authorization", "Bearer "+s.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// The same client shape as every other sender of an sr- key: redirects
	// are same-origin bounded, never net/http's follow-anywhere default.
	resp, err := (&http.Client{Timeout: timeout, CheckRedirect: auth.SameOriginRedirects, Transport: loginProbeTransport}).Do(req) // #nosec G704 -- as above, and a redirect stays on that origin
	if err != nil {
		return runKeysReply{exitCode: exitTransport, code: "transport_error", action: actionRetry, err: withoutQueries(err)}
	}
	defer func() { _ = resp.Body.Close() }()
	// A 301, 302 or 303 is followed as a GET, whose answer says nothing about
	// the write that was asked for: it may have been made or not.
	if method != http.MethodGet && resp.Request.Method != method {
		return runKeysReply{status: resp.StatusCode, redirectedAway: true, exitCode: exitServerErr, code: "invalid_router_response",
			action: actionReport, err: fmt.Errorf("the router redirected the %s and it was followed as a %s: whether the change was made is not known",
				method, resp.Request.Method)}
	}
	raw, bodyErr := readBoundedBody(resp.Body, limit)
	var slow net.Error
	if method == http.MethodGet && errors.As(bodyErr, &slow) && slow.Timeout() {
		// The time ran out, not the router's answer. Only for a read: a
		// write whose answer was cut may have been made, and its caller
		// says so.
		return runKeysReply{exitCode: exitTransport, code: "transport_error", action: actionRetry, timedOut: true, err: withoutQueries(bodyErr)}
	}
	if bodyErr != nil {
		return runKeysReply{status: resp.StatusCode, exitCode: exitServerErr, code: "invalid_router_response", action: actionReport, err: bodyErr}
	}
	out := runKeysReply{status: resp.StatusCode, body: raw, exitCode: exitOK}
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return out
	}

	out.code = "router_rejected"
	message := fmt.Errorf("the router answered HTTP %d", resp.StatusCode)
	if e, ok := decodeSearchHostError(raw); ok {
		if c, isCode := machineCodeLike(e.Code); isCode {
			out.code = c
		}
		if e.Error != "" {
			message = routerErr{e.Error}
		}
	}
	out.err = message
	if ms, ok := retryAfterMS(resp.Header, time.Now()); ok {
		out.retryAfter = &ms
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		out.exitCode, out.action = exitClientErr, actionRetry
	case resp.StatusCode == http.StatusUnauthorized:
		out.exitCode, out.action = exitClientErr, actionLogin
	case resp.StatusCode == http.StatusForbidden:
		out.exitCode, out.action = exitClientErr, actionCheckAccess
	case resp.StatusCode >= 500:
		// A 5xx the service says to send again, by its code or by a
		// Retry-After, is retried; every other 5xx is reported. Never
		// run_key_not_revoked: another mint would leave another key.
		out.exitCode, out.action = exitServerErr, actionReport
		if retryable5xxCodes[out.code] || out.retryAfter != nil && out.code != "run_key_not_revoked" {
			out.action = actionRetry
		}
	default:
		out.exitCode, out.action = exitClientErr, actionFixInput
	}
	// A deployment that does not serve run keys answers all three routes
	// 404 unknown_route. That is a deployment that does not serve them, and no change to the input
	// helps, so it is not fix_input and it says what it is.
	if out.code == "unknown_route" && strings.HasPrefix(path, "/v1/run-keys") {
		out.action = actionReport
		out.err = errors.New("this deployment does not serve run keys (it is not turned on there)")
	}
	// The one refusal where a person must act: a key is stored, nobody holds
	// its secret, and it takes one of the project's live slots until it is
	// revoked. The service gives the remedy as an HTTP call; this command is
	// the remedy.
	if out.code == "run_key_not_revoked" {
		out.err = withRevokeRemedy(message)
	}
	return out
}

// runKeyRevokeRemedy is what run_key_not_revoked asks of a person, given as
// this command rather than as the HTTP call the service names.
const runKeyRevokeRemedy = " — revoke it with jevlin run-keys revoke <the id above> (jevlin run-keys list shows it), then mint again"

// withRevokeRemedy composes run_key_not_revoked's message: the service's
// words, which name the key, then this command's remedy. The sentence is this
// client's, so it is reported as the client's.
//
// The service's words stay wrapped as a routerErr rather than copied into a
// plain error: a plain error is printed as written in text mode, and an
// escape sequence in the service's text would then be live in the terminal.
// Wrapped, failRunKeys sees remote text inside and cleans the whole.
//
// They are also cleaned and cut here, before the remedy is added, short
// enough that the whole fits runKeyMessageCap. Both modes cut the whole at
// that cap, and the remedy is the point of this message: a long refusal
// must not push it off the end. The service's real sentence is about 280
// bytes and fits whole.
func withRevokeRemedy(message error) error {
	remote, ok := message.(routerErr) //nolint:errorlint // built in runKeysSender.call, never wrapped
	if !ok {
		// No words from the service: "the router answered HTTP 500" is ours.
		return fmt.Errorf("%w%s", message, runKeyRevokeRemedy)
	}
	room := runKeyMessageCap - len(runKeyRevokeRemedy) - len("…")
	return fmt.Errorf("%w%s", routerErr{oneLine(boundMessage(remote.msg), room)}, runKeyRevokeRemedy)
}

// retryableAction says which actions mean "the same call may work later".
func retryableAction(action string) bool { return action == actionRetry }

// routerErr marks a diagnostic as the service's own words. It is remote,
// untrusted text: bounded and redacted before it reaches a terminal or an
// envelope, attributed to the router there, and never parsed. A command that
// handles secrets cannot print it raw — an escape sequence in it is live in
// the terminal, and a key-shaped string in it is a key-shaped string.
type routerErr struct{ msg string }

func (e routerErr) Error() string { return e.msg }

func failRunKeys(stdout, stderr io.Writer, machine bool, exitCode int, code, action string, retryAfter *int64, err error) int {
	return failCmd("run-keys", stdout, stderr, machine, exitCode, code, action, retryAfter, err)
}

// failCmd is failRunKeys for any command that sends through runKeysSender.
func failCmd(cmd string, stdout, stderr io.Writer, machine bool, exitCode int, code, action string, retryAfter *int64, err error) int {
	// Three cases, and the difference matters. An error that *is* a routerErr
	// is the service's sentence, attributed to it. One that *wraps* a
	// routerErr is this client's sentence with the service's words inside it,
	// so it is ours — and the whole of it is bounded and redacted, since part
	// of it is remote. Anything else is ours alone, printed as written,
	// because our sentences name the paths and ids we put in them.
	remote, isRouter := err.(routerErr) //nolint:errorlint // exactly, not wrapped: see above
	var wrapped routerErr
	carriesRouter := !isRouter && errors.As(err, &wrapped)
	if machine {
		msg := clientMessage(err)
		switch {
		case isRouter:
			msg = routerMessage(remote.msg)
		case carriesRouter:
			msg = clientMessage(errors.New(boundMessage(err.Error())))
		}
		emitMachine(stdout, runKeysEnvelope{
			machineHeader: newMachineHeader(cmd, exitCode, code, retryableAction(action), action),
			RetryAfterMS:  retryAfter,
			Error:         msg,
		})
		return exitCode
	}
	// boundMessage redacts and collapses whitespace, which the envelope
	// needs; a terminal needs more. ESC and BEL are not whitespace, so a
	// message carrying them would still set the window title and clear the
	// screen. oneLine takes them out.
	text := err.Error()
	switch {
	case isRouter:
		text = oneLine(boundMessage(remote.msg), runKeyMessageCap)
	case carriesRouter:
		text = oneLine(boundMessage(err.Error()), runKeyMessageCap)
	}
	// A 429's wait is in the envelope; in text mode it was nowhere, while
	// the help tells people to wait it.
	if retryAfter != nil {
		fmt.Fprintf(stderr, "jevlin %s: %s (retry in %s)\n", cmd, text, retryAfterWords(*retryAfter))
		return exitCode
	}
	fmt.Fprintln(stderr, "jevlin "+cmd+":", text)
	return exitCode
}

func okRunKeys(stdout io.Writer, machine bool, data any) {
	if machine {
		emitMachine(stdout, runKeysEnvelope{
			machineHeader: newMachineHeader("run-keys", exitOK, "ok", false, actionNone),
			Data:          data,
		})
	}
}

// runKeyWriteSecret puts the secret in the file and makes it durable. It is
// a variable so a test can make the write fail after a 201 and prove the
// key is revoked rather than lost.
var runKeyWriteSecret = func(f *os.File, secret string) error {
	if _, err := io.WriteString(f, secret+"\n"); err != nil {
		return err
	}
	return f.Sync()
}

// mintOutFile creates the file the secret will go into, before anything is
// sent: 0600, and O_EXCL so an existing file or a symlink is refused rather
// than followed or overwritten. The directory is not created — a mistyped
// path must not scatter directories, and a secret must not land somewhere
// the user did not mean.
func mintOutFile(path string) (*os.File, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("-out is required: the minted key is shown once, and this file is where it goes")
	}
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("the directory for -out does not exist: %s", oneLine(dir, 120))
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- the path is the user's own choice, created exclusively
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("-out already exists and is left as it is: %s", oneLine(path, 120))
		}
		return nil, fmt.Errorf("-out could not be created: %w", err)
	}
	return f, nil
}

func runKeysMint(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	fs := newFlagSet("run-keys mint", stderr)
	// The flag package's own error line echoes the value it refused; this
	// command prints that line itself, redacted (runKeysParseErr).
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the summary")
	out := fs.String("out", "", "file the minted key is written to, created 0600; required")
	asOf := &givenString{}
	fs.Var(asOf, "as-of", "the cutoff every call of this key is served at: an RFC 3339 time with a zone")
	expires := &givenString{}
	fs.Var(expires, "expires-at", "when the key stops working: an RFC 3339 time with a zone, at most 30 days ahead")
	searches := &givenInt64{name: "searches"}
	fs.Var(searches, "searches", "how many searches the key may run")
	reads := &givenInt64{name: "reads"}
	fs.Var(reads, "reads", "how many page reads the key may make")
	spend := &givenInt64{name: "spend-micros"}
	fs.Var(spend, "spend-micros", "how much the key may spend, in micro-dollars")
	scopes := fs.String("scopes", "", "comma list of search and read; unset, those of the two the minting key holds")
	groupID := fs.String("group-id", "", "the rollout group this run belongs to")
	label := fs.String("label", "", "a name for this run, for the key list")
	if err := fs.Parse(args); err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("run-keys mint takes no arguments; the minting key comes from the environment or the stored credential, never from the command line"))
	}

	body := map[string]any{}
	if !asOf.given || strings.TrimSpace(asOf.value) == "" {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("-as-of is required: a run key is pinned to one cutoff, and every call it makes is served at that cutoff"))
	}
	body["as_of"] = asOf.value
	if !expires.given || strings.TrimSpace(expires.value) == "" {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("-expires-at is required: a run key stops working then, and the service refuses one that never does"))
	}
	body["expires_at"] = expires.value

	budget := map[string]any{}
	if searches.given {
		budget["searches"] = searches.value
	}
	if reads.given {
		budget["reads"] = reads.value
	}
	if spend.given {
		budget["spend_micros"] = spend.value
	}
	if len(budget) == 0 {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("a budget is required: give at least one of -searches, -reads and -spend-micros"))
	}
	body["budget"] = budget

	if *scopes != "" {
		list, err := runKeyScopes(*scopes)
		if err != nil {
			return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
		}
		body["scopes"] = list
	}
	if *groupID != "" {
		body["group_id"] = *groupID
	}
	if *label != "" {
		body["label"] = *label
	}

	// The file first: a secret must never be read from the wire with
	// nowhere safe to put it.
	file, err := mintOutFile(*out)
	if err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	remove := func() {
		_ = file.Close()
		_ = os.Remove(*out)
	}

	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		remove()
		return failRunKeys(stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		remove()
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	reply := sender.call(http.MethodPost, "/v1/run-keys", raw)
	if reply.err != nil {
		remove()
		// The request may have arrived and the answer been lost: no answer
		// at all (a timeout, a connection dropped after the key was
		// stored), an acceptance cut short, a redirect followed as a read,
		// or the service failing after it stored one. A 4xx is a refusal
		// before anything was stored, and reload_failed is the service's
		// own "try again", so neither gets the note.
		if reply.status < 300 || reply.redirectedAway || (reply.status >= 500 && reply.code != "reload_failed") {
			return failRunKeys(stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter,
				fmt.Errorf("%w — %s", reply.err, mayHaveMinted))
		}
		return failRunKeys(stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	if reply.status != http.StatusCreated {
		remove()
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("the router answered HTTP %d to a mint, not 201 — %s", reply.status, mayHaveMinted))
	}

	var answer mintAnswer
	if err := json.Unmarshal(reply.body, &answer); err != nil {
		remove()
		// A 201 whose body cannot be read: the key was minted and its id is
		// unreadable too, so it can only be found in the list.
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("the mint's answer is not JSON — %s", mayHaveMinted))
	}
	// The secret's only name is this closure's parameter: it is never a
	// variable of this function, so no later line can print it by mistake,
	// and the field it came from is cleared before anything else runs. (Go
	// cannot scrub a string's bytes, so not naming it is the real guard;
	// clearing a variable afterwards would only look like one.)
	emptyAnswer := errors.New("the mint's answer carried no key")
	writeErr := func(secret string) error {
		answer.Key = ""
		if secret == "" {
			return emptyAnswer
		}
		return runKeyWriteSecret(file, secret)
	}(answer.Key)
	if errors.Is(writeErr, emptyAnswer) {
		remove()
		// A 201 with no key: minted, and unusable. The id is readable here,
		// so it can be revoked by name.
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("%w — it is id %s; revoke it with jevlin run-keys revoke %s",
				emptyAnswer, oneLine(answer.ID, 128), oneLine(answer.ID, 128)))
	}
	if writeErr != nil {
		remove()
		// The key exists at the service and its secret is lost, so it is
		// revoked at once. Whether that worked is said either way, with the
		// id, so an operator can finish by hand.
		revoked := "revoked it"
		byHand := "could not revoke it: revoke it by hand with jevlin run-keys revoke " + oneLine(answer.ID, 128)
		del := sender.call(http.MethodDelete, "/v1/run-keys/"+url.PathEscape(answer.ID), nil)
		switch {
		case del.err != nil || del.status < 200 || del.status > 299:
			revoked = byHand
		default:
			// A 2xx is not a revoke on its own, here as in the revoke
			// subcommand.
			var confirm revokeAnswer
			if err := json.Unmarshal(del.body, &confirm); err != nil || revokeConfirmed(confirm, answer.ID) != nil {
				revoked = byHand
			}
		}
		return failRunKeys(stdout, stderr, machine, exitTransport, "out_file_unwritable", actionFixInput, nil,
			fmt.Errorf("the key could not be written to %s, so it was not kept: %v — the key is id %s and this %s",
				oneLine(*out, 120), writeErr, oneLine(answer.ID, 128), revoked))
	}
	if err := file.Close(); err != nil {
		return failRunKeys(stdout, stderr, machine, exitTransport, "out_file_unwritable", actionFixInput, nil,
			fmt.Errorf("the key was written to %s but the file could not be closed: %w", oneLine(*out, 120), err))
	}

	if machine {
		okRunKeys(stdout, true, answer.runKeyMeta)
		return exitOK
	}
	printRunKey(stdout, answer.runKeyMeta)
	fmt.Fprintf(stdout, "secret written to %s (mode 0600)\n", *out)
	fmt.Fprintf(stdout, "use it for one run, from the environment and never in a command line:\n")
	fmt.Fprintf(stdout, "  JEVLIN_API_KEY=\"$(cat %s)\" jevlin search -as-of %s <query words>\n",
		shellSingleQuoted(*out), shellSingleQuoted(asOf.value))
	fmt.Fprintln(stdout, "that file is the only copy; this command cannot show the key again.")
	return exitOK
}

// runKeyScopes reads the -scopes list: search, read, each at most once.
func runKeyScopes(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		s := strings.TrimSpace(part)
		if s != "search" && s != "read" {
			return nil, fmt.Errorf("-scopes takes search and read, not %q", oneLine(s, 24))
		}
		if seen[s] {
			return nil, fmt.Errorf("-scopes names %s twice", s)
		}
		seen[s] = true
		out = append(out, s)
	}
	return out, nil
}

func runKeysList(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	fs := newFlagSet("run-keys list", stderr)
	// The flag package's own error line echoes the value it refused; this
	// command prints that line itself, redacted (runKeysParseErr).
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the table")
	if err := fs.Parse(args); err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("run-keys list takes no arguments"))
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failRunKeys(stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(http.MethodGet, "/v1/run-keys", nil)
	if reply.err != nil {
		return failRunKeys(stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	var answer runKeysListAnswer
	if err := json.Unmarshal(reply.body, &answer); err != nil {
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			errors.New("the run-keys list is not JSON"))
	}
	if machine {
		okRunKeys(stdout, true, answer)
		return exitOK
	}
	if len(answer.RunKeys) == 0 {
		fmt.Fprintln(stdout, "no run keys")
		return exitOK
	}
	for i, k := range answer.RunKeys {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		printRunKey(stdout, k)
	}
	return exitOK
}

func runKeysRevoke(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	fs := newFlagSet("run-keys revoke", stderr)
	// The flag package's own error line echoes the value it refused; this
	// command prints that line itself, redacted (runKeysParseErr).
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the line")
	if err := fs.Parse(args); err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			runKeysParseErr(err))
	}
	if fs.NArg() != 1 {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("run-keys revoke takes one run key id, which run-keys list shows"))
	}
	id := fs.Arg(0)
	if strings.HasPrefix(id, "sr-") {
		// Never echoed: it may be a live secret, and a refusal that repeats
		// it puts it in a terminal and a shell history.
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("that looks like a key; revoke takes the run key's id, which run-keys list shows"))
	}
	if err := checkRunKeyID(id); err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failRunKeys(stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(http.MethodDelete, "/v1/run-keys/"+url.PathEscape(id), nil)
	if reply.err != nil {
		return failRunKeys(stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	var answer revokeAnswer
	if err := json.Unmarshal(reply.body, &answer); err != nil {
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			errors.New("the revoke's answer is not JSON"))
	}
	// People run this during an incident. A 2xx that parses is not a
	// revoke: only {"id": <the id sent>, "revoked": true} is.
	if err := revokeConfirmed(answer, id); err != nil {
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil, err)
	}
	if machine {
		okRunKeys(stdout, true, answer)
		return exitOK
	}
	fmt.Fprintf(stdout, "revoked %s\n", oneLine(answer.ID, 128))
	return exitOK
}

// revokeConfirmed holds a 2xx to the one shape that means the key is gone:
// the id that was sent, and revoked true. Anything else — another id, no id,
// revoked false — is an answer this client cannot read as a revoke, and
// saying "revoked" for it would be worse than saying nothing.
func revokeConfirmed(answer revokeAnswer, sent string) error {
	switch {
	case !answer.Revoked:
		return fmt.Errorf("the service did not confirm the revoke of %s: it answered 2xx but did not say the key is revoked; check jevlin run-keys list", oneLine(sent, 128))
	case answer.ID != sent:
		return fmt.Errorf("the service confirmed a revoke of another key (%s was sent); check jevlin run-keys list", oneLine(sent, 128))
	}
	return nil
}

// runKeyMessageCap bounds the service's own diagnostic on a terminal. It is
// the envelope's cap, so the two modes say the same thing.
const runKeyMessageCap = machineMessageCap

// mayHaveMinted goes on every mint failure after the request left: the key
// may exist, nobody can use it because its secret is lost, and it takes one
// of the project's live slots until it expires, up to 30 days.
const mayHaveMinted = "a key may have been minted: check jevlin run-keys list and revoke any you do not hold"

// shellSingleQuoted makes a value safe to paste into a shell command: single
// quotes, with any single quote inside closed, escaped and reopened. oneLine
// takes terminal escapes out of remote text but not shell syntax, and the
// line this builds is made to be pasted.
func shellSingleQuoted(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// checkRunKeyID refuses an id that could change which route is called. The
// service does not state the id's format, so no length or character set is
// imposed beyond that: this is the client's own safety rule, not the
// contract's, and anything else is sent path-escaped and answered by the
// service (404 run_key_not_found for one it does not know).
func checkRunKeyID(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("the run key's id is empty")
	}
	for _, r := range id {
		switch {
		case r == '/' || r == '?' || r == '#' || r == '%':
			return fmt.Errorf("a run key's id cannot hold %q: it would change which address is called", string(r))
		case r <= ' ' || r == 0x7f:
			return errors.New("a run key's id cannot hold a space or a control character")
		}
	}
	return nil
}

// printRunKey is one key for a person: what it is pinned to, what it has
// spent of what it may, and when it stops. Never its secret.
func printRunKey(stdout io.Writer, k runKeyMeta) {
	state := "expired"
	switch {
	case k.Active:
		state = "active"
	case k.Revoked:
		state = "revoked"
	}
	fmt.Fprintf(stdout, "%s  %s\n", oneLine(k.ID, 128), state)
	if k.Label != "" {
		fmt.Fprintf(stdout, "  label        %s\n", oneLine(k.Label, 80))
	}
	fmt.Fprintf(stdout, "  as of        %s\n", oneLine(k.AsOf, 40))
	fmt.Fprintf(stdout, "  expires      %s\n", oneLine(k.ExpiresAt, 40))
	if k.LastUsed != "" {
		fmt.Fprintf(stdout, "  last used    %s\n", oneLine(k.LastUsed, 40))
	}
	if len(k.Scopes) > 0 {
		clean := make([]string, 0, len(k.Scopes))
		for _, s := range k.Scopes {
			clean = append(clean, oneLine(s, 24))
		}
		fmt.Fprintf(stdout, "  scopes       %s\n", strings.Join(clean, " "))
	}
	if k.GroupID != "" {
		fmt.Fprintf(stdout, "  group        %s\n", oneLine(k.GroupID, 128))
	}
	usedOf := func(name string, used, budget *int64, money bool) {
		if budget == nil && used == nil {
			return
		}
		show := func(v *int64) string {
			if v == nil {
				return "not reported"
			}
			if money {
				return dollars(*v)
			}
			return strconv.FormatInt(*v, 10)
		}
		limit := "none"
		if budget != nil {
			limit = show(budget)
		}
		fmt.Fprintf(stdout, "  %-12s %s of %s\n", name, show(used), limit)
	}
	var used, budget runKeyBudget
	if k.Used != nil {
		used = *k.Used
	}
	if k.Budget != nil {
		budget = *k.Budget
	}
	usedOf("searches", used.Searches, budget.Searches, false)
	usedOf("reads", used.Reads, budget.Reads, false)
	usedOf("spend", used.SpendMicros, budget.SpendMicros, true)
}
