package main

// `jevlin fetch --stdin`: the full text of pages a search already found.
//
// A search's merged list gives each page an excerpt; when the excerpt shows
// the page is the right one but not the fact the agent needs, fetch asks
// the router for the page's text, capped and paged. The router serves only
// pages from this tenant's own recent search results (a page outside them
// comes back "not_recent"), at most five a call, so this is not a general
// fetcher, and nothing here tries to make it one.
//
// It is search --stdin's sibling and shares its transport: the stored key,
// the router URL from the config, the deadline, the redirect policy, the
// user agent and the bounded read. The request is strict and validated
// before anything is sent; the answer is one envelope with the machine
// header. A fetch records nothing on this machine.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Stable client codes for a fetch request this client refused to send,
// beside the ones search --stdin shares with it (unknown_field,
// invalid_max_chars and the rest of the reading). All are exit 2 /
// usage_error / fix_input.
const (
	codeMissingPages    = "missing_pages"
	codeInvalidPages    = "invalid_pages"
	codeInvalidSourceID = "invalid_source_id"
	codeInvalidURL      = "invalid_url"
	codeInvalidOffset   = "invalid_offset"
	codeInvalidQuery    = "invalid_query"
)

// The router's codes and statuses fetch answers with its own advice.
const (
	// fetchUnavailableCode is the router's 403 for an account that cannot
	// fetch: not claimed, set to zero retention, or with no credit to bill.
	// The account, not the request, is what is missing, and the router's
	// message says which.
	fetchUnavailableCode = "fetch_unavailable"
	// fetchNotSupportedCode is this client's name for a router without the
	// endpoint: it answers /v1/fetch with 404 or 405.
	fetchNotSupportedCode = "fetch_not_supported"
	// rolloutNotFoundCode is the router's 404 for a managed read's handle.
	rolloutNotFoundCode = "rollout_not_found"
	// fetchDisabledCode is the router's 503 for a deployment with fetch
	// switched off. It is the code that says so, not the status: another 503,
	// the platform pausing, is a retry like any 5xx.
	fetchDisabledCode = "fetch_disabled"
)

// The router's bounds on a fetch request, mirrored so a request it would
// refuse costs no call and its answer names the field.
const (
	fetchPagesMax     = 5
	fetchMaxCharsMin  = 1000
	fetchMaxCharsMax  = 50000
	fetchQueryMaxRune = 500
)

// sourceIDPattern is the router's page id: "s_" and 32 lowercase hex digits.
var sourceIDPattern = regexp.MustCompile(`^s_[0-9a-f]{32}$`)

// fetchPageRef is one page asked for: exactly one of a source_id or a URL.
type fetchPageRef struct {
	sourceID string
	url      string
}

// machineFetchRequest is the v1 request, after validation. The options are
// nil when the caller left them out, so the router's defaults apply.
type machineFetchRequest struct {
	pages    []fetchPageRef
	maxChars *int
	offset   *int
	query    *string
	// asOf is a dated read's cutoff, as the caller wrote it: each page as it
	// was saved at or before then. nil for a live read.
	asOf *string
	// use is what a dated read's pages are for ("training", "evaluation" or
	// "serving"), as the caller wrote it; nil when not given.
	use *string
	// rollout is the read's rollout tag, held to the search's rule by the
	// search's own decoder (rollout.go), exactly as the caller gave it; nil
	// for an untagged read.
	rollout *rolloutTag
	// managed is a managed rollout call's two header values, and nil for
	// every other read.
	managed *managedCall
}

type wireFetchRequest struct {
	Version  *int            `json:"version"`
	Pages    json.RawMessage `json:"pages"`
	MaxChars json.RawMessage `json:"max_chars"`
	Offset   json.RawMessage `json:"offset"`
	Query    json.RawMessage `json:"query"`
	AsOf     json.RawMessage `json:"as_of"`
	Use      json.RawMessage `json:"use"`
	Rollout  json.RawMessage `json:"rollout"`
	// The two headers of a managed call; never part of the body.
	RolloutHandle json.RawMessage `json:"rollout_handle"`
	ToolID        json.RawMessage `json:"tool_id"`
}

type wireFetchPage struct {
	SourceID json.RawMessage `json:"source_id"`
	URL      json.RawMessage `json:"url"`
}

