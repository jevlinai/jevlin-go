package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// The help text, in one shape for every command: a usage line, a short
// description, the flags as a table, and examples; and for the commands an
// agent calls, the request and the exit status. The top-level help is an
// index of one line per command; the detail lives in each command's own help
// and in `jevlin help config`, because a person who asked for the index was
// looking for a command, not for every field of a JSON request. Every line
// fits in 80 columns, and help_test.go holds each text to this shape.

// usageText is what `jevlin help` and `jevlin -h` print.
const usageText = `jevlin: supersearch for coding agents

usage: jevlin <command> [flags]
       jevlin help <command>    the help for one command
       jevlin help config       which config a command reads, and what it holds

search:
  search     search every engine at once; each result names its engines
  fetch      read in full the pages a search returned (agents, --stdin)
  decide     ask a decision model typed questions (agents, --stdin)
  mcp        serve search, fetch and decide as MCP tools

set up:
  setup      the config, the registration and your coding agents, in one go
  connect    register this machine and print the claim link
  login      store an sr- key you already have
  agents     add, check or remove the skill and hooks in each coding agent
  upgrade    replace this binary with the latest release, or roll back
  uninstall  remove what setup added; -purge-state destroys the key too

check:
  status     what this installation has set up, and whether it is claimed
  doctor     checks in plain language, each saying what to do
  limits     this key's spend caps and today's spend
  run-keys   mint, list and revoke a run's own pinned key
  account    what the router knows about this key and its project
  fast-sets  the fast presets the router offers, and the default
  rollouts   a training run's summary, export, outcomes and managed rollouts
  traces     list and read the searches the router stored for the project
  feedback   tell the router what became of a search's results
  version    print this binary's version

examples:
  jevlin setup
  jevlin search how to rotate a postgres password
  jevlin help search

Searches work as soon as setup (or connect) stores the key, before the claim.
`

// helpCommands is the index's commands, in its order: each has a help of
// its own, and help_test.go holds the two to each other.
var helpCommands = []string{
	"search", "fetch", "decide", "mcp",
	"setup", "connect", "login", "agents", "upgrade", "uninstall",
	"status", "doctor", "limits", "run-keys", "account", "fast-sets", "rollouts",
	"traces", "feedback", "version",
}

// commandHelp is the help `jevlin help <name>` and `jevlin <name> -h` print.
// "config" is a topic rather than a command, and "hook" is internal: it is
// answered here but left out of the index.
func commandHelp(name string) (string, bool) {
	switch name {
	case "search":
		return searchUsage, true
	case "fetch":
		return fetchUsage, true
	case "decide":
		return decideUsage, true
	case "mcp":
		return mcpUsage, true
	case "setup":
		return renderSetupUsage(), true
	case "connect":
		return connectUsage, true
	case "login":
		return loginUsage, true
	case "agents":
		return agentsUsage, true
	case "upgrade":
		return upgradeUsage, true
	case "uninstall":
		return uninstallUsage, true
	case "status":
		return statusHelp, true
	case "doctor":
		return doctorUsage, true
	case "limits":
		return limitsUsage, true
	case "run-keys":
		return runKeysUsage, true
	case "account":
		return accountUsage, true
	case "fast-sets":
		return fastSetsUsage, true
	case "rollouts":
		return rolloutsUsage, true
	case "traces":
		return tracesUsage, true
	case "feedback":
		return feedbackUsage, true
	case "version":
		return versionUsage, true
	case "config":
		return configHelp, true
	case "hook":
		return hookUsage, true
	}
	return "", false
}

// agentsSubcommands are the subcommands agentsMain runs, the ones whose -h
// is the agents help.
var agentsSubcommands = []string{"install", "status", "uninstall", "prefer", "tier"}

// isHelpFlag is the spelling of a request for help that every command takes.
func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help"
}

