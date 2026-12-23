package main

// `jevlin search --stdin`: the stable machine path.
//
// The query arrives as JSON on stdin and never as shell text, which is the
// point of the mode — an agent composing a command line has to escape the
// query correctly every time, and a query is exactly the kind of string
// that contains quotes, backticks, semicolons and newlines. Here it is one
// JSON string, decoded once, forwarded byte-for-byte.
//
// The answer is one envelope. An agent decides what to do next from ok,
// retryable and action, never by reading a message, and never by matching
// on the router's prose.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	machineRequestVersion = 1
	// machineStdinMax bounds the request before any JSON decoding. Read
	// max+1, for the same reason the router's response is: a truncating
	// read would hand the decoder a prefix and call the result a request.
	machineStdinMax = 1 << 20
)

// Stable client codes for a request this client refused to send. All of
// them are exit 2 / usage_error / fix_input: the caller has something to
// correct, and no amount of retrying corrects it.
const (
	codeInputTooLarge        = "input_too_large"
	codeInvalidUTF8          = "invalid_utf8"
	codeInvalidJSON          = "invalid_json"
	codeUnsupportedVersion   = "unsupported_version"
	codeUnknownField         = "unknown_field"
	codeMissingQuery         = "missing_query"
	codeEmptyQuery           = "empty_query"
	codeUnexpectedArgument   = "unexpected_argument"
	codeInvalidFlags         = "invalid_flags"
	codeInvalidRecency       = "invalid_recency"
	codeInvalidDomainFilter  = "invalid_domain_filter"
	codeInvalidMaxResults    = "invalid_max_results"
	codeInvalidView          = "invalid_view"
	codeInvalidProviders     = "invalid_providers"
	codeInvalidObjective     = "invalid_objective"
	codeInvalidSearchQueries = "invalid_search_queries"
	codeInvalidMergedLimit   = "invalid_merged_limit"
	codeInvalidMaxChars      = "invalid_max_chars"
	codeInvalidPageChars     = "invalid_page_chars"
	codeInvalidCache         = "invalid_cache"
	// codeAsOfInvalid and codeAsOfWithRecency are the router's own codes for
	// the two as_of refusals this client makes before sending: an as_of that
	// is not a non-blank string, and one beside recency. One vocabulary for
	// one rule, whichever side refuses it; a local refusal still exits 2.
	codeAsOfInvalid     = "as_of_invalid"
	codeAsOfWithRecency = "as_of_with_recency"
	// codeUndatedInvalid is the router's own code for an undated this
	// client refuses before sending: a value that is not "keep" or "drop",
	// or the field named twice. Same vocabulary either side of the wire.
	codeUndatedInvalid = "undated_invalid"
	// codeUseInvalid is the router's own code for a use outside "training",
	// "evaluation" and "serving" (openapi, SearchRequest.use).
	codeUseInvalid = "use_invalid"
)

// inputError is a local refusal with a stable machine code. It is a type
// rather than a string so the classifier reads the code off the value.
type inputError struct {
	Code string
	Msg  string
}

func (e *inputError) Error() string { return e.Msg }

func inputErrorf(code, msg string) *inputError { return &inputError{Code: code, Msg: msg} }

// machineSearchRequest is the v1 request, after validation. The three
// router options are pointers/slices left nil when the caller's request
// did not carry them, so the body this client sends can tell "absent"
// from "present and empty" the same way the wire request does.
type machineSearchRequest struct {
	query        string
	tier         string
	recency      *string
	domainFilter []string
	maxResults   *int
	providers    []string
	// view is "" (absent, meaning "merged") or the caller's validated
	// choice of "full" or "merged" — never any other string, since
	// validateView refuses anything else before this is ever set.
	view string
	// objective and searchQueries are the query forms: what the caller is
	// trying to find out, in its own words, and up to four reformulations
	// of query. nil when the request did not carry them, so a field the
	// caller left out is left out of the router's body too.
	objective     *string
	searchQueries []string
	// mergedLimit and maxChars size the router's merged view: how many
	// pages, and how many characters of excerpt across them. nil when the
	// request did not carry them, so the router's own defaults apply.
	mergedLimit *int
	maxChars    *int
	// pageChars caps each page's excerpt (the router's page_chars),
	// where maxChars is one budget for the whole list.
	pageChars *int
	// cache is "" (the router's default) or "refresh". A request that says
	// "default" is the same as one that says nothing, and is sent as nothing.
	cache string
	// undated is a dated search's treatment of pages no provider dated:
	// "keep" or "drop", as the service names them. nil when the request did
	// not carry it, so the field is left out of the router's body and the
	// service's own default (keep) applies.
	undated *string
	// use is what a dated search's pages are for, as the caller wrote it.
	use *string
	// asOf is the cutoff of a dated search, as the caller wrote it: the web
	// as it was saved at or before then. nil for a live search, which is
	// every request that leaves the field out.
	asOf *string
	// rollout is the search's rollout tag, exactly as the caller gave it,
	// and nil for an untagged search.
	rollout *rolloutTag
	// managed is a managed rollout call's two header values, and nil for
	// every other search.
	managed *managedCall
}

// wireSearchRequest is the decoded shape. Pointers distinguish an absent
// field from a present empty one, which is the difference between
// missing_query and empty_query. recency, domainFilter and maxResults are
// decoded as raw JSON first so a type mismatch (a number where a string
// was expected, and so on) can be answered with a message naming the
// field, rather than the generic "unknown field" a struct-typed decode
// failure would give no matter which field caused it.
type wireSearchRequest struct {
	Version       *int            `json:"version"`
	Query         *string         `json:"query"`
	Tier          *string         `json:"tier"`
	Recency       json.RawMessage `json:"recency"`
	DomainFilter  json.RawMessage `json:"domain_filter"`
	MaxResults    json.RawMessage `json:"max_results"`
	Providers     json.RawMessage `json:"providers"`
	View          json.RawMessage `json:"view"`
	Objective     json.RawMessage `json:"objective"`
	SearchQueries json.RawMessage `json:"search_queries"`
	MergedLimit   json.RawMessage `json:"merged_limit"`
	MaxChars      json.RawMessage `json:"max_chars"`
	PageChars     json.RawMessage `json:"page_chars"`
	Cache         json.RawMessage `json:"cache"`
	AsOf          json.RawMessage `json:"as_of"`
	Undated       json.RawMessage `json:"undated"`
	Use           json.RawMessage `json:"use"`
	Rollout       json.RawMessage `json:"rollout"`
	RolloutHandle json.RawMessage `json:"rollout_handle"`
	ToolID        json.RawMessage `json:"tool_id"`
}

