package main

// Managed rollout calls: a search or a page read that names
// a rollout's handle in the Jevlin-Rollout header and its own operation in
// Jevlin-Tool-Id. The router takes only one body for each and refuses
// anything else as invalid_request, so the body is held to it here: a field
// the caller wrote that cannot go in it is refused before anything is sent,
// never dropped. Nothing of the trace goes with such a call, no default of
// this client's is added to it, and it is never sent a second time in
// another shape.
//
// The handle and the operation id travel as headers and never in the body.
// They are given in the --stdin request, as rollout_handle and tool_id, and
// both or neither.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
)

const (
	headerRollout = "Jevlin-Rollout"
	headerToolID  = "Jevlin-Tool-Id"

	codeInvalidRolloutHandle = "invalid_rollout_handle"
	codeInvalidToolID        = "invalid_tool_id"
	// The router's own codes for the same refusals.
	codeRolloutHandleRequired = "rollout_handle_required"
	codeRolloutCutoffRequired = "rollout_cutoff_required"
	codeInvalidRequest        = "invalid_request"
	// This client's: a handle given without its operation id.
	codeToolIDRequired = "tool_id_required"

	// The fixed values of a managed call's body.
	managedTier       = "balanced"
	managedMaxResults = 10
	managedMaxChars   = 6000
)

var (
	rolloutHandlePattern = regexp.MustCompile(`^rh_[0-9a-f]{32}$`)
	toolIDPattern        = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)

// The top-level keys a managed --stdin request may carry: what goes in the
// body, the two header values, the version, and the client's own view.
var (
	managedSearchFields = []string{"version", "query", "as_of", "providers", "tier", "max_results",
		"rollout", "view", "rollout_handle", "tool_id"}
	managedFetchFields = []string{"version", "pages", "max_chars", "as_of", "rollout", "rollout_handle", "tool_id"}
)

// managedCall is the two header values of a managed call.
type managedCall struct{ handle, toolID string }

func (m *managedCall) setHeaders(h http.Header) {
	h.Set(headerRollout, m.handle)
	h.Set(headerToolID, m.toolID)
}

// decodeManagedCall reads rollout_handle and tool_id of a --stdin request,
// nil when it names neither. Neither value is repeated in a refusal.
func decodeManagedCall(raw []byte, handle, toolID json.RawMessage) (*managedCall, *inputError) {
	for _, k := range []string{"rollout_handle", "tool_id"} {
		if topLevelKeyCount(raw, k) > 1 {
			return nil, inputErrorf(codeInvalidRequest, fmt.Sprintf(`%q is named more than once; send one`, k))
		}
	}
	switch {
	case len(handle) == 0 && len(toolID) == 0:
		return nil, nil
	case len(handle) == 0:
		return nil, inputErrorf(codeRolloutHandleRequired, `"tool_id" goes with "rollout_handle": send both, or neither`)
	case len(toolID) == 0:
		return nil, inputErrorf(codeToolIDRequired, `"rollout_handle" goes with "tool_id": send both, or neither`)
	}
	m := &managedCall{}
	if json.Unmarshal(handle, &m.handle) != nil || !rolloutHandlePattern.MatchString(m.handle) {
		return nil, inputErrorf(codeInvalidRolloutHandle, `"rollout_handle" must be "rh_" and 32 lowercase hex digits`)
	}
	if json.Unmarshal(toolID, &m.toolID) != nil || !toolIDPattern.MatchString(m.toolID) {
		return nil, inputErrorf(codeInvalidToolID, `"tool_id" must be 1 to 128 characters of A-Z, a-z, 0-9, '.', '_', ':' and '-'`)
	}
	return m, nil
}

// managedKeys refuses any key of a managed request that cannot go in one.
func managedKeys(raw []byte, allowed []string) *inputError {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return inputErrorf(codeInvalidRequest, "the request could not be read")
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			return inputErrorf(codeInvalidRequest, fmt.Sprintf(
				`%q cannot go with "rollout_handle": a managed call takes only the router's own body; leave it out`, k))
		}
	}
	return nil
}

func managedSearchCheck(raw []byte, req machineSearchRequest) *inputError {
	if ierr := managedKeys(raw, managedSearchFields); ierr != nil {
		return ierr
	}
	switch {
	case req.asOf == nil:
		return inputErrorf(codeRolloutCutoffRequired, `a managed search needs "as_of", the rollout's cutoff`)
	case len(req.providers) != 1:
		return inputErrorf(codeInvalidRequest, `a managed search needs "providers" with one name, the rollout's search_provider`)
	case req.tier != "" && req.tier != managedTier:
		return inputErrorf(codeInvalidRequest, `a managed search runs on tier "balanced"; leave "tier" out`)
	case req.maxResults != nil && *req.maxResults != managedMaxResults:
		return inputErrorf(codeInvalidRequest, `a managed search returns "max_results" 10; leave it out`)
	case req.view == "merged":
		return inputErrorf(codeInvalidRequest, `a managed search asks for no merged view; leave "view" out`)
	}
	return nil
}

func managedFetchCheck(raw []byte, req machineFetchRequest) *inputError {
	if ierr := managedKeys(raw, managedFetchFields); ierr != nil {
		return ierr
	}
	switch {
	case req.asOf == nil:
		return inputErrorf(codeRolloutCutoffRequired, `a managed read needs "as_of", the rollout's cutoff`)
	case len(req.pages) != 1 || req.pages[0].url == "":
		return inputErrorf(codeInvalidRequest, `a managed read takes one page, named by "url"`)
	case req.maxChars != nil && *req.maxChars != managedMaxChars:
		return inputErrorf(codeInvalidRequest, `a managed read takes "max_chars" 6000; leave it out`)
	}
	return nil
}