// helpRequested answers `jevlin help [name]` and `jevlin <name> -h`: help
// asked for goes to stdout and exits 0. It reports false for anything else,
// which the command then runs as usual. The hook is left to its own runner
// when it is called with -h, because a coding agent is what runs it; only
// `jevlin help hook` describes it.
func helpRequested(name string, args []string, stdout, stderr io.Writer) (int, bool) {
	if name == "help" || isHelpFlag(name) {
		if len(args) == 0 || (len(args) == 1 && isHelpFlag(args[0])) {
			// jevlin help -h is a request for the same index.
			fmt.Fprint(stdout, usageText)
			return exitOK, true
		}
		if h, ok := commandHelp(args[0]); ok && len(args) == 1 {
			fmt.Fprint(stdout, h)
			return exitOK, true
		}
		fmt.Fprintf(stderr, "jevlin help: no help for %q; jevlin help lists the commands\n", strings.Join(args, " "))
		return exitUsage, true
	}
	if name == "agents" && len(args) == 2 && isHelpFlag(args[1]) {
		// agents install -h and the rest: the subcommands share one help.
		// Only a subcommand agents has: a misspelled one goes on to
		// agentsMain, which names it as unknown and exits 2, rather than
		// answering help with exit 0 as if it existed.
		if !slices.Contains(agentsSubcommands, args[0]) {
			return 0, false
		}
		args = args[1:]
	}
	if name == "hook" || len(args) != 1 || !isHelpFlag(args[0]) {
		return 0, false
	}
	h, ok := commandHelp(name)
	if !ok {
		return 0, false
	}
	fmt.Fprint(stdout, h)
	return exitOK, true
}

// flagSetUsage is what a command's flag set prints when its flags do not
// parse: the command's own help, never the flag package's listing of
// defaults, which no participant can read a command from.
func flagSetUsage(name string, w io.Writer) func() {
	return func() {
		if h, ok := commandHelp(name); ok {
			fmt.Fprint(w, h)
			return
		}
		fmt.Fprintln(w, "jevlin help lists the commands")
	}
}

const searchUsage = `usage: jevlin search [flags] <query words>
       jevlin search --stdin [-config file] [-timeout duration]

Searches every engine in the set in one call and answers with the results,
each naming the engines that found it. The first form is for a person and
prints the router's answer. The --stdin form is for an agent: one version-1
JSON request on stdin, one JSON envelope on stdout.

flags:
  -tier name          fast, balanced or max; balanced and max need a claimed
                      agent (default: the tier jevlin agents tier saved, else
                      [router] tier, else the router's own)
  -format json|model  json prints the router's bytes as they came; model
                      prints compact text for an agent (default json)
  -view full|merged   merged adds the router's merged list and per-engine
                      indexes to the answer (default full, which adds neither)
  -fresh              search live instead of serving a result the router
                      cached in the last 15 minutes; costs the same as any
                      live search
  -as-of time         a dated search: the web as it was saved at or before
                      this RFC 3339 time with a zone, up to 365 days back
                      (for example 2026-03-01T12:00:00Z)
  -undated keep|drop  on a dated search: keep (the default) keeps pages no
                      engine dated, drop removes them, so every page left
                      has a known date on or before the cutoff's day
  -use use            on a dated search: what the pages are for, training
                      (the default), evaluation or serving; a source's
                      terms decide which uses it may serve
  -rollout-question id
  -rollout-group id
  -rollout-id id      tag the search with the rollout of a training or
                      evaluation run it belongs to: the question's id, the
                      group's (optional) and the rollout's own (rollout
                      tags, below)
  -timeout duration   the deadline for the whole search (default 1m0s)
  -config file        the config to read (jevlin help config)
  --stdin             read one JSON request on stdin; -format, -view,
                      -fresh, -as-of and the -rollout flags do not apply

  The flags go before the query words. -tier, -view, -fresh, -as-of or a
  -rollout flag after them, as -as-of 2026-03-01T12:00:00Z or
  -as-of=2026-03-01T12:00:00Z, would be searched for and the search sent
  without it, so it is refused, exit 2, and nothing is sent. After --, every
  word is searched as text.

the --stdin request:
  query (required), and optionally objective, search_queries, tier, recency,
  domain_filter, max_results, providers, view ("merged" or "full"),
  merged_limit, max_chars, page_chars, cache ("refresh"), rollout_handle with
  tool_id, as_of and rollout.
  A value that is not valid answers fix_input before the router is called.
  The envelope's result.merged is the router's merged view, and view
  "merged" leaves the candidates out. docs/reference.md describes every
  field.

dated search (as_of, or -as-of):
  Results are the web as it was saved at or before the cutoff, so fewer than
  asked for, or none, is a valid answer. result.as_of echoes the cutoff and
  result.filters_applied.as_of says how many results the router dropped for a
  later publication date. as_of does not combine with recency (refused here,
  as_of_with_recency), and an empty or repeated one is refused here
  (as_of_invalid). The router refuses with its own code: as_of_not_enabled,
  as_of_invalid, as_of_out_of_range, as_of_conflict (with search_queries) and
  as_of_unsupported_for_selection (fix_input); as_of_requires_platform_key
  (check_access); as_of_rate_limited (429, retry after retry_after_ms).
  Each result of a dated search also says how sure the service is that the
  page predates the cutoff: date: published_before (a day before the
  cutoff's day), same_day (the cutoff's day, so it may be after the cutoff
  time) or undated (no engine gave it a date).
  -undated drop asks for the undated pages to be left out. The value must be
  keep or drop (refused here), but a search with -undated and no -as-of is
  sent: a pinned run key carries its own cutoff and the key is opaque here,
  so the service answers undated_requires_as_of if there is no cutoff at
  all. Its other codes are undated_invalid and undated_conflict (fix_input).
  A service that does not take undated yet refuses the whole body as
  malformed_json, which names no field; one line on stderr says that is what
  happened. A --stdin request carries "undated": "keep" or "drop" itself.
  -use takes training, evaluation or serving, case included (refused here
  otherwise). The service answers use_requires_as_of without a cutoff and
  use_serving_in_rollout for serving with a rollout tag. A --stdin request
  carries "use" itself.

rollout tags (rollout, or -rollout-question, -rollout-group, -rollout-id):
  {"question_id": "...", "group_id": "..." (optional), "rollout_id": "..."},
  each 1 to 128 of A-Z, a-z, 0-9, '.', '_', ':' and '-'. The router keeps the
  tag with the search, for an account that keeps content, and groups the
  searches of one rollout for its rollout summary and export; the tag changes
  nothing about the results. A tag of any other shape is refused here before
  anything is sent, never dropped (rollout_invalid, fix_input); the router
  refuses one with the same code. The -rollout flags go before the query
  words, as above. A read takes the same tag (jevlin help fetch).

managed rollouts (rollout_handle and tool_id, --stdin only):
  Searches inside a managed rollout (jevlin help rollouts), both fields or
  neither; they go as headers. tool_id names this operation: 1 to 128 of
  A-Z, a-z, 0-9, '.', '_', ':' and '-', the same on every retry of it. The
  request then takes only query, as_of and providers with one name (all
  three required), rollout, tier balanced, max_results 10 and view "full";
  anything else is refused here. No trace goes with it, and the envelope
  carries the candidates. The command line has no form of this.

exit status:
  0  the router answered with a valid search response
  1  transport failure, timeout or cancel
  2  usage error
  3  HTTP 4xx, or no usable key
  4  HTTP 5xx, or an invalid server response

examples:
  jevlin search rust async http client
  jevlin search -format model -tier balanced postgres 17 release notes
  jevlin search -as-of 2026-03-01T12:00:00Z -tier balanced go release notes
  jevlin search -rollout-question q-17 -rollout-id q-17.r3 go release notes
  echo '{"version":1,"query":"go 1.27 release notes"}' | jevlin search --stdin
`