// decodeMachineSearchRequest reads exactly one v1 request from r.
//
// Strict, unlike the router's response, and deliberately so: this is the
// client's own contract with its caller, not someone else's product API.
// Unknown fields are refused, which is also what keeps a caller from
// supplying trace or lineage — those are local host state, decided here,
// and a request that could set them would let the caller forge the
// trajectory a search is attributed to.
func decodeMachineSearchRequest(r io.Reader) (machineSearchRequest, error) {
	raw, ierr := readExactMachineRequest(r, "search", searchRequestFields)
	if ierr != nil {
		return machineSearchRequest{}, ierr
	}
	if ierr := refuseRepeatedAsOf(raw); ierr != nil {
		return machineSearchRequest{}, ierr
	}
	if ierr := refuseRepeatedUndated(raw); ierr != nil {
		return machineSearchRequest{}, ierr
	}
	if ierr := refuseRepeatedRollout(raw); ierr != nil {
		return machineSearchRequest{}, ierr
	}

	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var wire wireSearchRequest
	if err := dec.Decode(&wire); err != nil {
		return machineSearchRequest{}, inputErrorf(codeUnknownField,
			"the request carries a field this version does not accept")
	}
	if wire.Query == nil {
		return machineSearchRequest{}, inputErrorf(codeMissingQuery, "the request needs a \"query\"")
	}
	// Trimming decides emptiness and nothing else. The query that goes to
	// the router is the caller's bytes, unaltered — leading whitespace,
	// shell metacharacters, combining marks and all.
	if strings.TrimSpace(*wire.Query) == "" {
		return machineSearchRequest{}, inputErrorf(codeEmptyQuery, "the query is empty")
	}
	req := machineSearchRequest{query: *wire.Query}
	if wire.Tier != nil {
		req.tier = *wire.Tier
	}
	if len(wire.Recency) > 0 {
		recency, err := validateRecency(wire.Recency)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.recency = &recency
	}
	if len(wire.DomainFilter) > 0 {
		domainFilter, err := validateDomainFilter(wire.DomainFilter)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.domainFilter = domainFilter
	}
	if len(wire.MaxResults) > 0 {
		maxResults, err := validateMaxResults(wire.MaxResults)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.maxResults = &maxResults
	}
	if len(wire.Providers) > 0 {
		providers, err := validateProviders(wire.Providers)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.providers = providers
	}
	if len(wire.View) > 0 {
		view, err := validateView(wire.View)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.view = view
	}
	if len(wire.Objective) > 0 {
		objective, err := validateObjective(wire.Objective)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.objective = &objective
	}
	if len(wire.SearchQueries) > 0 {
		forms, err := validateSearchQueries(wire.SearchQueries)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.searchQueries = forms
	}
	if len(wire.MergedLimit) > 0 {
		n, err := validateMergedLimit(wire.MergedLimit)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.mergedLimit = &n
	}
	if len(wire.MaxChars) > 0 {
		n, err := validateMaxChars(wire.MaxChars)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.maxChars = &n
	}
	if len(wire.PageChars) > 0 {
		n, err := validatePageChars(wire.PageChars)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.pageChars = &n
	}
	if len(wire.Cache) > 0 {
		cache, err := validateCache(wire.Cache)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.cache = cache
	}
	if len(wire.AsOf) > 0 {
		asOf, err := validateAsOf(wire.AsOf)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.asOf = &asOf
		if req.recency != nil {
			return machineSearchRequest{}, inputErrorf(codeAsOfWithRecency,
				`"as_of" and "recency" do not combine: a dated search returns the web as it was then, with no date window; send one or the other`)
		}
	}
	if len(wire.Use) > 0 {
		use, err := validateUse(wire.Use, topLevelKeyCount(raw, "use"))
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.use = &use
	}
	if len(wire.Undated) > 0 {
		undated, err := validateUndated(wire.Undated)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.undated = &undated
	}
	if len(wire.Rollout) > 0 {
		tag, err := decodeRolloutTag(wire.Rollout)
		if err != nil {
			return machineSearchRequest{}, err
		}
		req.rollout = tag
	}
	managed, ierr := decodeManagedCall(raw, wire.RolloutHandle, wire.ToolID)
	if ierr != nil {
		return machineSearchRequest{}, ierr
	}
	if managed != nil {
		if ierr := managedSearchCheck(raw, req); ierr != nil {
			return machineSearchRequest{}, ierr
		}
		// The body's fixed values, said whether or not the caller said them.
		size := managedMaxResults
		req.managed, req.maxResults = managed, &size
	}
	return req, nil
}

// refuseRepeatedAsOf refuses a request that names as_of more than once at
// its top level. encoding/json keeps the last of two keys, so without this
// a request with two cutoffs would go out with one of them, chosen by
// position: an ambiguous dated search answered as though it were not, which
// the router refuses as as_of_invalid. The keys are read as JSON tokens, so
// a spelling with an escape ("as\u005fof") is the same key, as it is to the
// decoder; a spelling in another case is already unknown_field. raw is one
// JSON object, as readExactMachineRequest has already checked.
func refuseRepeatedAsOf(raw []byte) *inputError {
	if topLevelKeyCount(raw, "as_of") > 1 {
		return inputErrorf(codeAsOfInvalid, `"as_of" is named more than once; send one cutoff`)
	}
	return nil
}

// refuseRepeatedUndated refuses a request that names undated more than once
// at its top level, for the reason refuseRepeatedAsOf gives: the decoder
// keeps the last of two keys, so a request asking for both treatments would
// go out with one of them, chosen by position, and the answer would look
// like an answer to what was asked.
func refuseRepeatedUndated(raw []byte) *inputError {
	if topLevelKeyCount(raw, "undated") > 1 {
		return inputErrorf(codeUndatedInvalid, `"undated" is named more than once; send one treatment`)
	}
	return nil
}

// validateUndated takes a dated search's treatment of pages no provider
// dated. "keep" or "drop", case included, as the service names them: one of
// two values, so a typo is worth refusing here rather than after a round
// trip. Whether the search has a cutoff is NOT checked, for the reason the
// command line's own check gives: a pinned run key carries its own cutoff
// and is opaque here, so the service answers that with
// undated_requires_as_of.
func validateUndated(raw json.RawMessage) (string, *inputError) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeUndatedInvalid,
			`"undated" must be a string, "keep" or "drop"`)
	}
	switch s {
	case "keep", "drop":
		return s, nil
	default:
		return "", inputErrorf(codeUndatedInvalid,
			fmt.Sprintf(`"undated" must be "keep" or "drop", not %q`, oneLine(s, 40)))
	}
}

// topLevelKeyCount is how many times raw, one JSON object, names key at its
// top level, read as JSON tokens; 0 for anything it cannot read, which the
// decoder then refuses on its own.
func topLevelKeyCount(raw []byte, key string) int {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return 0
	}
	seen := 0
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return 0
		}
		if k, _ := t.(string); k == key {
			seen++
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return 0
		}
	}
	return seen
}

// validateAsOf takes a dated search's or a dated read's cutoff. Only its
// shape is held here, a non-blank string: the router owns the rest (RFC 3339
// with a zone, at least a minute old, at most 365 days back) and answers it
// with its own as_of_* code and message, which this client passes on.
// Present asks for a dated answer, so an empty, blank or null value is
// refused, never read as a live one; leaving the field out is a live one.
// The value goes on the wire as the caller wrote it.
func validateAsOf(raw json.RawMessage) (string, *inputError) {
	if isJSONNull(raw) {
		return "", inputErrorf(codeAsOfInvalid,
			`"as_of" must not be null: give an RFC 3339 time with a zone, such as "2026-03-01T12:00:00Z", or leave it out for a live answer`)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeAsOfInvalid,
			`"as_of" must be a string: an RFC 3339 time with a zone, such as "2026-03-01T12:00:00Z"`)
	}
	if strings.TrimSpace(s) == "" {
		return "", inputErrorf(codeAsOfInvalid,
			`"as_of" must not be empty: give an RFC 3339 time with a zone, such as "2026-03-01T12:00:00Z", or leave it out for a live answer`)
	}
	return s, nil
}

