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
// No refusal carries a claim link. A link printed beside a refusal could be
// another agent's, spent, expired, or cut short by the envelope's bound; the
// one command that prints a link is `jevlin connect`, which a person runs
// and which asks the platform first (invariant 13). A refusal says only that
// claiming raises the limits, and only when the refused request's own key is
// provably this installation's registered agent's (registeredAgentUnclaimed).

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/jevlinai/jevlin-go/pkg/auth"
	"github.com/jevlinai/jevlin-go/pkg/config"
)

// limitHints is what the local installation adds to a refusal.
type limitHints struct {
	// PlatformURL is the configured [platform] url; empty when none is known.
	PlatformURL string
	// Unclaimed is true when the refused request carried this installation's
	// registered agent's own key and that agent's registration says it is
	// unclaimed (registeredAgentUnclaimed).
	Unclaimed bool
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

// claimHints is what a refusal adds, for each code an unclaimed agent's tier
// can cause, when the hint applies (limitHints.Unclaimed). The local record
// can be behind the platform, a claim made in a browser a moment ago among
// them, so the agent only appears to be unclaimed. And where the code has a
// cause a claim does not clear, the relief is conditional: spend_ceiling can
// be a cap set on the account or requests still settling, and concurrency
// the router's idempotency store.
var claimHints = map[string]string{
	"rate_limited":  claimHint("request rate limit", ""),
	"spend_ceiling": claimHint("daily ceiling", "if that is the cap reached, "),
	"concurrency":   claimHint("limit on requests in flight", "if that is the limit reached, "),
}

// claimHint is one hint: what an unclaimed agent has less of, and when
// claiming is the remedy. It names the claim block's command for the link,
// never the link: a person gets it, or a fresh one, from `jevlin connect`.
func claimHint(limit, condition string) string {
	return "This agent appears to be unclaimed, and an unclaimed agent's " + limit + " is lower; " + condition +
		"claiming the agent raises it. To get or refresh the claim link, a person runs `jevlin connect` in a terminal."
}

// limitHintsFor reads the local installation's side of a refusal: the
// portal, and, for a code an unclaimed agent's tier can cause, whether the
// request's key is the registered, unclaimed agent's. It reads nothing for a
// refusal limitMessage does not word, and never the network.
func limitHintsFor(cfg *config.Config, status int, code, key string, src keySource) limitHints {
	if want, known := limitStatusOf[code]; !known || want != status {
		return limitHints{}
	}
	h := limitHints{PlatformURL: strings.TrimRight(strings.TrimSpace(cfg.Platform.BaseURL), "/")}
	if _, claimable := claimHints[code]; claimable {
		h.Unclaimed = registeredAgentUnclaimed(cfg.Search, key, src)
	}
	return h
}

// unclaimedCheckedHook runs between registeredAgentUnclaimed's first look at
// the key and its read of the registration, when a test sets it: the seam a
// test uses to replace the registration at exactly that moment. Nil in
// production.
var unclaimedCheckedHook func()

// registeredAgentUnclaimed reports whether a refused request's key is this
// installation's registered agent's own and that agent's registration says
// it is unclaimed: the one case in which a refusal may say that claiming the
// agent raises its limits. It reads local files only. Which agent a key
// belongs to is the platform's to say (GET /v1/agents/me), and only a
// foreground `jevlin connect` asks; so this says yes only when every local
// record agrees, and no when any is missing, unreadable or names something
// else:
//
//   - the key came from credentials.json, not from JEVLIN_API_KEY, which can
//     be any account's key;
//   - credentials.json still holds that key, so no registration replaced it
//     while the request was in flight, and records the agents API it was
//     published for, which a key `jevlin login` stored does not;
//   - no registration journal is beside it: one is there while a
//     registration is published or replaced, when the key and the records
//     need not agree;
//   - agent.json says unclaimed, and the claim record beside
//     credentials.json names the same agent. agent.json is in the state
//     directory a sandboxed command can write; the claim record is written
//     only by a foreground run, for the agent its key was issued to.
//
// The journal and the key are read again after the records, so a
// replacement that finished between the reads is seen.
func registeredAgentUnclaimed(m config.Search, key string, src keySource) bool {
	if src != keyFromFile || key == "" || m.StateDir == "" {
		return false
	}
	if !keyStillPublished(m, key) {
		return false
	}
	if unclaimedCheckedHook != nil {
		unclaimedCheckedHook()
	}
	store, err := auth.OpenStoreExisting(m.StateDir)
	if err != nil {
		return false
	}
	reg, ok, err := store.LoadAgentRegistration()
	if err != nil || !ok || reg.Status != "unclaimed" {
		return false
	}
	if _, ok := claimFor(m, reg.AgentID, nil); !ok {
		return false
	}
	return keyStillPublished(m, key)
}

// keyStillPublished: no registration is being published beside
// credentials.json, and credentials.json holds key as a registration
// published it. A journal or a credential that cannot be read is a no.
func keyStillPublished(m config.Search, key string) bool {
	journal, err := registrationJournal(m)
	if err != nil {
		return false
	}
	if _, pending, err := journal.Load(); err != nil || pending {
		return false
	}
	creds, err := readCredentials(credentialsPath(m))
	if err != nil || creds.AgentsAPI == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(creds.APIKey), []byte(key)) == 1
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
	say := func(portal string) string {
		msg := limitSentence(code, retryAfterMS, hasRetryAfter, portal)
		if hint, claimable := claimHints[code]; claimable && h.Unclaimed {
			msg += " " + hint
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
func limitSentence(code string, retryAfterMS int64, hasRetryAfter bool, portal string) string {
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
			"; requests resume within a minute of payment."
	case "spend_ceiling":
		return "the daily spend ceiling or a cap set on the account is reached, or requests still running hold what is " +
			"left until they settle. `jevlin limits` shows the caps and spend; a cap you set can be raised " + at +
			", and the day resets at UTC midnight."
	case "search_credit_only":
		credit := "adding credit"
		if portal != "" {
			credit += " at " + portal
		}
		return "the weekly allowance left is for search only, so fetch and decide are refused until it resets; search " +
			"still works. `jevlin limits` shows the week's spend, and " + credit + " clears it sooner."
	case "budget_exceeded":
		return "no provider set fits this tier's per-query ceiling; retry with a cheaper -tier, not as-is."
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