const mcpUsage = `usage: jevlin mcp [-log] [-config file]

Serves search, fetch and decide as MCP tools, and decide --models as
decide_models, over stdio: newline-delimited JSON-RPC on stdin and stdout.
A host that registers it starts it and holds it open; it is not a command
to run by hand. Each tool answers with the envelope --stdin prints.

flags:
  -log          write one line per message to stderr: the method, the tool
                and the outcome, never what a request carried
  -config file  the config to read (jevlin help config)

example, registering it with Claude Code:
  claude mcp add jevlin -- jevlin mcp
`

const connectUsage = `usage: jevlin connect [-name name] [-force] [-json] [-config file]

Registers this machine with the search platform, stores the search key, and
prints the claim link and code; then it waits, up to three minutes, for you
to claim it. Searches work as soon as the key is stored, before the claim.
Run connect again to pick up where it left off; the next search does the
same on its own. jevlin setup runs connect for you.

flags:
  -name name    a name for this agent (optional)
  -force        replace a stored key that belongs to another registration
  -json         print one JSON envelope instead of narration
  -config file  the config to read; connect needs one (jevlin help config)

examples:
  jevlin connect
  jevlin connect -json
`

const loginUsage = `usage: jevlin login [-key-env VAR] [-no-verify] [-config file]
       jevlin login -show | -forget [-config file]

Stores an sr- key you already have, for searches. The key is read from
stdin, or from the variable -key-env names, never from an argument; it is
checked against the router without spending, and written to a file only
you can read. jevlin connect stores a key for you; login is for a key you
were given.

flags:
  -key-env VAR  read the key from this environment variable, not stdin
  -no-verify    store the key without checking it against the router
  -show         say where a search would get its key, masked
  -forget       remove the stored key file
  -config file  the config to read (jevlin help config)

examples:
  jevlin login < key.txt
  jevlin login -show
`