// searchRequestFields and fetchRequestFields are every top-level key a v1
// search or fetch request may carry, spelled exactly: the json tags of the
// wire struct each decodes into, so the set and the struct cannot disagree.
var (
	searchRequestFields = wireFieldNames(wireSearchRequest{})
	fetchRequestFields  = wireFieldNames(wireFetchRequest{})
)

// wireFieldNames is the set of json tag names of a wire struct's fields.
func wireFieldNames(v any) map[string]bool {
	rt := reflect.TypeOf(v)
	names := make(map[string]bool, rt.NumField())
	for i := range rt.NumField() {
		names[strings.Split(rt.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	return names
}

// readExactMachineRequest is readMachineRequest for a request whose
// top-level keys must be spelled exactly as allowed has them. encoding/json
// matches a struct's fields without regard to case, and DisallowUnknownFields
// does not change that, so a "QUERY" beside "query" would pass and replace
// it; a request is held to the exact names before it is decoded. decide holds
// its own request to the same rule through decideRequestFields.
func readExactMachineRequest(r io.Reader, command string, allowed map[string]bool) ([]byte, *inputError) {
	// The shared reader reads "version" without regard to case, so a request
	// whose only version key is misspelled would be told its version is
	// unsupported; the copy lets that answer be corrected. It holds no more
	// than the reader's own bound.
	var seen bytes.Buffer
	raw, ierr := readMachineRequest(io.TeeReader(r, &seen), command)
	if ierr != nil {
		if ierr.Code == codeUnsupportedVersion {
			if key, ok := inexactKey(trimUTF8BOM(seen.Bytes()), map[string]bool{"version": true}, true); ok {
				return nil, unknownFieldNamed(key)
			}
		}
		return nil, ierr
	}
	if key, ok := inexactKey(raw, allowed, false); ok {
		return nil, unknownFieldNamed(key)
	}
	return raw, nil
}

// inexactKey returns the first top-level key of raw, in sorted order, that
// allowed does not have spelled exactly. With onlyFolded, only a key that
// differs from an allowed one by case counts: the version answer is
// corrected for a misspelled "version" alone, and a future version is told
// its version is unsupported, not lectured about its new fields.
func inexactKey(raw []byte, allowed map[string]bool, onlyFolded bool) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return "", false
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if allowed[k] {
			continue
		}
		if !onlyFolded {
			return k, true
		}
		for name := range allowed {
			if strings.EqualFold(k, name) {
				return k, true
			}
		}
	}
	return "", false
}

// unknownFieldNamed is unknown_field naming the key, quoted and cut to a
// bound: the key is the caller's text, and the envelope is what a model reads.
func unknownFieldNamed(key string) *inputError {
	const max = 64
	if utf8.RuneCountInString(key) > max {
		key = string([]rune(key)[:max]) + "…"
	}
	return inputErrorf(codeUnknownField, fmt.Sprintf(
		"the request carries %q, a field this version does not accept; field names are spelled exactly", key))
}

// readMachineRequest reads one version-1 request object from r, for the
// machine command named: bounded, valid UTF-8, exactly one JSON object, and
// "version": 1. What the object may carry is the command's own to decide.
func readMachineRequest(r io.Reader, command string) ([]byte, *inputError) {
	raw, err := io.ReadAll(io.LimitReader(r, machineStdinMax+1))
	if err != nil {
		return nil, inputErrorf(codeInvalidJSON, "the request could not be read from stdin")
	}
	if int64(len(raw)) > machineStdinMax {
		// Oversized input is a usage error, not a partially parsed request.
		return nil, inputErrorf(codeInputTooLarge,
			"the request is larger than the 1 MiB limit")
	}
	if !utf8.Valid(raw) {
		return nil, inputErrorf(codeInvalidUTF8, "the request is not valid UTF-8")
	}
	raw = trimUTF8BOM(raw)
	if err := singleJSONObject(raw); err != nil {
		return nil, inputErrorf(codeInvalidJSON,
			"the request must be exactly one JSON object with nothing after it")
	}

	// The version is read with a permissive decode first, so a future
	// version is told its version is unsupported rather than being
	// lectured about the new fields that came with it.
	var probe struct {
		Version *int `json:"version"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil || probe.Version == nil {
		return nil, inputErrorf(codeUnsupportedVersion,
			"the request needs \"version\": 1")
	}
	if *probe.Version != machineRequestVersion {
		return nil, inputErrorf(codeUnsupportedVersion,
			"this client speaks "+command+" request version 1")
	}
	return raw, nil
}

// isJSONNull reports whether raw is the literal JSON null, distinct from
// an absent field (wire.Recency etc. is empty, not "null", when the
// caller never wrote the key at all) and distinct from a present zero
// value. Checked explicitly, ahead of every option's own unmarshal: for a
// pointer-shaped field like recency and max_results, json.Unmarshal of
// null into the destination happens to leave it at its Go zero value with
// no error, which coincidentally fails the bounds check below and gets
// refused anyway — but "domain_filter" unmarshals null into a nil slice
// exactly as it would for an absent field, so relying on the coincidence
// would silently treat a caller's explicit null as "say nothing". A
// caller who writes the key with a null value has said something, even
// if that something is "I don't know" — never the same as not asking.
func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// validRecencyWords is the router's own closed vocabulary for "recency",
// mirrored here so a bad value costs the caller no router call.
var validRecencyWords = map[string]bool{"day": true, "week": true, "month": true, "year": true}

func validateRecency(raw json.RawMessage) (string, *inputError) {
	if isJSONNull(raw) {
		return "", inputErrorf(codeInvalidRecency, `"recency" must not be null`)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeInvalidRecency, `"recency" must be a string`)
	}
	if !validRecencyWords[s] {
		return "", inputErrorf(codeInvalidRecency, `"recency" must be one of "day", "week", "month", "year"`)
	}
	return s, nil
}

// validateCache mirrors the router's closed vocabulary for "cache", so a bad
// value costs the caller no router call. "default" is what omitting the field
// means, so it is returned as "" and never goes on the wire; "refresh" skips
// the router's response-cache read and runs the search live.
func validateCache(raw json.RawMessage) (string, *inputError) {
	if isJSONNull(raw) {
		return "", inputErrorf(codeInvalidCache, `"cache" must not be null`)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeInvalidCache, `"cache" must be a string`)
	}
	switch s {
	case "default":
		return "", nil
	case "refresh":
		return s, nil
	}
	return "", inputErrorf(codeInvalidCache, `"cache" must be omitted, "default" or "refresh"`)
}

// domainFilterMax is the router's own cap on the "domain_filter" array,
// mirrored here so an oversized list costs the caller no router call.
const domainFilterMax = 16

// providersMax matches domainFilterMax: the router's own skill file names
// about fifteen arms, and a list longer than every arm that exists is a
// caller mistake, not a fan-out.
const providersMax = 16

// validateProviders mirrors validateDomainFilter's shape rules: an
// explicit null or [] is refused rather than guessed at, and each entry
// must look like a provider name — the code-like charset the router's own
// arm names use (exa, parallel-search, pplx-agent), never whitespace or a
// control character. An unknown name is deliberately NOT refused here:
// the router owns its provider list, and a name this build predates must
// reach it rather than be vetoed by a stale local copy.
func validateProviders(raw json.RawMessage) ([]string, *inputError) {
	if isJSONNull(raw) {
		return nil, inputErrorf(codeInvalidProviders, `"providers" must not be null`)
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return nil, inputErrorf(codeInvalidProviders, `"providers" must be an array of strings`)
	}
	if len(names) == 0 {
		return nil, inputErrorf(codeInvalidProviders, `"providers" must not be empty`)
	}
	if len(names) > providersMax {
		return nil, inputErrorf(codeInvalidProviders,
			fmt.Sprintf(`"providers" accepts at most %d names`, providersMax))
	}
	for _, n := range names {
		if _, ok := machineCodeLike(n); !ok {
			return nil, inputErrorf(codeInvalidProviders,
				fmt.Sprintf(`"providers" entry %q must be a provider name: letters, digits, '.', '_' or '-'`, n))
		}
	}
	return names, nil
}

// queryFormMaxBytes is the router's bound on objective and on each
// search_queries entry, the same as its bound on query; searchQueriesMax is
// its bound on how many reformulations one request may carry. Both are
// checked here, before the router is called, so a request the router
// would refuse with invalid_request costs nothing and its answer names the
// field.
const (
	queryFormMaxBytes = 4096
	searchQueriesMax  = 4
)

// validateObjective takes the caller's goal as a string of its own. An
// explicit null or a blank string is refused, as an empty view is: a
// caller who wrote the key owes a value, and forwarding nothing in its
// place would be this client deciding what the caller meant.
func validateObjective(raw json.RawMessage) (string, *inputError) {
	if isJSONNull(raw) {
		return "", inputErrorf(codeInvalidObjective, `"objective" must not be null`)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeInvalidObjective, `"objective" must be a string`)
	}
	if strings.TrimSpace(s) == "" {
		return "", inputErrorf(codeInvalidObjective, `"objective" must not be empty`)
	}
	if len(s) > queryFormMaxBytes {
		return "", inputErrorf(codeInvalidObjective,
			fmt.Sprintf(`"objective" must be at most %d bytes`, queryFormMaxBytes))
	}
	return s, nil
}

// validateSearchQueries mirrors validateDomainFilter's shape rules: an
// explicit null or [] is refused rather than guessed at, and so is a list
// longer than the router accepts. Each entry is a query of its own, held to
// query's rules: not blank, at most 4096 bytes, and forwarded as the
// caller's bytes. A repeat of query or of another entry is not refused
// here: the router drops it, and that rule is the router's to keep.
func validateSearchQueries(raw json.RawMessage) ([]string, *inputError) {
	if isJSONNull(raw) {
		return nil, inputErrorf(codeInvalidSearchQueries, `"search_queries" must not be null`)
	}
	var forms []string
	if err := json.Unmarshal(raw, &forms); err != nil {
		return nil, inputErrorf(codeInvalidSearchQueries, `"search_queries" must be an array of strings`)
	}
	if len(forms) == 0 {
		return nil, inputErrorf(codeInvalidSearchQueries, `"search_queries" must not be empty`)
	}
	if len(forms) > searchQueriesMax {
		return nil, inputErrorf(codeInvalidSearchQueries,
			fmt.Sprintf(`"search_queries" accepts at most %d entries`, searchQueriesMax))
	}
	for i, f := range forms {
		if strings.TrimSpace(f) == "" {
			return nil, inputErrorf(codeInvalidSearchQueries,
				fmt.Sprintf(`"search_queries" entry %d is empty`, i))
		}
		if len(f) > queryFormMaxBytes {
			return nil, inputErrorf(codeInvalidSearchQueries,
				fmt.Sprintf(`"search_queries" entry %d must be at most %d bytes`, i, queryFormMaxBytes))
		}
	}
	return forms, nil
}

func validateDomainFilter(raw json.RawMessage) ([]string, *inputError) {
	if isJSONNull(raw) {
		return nil, inputErrorf(codeInvalidDomainFilter, `"domain_filter" must not be null`)
	}
	var hosts []string
	if err := json.Unmarshal(raw, &hosts); err != nil {
		return nil, inputErrorf(codeInvalidDomainFilter, `"domain_filter" must be an array of strings`)
	}
	// An explicit [] is a caller sending a filter that excludes every
	// hostname, which is not a request this client can send meaningfully
	// — the router does not document what an empty domain_filter does,
	// and silently forwarding it is far more likely to be a caller
	// mistake than a deliberate "no domains" request. Refused the same
	// way a bad entry is, rather than passed through as "no filter."
	if len(hosts) == 0 {
		return nil, inputErrorf(codeInvalidDomainFilter, `"domain_filter" must not be empty`)
	}
	if len(hosts) > domainFilterMax {
		return nil, inputErrorf(codeInvalidDomainFilter,
			fmt.Sprintf(`"domain_filter" accepts at most %d hostnames`, domainFilterMax))
	}
	for _, h := range hosts {
		if !bareHostname(h) {
			return nil, inputErrorf(codeInvalidDomainFilter,
				fmt.Sprintf(`"domain_filter" entry %q must be a bare hostname: no scheme, path, port or whitespace`, h))
		}
	}
	return hosts, nil
}

// bareHostname is deliberately strict rather than a URL parse: a scheme
// or a path both put a "/" in the string, and a port puts a ":" in it, so
// refusing both catches every shape the router's own rule names without
// needing to parse the entry as a URL first (which would accept things a
// bare hostname is not, such as a scheme-relative "//host").
func bareHostname(h string) bool {
	if h == "" {
		return false
	}
	if strings.ContainsAny(h, ":/") {
		return false
	}
	for _, r := range h {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func validateMaxResults(raw json.RawMessage) (int, *inputError) {
	if isJSONNull(raw) {
		return 0, inputErrorf(codeInvalidMaxResults, `"max_results" must not be null`)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, inputErrorf(codeInvalidMaxResults, `"max_results" must be an integer`)
	}
	if n < 1 || n > 25 {
		return 0, inputErrorf(codeInvalidMaxResults, `"max_results" must be between 1 and 25`)
	}
	return n, nil
}

// mergedLimitMax is the router's bound on merged_limit, mirrored here so a
// value it would refuse costs the caller no router call. The router's own
// default is 12 pages (24 on max, and more when search_queries are sent).
const mergedLimitMax = 50

// validateMergedLimit takes the merged view's window: an integer from 1 to
// 50, as the router accepts it.
func validateMergedLimit(raw json.RawMessage) (int, *inputError) {
	if isJSONNull(raw) {
		return 0, inputErrorf(codeInvalidMergedLimit, `"merged_limit" must not be null`)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, inputErrorf(codeInvalidMergedLimit, `"merged_limit" must be an integer`)
	}
	if n < 1 || n > mergedLimitMax {
		return 0, inputErrorf(codeInvalidMergedLimit,
			fmt.Sprintf(`"merged_limit" must be between 1 and %d`, mergedLimitMax))
	}
	return n, nil
}

// The router's bounds on page_chars, mirrored here so a value it would
// refuse costs no request.
const (
	pageCharsMin = 200
	pageCharsMax = 4000
)

// validatePageChars takes the per-page excerpt cap: an integer from 200 to
// 4000.
func validatePageChars(raw json.RawMessage) (int, *inputError) {
	if string(raw) == "null" {
		return 0, inputErrorf(codeInvalidPageChars, `"page_chars" must not be null`)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, inputErrorf(codeInvalidPageChars, `"page_chars" must be an integer`)
	}
	if n < pageCharsMin || n > pageCharsMax {
		return 0, inputErrorf(codeInvalidPageChars,
			fmt.Sprintf(`"page_chars" must be between %d and %d`, pageCharsMin, pageCharsMax))
	}
	return n, nil
}

// validateMaxChars takes the merged view's total excerpt budget, a positive
// integer. The router sets no upper bound and neither does this client: a
// budget larger than the pages' text cuts nothing.
func validateMaxChars(raw json.RawMessage) (int, *inputError) {
	if isJSONNull(raw) {
		return 0, inputErrorf(codeInvalidMaxChars, `"max_chars" must not be null`)
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, inputErrorf(codeInvalidMaxChars, `"max_chars" must be an integer`)
	}
	if n < 1 {
		return 0, inputErrorf(codeInvalidMaxChars, `"max_chars" must be a positive integer`)
	}
	return n, nil
}

// validateView refuses anything but the two shapes this client renders.
// An absent "view" never reaches here — wire.View is empty and
// decodeMachineSearchRequest leaves req.view at its zero value, which
// means "merged" everywhere it is read: only an explicit "full" asks for
// the candidates. Decoded as raw JSON first, like
// recency, domain_filter and max_results: a plain *string field would let
// an explicit "view": null decode to the same nil the field has when the
// caller never wrote the key at all, silently treating a stated null as
// absent instead of refusing it — the same gap already closed for
// domain_filter. An explicit "" is not "full" either: a caller who wrote
// the key owes a real value, the same as any other option here.
func validateView(raw json.RawMessage) (string, *inputError) {
	if isJSONNull(raw) {
		return "", inputErrorf(codeInvalidView, `"view" must not be null`)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeInvalidView, `"view" must be a string`)
	}
	switch s {
	case "full", "merged":
		return s, nil
	default:
		return "", inputErrorf(codeInvalidView, `"view" must be "full" or "merged"`)
	}
}

// ── the envelope ────────────────────────────────────────────────────────

type searchEnvelope struct {
	machineHeader
	HTTPStatus   int            `json:"http_status,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	RetryAfterMS *int64         `json:"retry_after_ms,omitempty"`
	Result       *machineResult `json:"result,omitempty"`
	Error        *machineError  `json:"error,omitempty"`
}

// machineResult is the client-owned view of a search: the fields this
// client understands, not a passthrough of whatever the router sent. The
// raw router JSON stays available on the human -format json path for
// callers that deliberately want it.
//
// The query is not echoed. The caller sent it; repeating it back costs
// bytes and puts the one piece of model-influenceable text in this
// envelope somewhere it serves no purpose.
type machineResult struct {
	RequestID string `json:"request_id"`
	Chosen    int    `json:"chosen"`
	SessionID string `json:"session_id,omitempty"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	// Decision and Usage are nil, and so absent from the envelope, exactly
	// when the router's own response omitted them — never a zeroed struct
	// standing in for "the router didn't say."
	Decision *machineDecision `json:"decision,omitempty"`
	Usage    *machineUsage    `json:"usage,omitempty"`
	// Indexes is the router's indexes.by_provider, in its order: each arm's
	// status, and for one that answered its result count and latency. It is
	// how a caller tells "nothing exists" from "an index failed": a status
	// other than "ok" means that arm's pages are missing from merged. Absent
	// exactly when the router sent no indexes block, like Decision and Usage.
	Indexes *[]machineIndex `json:"indexes,omitempty"`
	// Merged is present in every view: it is what an agent reads first,
	// and with no view asked for it is nearly all the envelope carries. It is the router's merged view, in the router's order
	// and cut to the router's window: one merge, the router's, which every
	// deployed router has returned since before v0.1.0. This client used to
	// run a second one of its own over the candidates, and every benchmark
	// that included it was measuring a merge nobody maintained.
	Merged []machineMergedPage `json:"merged"`
	// Coverage, MergedLimit, MergedTotal and ExcerptsTrimmed are the
	// router's account of its merged view, carried when the router sent
	// them (Jevlin-core #55 adds them) and absent when it did not: the
	// window it applied, how many pages there were before it, and whether
	// its character budget cut an excerpt.
	Coverage        *machineCoverage `json:"coverage,omitempty"`
	MergedLimit     *int             `json:"merged_limit,omitempty"`
	MergedTotal     *int             `json:"merged_total,omitempty"`
	ExcerptsTrimmed bool             `json:"excerpts_trimmed,omitempty"`
	// FormsDropped says the search ran without the caller's objective and
	// search_queries: the router refused the request as malformed_json
	// while it carried them — because it predates them, or because the
	// body was more than it reads — and the one retry left them out. Not
	// a failure: the search ran, on query alone.
	FormsDropped bool `json:"forms_dropped,omitempty"`
	// FiltersApplied is the router's filters_applied, field for field, in
	// every view, and absent exactly when the router sent none. Present, it
	// says the router held every page to the request's recency and
	// domain_filter; absent on a request that carried one, the router is
	// older than that and the pages are unfiltered.
	FiltersApplied *machineFiltersApplied `json:"filters_applied,omitempty"`
	// AsOf is the cutoff a dated search was served at, as the router echoed
	// it (in UTC, to the second), and absent on a live search: present, every
	// page is the web as it was saved at or before then.
	AsOf string `json:"as_of,omitempty"`
	// Candidates is carried only for "view":"full". Every page in merged
	// already holds the text the candidates' citations repeat, and the
	// providers' own answer texts are what a caller asks "full" for. A
	// pointer so the default and "merged" omit the key entirely (a nil
	// pointer with omitempty) while "full" always carries it, even on the
	// (real-router-never-sends-this) edge case of zero candidates: a
	// non-nil pointer to an empty slice is not "empty" to encoding/json,
	// only a nil pointer is.
	Candidates *[]machineCandidate `json:"candidates,omitempty"`
}

// machineMergedPage is one page of the router's merged view, mapped field
// for field. The six fields this envelope has always carried keep their
// names and types; the rest are the router's own evidence for the page,
// present when the router sent them.
type machineMergedPage struct {
	URL string `json:"url"`
	// ResultID is the router's name for the page in the result stored under
	// request_id, so a later call can refer to the page without its URL.
	ResultID string `json:"result_id,omitempty"`
	// SourceID is the router's name for the page across searches, "s_" and
	// 32 hex digits, present when the router sent one: the same page found
	// twice carries the same id, and fetch --stdin takes it.
	SourceID string `json:"source_id,omitempty"`
	// CanonicalURL is the key the router merged the page under, carried in
	// the full view only. It is informational: cite URL, which is a
	// spelling a provider returned, and on almost every page the two are
	// the same string.
	CanonicalURL string `json:"canonical_url,omitempty"`
	Title        string `json:"title,omitempty"`
	// Published is the page's date as a provider gave it, RFC 3339, absent
	// when none did. Carried as the router's string, never parsed: the
	// caller compares it with the question's time, and a reformatted date
	// would be this client's claim rather than the provider's.
	Published string `json:"published,omitempty"`
	// DateEvidence is a dated search's statement about this page:
	// published_before, same_day or undated. Absent on a live search.
	DateEvidence string `json:"date_evidence,omitempty"`
	// Snippet is the router's excerpt: since Jevlin-core #55 every
	// provider's text for the page, joined; before it, the longest one.
	Snippet string `json:"snippet,omitempty"`
	// Excerpts is the texts Snippet joins, one per provider, carried in the
	// full view only: in the default view it would repeat Snippet whole.
	Excerpts []string `json:"excerpts,omitempty"`
	// FoundBy is the providers that listed the page, each once, in the
	// order the router lists them.
	FoundBy []string `json:"found_by"`
	// FoundIn is where those providers cited the page in the result the
	// router stores under request_id: one entry per FoundBy provider, in
	// the same order. It is what keeps a merged-only envelope joinable.
	// With "view":"merged" the candidates list is omitted, so
	// without these positions nothing maps a page back into the stored
	// result's candidates.
	FoundIn []machineMergedPosition `json:"found_in"`
	// BestRank is 0-based, as it always was here; the router's is 1-based.
	BestRank int `json:"best_rank"`
	// Votes, Groups, Exclusive and MatchedTerms are the router's
	// corroboration for the page (Jevlin-core #55): distinct (index group,
	// query form) pairs that listed it, distinct index groups, whether
	// exactly one group did, and the query's identifiers found in it.
	Votes        int      `json:"votes,omitempty"`
	Groups       int      `json:"groups,omitempty"`
	Exclusive    bool     `json:"exclusive,omitempty"`
	MatchedTerms []string `json:"matched_terms,omitempty"`
}

// machineMergedPosition is one (candidate, citation) position in the
// router's own result: the candidate's index in result.candidates —
// every candidate, not only the "ok" ones the merge reads — and the
// citation's index within that candidate's list.
type machineMergedPosition struct {
	Candidate int `json:"candidate"`
	Citation  int `json:"citation"`
}

// machineCoverage is the router's account of its whole merge, not only
// the window (Jevlin-core #55): how many pages, how many only one index
// group returned and how many two or more did, pages per group, and —
// when search_queries were sent — pages per query form, index 0 being the
// query itself, and how many only a reformulation found.
type machineCoverage struct {
	Pages             int            `json:"pages"`
	Exclusive         int            `json:"exclusive"`
	Corroborated      int            `json:"corroborated"`
	Groups            int            `json:"groups"`
	ByGroup           map[string]int `json:"by_group,omitempty"`
	ExclusiveByGroup  map[string]int `json:"exclusive_by_group,omitempty"`
	ByForm            []int          `json:"by_form,omitempty"`
	ReformulationOnly int            `json:"reformulation_only,omitempty"`
}

// machineDecision is the router's decision block, carried through: which
// tier ran, which providers it dispatched, and which it dropped for cost.
type machineDecision struct {
	Tier      string   `json:"tier,omitempty"`
	Providers []string `json:"providers,omitempty"`
	Trimmed   []string `json:"trimmed,omitempty"`
	// Build is the router build that answered, when the router said.
	Build *machineBuild `json:"build,omitempty"`
}

// machineBuild is routerBuild's fields, converted rather than copied.
type machineBuild struct {
	Version    string `json:"version,omitempty"`
	ConfigHash string `json:"config_hash,omitempty"`
}

// machineFiltersApplied and its two entries are the router's, field for
// field, converted rather than copied so a field either side gains stops
// the build until the other has it.
type machineFiltersApplied struct {
	Recency      *machineRecencyFilter `json:"recency,omitempty"`
	DomainFilter *machineDomainFilter  `json:"domain_filter,omitempty"`
	AsOf         *machineAsOfFilter    `json:"as_of,omitempty"`
}

// machineAsOfFilter is a dated search's account: the cutoff, and how many
// results the router removed for a publication day after it. Every index a
// dated search asks is sent the cutoff, so there is no sent_to or not_sent.
type machineAsOfFilter struct {
	Cutoff  string `json:"cutoff,omitempty"`
	Dropped *int   `json:"dropped,omitempty"`
}

type machineRecencyFilter struct {
	Requested      string    `json:"requested,omitempty"`
	PublishedAfter string    `json:"published_after,omitempty"`
	SentTo         *[]string `json:"sent_to,omitempty"`
	NotSent        *[]string `json:"not_sent,omitempty"`
	Dropped        *int      `json:"dropped,omitempty"`
}

type machineDomainFilter struct {
	Requested []string  `json:"requested,omitempty"`
	SentTo    *[]string `json:"sent_to,omitempty"`
	NotSent   *[]string `json:"not_sent,omitempty"`
	Dropped   *int      `json:"dropped,omitempty"`
}

// filtersAppliedOf maps the router's filters_applied, nil for nil.
func filtersAppliedOf(f *routerFiltersApplied) *machineFiltersApplied {
	if f == nil {
		return nil
	}
	out := &machineFiltersApplied{}
	if f.Recency != nil {
		r := machineRecencyFilter(*f.Recency)
		out.Recency = &r
	}
	if f.DomainFilter != nil {
		d := machineDomainFilter(*f.DomainFilter)
		out.DomainFilter = &d
	}
	if f.AsOf != nil {
		a := machineAsOfFilter(*f.AsOf)
		out.AsOf = &a
	}
	return out
}

// machineUsage is the router's cost and cache ledger for the whole
// search. The maintainer's call, 2026-09-18: a participant should see
// what a search costs the network even though it is free to them.
type machineUsage struct {
	CostMicros int64 `json:"cost_micros,omitempty"`
	CacheHit   bool  `json:"cache_hit,omitempty"`
	// CacheRefresh, present only when true as CacheHit is, says the search
	// ran live because the request asked for it (cache "refresh"), and that
	// the router wrote the fresh result back for the next caller.
	CacheRefresh bool  `json:"cache_refresh,omitempty"`
	Pending      int   `json:"pending,omitempty"`
	LatencyMS    int64 `json:"latency_ms,omitempty"`
	// DeadlineHit, present only when true as CacheHit is, says the router
	// answered at its deadline with arms still out: the search was cut
	// short, and an empty or thin merged list is not evidence of absence.
	DeadlineHit bool `json:"deadline_hit,omitempty"`
}

// machineIndex is one arm's line in result.indexes. Results and LatencyMS
// are absent, not zero, when the router did not send them, which it does
// for an arm that did not answer; an arm that answered with nothing says
// "results": 0.
type machineIndex struct {
	Provider  string `json:"provider"`
	Status    string `json:"status"`
	Results   *int   `json:"results,omitempty"`
	LatencyMS *int64 `json:"latency_ms,omitempty"`
}

type machineCandidate struct {
	Provider  string            `json:"provider,omitempty"`
	Kind      string            `json:"kind,omitempty"`
	Status    string            `json:"status,omitempty"`
	Chosen    bool              `json:"chosen"`
	Answer    string            `json:"answer,omitempty"`
	Error     string            `json:"error,omitempty"`
	Citations []machineCitation `json:"citations,omitempty"`
	// CostMicros and LatencyMS are per-candidate, unlike the search-wide
	// Usage above: each arm has its own cost and its own clock. LatencyMS
	// is the candidate's total latency (latency.total_ms on the wire),
	// not its time to first byte.
	CostMicros int64 `json:"cost_micros,omitempty"`
	LatencyMS  int64 `json:"latency_ms,omitempty"`
}

type machineCitation struct {
	URL     string `json:"url,omitempty"`
	Title   string `json:"title,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	// DateEvidence and Published are copied as the router sent them.
	// DateEvidence (published_before, same_day or undated) comes from a
	// dated search only and is absent on a live one; it is computed from
	// the earliest date any index gave the page, which is the merged
	// entry's Published, not this one's.
	//
	// Published is this listing's own date, the date the index that listed
	// it gave, and the router sends it on live searches too where it has
	// one. So a live full-view envelope can carry published on a citation,
	// which it did not before this field existed.
	DateEvidence string `json:"date_evidence,omitempty"`
	Published    string `json:"published,omitempty"`
}

// machineResultOf is data, not presentation. Answers and snippets are
// carried as the router sent them: JSON already makes control bytes
// syntactically inert, and rewriting a provider's answer to make it
// prettier would corrupt the thing the caller asked for. The terminal
// sanitizing belongs to the human renderer, where a control byte would
// actually do something.
//
// view is the caller's: only "full" carries the candidates and each page's
// excerpts and canonical_url; "merged" and an absent view leave them out.
func machineResultOf(s routerSuccess, view string) *machineResult {
	r := s.Response
	full := view == "full"
	out := &machineResult{
		RequestID:       s.RequestID,
		Chosen:          r.Chosen,
		Merged:          mergedOf(r, full),
		MergedLimit:     r.MergedLimit,
		MergedTotal:     r.MergedTotal,
		ExcerptsTrimmed: r.ExcerptsTrimmed,
	}
	if r.Coverage != nil {
		cov := machineCoverage(*r.Coverage)
		out.Coverage = &cov
	}
	if r.Session != nil {
		out.SessionID = r.Session.ID
	}
	if r.Usage != nil {
		out.LatencyMS = r.Usage.LatencyMS
		out.Usage = &machineUsage{
			CostMicros:   r.Usage.CostMicros,
			CacheHit:     r.Usage.CacheHit,
			CacheRefresh: r.Usage.CacheRefresh,
			Pending:      r.Usage.Pending,
			LatencyMS:    r.Usage.LatencyMS,
			DeadlineHit:  r.Usage.DeadlineHit,
		}
	}
	if r.Indexes != nil {
		indexes := make([]machineIndex, 0, len(r.Indexes.ByProvider))
		for _, ix := range r.Indexes.ByProvider {
			indexes = append(indexes, machineIndex(ix))
		}
		out.Indexes = &indexes
	}
	if r.Decision != nil {
		out.Decision = &machineDecision{
			Tier:      r.Decision.Tier,
			Providers: r.Decision.Providers,
			Trimmed:   r.Decision.Trimmed,
		}
		if r.Decision.Build != nil {
			b := machineBuild(*r.Decision.Build)
			out.Decision.Build = &b
		}
	}
	out.FiltersApplied = filtersAppliedOf(r.FiltersApplied)
	out.AsOf = r.AsOf
	if !full {
		return out
	}
	candidates := make([]machineCandidate, 0, len(r.Candidates))
	for i, c := range r.Candidates {
		mc := machineCandidate{
			Provider:   c.Provider,
			Kind:       c.Kind,
			Status:     c.Status,
			Chosen:     i == r.Chosen,
			Answer:     c.Answer,
			Error:      c.Error,
			CostMicros: c.CostMicros,
		}
		if c.Latency != nil {
			mc.LatencyMS = c.Latency.TotalMS
		}
		for _, cit := range c.Citations {
			// Field by field, and on purpose not rank and form: they are the
			// router's keys for a citation, which mergedOf reads to find
			// found_in's positions, and the envelope's position is the
			// index in this list. TestTheRouterCitationsFieldsAreDecided
			// pins routerCitation's fields, so one the router grows stops
			// the build's tests until someone decides whether the machine
			// contract carries it.
			mc.Citations = append(mc.Citations, machineCitation{
				URL: cit.URL, Title: cit.Title, Snippet: cit.Snippet,
				DateEvidence: cit.DateEvidence, Published: cit.Published,
			})
		}
		candidates = append(candidates, mc)
	}
	out.Candidates = &candidates
	return out
}

// mergedOf maps the router's merged view into the envelope's, in the
// router's order, with no re-sorting and no re-deduplication: the order and
// the page identity are the router's contract, and a second opinion here
// is what this replaced. Each page's excerpts and canonical_url are kept
// only when full is set; the rest of the page is the same in every view.
//
// A 200 to a search that asked for the merged view and has no "merged" key
// is the router breaking that contract. It maps to an empty list, never to
// a failure: the search ran, and its candidates are intact. Nothing is
// said on stderr: machine mode writes none, because the host that runs the
// search hands its stderr to the model as well, and the envelope is the
// answer.
func mergedOf(r routerResponse, full bool) []machineMergedPage {
	if r.Merged == nil {
		return []machineMergedPage{}
	}
	pages := make([]machineMergedPage, 0, len(*r.Merged))
	for _, m := range *r.Merged {
		page := machineMergedPage{
			URL:          m.URL,
			ResultID:     m.ResultID,
			SourceID:     m.SourceID,
			Title:        m.Title,
			Published:    m.Published,
			DateEvidence: m.DateEvidence,
			Snippet:      m.Excerpt,
			FoundBy:      []string{},
			FoundIn:      []machineMergedPosition{},
			// The router's rank is 1-based and this envelope's has always
			// been 0-based. A rank below 1 is not one the router writes;
			// it is held at 0 rather than carried out as a negative.
			BestRank:     max(m.BestRank-1, 0),
			Votes:        m.Votes,
			Groups:       m.Groups,
			Exclusive:    m.Exclusive,
			MatchedTerms: m.MatchedTerms,
		}
		// found_by on the wire is one entry per listing — a provider that
		// found the page under the query and under a reformulation is
		// listed twice. The envelope's is the providers, each once, in the
		// router's order, and each provider's position is taken from its
		// first listing.
		seen := map[string]bool{}
		var firsts []routerFoundBy
		for _, fb := range m.FoundBy {
			if seen[fb.Provider] {
				continue
			}
			seen[fb.Provider] = true
			page.FoundBy = append(page.FoundBy, fb.Provider)
			firsts = append(firsts, fb)
		}
		page.FoundIn = positionsOf(r.Candidates, firsts)
		if full {
			page.CanonicalURL = m.CanonicalURL
			page.Excerpts = m.Excerpts
		}
		pages = append(pages, page)
	}
	return pages
}

// positionsOf finds each listing's (candidate, citation) position in the
// router's candidates. The candidate is the provider's index in the whole
// list. The citation is found by its (form, rank) pair, never computed as
// rank − 1: since Jevlin-core #55 a candidate's ranks restart for each
// query form, so a rank names one citation only together with its form,
// and rank − 1 points at the wrong one the moment a candidate carries two
// forms.
//
// found_in is read in step with found_by, entry for entry. So when any
// listing cannot be found — a provider with no candidate, or no citation
// at that form and rank, which a router keeping its own contract never
// sends — the page carries no positions at all. A shorter list would pair
// every later position with the wrong provider, which is worse than none,
// and a guessed one would name a citation the provider never gave.
func positionsOf(candidates []routerCandidate, listings []routerFoundBy) []machineMergedPosition {
	positions := make([]machineMergedPosition, 0, len(listings))
	for _, fb := range listings {
		ci := slices.IndexFunc(candidates, func(c routerCandidate) bool { return c.Provider == fb.Provider })
		if ci < 0 {
			return []machineMergedPosition{}
		}
		ti := slices.IndexFunc(candidates[ci].Citations, func(c routerCitation) bool {
			return c.Form == fb.Form && c.Rank == fb.Rank
		})
		if ti < 0 {
			return []machineMergedPosition{}
		}
		positions = append(positions, machineMergedPosition{Candidate: ci, Citation: ti})
	}
	return positions
}

// ── classification ──────────────────────────────────────────────────────

// searchClassification is the recovery advice for one outcome. It is
// computed from the fault value and the HTTP status, and from nothing
// else — in particular, never from the text of an error or of the
// router's "error" field.
type searchClassification struct {
	ExitCode  int
	Code      string
	Retryable bool
	Action    string
}

func classifySearch(out searchOutcome) searchClassification {
	switch out.Fault {
	case faultNone:
		return searchClassification{exitOK, "ok", false, actionNone}
	case faultNoCredential:
		return searchClassification{exitClientErr, string(faultNoCredential), false, actionConnect}
	case faultTimeout:
		return searchClassification{exitTransport, string(faultTimeout), true, actionRetry}
	case faultCanceled:
		// A person stopped this. Telling an agent to retry it would
		// undo the interruption.
		return searchClassification{exitTransport, string(faultCanceled), false, actionNone}
	case faultTransport:
		return searchClassification{exitTransport, "transport_failed", true, actionRetry}
	case faultOversized, faultInvalidResponse, faultMissingID:
		// A 2xx the client could not use. Not a safe automatic replay
		// signal: the request may well have been served and billed, and
		// repeating it would not make the answer parseable.
		return searchClassification{exitServerErr, string(out.Fault), false, actionReport}
	}
	return classifyRouterStatus(out)
}

func classifyRouterStatus(out searchOutcome) searchClassification {
	c := searchClassification{Code: routerCodeFor(out)}
	switch {
	case out.HTTPStatus >= 500:
		c.ExitCode, c.Retryable, c.Action = exitServerErr, true, actionRetry
	case out.HTTPStatus == 401:
		// 401 means this key is not accepted. It does NOT mean "never
		// registered" — a registered installation with an expired or
		// rotated key gets exactly this, and sending it to connect would
		// start a second registration for one participant. connect is for
		// the registration/claim workflow; this is a credential.
		c.ExitCode, c.Retryable, c.Action = exitClientErr, false, actionLogin
	case out.HTTPStatus == 403:
		c.ExitCode, c.Retryable, c.Action = exitClientErr, false, actionCheckAccess
	case out.HTTPStatus == 429:
		c.ExitCode, c.Retryable, c.Action = exitClientErr, true, actionRetry
	case requestFixable(out.HTTPStatus):
		c.ExitCode, c.Retryable, c.Action = exitClientErr, false, actionFixInput
	default:
		// Every other 4xx. Not retryable and not the caller's input
		// either — a 404 or a 409 from the search endpoint is a
		// deployment or state problem a caller cannot edit its way out
		// of, and saying fix_input would send it round a loop.
		c.ExitCode, c.Retryable, c.Action = exitClientErr, false, actionReport
	}
	return c
}

// requestFixable lists the statuses that name something the SEARCH CALLER
// can actually change: the request it composed.
//
// 400, 413 and 422 are about the query, the tier, or how much of them
// there is — a caller can send a different one. The rest of the 4xx range
// is not. A 405, 406, 411, 414, 415 or 431 is about the method, the Accept
// header, the framing, the endpoint URI or the headers, and every one of
// those is chosen by this client, not by its caller. Telling an agent to
// fix_input for them sends it round a loop editing a query that was never
// the problem, so they report instead.
func requestFixable(status int) bool {
	switch status {
	case 400, 413, 422:
		return true
	default:
		return false
	}
}

// routerCodeFor prefers the search host's own machine code, so an agent
// sees a stable identifier the router owns. It is accepted only when it
// looks like a code: an arbitrary human sentence in that field must not
// become one, which is the same rule that keeps prose out of action.
func routerCodeFor(out searchOutcome) string {
	if out.HasRouterErr {
		if code, ok := machineCodeLike(out.RouterErr.Code); ok {
			return code
		}
	}
	switch {
	case out.HTTPStatus >= 500:
		return "router_error"
	case out.HTTPStatus == 401:
		return "unauthorized"
	case out.HTTPStatus == 403:
		return "forbidden"
	case out.HTTPStatus == 429:
		return "rate_limited"
	default:
		return "router_rejected"
	}
}

const routerCodeCap = 64

func machineCodeLike(s string) (string, bool) {
	if s == "" || len(s) > routerCodeCap {
		return "", false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
		default:
			return "", false
		}
	}
	return s, true
}

// ── assembling the answer ───────────────────────────────────────────────

// searchEnvelopeOf builds the whole answer from the structured outcome.
// It reads the normalized request id off the outcome rather than the raw
// body, so the identity in the envelope is the identity the observation
// was recorded against.
func searchEnvelopeOf(out searchOutcome, view string) (searchEnvelope, int) {
	c := classifySearch(out)
	env := searchEnvelope{
		machineHeader: newMachineHeader("search", c.ExitCode, c.Code, c.Retryable, c.Action),
		HTTPStatus:    out.HTTPStatus,
	}
	if out.HasRetryAfter && (c.Retryable || out.HTTPStatus == 429) {
		ms := out.RetryAfterMS
		env.RetryAfterMS = &ms
	}
	if out.ok() {
		env.RequestID = out.Success.RequestID
		env.Result = machineResultOf(out.Success, view)
		env.Result.FormsDropped = out.FormsDropped
		return env, c.ExitCode
	}
	if out.HasRouterErr {
		env.Error = routerMessage(out.RouterErr.Error)
		if msg, ok := limitMessage(out.HTTPStatus, out.RouterErr.Code, out.RetryAfterMS, out.HasRetryAfter, out.Limits); ok {
			env.Error = &machineError{Message: boundMessage(msg), Source: "client"}
		}
	}
	if env.Error == nil {
		env.Error = clientMessage(out.Err)
	}
	return env, c.ExitCode
}

// failSearchInput answers a request this client refused to send. It never
// reaches the router, so there is no HTTP status to
// report.
func failSearchInput(stdout io.Writer, err *inputError) int {
	env := searchEnvelope{
		machineHeader: newMachineHeader("search", exitUsage, err.Code, false, actionFixInput),
		Error:         clientMessage(err),
	}
	emitMachine(stdout, env)
	return exitUsage
}

// failSearchSetup answers a local failure that stopped the search before
// any request: an unreadable config, no router, no credential. The exit
// code is the one this command has always used for that state; only the
// explanation is new.
func failSearchSetup(stdout io.Writer, exitCode int, code, action string, err error) int {
	env := searchEnvelope{
		machineHeader: newMachineHeader("search", exitCode, code, false, action),
		Error:         clientMessage(err),
	}
	emitMachine(stdout, env)
	return exitCode
}

// validUse is the router's closed vocabulary for "use", case included.
func validUse(s string) bool {
	return s == "training" || s == "evaluation" || s == "serving"
}

// validateUse mirrors the router's refusals for "use" (SearchRequest.use):
// named once, a string, and one of training, evaluation or serving. Whether
// the search is dated is not checked here: a pinned run key carries its own
// cutoff, and the router answers use_requires_as_of.
func validateUse(raw json.RawMessage, named int) (string, *inputError) {
	if named > 1 {
		return "", inputErrorf(codeUseInvalid, `"use" is named more than once; send one`)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", inputErrorf(codeUseInvalid, `"use" must be a string: "training", "evaluation" or "serving"`)
	}
	if !validUse(s) {
		return "", inputErrorf(codeUseInvalid,
			fmt.Sprintf(`"use" must be "training", "evaluation" or "serving", not %q`, oneLine(s, 40)))
	}
	return s, nil
}
