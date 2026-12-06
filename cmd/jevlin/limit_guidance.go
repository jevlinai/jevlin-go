package main

// What a person, or an agent reading the machine envelope or an MCP tool
// result, is told when the router refuses a request for a limit: what
// happened and the one thing that clears it. Said here once. The terminal
// path (renderSearchForHuman) and the three machine paths (search, fetch and
// decide, which `jevlin mcp` returns unchanged) all ask limitMessage, so the
// words cannot drift between surfaces.
//
// Branched on the router's machine code, never its message, and only for
// codes this client knows, each paired with the status the router documents
// it under: a known code on any other status, or an unknown code, gets no
// guidance and the caller keeps its bare status line rather than guessing.
// Nothing is hardcoded about where the platform lives: the top-up address is
// the configured [platform] url, and with none the sentence names the
// console without a link.

import (
	"net/http"
	"strings"

	"github.com/jevlinai/jevlin-go/pkg/auth"
	"github.com/jevlinai/jevlin-go/pkg/config"
)

// limitHints is what the local installation adds to a refusal: where the
// platform's console is, and whether this agent is still unclaimed.
type limitHints struct {
	// PlatformURL is the configured [platform] url; empty when none is known.
	PlatformURL string
	// Unclaimed is true when the local registration says this agent has not
	// been claimed, which is when claiming lifts the tier limits.
	Unclaimed bool
	// ClaimURL is the claim link on file for it, already checked against the
	// configured platform; empty when none is on file.
	ClaimURL string
}

// limitStatusOf is the status each code the router documents for a limit
// arrives under.
var limitStatusOf = map[string]int{
	"credits_exhausted":  http.StatusPaymentRequired,
	"spend_ceiling":      http.StatusPaymentRequired,
	"search_credit_only": http.StatusPaymentRequired,
	"budget_exceeded":    http.StatusPaymentRequired,
	"rate_limited":       http.StatusTooManyRequests,
	"concurrency":        http.StatusTooManyRequests,
	"paused":             http.StatusServiceUnavailable,
	"overloaded":         http.StatusServiceUnavailable,
	"spend_unavailable":  http.StatusServiceUnavailable,
	"ledger_unavailable": http.StatusServiceUnavailable,
}

// limitHintsFor reads the local installation's side of a refusal. It does
// nothing for a status that is not one of the three limit statuses, so a
// search that is answered, or refused for another reason, reads no file.
func limitHintsFor(cfg *config.Config, status int) limitHints {
	switch status {
	case http.StatusPaymentRequired, http.StatusTooManyRequests, http.StatusServiceUnavailable:
	default:
		return limitHints{}
	}
	h := limitHints{PlatformURL: strings.TrimRight(strings.TrimSpace(cfg.Platform.BaseURL), "/")}
	if cfg.Search.StateDir == "" {
		return h
	}
	store, err := auth.OpenStoreExisting(cfg.Search.StateDir)
	if err != nil {
		return h
	}
	reg, ok, err := store.LoadAgentRegistration()
	if err != nil || !ok || reg.Status != "unclaimed" {
		return h
	}
	h.Unclaimed = true
	if claim, ok := claimFor(cfg.Search, reg.AgentID, nil); ok {
		h.ClaimURL = printableClaimURL(claim.ClaimURL, cfg.Platform.BaseURL, nil)
	}
	return h
}

// limitMessage is the sentence for a refusal, without the status: the
// terminal puts "HTTP 402 — " before it and an envelope carries it as
// error.message. ok is false for a code this client does not know, or one
// that arrives on a status the router does not give it. retryAfterMS is the
// router's Retry-After when it sent one (hasRetryAfter).
func limitMessage(status int, code string, retryAfterMS int64, hasRetryAfter bool, h limitHints) (string, bool) {
	if want, known := limitStatusOf[code]; !known || want != status {
		return "", false
	}
	wait := func(otherwise string) string {
		if hasRetryAfter {
			return "retry after " + retryAfterWords(retryAfterMS) + "."
		}
		return otherwise
	}
	var msg string
	claimable := false
	switch code {
	case "credits_exhausted":
		msg = "the account is out of credit; retrying will not fix it. Top up at the platform console."
		if h.PlatformURL != "" {
			msg = "the account is out of credit; retrying will not fix it. Top up at " + h.PlatformURL +
				"; requests resume within a minute of payment."
		}
	case "spend_ceiling":
		msg = "a spend cap is reached. `jevlin limits` shows the caps and today's spend; the day resets at UTC midnight, " +
			"the week on Monday, the month on the 1st."
		claimable = true
	case "search_credit_only":
		msg = "the weekly allowance left is for search only, so fetch and decide are refused until it resets; search " +
			"still works. `jevlin limits` shows the week's spend, and adding credit" + atConsole(h) + " clears it sooner."
	case "budget_exceeded":
		msg = "no provider set fits this tier's per-query ceiling; retry with a cheaper -tier, not as-is."
	case "rate_limited":
		msg = "the request rate limit is reached; " + wait("wait about a minute, then try again.")
		claimable = true
	case "concurrency":
		msg = "too many requests are in flight at once; " + wait("wait for the running ones to finish, then try again.")
		claimable = true
	case "paused":
		msg = "the platform is paused, which nothing on this machine can change; " + wait("try again in a few minutes.")
	case "overloaded":
		msg = "the router is at its limit of requests in flight; " + wait("try again in a few seconds.")
	case "spend_unavailable":
		msg = "the router could not read its spend counter and sent nothing, so nothing was charged; wait a second and " +
			"try again, doubling the wait each time."
	case "ledger_unavailable":
		msg = "the router could not record the charge, so it sent no answer and charged nothing; " + wait("try again in a second.")
	}
	if claimable && h.Unclaimed {
		msg += " " + claimLimitLine(h.ClaimURL)
	}
	return msg, true
}

// atConsole is " at <url>" when the platform url is known, and nothing when
// it is not.
func atConsole(h limitHints) string {
	if h.PlatformURL == "" {
		return ""
	}
	return " at " + h.PlatformURL
}