// decodeMachineFetchRequest reads exactly one v1 fetch request from r. It
// is as strict as search's: an unknown field, at the top or in a page, is
// refused, and so is every value outside the router's bounds.
func decodeMachineFetchRequest(r io.Reader) (machineFetchRequest, *inputError) {
	raw, ierr := readExactMachineRequest(r, "fetch", fetchRequestFields)
	if ierr != nil {
		return machineFetchRequest{}, ierr
	}
	if ierr := refuseRepeatedAsOf(raw); ierr != nil {
		return machineFetchRequest{}, ierr
	}
	if ierr := refuseRepeatedRollout(raw); ierr != nil {
		return machineFetchRequest{}, ierr
	}
	var wire wireFetchRequest
	if err := strictDecode(raw, &wire); err != nil {
		return machineFetchRequest{}, inputErrorf(codeUnknownField,
			"the request carries a field this version does not accept")
	}
	if len(wire.Pages) == 0 {
		return machineFetchRequest{}, inputErrorf(codeMissingPages, `the request needs "pages"`)
	}
	pages, ierr := validateFetchPages(wire.Pages)
	if ierr != nil {
		return machineFetchRequest{}, ierr
	}
	req := machineFetchRequest{pages: pages}
	if len(wire.MaxChars) > 0 {
		n, ierr := validateFetchMaxChars(wire.MaxChars)
		if ierr != nil {
			return machineFetchRequest{}, ierr
		}
		req.maxChars = &n
	}
	if len(wire.Offset) > 0 {
		n, ierr := validateFetchOffset(wire.Offset)
		if ierr != nil {
			return machineFetchRequest{}, ierr
		}
		req.offset = &n
	}
	if len(wire.Query) > 0 {
		q, ierr := validateFetchQuery(wire.Query)
		if ierr != nil {
			return machineFetchRequest{}, ierr
		}
		req.query = &q
	}
	if len(wire.AsOf) > 0 {
		asOf, ierr := validateAsOf(wire.AsOf)
		if ierr != nil {
			return machineFetchRequest{}, ierr
		}
		req.asOf = &asOf
	}
	if len(wire.Use) > 0 {
		use, ierr := validateUse(wire.Use, topLevelKeyCount(raw, "use"))
		if ierr != nil {
			return machineFetchRequest{}, ierr
		}
		req.use = &use
	}
	if len(wire.Rollout) > 0 {
		tag, ierr := decodeRolloutTag(wire.Rollout)
		if ierr != nil {
			return machineFetchRequest{}, ierr
		}
		req.rollout = tag
	}
	managed, ierr := decodeManagedCall(raw, wire.RolloutHandle, wire.ToolID)
	if ierr != nil {
		return machineFetchRequest{}, ierr
	}
	if managed != nil {
		if ierr := managedFetchCheck(raw, req); ierr != nil {
			return machineFetchRequest{}, ierr
		}
		n := managedMaxChars
		req.managed, req.maxChars = managed, &n
	}
	return req, nil
}