const statusHelp = `usage: jevlin status [-json] [-config file]

Says what this installation has set up: the config and state directory it
uses, whether a newer release is out, whether the agent is registered and
claimed, and whether the trace and the turn end are on, and if not, why.
It reads only what is stored here: after you claim the agent on the
website, it shows the claim once a search or jevlin connect has run.

flags:
  -json         print one JSON object instead of text
  -config file  the config to read (jevlin help config)

examples:
  jevlin status
  jevlin status -json
`

const doctorUsage = `usage: jevlin doctor [-json] [-config file]

Runs plain-language checks, each saying what to do: the stored search key,
the registration, the trace key, whether this copy is the latest release,
the binary on PATH and, on Windows, state access. It changes nothing.

State access says whose the state directory and its credentials are, and
names anyone else its access list admits, as an agent's sandbox is expected
to be.

flags:
  -json         print one JSON object instead of text
  -config file  the config to read (jevlin help config)

exit status:
  non-zero only when every check came back UNKNOWN; a NO is a successful
  diagnosis

examples:
  jevlin doctor
  jevlin doctor -json
`

const limitsUsage = `usage: jevlin limits [-json] [-config file]
       jevlin limits set [-daily-micros n] [-weekly-micros n]
                         [-monthly-micros n] [-json] [-config file]

Prints this key's daily, weekly and monthly spend caps, as the router
reports them, and today's spend against the effective ceiling: the lowest
of the credit balance and the caps. Reading spends nothing and works even
at the ceiling. A day resets at UTC midnight, a week on Monday, a month on
the 1st.

set changes the project's own caps, and so needs a key with the limits scope
(or a key with no scopes). Only the windows named are sent: one left out
stays as it is, and 0 clears its cap. It answers as limits does.

flags:
  -daily-micros n    set: the cap per UTC day, in micro-dollars
                     (1000000 is $1)
  -weekly-micros n   set: the cap per week, from Monday
  -monthly-micros n  set: the cap per calendar month
  -json              print one JSON envelope instead of the table
  -config file       the config to read (jevlin help config)

examples:
  jevlin limits
  jevlin limits -json
  jevlin limits set -daily-micros 5000000 -monthly-micros 0
`

const accountUsage = `usage: jevlin account [-json] [-config file]

Prints what the router knows about this key and its project: the key's id,
label, scopes and expiry, the rate windows, today's spend against the daily
ceiling, the caps, the retention posture, the tiers the key may request and
the console URL. The credit balance is not here; the console shows it.
Reading spends nothing. Needs a key with the read scope.

flags:
  -json         print one JSON envelope instead of the router's JSON
  -config file  the config to read (jevlin help config)

examples:
  jevlin account
  jevlin account -json
`

const fastSetsUsage = `usage: jevlin fast-sets [-json] [-config file]

Prints the fast presets the router offers, in name order, each with its
indexes and the router's estimate in micro-dollars for one search, and the
default. A router that names none answers an empty list. Spends nothing.

flags:
  -json         print one JSON envelope instead of the router's JSON
  -config file  the config to read (jevlin help config)

examples:
  jevlin fast-sets
`

