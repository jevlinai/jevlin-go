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
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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

// givenInt64 is a non-negative integer flag that remembers whether it was
// given: a budget of 0 is a budget ("refuse at once"), and absent is no
// budget on that count at all.
type givenInt64 struct {
	value int64
	given bool
	name  string
}

func (f *givenInt64) String() string { return strconv.FormatInt(f.value, 10) }

func (f *givenInt64) Set(s string) error {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return fmt.Errorf("-%s takes a whole number, not %q", f.name, oneLine(s, 40))
	}
	if n < 0 {
		return fmt.Errorf("-%s cannot be negative", f.name)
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
}

func (s runKeysSender) call(method, path string, body []byte) runKeysReply {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, s.base+path, reader)
	if err != nil {
		return runKeysReply{exitCode: exitTransport, code: "transport_error", action: actionRetry, err: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", searchUserAgent+"/"+strings.TrimPrefix(buildVersion(), "v"))
	req.Header.Set("Authorization", "Bearer "+s.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// The same client shape as every other sender of an sr- key: redirects
	// are same-origin bounded, never net/http's follow-anywhere default.
	resp, err := (&http.Client{Timeout: runKeysTimeout, CheckRedirect: auth.SameOriginRedirects, Transport: loginProbeTransport}).Do(req)
	if err != nil {
		return runKeysReply{exitCode: exitTransport, code: "transport_error", action: actionRetry, err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, bodyErr := readBoundedBody(resp.Body, searchMaxBody)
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
			message = errors.New(e.Error)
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
		// 502 reload_failed is the service's own "try again"; every other
		// 5xx is reported.
		out.exitCode, out.action = exitServerErr, actionRetry
		if out.code != "reload_failed" {
			out.action = actionReport
		}
	default:
		out.exitCode, out.action = exitClientErr, actionFixInput
	}
	return out
}

// retryableAction says which actions mean "the same call may work later".
func retryableAction(action string) bool { return action == actionRetry }

func failRunKeys(stdout, stderr io.Writer, machine bool, exitCode int, code, action string, retryAfter *int64, err error) int {
	if machine {
		emitMachine(stdout, runKeysEnvelope{
			machineHeader: newMachineHeader("run-keys", exitCode, code, retryableAction(action), action),
			RetryAfterMS:  retryAfter,
			Error:         clientMessage(err),
		})
		return exitCode
	}
	fmt.Fprintln(stderr, "jevlin run-keys:", err)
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
			errors.New("the flags could not be parsed"))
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
		return failRunKeys(stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	if reply.status != http.StatusCreated {
		remove()
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			fmt.Errorf("the router answered HTTP %d to a mint, not 201", reply.status))
	}

	var answer mintAnswer
	if err := json.Unmarshal(reply.body, &answer); err != nil {
		remove()
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil,
			errors.New("the mint's answer is not JSON"))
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
		return failRunKeys(stdout, stderr, machine, exitServerErr, "invalid_router_response", actionReport, nil, emptyAnswer)
	}
	if writeErr != nil {
		remove()
		// The key exists at the service and its secret is lost, so it is
		// revoked at once. Whether that worked is said either way, with the
		// id, so an operator can finish by hand.
		revoked := "revoked it"
		if reply := sender.call(http.MethodDelete, "/v1/run-keys/"+url.PathEscape(answer.ID), nil); reply.err != nil || reply.status < 200 || reply.status > 299 {
			revoked = "could not revoke it: revoke it by hand with jevlin run-keys revoke " + oneLine(answer.ID, 128)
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
	fmt.Fprintf(stdout, "  JEVLIN_API_KEY=\"$(cat %s)\" jevlin search -as-of %s <query words>\n", *out, oneLine(answer.AsOf, 40))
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
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the table")
	if err := fs.Parse(args); err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("the flags could not be parsed"))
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
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the line")
	if err := fs.Parse(args); err != nil {
		return failRunKeys(stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("the flags could not be parsed"))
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
	if machine {
		okRunKeys(stdout, true, answer)
		return exitOK
	}
	fmt.Fprintf(stdout, "revoked %s\n", oneLine(answer.ID, 128))
	return exitOK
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
	state := "revoked or expired"
	if k.Active {
		state = "active"
	}
	fmt.Fprintf(stdout, "%s  %s\n", oneLine(k.ID, 128), state)
	if k.Label != "" {
		fmt.Fprintf(stdout, "  label        %s\n", oneLine(k.Label, 80))
	}
	fmt.Fprintf(stdout, "  as of        %s\n", oneLine(k.AsOf, 40))
	fmt.Fprintf(stdout, "  expires      %s\n", oneLine(k.ExpiresAt, 40))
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