// strictDecode decodes one JSON value into v, refusing a field v has no
// place for.
func strictDecode(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func validateFetchPages(raw json.RawMessage) ([]fetchPageRef, *inputError) {
	if isJSONNull(raw) {
		return nil, inputErrorf(codeInvalidPages, `"pages" must not be null`)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, inputErrorf(codeInvalidPages, `"pages" must be an array of objects`)
	}
	if len(entries) == 0 || len(entries) > fetchPagesMax {
		return nil, inputErrorf(codeInvalidPages,
			fmt.Sprintf(`"pages" must hold 1 to %d entries`, fetchPagesMax))
	}
	pages := make([]fetchPageRef, 0, len(entries))
	for i, e := range entries {
		var w wireFetchPage
		if t := bytes.TrimSpace(e); len(t) == 0 || t[0] != '{' {
			return nil, inputErrorf(codeInvalidPages, fmt.Sprintf(`"pages" entry %d must be an object`, i))
		}
		if err := strictDecode(e, &w); err != nil {
			return nil, inputErrorf(codeUnknownField,
				fmt.Sprintf(`"pages" entry %d carries a field other than "source_id" or "url"`, i))
		}
		hasID, hasURL := len(w.SourceID) > 0, len(w.URL) > 0
		if hasID == hasURL {
			return nil, inputErrorf(codeInvalidPages,
				fmt.Sprintf(`"pages" entry %d must carry exactly one of "source_id" or "url"`, i))
		}
		if hasID {
			id, ierr := validateSourceID(w.SourceID, i)
			if ierr != nil {
				return nil, ierr
			}
			pages = append(pages, fetchPageRef{sourceID: id})
			continue
		}
		u, ierr := validateFetchURL(w.URL, i)
		if ierr != nil {
			return nil, ierr
		}
		pages = append(pages, fetchPageRef{url: u})
	}
	return pages, nil
}

func validateSourceID(raw json.RawMessage, i int) (string, *inputError) {
	var s string
	if isJSONNull(raw) || json.Unmarshal(raw, &s) != nil || !sourceIDPattern.MatchString(s) {
		return "", inputErrorf(codeInvalidSourceID,
			fmt.Sprintf(`"pages" entry %d: "source_id" must be "s_" followed by 32 lowercase hex digits, as a search returned it`, i))
	}
	return s, nil
}

// validateFetchURL takes an absolute http or https URL with a host. It is
// sent as the caller wrote it: the router matches it against the pages its
// searches returned, and a URL this client rewrote might match none.
func validateFetchURL(raw json.RawMessage, i int) (string, *inputError) {
	bad := inputErrorf(codeInvalidURL,
		fmt.Sprintf(`"pages" entry %d: "url" must be an absolute http or https URL`, i))
	var s string
	if isJSONNull(raw) || json.Unmarshal(raw, &s) != nil {
		return "", bad
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", bad
	}
	return s, nil
}

func validateFetchMaxChars(raw json.RawMessage) (int, *inputError) {
	var n int
	if isJSONNull(raw) || json.Unmarshal(raw, &n) != nil || n < fetchMaxCharsMin || n > fetchMaxCharsMax {
		return 0, inputErrorf(codeInvalidMaxChars,
			fmt.Sprintf(`"max_chars" must be an integer from %d to %d`, fetchMaxCharsMin, fetchMaxCharsMax))
	}
	return n, nil
}

func validateFetchOffset(raw json.RawMessage) (int, *inputError) {
	var n int
	if isJSONNull(raw) || json.Unmarshal(raw, &n) != nil || n < 0 {
		return 0, inputErrorf(codeInvalidOffset, `"offset" must be an integer of 0 or more`)
	}
	return n, nil
}

// validateFetchQuery takes the words the router starts a long page's text
// near. A blank one is refused, as a blank objective is: a caller who wrote
// the key owes a value.
func validateFetchQuery(raw json.RawMessage) (string, *inputError) {
	var s string
	if isJSONNull(raw) || json.Unmarshal(raw, &s) != nil {
		return "", inputErrorf(codeInvalidQuery, `"query" must be a string`)
	}
	if strings.TrimSpace(s) == "" {
		return "", inputErrorf(codeInvalidQuery, `"query" must not be empty`)
	}
	if utf8.RuneCountInString(s) > fetchQueryMaxRune {
		return "", inputErrorf(codeInvalidQuery,
			fmt.Sprintf(`"query" must be at most %d characters`, fetchQueryMaxRune))
	}
	return s, nil
}

// body is what goes to POST /v1/fetch: the request without its version,
// and without any option the caller left out.
func (r machineFetchRequest) body() map[string]any {
	pages := make([]map[string]string, 0, len(r.pages))
	for _, p := range r.pages {
		if p.sourceID != "" {
			pages = append(pages, map[string]string{"source_id": p.sourceID})
		} else {
			pages = append(pages, map[string]string{"url": p.url})
		}
	}
	body := map[string]any{"pages": pages}
	if r.maxChars != nil {
		body["max_chars"] = *r.maxChars
	}
	if r.offset != nil {
		body["offset"] = *r.offset
	}
	if r.query != nil {
		body["query"] = *r.query
	}
	if r.asOf != nil {
		body["as_of"] = *r.asOf
	}
	if r.use != nil {
		body["use"] = *r.use
	}
	if r.rollout != nil {
		body["rollout"] = r.rollout
	}
	return body
}

// ── the router's answer ─────────────────────────────────────────────────

// routerFetchResponse is the router's answer to /v1/fetch, decoded
// permissively like search's (invariant 6). Pages is a pointer so a 2xx
// with no "pages" key, which is no answer to a fetch, is told apart from
// an empty list.
type routerFetchResponse struct {
	RequestID string             `json:"request_id"`
	Pages     *[]routerFetchPage `json:"pages"`
	Usage     *routerFetchUsage  `json:"usage,omitempty"`
	// AsOf is the cutoff a dated read was served at, echoed by the router in
	// UTC to the second; absent on a live read.
	AsOf string `json:"as_of,omitempty"`
}

// routerFetchPage is one page as the router returns it. Status is "ok",
// "failed", "not_recent" (the page is not among this tenant's recent search
// results) or "invalid". The numbers and the flags are pointers, because 0
// and false are answers and absence is another. ContentLength is the length
// of the text that can be paged through; when the upstream cut the page,
// Truncated is true and FullLength is the page's whole length. Reason says
// why a failed page failed: "upstream_failed" (a later try may work) or
// "unrendered" (the page needs a browser; asking again will not help), and
// on a dated read "blocked" (the site does not allow its saved copies to be
// read) or "not_saved_at_as_of" (no copy was saved by the cutoff). Neither of
// those two is an error, and neither changes on a retry. Absent on an ok page.
type routerFetchPage struct {
	SourceID      string  `json:"source_id,omitempty"`
	URL           string  `json:"url,omitempty"`
	Title         string  `json:"title,omitempty"`
	Status        string  `json:"status"`
	Content       *string `json:"content,omitempty"`
	Offset        *int    `json:"offset,omitempty"`
	NextOffset    *int    `json:"next_offset,omitempty"`
	ContentLength *int    `json:"content_length,omitempty"`
	Truncated     *bool   `json:"truncated,omitempty"`
	FullLength    *int    `json:"full_length,omitempty"`
	Reason        string  `json:"reason,omitempty"`
	Provider      string  `json:"provider,omitempty"`
	Cached        *bool   `json:"cached,omitempty"`
	CostMicros    *int64  `json:"cost_micros,omitempty"`
}

type routerFetchUsage struct {
	CostMicros *int64 `json:"cost_micros,omitempty"`
	LatencyMS  *int64 `json:"latency_ms,omitempty"`
}

// machineFetchPage and machineFetchUsage are the router's, field for field,
// converted rather than copied so a field either gains stops the build.
// Content is the page text the caller asked for and is carried as it came:
// JSON makes its control bytes inert, and any other change would be this
// client editing a page.
type machineFetchPage struct {
	SourceID      string  `json:"source_id,omitempty"`
	URL           string  `json:"url,omitempty"`
	Title         string  `json:"title,omitempty"`
	Status        string  `json:"status"`
	Content       *string `json:"content,omitempty"`
	Offset        *int    `json:"offset,omitempty"`
	NextOffset    *int    `json:"next_offset,omitempty"`
	ContentLength *int    `json:"content_length,omitempty"`
	Truncated     *bool   `json:"truncated,omitempty"`
	FullLength    *int    `json:"full_length,omitempty"`
	Reason        string  `json:"reason,omitempty"`
	Provider      string  `json:"provider,omitempty"`
	Cached        *bool   `json:"cached,omitempty"`
	CostMicros    *int64  `json:"cost_micros,omitempty"`
}

type machineFetchUsage struct {
	CostMicros *int64 `json:"cost_micros,omitempty"`
	LatencyMS  *int64 `json:"latency_ms,omitempty"`
}

type machineFetchResult struct {
	RequestID string             `json:"request_id,omitempty"`
	Pages     []machineFetchPage `json:"pages"`
	Usage     *machineFetchUsage `json:"usage,omitempty"`
	// AsOf is the cutoff a dated read was served at, as the router echoed it,
	// and absent on a live read.
	AsOf string `json:"as_of,omitempty"`
}

type fetchEnvelope struct {
	machineHeader
	HTTPStatus   int                 `json:"http_status,omitempty"`
	RequestID    string              `json:"request_id,omitempty"`
	RetryAfterMS *int64              `json:"retry_after_ms,omitempty"`
	Result       *machineFetchResult `json:"result,omitempty"`
	Error        *machineError       `json:"error,omitempty"`
}

// fetchOutcome is one fetch's result, as a value the envelope is built
// from. Fault is search's vocabulary: the transport is the same, and so
// are the ways it fails.
type fetchOutcome struct {
	Fault         searchFault
	Err           error
	HTTPStatus    int
	RouterErr     searchHostError
	HasRouterErr  bool
	RetryAfterMS  int64
	HasRetryAfter bool
	RequestID     string
	Response      routerFetchResponse
	// Limits: as searchOutcome's.
	Limits limitHints
}

// performFetch sends one POST under ctx's deadline. Never retried: a fetch
// is billed per page, and nothing the router says licenses a second one.
func performFetch(ctx context.Context, now func() time.Time, endpoint, key string, body map[string]any, managed *managedCall) fetchOutcome {
	var out fetchOutcome
	var header func(*http.Request)
	if managed != nil {
		header = func(req *http.Request) { managed.setHeaders(req.Header) }
	}
	attempt, err := postRouter(ctx, routerClient(), endpoint, key, body, header)
	if err != nil {
		out.Err = err
		out.Fault = contextFault(ctx, err, faultTransport)
		return out
	}
	out.HTTPStatus = attempt.Status
	if ms, ok := retryAfterMS(attempt.Header, now()); ok {
		out.RetryAfterMS, out.HasRetryAfter = ms, true
	}
	if attempt.BodyErr != nil {
		if f := contextFault(ctx, attempt.BodyErr, faultNone); f != faultNone {
			out.Err, out.Fault = attempt.BodyErr, f
			return out
		}
	}
	if attempt.Status < 200 || attempt.Status > 299 {
		out.Fault = faultRouterStatus
		if attempt.BodyErr == nil {
			if e, ok := decodeSearchHostError(attempt.Raw); ok {
				out.RouterErr, out.HasRouterErr = e, true
			}
		}
		return out
	}
	if attempt.BodyErr != nil {
		out.Err = attempt.BodyErr
		out.Fault = faultInvalidResponse
		if errors.Is(attempt.BodyErr, errBodyOversized) {
			out.Fault = faultOversized
		}
		return out
	}
	if err := singleJSONObject(attempt.Raw); err != nil {
		out.Err, out.Fault = err, faultInvalidResponse
		return out
	}
	if err := json.Unmarshal(attempt.Raw, &out.Response); err != nil {
		out.Err, out.Fault = errBodyNotJSON, faultInvalidResponse
		return out
	}
	if out.Response.Pages == nil {
		out.Err, out.Fault = errors.New("the router's fetch response carries no pages"), faultInvalidResponse
		return out
	}
	// The body's id wins, as it does for a search; the header stands in when
	// the body has none. Nothing here depends on the id, so an answer with
	// neither is still an answer, and simply carries no id.
	out.RequestID = strings.TrimSpace(out.Response.RequestID)
	if out.RequestID == "" {
		out.RequestID = strings.TrimSpace(attempt.Header.Get("X-Request-Id"))
	}
	return out
}

// classifyFetch is search's classification, with the router's answers that
// only a fetch gets read first: an account that cannot fetch, a router with
// no fetch endpoint, and a router with fetch switched off. None is the
// request's fault and none changes on a retry.
func classifyFetch(out fetchOutcome) searchClassification {
	if out.Fault != faultRouterStatus {
		return classifySearch(searchOutcome{Fault: out.Fault})
	}
	switch {
	case out.HTTPStatus == http.StatusForbidden && out.HasRouterErr && out.RouterErr.Code == fetchUnavailableCode:
		// The account cannot fetch: not claimed, zero retention, or no
		// credit, which the router's message says. connect is kept for all
		// three: the account, which the claim workflow is about, is what
		// needs attention, and the closed action set has nothing nearer.
		return searchClassification{exitClientErr, fetchUnavailableCode, false, actionConnect}
	case out.HTTPStatus == http.StatusNotFound && out.HasRouterErr && out.RouterErr.Code == rolloutNotFoundCode:
		// A managed read's handle is unknown: the endpoint is there.
	case out.HTTPStatus == http.StatusNotFound, out.HTTPStatus == http.StatusMethodNotAllowed:
		return searchClassification{exitClientErr, fetchNotSupportedCode, false, actionReport}
	case out.HTTPStatus == http.StatusServiceUnavailable && out.HasRouterErr && out.RouterErr.Code == fetchDisabledCode:
		// This router has fetch switched off, which no retry changes. Exit 3
		// as for fetch_not_supported, the other "this router cannot fetch".
		return searchClassification{exitClientErr, fetchDisabledCode, false, actionReport}
	}
	return classifyRouterStatus(searchOutcome{
		HTTPStatus: out.HTTPStatus, RouterErr: out.RouterErr, HasRouterErr: out.HasRouterErr,
	})
}

func fetchEnvelopeOf(out fetchOutcome) (fetchEnvelope, int) {
	c := classifyFetch(out)
	env := fetchEnvelope{
		machineHeader: newMachineHeader("fetch", c.ExitCode, c.Code, c.Retryable, c.Action),
		HTTPStatus:    out.HTTPStatus,
	}
	if out.HasRetryAfter && (c.Retryable || out.HTTPStatus == http.StatusTooManyRequests) {
		ms := out.RetryAfterMS
		env.RetryAfterMS = &ms
	}
	if out.Fault == faultNone {
		env.RequestID = out.RequestID
		result := &machineFetchResult{RequestID: out.RequestID, Pages: []machineFetchPage{}, AsOf: out.Response.AsOf}
		for _, p := range *out.Response.Pages {
			result.Pages = append(result.Pages, machineFetchPage(p))
		}
		if u := out.Response.Usage; u != nil {
			mu := machineFetchUsage(*u)
			result.Usage = &mu
		}
		env.Result = result
		return env, c.ExitCode
	}
	if out.HasRouterErr {
		env.Error = routerMessage(out.RouterErr.Error)
		if msg, ok := limitMessage(out.HTTPStatus, out.RouterErr.Code, out.RetryAfterMS, out.HasRetryAfter, out.Limits); ok {
			env.Error = &machineError{Message: boundMessage(msg), Source: "client"}
		}
	}
	if env.Error == nil {
		switch c.Code {
		case fetchNotSupportedCode:
			env.Error = clientMessage(errors.New("this router has no fetch endpoint; use the host's own fetch tool"))
		case fetchDisabledCode:
			env.Error = clientMessage(errors.New("this router has fetch switched off; use the host's own fetch tool"))
		default:
			env.Error = clientMessage(out.Err)
		}
	}
	return env, c.ExitCode
}

func failFetch(stdout io.Writer, exitCode int, code, action string, err error) int {
	emitMachine(stdout, fetchEnvelope{
		machineHeader: newMachineHeader("fetch", exitCode, code, false, action),
		Error:         clientMessage(err),
	})
	return exitCode
}

// ── the command ─────────────────────────────────────────────────────────

func cmdFetch(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	return fetchMain(time.Now, args, stdin, stdout, stderr, getenv)
}

// fetchUsage is what fetch -h prints. The flag set below is built only in
// machine mode, where its output is discarded, so it cannot say this itself.
const fetchUsage = `usage: jevlin fetch --stdin [-config file] [-timeout duration]

Reads in full the pages a search returned, for an agent: one version-1 JSON
request on stdin, one JSON envelope on stdout with result.pages, each with
its status, content and next_offset. The router serves only pages from this
account's recent searches, and only to an account that can fetch.

flags:
  --stdin            required: read the request from stdin
  -timeout duration  the deadline for the whole fetch (default 1m0s)
  -config file       the config to read, given at most once (jevlin help
                     config)

the request:
  pages (1 to 5, each a source_id from a search's result, or a url), and
  optionally max_chars (1000 to 50000), offset, query, rollout_handle with
  tool_id, use, as_of and rollout.
  as_of, an RFC 3339 time with a zone, reads each page as it was saved at or
  before then; result.as_of echoes the cutoff. On such a read a page can come
  back failed with reason "blocked" (the site does not allow its saved copies
  to be read) or "not_saved_at_as_of" (no copy was saved by then); neither is
  an error, and the call still answers ok. An empty or non-string as_of is
  refused here; the router refuses one it cannot serve (as_of_not_enabled,
  as_of_invalid, as_of_out_of_range, 429 as_of_rate_limited with
  retry_after_ms), with its own code and message.
  use (training, evaluation or serving) says what a dated read's pages are
  for; it needs as_of, and anything else is refused here as use_invalid.

rollout tags (rollout):
  {"question_id": "...", "group_id": "..." (optional), "rollout_id": "..."},
  the search's tag, held to the search's rule (jevlin help search): one of
  another shape is refused here before anything is sent, never dropped
  (rollout_invalid, fix_input), and the router refuses one with the same
  code. For an account that keeps content, the router keeps each page of a
  tagged read as a step of kind "read" of that rollout, with
  no page content; its cost_micros is what the ledger bills, 0 on your own
  provider key. The tag changes nothing about the pages read.

managed rollouts (rollout_handle and tool_id):
  Reads inside a managed rollout (jevlin help rollouts), both fields or
  neither. rollout_handle is what the create answered, tool_id names this
  operation: 1 to 128 of A-Z, a-z, 0-9, '.', '_', ':' and '-', the same on
  every retry of it. Both go as headers. The request then takes only pages
  with one url, as_of (required), rollout and max_chars 6000; anything else
  is refused here before anything is sent.

exit status: as for jevlin search.

examples:
  echo '{"version":1,"pages":[{"source_id":"s_..."}]}' | jevlin fetch --stdin
  echo '{"version":1,"pages":[{"source_id":"s_..."}],
        "as_of":"2026-03-01T12:00:00Z"}' | jevlin fetch --stdin
`

func fetchMain(now func() time.Time, args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "-help" || args[0] == "--help") {
		fmt.Fprint(stdout, fetchUsage)
		return exitOK
	}
	if !hasBoolFlag(args, "stdin") {
		fmt.Fprintln(stderr, "jevlin fetch: --stdin is required: send one version-1 JSON request on stdin")
		return exitUsage
	}
	return fetchMainIn(signalContext, now, args, stdin, stdout, getenv)
}