const rolloutsUsage = `usage: jevlin rollouts summary [filters] [-json] [-config file]
       jevlin rollouts export [filters] [-rollout-id id] [-config file]
       jevlin rollouts outcome set -question-id id -rollout-id id
                               -answer json -outcome json [-group-id id]
                               [-reward n] [-resolved-at time]
                               [-rollout-handle rh_...]
       jevlin rollouts outcome delete -question-id id [-rollout-id id]
       jevlin rollouts outcome delete -group-id id
       jevlin rollouts managed create -question-id id -rollout-id id
                               [-group-id id] -arm name -as-of time
                               -max-searches n -max-reads n
                               [-search-provider name]
       jevlin rollouts managed delete -rollout-handle rh_...

Reads and writes what the router kept of the searches and page reads tagged
with a rollout. summary counts searches and page reads, dated against live,
cache hits and cost, per rollout, question and group. export prints one
NDJSON line per rollout, then an end line with the cursor of the next page,
each the same JSON the router sent (a character a terminal acts on or hides
is written as its \u escape); it is not wrapped in an envelope.

outcome set attaches the answer, the outcome and the reward, afterwards. A
later write replaces the earlier one whole, so each write states every field.
outcome delete removes your own outcomes: one rollout's, a question's, or a
group's, and no other combination.

A managed rollout is one the router runs: pinned to one cutoff and held to
its budgets. managed create answers its rollout_handle; an exact retry
answers the same one. search and fetch --stdin take that handle with a
tool_id (jevlin help search). outcome set with -rollout-handle closes it,
and managed delete removes it. A router that does not offer managed rollouts
answers managed_rollouts_disabled.

filters (summary and export):
  -question-id id     only rollouts of this question
  -group-id id        only rollouts in this group
  -since time         activity at or after this RFC 3339 time
  -until time         activity before this RFC 3339 time
  -limit n            rollouts per page
  -cursor text        the next_cursor of the previous page
  -run-key id         summary only: a run key's id, not its secret; not
                      with -view managed
  -view managed       the managed rollouts, one row per create
  -rollout-handle rh  with -view managed: this rollout only

managed create:
  -arm name           the run's arm; closed_book takes budgets 0 and 0
  -as-of time         the cutoff every call is pinned to, RFC 3339
  -max-searches n     0 to 5
  -max-reads n        0 to 3
  -search-provider p  optional; the router's default when left out

examples:
  jevlin rollouts summary -group-id step-412
  jevlin rollouts export -question-id q1 -limit 50
  jevlin rollouts outcome set -question-id q1 -rollout-id r1 \
    -answer '"yes"' -outcome '"yes"' -reward 1
  jevlin rollouts managed create -question-id q1 -rollout-id r1 \
    -arm tools -as-of 2026-03-01T12:00:00Z -max-searches 2 -max-reads 1
`

const runKeysUsage = `usage: jevlin run-keys mint -as-of time -expires-at time -out file
                        [-searches n] [-reads n] [-spend-micros n]
                        [-scopes search,read] [-group-id id] [-label text]
                        [-json] [-config file]
       jevlin run-keys list [-json] [-config file]
       jevlin run-keys revoke [-json] [-config file] <id>

A run key is pinned: every search or page read it makes is served at one
cutoff, inside the budgets you set, until it expires. One key of the project
mints it, which is the key this installation already holds — minting needs a
key issued with the keys:mint scope, which no key holds by default, so
JEVLIN_API_KEY="$(cat ./minting.key)" jevlin run-keys mint ... supplies one
for a single command.

A deployment that does not serve run keys answers all three routes
404 unknown_route, which is reported, not something a different input
would fix.

The minted key is shown once, by the service, and goes to the file named by
-out and nowhere else. That file is created owner-only (0600) before the
request is sent, is never an existing file or a symlink, and is removed
again if the mint is refused. The key is never printed, never written to the
stored credential, and never taken from a command line. On Windows the file
has the access rules of the directory it is created in.

Give it to one run through the environment, never in a command line:

  JEVLIN_API_KEY="$(cat ./run.key)" \
    jevlin search -as-of 2026-03-01T00:00:00Z <query words>

mint flags:
  -as-of time       required: the cutoff every call of this key is served at
  -expires-at time  required: when the key stops working, at most 30 days
                    ahead and no later than the minting key's own expiry
  -out file         required: where the key is written, created 0600
  -searches n       how many searches it may run
  -reads n          how many page reads it may make
  -spend-micros n   how much it may spend, in micro-dollars
                    (at least one of the three is required, each 1 or more;
                    a budget left out is bounded only by the others and by
                    the project's limits — use -scopes to forbid a kind of
                    call)
  -scopes list      search, read, or both; unset, those the minting key holds
  -group-id id      the rollout group this run belongs to
  -label text       a name for the run, shown by list

flags on all three:
  -json         print one JSON envelope instead of the text
  -config file  the config to read (jevlin help config)

The service refuses with its own code: scope (a key without keys:mint),
run_keys_limit (the project already holds the most it may), rate_limited
(wait retry_after_ms), as_of_invalid and as_of_out_of_range, invalid_request,
malformed_json, reload_failed (retry), unknown_route (the deployment does not
serve run keys), run_key_not_found, run_key_not_revoked (its message names
the id to revoke by hand) and pinned_key_dated_only (a run key cannot mint).

examples:
  jevlin run-keys mint -as-of 2026-03-01T00:00:00Z \
    -expires-at 2026-12-21T00:00:00Z -searches 200 \
    -spend-micros 2000000 -label "run 7" -out ./run.key
  jevlin run-keys list
  jevlin run-keys revoke rk-1
`

