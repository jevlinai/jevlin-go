package main

// What a person, or an agent reading the machine envelope or an MCP tool
// result, is told when the router refuses a request for a limit: what
// happened and what clears it. Said here once. The terminal path
// (renderSearchForHuman) and the three machine paths (search, fetch and
// decide, which `jevlin mcp` returns unchanged) all ask limitMessage, so the
// words cannot drift between surfaces.
//
// Branched on the router's machine code, never its message, and only for
// codes this client knows, each paired with the status the router documents
// it under: a known code on any other status, or an unknown code, gets no
// guidance, and the caller says what it said before (the bare status line,
// or the router's own retry time on a 429 that carries Retry-After). Nothing
// is hardcoded about where the platform lives: the top-up address is the
// configured [platform] url, which a config naming none resolves to the
// compiled portal.
//
// The message is worded from the router's answer and the config alone: it
// reads no registration, claim record or journal. The router gives an
// unclaimed agent's limits the same codes a claimed account gets, and which
// agent a key belongs to is the platform's to say, so the three codes an
// unclaimed agent's tier can cause end with one conditional sentence
// instead of a local guess, and no refusal carries a claim link. `jevlin
// connect`, which asks the platform first, is where a person gets one.

import (
	"net/http"
	"strings"

	"github.com/jevlinai/jevlin-go/pkg/config"
)

// tierControl is how a refused request chose its tier, which is what
// budget_exceeded's remedy names.
type tierControl int

const (
	tierNone  tierControl = iota // fetch and decide choose no tier
	tierFlag                     // `jevlin search` on the command line: -tier
	tierField                    // search --stdin and the MCP search tool: the request's tier field
)

// limitHints is what the installation adds to a refusal: where the portal
// is, and how the request chose its tier.
type limitHints struct {
	// PlatformURL is the configured [platform] url; empty when none is known.
	PlatformURL string
	Tier        tierControl
}

// limitHintsFor is the config's side of a refusal. It reads nothing.
func limitHintsFor(cfg *config.Config, tier tierControl) limitHints {
	_, _, _ = credentialFileState(credentialsPath(cfg.Search))
	return limitHints{PlatformURL: strings.TrimRight(strings.TrimSpace(cfg.Platform.BaseURL), "/"), Tier: tier}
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

// claimableLimits are the codes an unclaimed agent's tier can cause: its
// lower daily ceiling, request rate and requests in flight.
var claimableLimits = map[string]bool{"spend_ceiling": true, "rate_limited": true, "concurrency": true}

// claimSentence ends a refusal for each of claimableLimits. Conditional,
// because nothing here knows whose key the request carried, and each code
// has causes a claim does not clear. It names the command, never a link: a
// person gets a live one from `jevlin connect`.
const claimSentence = "If this is an unclaimed agent's key, claiming the agent raises these limits: a person runs " +
	"`jevlin connect` in a terminal to get the claim link."

// limitMessage is the sentence for a refusal, without the status: the
// terminal puts "HTTP 402 — " before it and an envelope carries it as
// error.message. ok is false for a code this client does not know, or one
// that arrives on a status the router does not give it. retryAfterMS is the
// router's Retry-After when it sent one (hasRetryAfter).
func limitMessage(status int, code string, retryAfterMS int64, hasRetryAfter bool, h limitHints) (string, bool) {
	if want, known := limitStatusOf[code]; !known || want != status {
		return "", false
	}
	say := func(portal string) string {
		msg := limitSentence(code, retryAfterMS, hasRetryAfter, portal, h.Tier)
		if claimableLimits[code] {
			msg += " " + claimSentence
		}
		return msg
	}
	msg := say(h.PlatformURL)
	// The portal's address is said whole or not at all: where the envelope's
	// bound or redaction would change the sentence, it names the console.
	if boundMessage(msg) != msg {
		msg = say("")
	}
	return msg, true
}

// limitSentence is what happened and what clears it, for one code. portal
// is the address a top-up or a cap is changed at; empty names the console
// without one.
func limitSentence(code string, retryAfterMS int64, hasRetryAfter bool, portal string, tier tierControl) string {
	wait := func(otherwise string) string {
		if hasRetryAfter {
			return "retry after " + retryAfterWords(retryAfterMS) + "."
		}
		return otherwise
	}
	at := "in the platform console"
	if portal != "" {
		at = "at " + portal
	}
	switch code {
	case "credits_exhausted":
		if portal == "" {
			return "the account is out of credit; retrying will not fix it. Top up at the platform console."
		}
		return "the account is out of credit; retrying will not fix it. Top up at " + portal +
			"; requests typically resume within about a minute of payment."
	case "spend_ceiling":
		// The refusal does not say which cap was reached (the daily ceiling,
		// a daily, weekly or monthly cap set on the account, or the room
		// running requests hold), and finding out would be a call, so every
		// reset is named and the one reached is left to `jevlin limits`.
		return "the daily spend ceiling or a cap set on the account is reached, or requests still running hold what is " +
			"left until they settle. `jevlin limits` shows the caps. The one reached resets at the start of the next UTC " +
			"day, week (Monday) or month (the 1st), and a cap you set can be raised " + at + "."
	case "search_credit_only":
		// `jevlin limits` shows the caps and today's spend, not the week's
		// allowance, which is the console's to show.
		console := "The platform console shows"
		if portal != "" {
			console = "The console at " + portal + " shows"
		}
		return "the weekly allowance left is for search only, so fetch and decide are refused until it resets; search " +
			"still works. " + console + " the week's allowance and when it resets, and adding credit there clears this sooner."
	case "budget_exceeded":
		switch tier {
		case tierFlag:
			return "no provider set fits this tier's per-query ceiling; retry with a cheaper -tier if one is available, not as-is."
		case tierField:
			// The caller is told to leave tier out (the MCP schema, the
			// skill), so the tier is the person's to change.
			return "no provider set fits this tier's per-query ceiling; retrying as-is will not help. If the request " +
				"named `providers`, name fewer; a cheaper tier, if one is available, is the person's to choose with " +
				"`jevlin agents tier`."
		}
		return "no provider set fits the per-query ceiling, so sending the same request again will not help."
	case "rate_limited":
		return "the request rate limit is reached; " + wait("wait about a minute, then try again.")
	case "concurrency":
		return "too many requests are in flight, or the router has no room to hold a new idempotency key, which can " +
			"happen with nothing running; " + wait("wait a second, then try again.")
	case "paused":
		return "the platform is paused, which nothing on this machine can change; " + wait("try again in a few minutes.")
	case "overloaded":
		return "the router is at its limit of requests in flight; " + wait("try again in a few seconds.")
	case "spend_unavailable":
		return "the router could not read its spend counter and sent nothing, so nothing was charged; wait a second and " +
			"try again, doubling the wait each time."
	case "ledger_unavailable":
		return "the router could not record the charge, so it sent no answer and charged nothing; " + wait("try again in a second.")
	}
	return ""
}