// fetchMainIn is fetchMain under the cancellation the caller chooses, as
// searchDeadline describes.
func fetchMainIn(cancelOn func() (context.Context, context.CancelFunc), now func() time.Time, args []string, stdin io.Reader, stdout io.Writer, getenv func(string) string) int {
	// Machine mode only, so everything is in the envelope, as for search
	// --stdin: nothing on stderr for a caller to parse instead.
	fs := newFlagSet("fetch", io.Discard)
	cfgPath := onceStringFlag(fs, "config", "path to TOML config file; given at most once")
	timeout := fs.Duration("timeout", defaultSearchTimeout, "whole-fetch deadline, covering connect, headers and body")
	fs.Bool("stdin", false, "read one version-1 JSON fetch request from stdin and answer with the machine envelope")
	if err := fs.Parse(args); err != nil {
		return failFetch(stdout, exitUsage, codeInvalidFlags, actionFixInput, errors.New("the flags could not be parsed"))
	}
	if len(fs.Args()) > 0 {
		return failFetch(stdout, exitUsage, codeUnexpectedArgument, actionFixInput,
			errors.New("--stdin takes the request from stdin, not from the command line"))
	}
	if *timeout <= 0 {
		return failFetch(stdout, exitUsage, codeInvalidFlags, actionFixInput, errors.New("-timeout must be positive"))
	}
	req, ierr := decodeMachineFetchRequest(stdin)
	if ierr != nil {
		return failFetch(stdout, exitUsage, ierr.Code, actionFixInput, ierr)
	}

	cfg, _, err := loadConfig(*cfgPath, getenv)
	if err != nil {
		return failFetch(stdout, exitTransport, "config_unreadable", actionFixInput, err)
	}
	if cfg.Search.RouterURL == nil {
		return failFetch(stdout, exitTransport, "no_router_configured", actionFixInput,
			errors.New("no router configured ([router] url)"))
	}
	// The stored key goes only to the router it records (resolveAPIKey), and
	// JEVLIN_API_KEY only to the installation's router, as for search and
	// limits. Either refusal is the config's to fix, not a reason to connect.
	key, keySrc, err := resolveAPIKey(getenv, cfg.Search)
	if err == nil && keySrc == keyFromEnv {
		err = envKeyRefusedFor(*cfgPath, cfg, getenv)
	}
	if err != nil {
		if keyRefusedForOrigin(err) {
			return failFetch(stdout, exitUsage, keyOriginCode, actionFixInput, err)
		}
		return failFetch(stdout, exitClientErr, "credential_unreadable", actionConnect, err)
	}
	if key == "" {
		return failFetch(stdout, exitClientErr, string(faultNoCredential), actionConnect,
			errors.New("this installation holds no search credential; run jevlin connect"))
	}

	ctx, cancel := searchDeadline(cancelOn, *timeout)
	defer cancel()
	out := performFetch(ctx, now, strings.TrimRight(cfg.Search.RouterURL.String(), "/")+"/v1/fetch", key, req.body(), req.managed)
	out.Limits = limitHintsFor(cfg, tierNone)
	env, code := fetchEnvelopeOf(out)
	emitMachine(stdout, env)
	return code
}