const versionUsage = `usage: jevlin version

Prints this binary's version: a release prints its number, and a build from
source prints dev and the commit it was built from.

example:
  jevlin version
`

const hookUsage = `usage: jevlin hook <event> ...

Internal: the hook the coding agents run around a search, written into
their settings by jevlin agents install. It is not a command to run by hand,
and it prints nothing and exits 0 when anything goes wrong.
JEVLIN_TRACE=off turns traces off entirely.
`

const configHelp = `usage: jevlin help config

Which config a command reads, the first that applies:
  1. -config file, when given (setup, upgrade and uninstall take -home dir)
  2. JEVLIN_CONFIG
  3. the installation's own: $JEVLIN_HOME/jevlin.toml, else
     ~/.jevlin/jevlin.toml, when that file exists
  4. the built-in defaults
A jevlin.toml in the working directory is never read unless named. status
and doctor print the file they used, or say that none was found and the
built-in defaults are in use. connect refuses to run with no config file,
and says to run jevlin setup.

What it holds, as configuration format 1 (every key is optional):
  schema = 1
  [router]    url    the router every search goes to (api.jevlin.ai)
              tier   the tier a search carries when jevlin agents tier
                     saved none
  [platform]  url    the portal a printed claim link must be on; it is
                     never contacted (platform.jevlin.ai)
  [agents]    url    where connect registers and checks the claim
                     (agents-v1.jevlin.ai)
  [search]    trace     false sends no trace and no turn end, as
                        JEVLIN_TRACE=off does (default true)
              turn_end  true sends, when a turn that searched ends, what
                        you asked, the answer and each tool's name and
                        outcome; setup writes it into a config it
                        creates, and a config without it sends none
              state_dir and sessions_dir
  [update]    mode   "apply" (the default), "notify" or "off"
A config with no schema line is from an older jevlin, and every command
says to run jevlin setup, which sets it aside and writes a new one.

environment:
  JEVLIN_CONFIG          the config to read, as above
  JEVLIN_HOME            the installation directory (default ~/.jevlin)
  JEVLIN_ROUTER_URL      replaces [router] url for one run
  JEVLIN_PLATFORM_URL    replaces [platform] url for one run
  JEVLIN_AGENTS_API_URL  replaces [agents] url for one run
  JEVLIN_API_KEY         the sr- key a search sends, instead of the stored
                         one; only to this installation's router
  JEVLIN_TRACE=off       send no trace and no turn end, whatever the
                         config says

Searches use JEVLIN_API_KEY when it is set, else the key connect or login
stored; jevlin login -show says which. docs/reference.md#config has more.
`

const tracesUsage = `usage: jevlin traces list [-limit n] [-before x] [-since t] [-until t]
                          [-json] [-config file]
       jevlin traces get <trace-id> [-json] [-config file]

Reads back what the router stored of the project's searches: all of them,
whoever's key made them, queries and results included. list prints one page
of summaries, newest first; get prints one stored response. Reading spends
nothing. Needs a key with the read scope.

flags:
  -limit n      list: traces on a page (the router's default when left out)
  -before x     list: the next_before of the previous page, or an RFC 3339
                time
  -since time   list: only searches at or after this RFC 3339 time
  -until time   list: only searches before this RFC 3339 time
  -json         print one JSON envelope instead of the router's JSON
  -config file  the config to read (jevlin help config)

examples:
  jevlin traces list -limit 20
  jevlin traces get 0197f3a2-7c1e-7d2b-9a44-2f6c1b0e8a11
`

const feedbackUsage = `usage: jevlin feedback -trace-id id -type name [-url u] [-provider p]
                       [-json] [-config file]

Tells the router what became of a search: one event about one of your own
traces. The id is the search's request_id. The router refuses a type it does
not know, and a trace it no longer keeps (trace_not_found).

flags:
  -trace-id id    required: the search's request_id
  -type name      required: result.fetched, result.cited, result.rejected,
                  query.reformulated, session.abandoned, answer.accepted,
                  judge.agree or judge.disagree
  -url u          the result's URL; required for the result.* types
  -provider p     the engine the result came from
  -json           print one JSON envelope instead of the line
  -config file    the config to read (jevlin help config)

examples:
  jevlin feedback -trace-id 0197f3a2-7c1e-7d2b-9a44-2f6c1b0e8a11 \
    -type result.cited -url https://go.dev/doc/
`
