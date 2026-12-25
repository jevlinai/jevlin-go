# Changelog

One heading per tag, newest first, each beginning `## vX.Y.Z — YYYY-MM-DD`. See
`docs/RELEASING.md` for how a release actually gets cut. `goreleaser`'s auto-generated
changelog (from `git log` between tags) already covers the mechanical commit-by-commit
record — what belongs here is the handful of things a participant or operator should be
told in plain language, that a list of commit subjects wouldn't make obvious on its own.

An entry describes the release it sits under, as that release behaved. A later release
superseding something does not make the older entry wrong, and older entries are not
rewritten to match newer behaviour; the newer entry says what changed.

## v0.10.1 — 2026-12-25

This release reads every configuration 0.10.0 reads and changes none, and it changes nothing a
search sends. Under the default `[update] mode = "apply"` a native installation of 0.10.0
installs it on its own at its daily check; from 0.9 or earlier, run `jevlin upgrade`. After an
npm update there is nothing to run.

- **`jevlin login -show` no longer says a key was verified when it was not.** It said "verified
  against" the router for every stored key, one stored with `-no-verify` included. It now says
  which router the key is stored for.

## v0.10.0 — 2026-12-24

This release reads every configuration 0.9.0 reads and changes none, and a search or fetch that
uses none of the new flags and fields sends exactly what it sent before. Two things that used to
pass are refused now, both because they did something other than what was asked: a flag such as
`--as-of` after the query words, and an MCP message that names a member twice.

**It does not install itself.** It is a new minor release, which the daily check only records:
`jevlin status` and `jevlin doctor` say it is available, and `jevlin upgrade` installs it. After an
npm update there is nothing to run.

- **`jevlin account`** says what the router knows about this key and its project, and
  **`jevlin fast-sets`** which fast presets it offers.
- **`jevlin rollouts summary | export | outcome set | outcome delete`** reads what the router kept
  of the searches and reads tagged with a rollout, and writes or removes their outcomes.
- **`-use`** on `jevlin search`, and `use` in a `--stdin` search or read, says what a dated
  request's pages are for: `training`, `evaluation` or `serving`.
- **Managed rollouts.** `jevlin rollouts managed create | delete` makes and removes a rollout the
  router runs, pinned to one cutoff and held to its budgets; `search --stdin` and `fetch --stdin`
  take `rollout_handle` and `tool_id` to call inside it, sending only the body the router takes
  for one and refusing anything else before it is sent; `rollouts outcome set -rollout-handle`
  closes it, and `rollouts summary` and `export` take `-view managed` and `-rollout-handle`. The
  MCP `search` and `fetch` tools offer neither field, nor `use`, and refuse a call naming one.
- **`jevlin traces list | get`** reads back the searches the router stored for the project, and
  **`jevlin feedback`** tells it what became of one search's results.
- **`jevlin limits set`** changes the project's own daily, weekly and monthly spend caps, with a
  key that has the `limits` scope. A window left out stays as it is, and `0` clears it. It is for
  a person: no skill, agent guidance or MCP tool names it, nor `traces`.
- **A dated search says what it knows about each result's date.** Every citation and merged page
  of a dated search carries the service's own statement — `published_before` (a day before the
  cutoff's day), `same_day` (the cutoff's day, which may be after the cutoff time) or `undated`
  (no engine gave it a date). `-format model` prints it as a `date:` line under the result, naming
  the listing's own publication date where the service gave one; `-format json` already printed
  the service's bytes; the `--stdin` envelope carries it on citations and merged pages. A dated
  search the service answers without the evidence prints exactly what it printed before, and so
  does every live search in `-format model` and `-format json`, which four golden files hold.
  One thing is new on a live search: citations in the `--stdin` **full** view now also carry
  `published` where the service sends one, which it does on live searches too. The default
  (merged) view has no citations, so its envelope is unchanged.
- **`jevlin search -undated drop`** asks a dated search to leave out the pages no engine dated,
  so every page left has a known date on or before the cutoff's day; `keep` is the default and
  the flag may be left out entirely, which sends the request this client always sent. The value
  must be `keep` or `drop`. A search with `-undated` and no `-as-of` is still sent: a pinned run
  key carries its own cutoff and the key is an opaque string here, so refusing locally would
  block the one case the drop exists for — the service answers `undated_requires_as_of` when
  there is no cutoff at all, and `undated_invalid` for a value it does not take. A `--stdin`
  request carries `"undated"` itself, `"keep"` or `"drop"`, refused here as `undated_invalid`
  for any other value, for `null`, for a non-string and for the field named twice; the `mcp`
  search tool takes it too. A service that does not serve the field yet refuses the whole body
  as `400 malformed_json`, which names nothing, so one line on stderr says the service does not
  take `-undated` yet — the call still exits 3 with the service's own code.
- **`jevlin run-keys mint | list | revoke`** makes a run its own pinned key: every search or
  page read it makes is served at one cutoff, inside the budgets given (`-searches`, `-reads`,
  `-spend-micros`, at least one, each `1` or more), until `-expires-at`. A budget **left out**
  is bounded only by the other budgets and the project's own limits, which is what the service
  reads an absent field as, and `-scopes` is how to forbid a kind of call; `0` is refused here,
  since at the service it means *no budget of that kind* and would do the opposite of what
  passing it looks like. Minting needs a key issued with the `keys:mint` scope, which no key
  holds by default and which the key this installation already holds is therefore unlikely to
  be: `JEVLIN_API_KEY=…` supplies one for a single command, held to this installation's router
  as every other sender's key is. **The minted key goes to the file
  named by `-out` and nowhere else**: the file is created owner-only before the request is
  sent, so a secret is never read from the wire with nowhere safe to put it; it is removed
  again if the mint is refused; a key the file could not take is revoked at once and its id is
  printed either way. The key is never printed, never written to `credentials.json`, and
  never accepted in a command line — an argument that looks like one is refused without being
  echoed back — the flag package's own echo of a refused value is discarded, and the line this
  command prints in its place is redacted. Give it to a run through the environment:
  `JEVLIN_API_KEY="$(cat ./run.key)" jevlin search -as-of … <query>`; the line the mint prints
  for pasting quotes both values for the shell.

  **A deployment that does not serve run keys** answers all three routes
  `404 unknown_route`, which is reported as `report` with a message saying so, not as something
  a different input would fix. A failure after the request left — a timeout, a dropped
  connection, a 201 that is not JSON or carries no key — says that a key may have been minted
  and to check `run-keys list`, because its secret is lost but it holds a live slot until it
  expires. A revoke is reported as done only when the service answered with the id that was
  sent and `revoked: true`; anything else is an unexpected answer, exit 4. The service's own
  diagnostics are bounded and redacted before they reach the terminal, as they already were in
  the envelope, where they are now attributed to `router` rather than `client`. `list` keeps
  the service's `revoked` and `last_used` fields, and shows revoked and expired as the two
  states they are.
- **A refusal for a limit says what happened and what clears it.** `jevlin search`, `search --stdin`,
  `fetch --stdin`, `decide --stdin` and the MCP tools say the same thing, from one place, for each
  code the router documents for a limit. Out of credit (`credits_exhausted`) names the top-up address
  from `[platform] url`, which a config naming none resolves to the compiled portal. `spend_ceiling`
  says it is the daily ceiling, a cap set on the account, or what running requests hold until they
  settle, and that the cap reached resets at the start of the next UTC day, week or month;
  `concurrency` says it is requests in flight or no room for a new idempotency key, which can happen
  with nothing running. `search_credit_only` points to the console for the week's allowance and its
  reset. `budget_exceeded` offers the remedy the surface has: a cheaper `-tier`, if one is available,
  on the command line; fewer `providers`, or a cheaper tier the person chooses with `jevlin agents
  tier`, for a machine search; and none for fetch and decide. `rate_limited`, `paused`, `overloaded`,
  `spend_unavailable` and `ledger_unavailable` say how long to wait. `rate_limited`, `spend_ceiling`
  and `concurrency` end with one conditional sentence: if this is an unclaimed agent's key, claiming
  the agent raises these limits, and a person runs `jevlin connect` for the claim link. No refusal
  carries a claim link, and the message is worded from the router's answer and the config alone. A
  code the client does not know keeps the bare `HTTP <status>` line, and a 429 carrying `Retry-After`
  the router's retry time, as before. The machine envelope's schema and typed header are unchanged.
  For these codes the sentence is `error.message` with `source` `client`, and a mapped refusal now
  fills the optional `error` even when the router sent no message, where the envelope used to omit it.
- **Cursor plugin manifest.** `plugin/.cursor-plugin/plugin.json` sits beside the Claude and
  portable manifests, so Cursor installs the setup skill from this repository and, once listed,
  from its Marketplace. Preflight holds it to the release's version with the other three.
- **Rollout tags.** A search can carry the rollout of a training or evaluation run it belongs to:
  `"rollout": {"question_id": "...", "group_id": "...", "rollout_id": "..."}` in a
  `search --stdin` request or the MCP `search` tool, or at a terminal
  `jevlin search --rollout-question ... --rollout-group ... --rollout-id ... <query words>`, with
  `group_id` optional and each id 1 to 128 characters of `A-Z`, `a-z`, `0-9`, `.`, `_`, `:` and
  `-`. The router keeps the tag with the search, for an account that keeps content, and groups
  the searches of one rollout for its rollout summary and export; the tag changes nothing about
  the results. A tag of any other shape is refused before anything is sent (`rollout_invalid`),
  never dropped, and neither retry a search may make leaves it out; on the command line the
  flags go before the query words, and one after them, as `--rollout-id r1` or
  `--rollout-id=r1`, is refused, while after `--` every word is searched as text. A search
  without a tag sends exactly what it sent before.
- **Rollout tags on a read.** The same `"rollout"` goes on a `fetch --stdin` request and the MCP
  `fetch` tool, held to the same rule by the same code, with the same refusals; `fetch` has no
  command-line form, so it has no flags. For an account that keeps content the router keeps each
  page of a tagged read as a step of kind `"read"` of that rollout, with no page content, and the
  step's `cost_micros` and the totals' `read_cost_micros` are what the ledger bills you: 0 for a
  read on your own provider key. A read without a tag sends exactly what it sent before.
- **`jevlin mcp` refuses a member named twice.** A `tools/call` whose `params` carry
  `"arguments"` or `"name"` twice, in any case or spelling, is refused as invalid params, and a
  message carrying `"params"`, `"method"`, `"id"` or `"jsonrpc"` twice as an invalid request.
  Each used to be read as the last of the two, so a tagged search could run untagged with no
  error.
- **`jevlin search` refuses `--as-of` after the query words.** The flag parser stops at the
  first query word, so `jevlin search what changed --as-of 2026-11-05` searched those five words
  live, with no cutoff, and said nothing. `--as-of` there is now refused, exit 2, with nothing
  sent, as a rollout flag there is, and so are the other flags that change what is sent:
  `--fresh`, which would have let a cached result through, `-tier` and `-view`. Each is refused
  with one dash or two and with or without `=value`; after `--` every word is still searched as
  text, and `-config`, `-format` and `-timeout` after the query words are still searched for as
  words.

What was checked: a macOS build of the merged code ran against the live service on 2026-12-24, in a
home directory of its own: the account, fast presets and stored searches; dated search with
`-undated` and `-use`; dated reads; rollout tags, outcomes, summary and export; a managed rollout
from create to delete, past its search budget; a run key from mint to revoke, past its search
budget; feedback; and the MCP server's search and refusals. Not run live: `limits set`, `use` on a
page read, a rollout tag or `undated` through the MCP server, the refusals for a limit other than
`rate_limited`, and the Cursor manifest in Cursor. No provider adapter changed, so none was smoked
again.

## v0.9.0 — 2026-11-27

This release reads every configuration 0.8.3 reads and changes none, and a search or fetch that
does not ask for `as_of` sends exactly what it sent before. Under the default `[update] mode =
"apply"` a native installation's daily check installs it on its own; after an npm update there is
nothing to run.

- **Dated search and dated reads (`as_of`).** A search can ask for the web as it was saved at or
  before an instant, up to 365 days back, for evaluating or backtesting against questions whose
  answers came later: `"as_of"` in a `search --stdin` request or the MCP `search` tool, or
  `jevlin search --as-of 2026-03-01T12:00:00Z ...` at a terminal. The answer echoes the cutoff in
  `result.as_of` and says in `result.filters_applied.as_of` how many results were dropped for a
  later publication date; the human forms say both. Fewer results, or none, is a valid answer. The
  same `as_of` on `fetch --stdin` and the MCP `fetch` tool reads each page as saved by then; a page
  with no saved copy comes back `failed` with reason `not_saved_at_as_of`, and a site whose saved
  copies cannot be read `failed` with `blocked`, neither an error. An empty `as_of`, or one beside
  `recency`, is refused before anything is sent; every other refusal is the router's own
  `as_of_*` code under its usual class, and a `429 as_of_rate_limited` carries `retry_after_ms`.
  The router serves dated searches only where it turns them on, and answers `as_of_not_enabled`
  elsewhere.
- The router now refuses a request body with anything after its one JSON value
  (`400 malformed_json`). This client sends exactly one value in every request, so nothing changes
  here.

**What was checked.** No host adapter changed. `as_of` is tested against the answers the router's
own search and fetch handlers write for a dated search and a dated read, and every refusal against
the router's codes. On 27 November a build of this release ran against the live router from a
throwaway installation, directly and through `jevlin mcp` over stdio: dated searches in both human
forms and through `--stdin`, the cutoff echoed and normalized to UTC; dated reads with `ok`,
`blocked` and `not_saved_at_as_of` pages; the refusals `as_of_invalid`, `as_of_out_of_range`,
`as_of_conflict` and `as_of_unsupported_for_selection`, and this client's own; `as_of_rate_limited`
with `retry_after_ms` under a burst of calls; and a repeated dated search served from the cache.
`as_of_not_enabled` and `as_of_requires_platform_key` were not run live, since the live router
serves dated searches and the account has no key of its own for them. The refusal of a repeated
`as_of`, added after that run, is this client's and is held by its tests.

## v0.8.3 — 2026-11-25

This release reads every configuration 0.8.2 reads and changes none, and it changes nothing a
search sends. Under the default `[update] mode = "apply"` a native installation's daily check
installs it on its own; after an npm update there is nothing to run.

- **`jevlin limits` shows the spend caps you set.** It read them from the wrong place in the
  router's answer, so every cap read "not reported" and `limits -json` carried none of them;
  today's spend and ceiling were right.
- `jevlin status` prints every value in one column. The `turn end:` line, added in 0.8.1,
  sat one column to the right of the others, and the `agent:` line one to the left.
- `jevlin uninstall -dry-run` names as left only the lock files the real run leaves. With
  `-purge-state` it also listed `setup.lock` and `state/connect.lock`, which the purge
  removes, and with `-binary` the binary's update lock, which goes with the binary.
- A turn report whose sender never ran, after a sleep, a shutdown or an upgrade mid-turn, no
  longer stays in `sessions/` for good: the next search an agent makes with turn reports on
  removes one more than an hour old.
- `jevlin agents install` with stdin from `/dev/null`, or `NUL` on Windows, no longer asks
  `Proceed?` of nobody and then reports the question unanswered. It takes the path a run with
  no terminal takes, as `setup` and `uninstall` already did, so for Codex it prints the lines a
  yes would write.
- Removing jevlin's Codex hooks says that Codex's record of your approval stays in
  `config.toml` only when there is one, as `jevlin agents status` reports it; when it cannot
  tell, it says that instead.
- When Codex had written a table of its own inside jevlin's region of `~/.codex/config.toml`,
  uninstall keeps the table where the region was and now leaves a blank line between it and
  the next table, as Codex lays its tables out.

**What was checked.** No host adapter changed. The `status` and `uninstall -dry-run` fixes
answer what a run of 0.8.2 on Linux (Ubuntu 26.04) found before it was released; the limits
fix is tested against the answer the router's own handler writes.

## v0.8.2 — 2026-11-15

This release reads every configuration 0.8.1 reads and changes none. Under the default `[update]
mode = "apply"` a native installation's daily check installs it on its own and re-renders the
opencode plugin of an installation that set opencode up, which is what makes it load on opencode 2;
after an npm update, `jevlin agents install` does.

- **The opencode plugin runs on opencode 2 as well as opencode 1.** One file serves both. On
  opencode 2 the trace reaches the search through the environment of the shell the call starts,
  so the command shown and approved is the one the agent wrote, and a trace prepared for one
  session is refused in another session's shell. A plugin file written by jevlin 0.7.0 or earlier
  does not load on opencode 2; run `jevlin agents install` again. A one-shot `opencode run` on
  opencode 2 can exit before its turn is reported (`docs/agents.md`, opencode).

**Which parts were live-smoked.** On 14 November, from #167 merged with 0.8.1's `main`: the
plugin in real opencode sessions on opencode 2.3.0 and 2.2.7 and on opencode 1.18.20 (macOS), and
on opencode 1.18.31 under PowerShell and Git Bash (Windows 11), each search traced with its
session, turn and call and each turn report matching them, with vendor tokens redacted in both;
against a loopback router and model. opencode 2 was not run on Windows.

## v0.8.1 — 2026-11-14

This release reads every configuration 0.8.0 reads, and an existing installation's config is not
changed: its turn end stays off unless the config says `turn_end = true`. It is a patch release,
so under the default `[update] mode = "apply"` a native installation's daily check installs it on
its own and re-renders the skills and hooks of the agents it set up; after an npm update,
`jevlin agents install` does. 0.8.0 refuses a key it does not know, so a config that sets the
new `trace` key must lose that line before `jevlin upgrade -rollback` puts 0.8.0 back.

- **New installations send the turn end; existing ones are unchanged.** A config `jevlin setup`
  creates now has `[search] turn_end = true`, so a turn that searched also sends what you asked,
  the assistant's text and its final answer, each tool's name, duration and outcome (never its
  input or output), and the model and token counts; `turn_end = false` under `[search]` stops
  that, the new `trace = false` there or `JEVLIN_TRACE=off` stops it and the trace, and a config
  without the line, which is every config an earlier version wrote, still sends none. Setup says
  this, with the config's path, where it used to print two lines about "search context".
- **Cursor no longer sends the model's reasoning.** The trace's text under Cursor is its reply;
  `afterAgentThought` still runs, from hooks files already installed, and records nothing.
- **Cursor's trace no longer carries the previous turn's reply.** Cursor's reply was kept until
  the next one replaced it, so the first search of a new turn, before Cursor had replied in that
  turn, sent the previous turn's reply as the text that led to the search. A reply now goes only
  with a search of the turn it was written in; a search before any reply of its turn carries no
  text.
- **`jevlin status` shows the trace and the turn end**, each on or off and why (`status -json`
  carries them as `trace` and `turn_end`), and under an unclaimed agent it says that `jevlin
  connect` records a claim made on the website.
- **Setup's closing message says which agents to restart, first.** Claude Code picks up the new
  skill and hooks in a session already open; every other agent it set up is still told to
  restart. An agent whose files could not be written is named among the failures, not told to
  restart.
- **The skill no longer asks for an `objective` on every search.** The field is experimental:
  the router is still testing how it uses one. The skill now lists it as optional and its example
  request leaves it out, where 0.8.0 asked for one with every search; `search --stdin` and the
  MCP `search` tool still accept it as before. An installed skill takes the new text the next time
  it is rendered, by `jevlin setup`, `jevlin agents install` or an upgrade.
- **Setup and `jevlin connect` say when they are waiting for the claim.** After the claim link
  they printed nothing for up to three minutes, which read as a hang. One line now says how long
  the wait lasts and what Ctrl-C does: in setup it ends setup before the environment and coding
  agents steps, which running setup again finishes; in a bare `connect` it stops the wait, and
  the next search or connect completes the claim. Setup then says the wait was interrupted and the
  key is stored, where it used to report "connect failed ... when that is fixed".
- **A claim seen by setup or `jevlin connect` points to the tiers it opened.** Searches stay on
  the fast tier after a claim, and nothing said that `balanced` and `max` were now open. The line
  after `claimed` names them and the two ways to choose one, `jevlin agents tier <tier>` and
  `/jevlin tier <tier>` in the agent. A claim connect could not record locally is not followed by
  that line.
- **A purge names what it leaves in `bin/`.** `uninstall -purge-state` listed what it left in the
  installation directory but skipped `bin/` as a whole, so a `jevlin-0.6.1` an earlier installer
  kept there, or a `jevlin.new` the install script could not remove, was never named. It now
  lists `bin/`'s entries too, in the dry run and the real run, with and without `-binary`, all
  but the binary, its `.previous`, the self-updater's staging files and the update lock.
- **The scrub removes more credential shapes, and payment card numbers.** Before a trace or a
  turn end leaves the machine, Google API keys, Slack tokens and the secret path of a Slack
  webhook URL, GitLab, npm, Hugging Face and PyPI tokens are now removed, as Stripe, GitHub and
  AWS keys already were; this client's own log lines lose them too. A payment card number goes
  from the trace and the turn end: 13 to 19 digits that pass the Luhn check and start as a card
  network's do, in one run or grouped by spaces or dashes as cards are printed. A long number of
  that shape with nothing joined to it, such as a decimal id, goes with them; one joined by a
  dash to more digits or letters, as in `build-12-4111-1111-1111-1111` or a version suffix, is
  part of another identifier and stays. `docs/privacy.md` lists them.
- **A successful `setup` or `agents install` acknowledges the installation.** A run that writes
  an agent's skill or hooks sends one empty request, with the installation's key, to the
  configured agents API. This best-effort request never changes the command result; the platform
  counts an installation only after account claim and Analytics consent. `docs/privacy.md` lists
  it.
- **The npm install unpacks on Windows when started from PowerShell 7.** The postinstall runs
  Windows PowerShell to unpack the release, and under PowerShell 7 it inherited a module path
  that put PowerShell 7's `Expand-Archive` first, which fails there with "Cannot find an overload
  for ExtractToDirectory". The postinstall now leaves that path out, so Windows PowerShell uses
  its own.
- **The help is an index, and each command has its own.** `jevlin help` lists the commands, one
  line each, with examples, where it was a 157-line page of paragraphs. `jevlin help <command>`
  and `jevlin <command> -h` show that command's usage, flags as a table, examples and, for the
  commands an agent calls, the request and the exit status; `jevlin help config` holds what the
  index used to say about the config. `jevlin help search` used to print the index, `search -h`
  and the other commands that had no help of their own printed Go's list of flag defaults and
  exited 2, and `version -h` printed the version; each now prints its help and exits 0, and a
  flag that does not parse shows the command's help. `jevlin agents <subcommand> -h` shows the
  agents help only for a subcommand that exists; a misspelled one is reported and exits 2.

**Which parts were live-smoked.** None, before the tag: the turn end on a fresh setup, the `trace`
switch, Cursor's thought hook recording nothing and its reply going only with a search of its own
turn, the claim-wait and tiers lines, the new scrub shapes and the installation acknowledgment
are tested against loopback stubs only.

## v0.8.0 — 2026-11-11

This release reads the same configuration as 0.7.0, so nothing needs to run after installing it:
a native upgrade rewrites the skills and hooks of the agents this installation set up, and after
an npm update `jevlin agents install` does.

- **The skill asks for an `objective` on every search.** Its request list described the field
  but said it does not reorder the list, and never asked for one. It now says to send, with
  every search, one sentence on what you are trying to find out: the indexes that accept a goal
  use it, and so does the router when it orders the pool. `docs/reference.md` says the same.
  An installed skill takes the new text the next time it is rendered, by `jevlin setup`,
  `jevlin agents install` or an upgrade.
- **`jevlin decide` asks a decision model typed questions about a state, where the router
  offers it.** `jevlin decide --stdin` takes one version-1 request (a `model`, a `state` and
  named `questions`) and answers with one envelope whose `result.answers` holds the model's
  answer to each question, a refusal included, as the router sent it; `jevlin decide --models`
  lists the models with each one's price and whether this account can call it. The state and
  questions reach the router byte for byte. A decision is billed, and the client never sends
  one twice. A router without decisions answers `decisions_not_supported`. The agents' skill
  does not teach it yet. `docs/reference.md` has the request, the result and every failure's
  action.
- **`jevlin mcp` serves search, fetch and decide as MCP tools.** It is an MCP server over stdio
  that offers `search --stdin`, `fetch --stdin`, `decide --stdin` and `decide --models` as the
  tools `search`, `fetch`, `decide` and `decide_models`, for a host that prefers MCP to a shell
  skill. A tool answers with the same envelope the command prints, and a
  refused request or a call before setup is a tool result with `isError` set. It runs only while
  a host holds it open. Setup does not register it; the reference shows the lines for Claude
  Code, Codex and Cursor.
- **`jevlin upgrade -rollback` says when the older binary cannot read the config.** After setup
  has moved an installation to configuration format 1, a rollback to a release older than 0.7.0
  succeeded and then every command of that release failed with "unknown key(s)". A rollback in
  that state now says so: the config is format 1, which the release rolled back to does not
  read, the older configuration is where setup set it aside (`jevlin.toml.old`, or the
  highest-numbered `jevlin.toml.old.N` when that name was taken), and setup moved the key and
  registration beside the state directory. It names the two ways out, rolling back again or
  moving the older configuration and the key back by hand, and moves nothing itself. A rollback
  to 0.7.0 or later says nothing, since that release reads the file.
- **`search --stdin` and `fetch --stdin` refuse a field in another case.** Go's JSON decoder
  matches a field name without regard to case, so a key spelled `QUERY` was read as `query`,
  and beside `query` it replaced it. Every top-level key must now be spelled exactly as the
  request defines it, as `decide --stdin` already required; anything else is `unknown_field`
  naming the key, exit 2, `fix_input`, and the router is never called. A `VERSION` key is
  `unknown_field` whatever its value. Through `jevlin mcp` the tools answer the same way.
- **The reference names the router's `402 search_credit_only`.** A router may answer a fetch or
  a decision with it when the credit left is the part of the weekly allowance kept for search:
  search still works, and fetch and decisions resume at the weekly reset or when credit is
  added. The client already carried the router's code with `report`, exit 3, not retryable;
  the fetch and decide failure tables in `docs/reference.md` now list it.

**Which parts were live-smoked.** On 2026-11-11, from this release's head: `jevlin mcp` through
Claude Code, Codex and Cursor's agent, each driving all four tools and one refused call; and
`jevlin decide` against the beta router, the models list, decisions on all three vendors, a
decision over fetched pages, and every client-side refusal. The live router does not serve
decisions yet.

## v0.7.0 — 2026-11-03

Run `jevlin setup` after installing this version. It reads only configuration format 1, and
sets a config from any earlier version aside before writing one.

**Upgrading from 0.6.1.** `jevlin upgrade`, or a fresh install, puts the new binary in place.
Nothing else changes until `jevlin setup` runs, and it is the only command that moves the
configuration: every other command, `search` included, stops with "this configuration is from
an older jevlin; run `jevlin setup`", and the agents' hooks keep failing open, never
failing the agent's own tool call. A native 0.6.1 install that updates itself at its daily
check can take this release the same way, so expect that message after it and run
`jevlin setup`. Setup sets
the old `jevlin.toml` aside as `jevlin.toml.old` (`jevlin.toml.old.1` and so on if the name is
taken), writes a format-1 `jevlin.toml` that keeps the router, portal and agents API addresses
and the state and sessions directories the old file named, and keeps the registration and the
stored key without registering again. It then rewrites the skills and hooks of the agents it
finds, so none of the old text is left: Claude Code's Stop hook is now `hook stop`
rather than `hook flush`, and Codex's permission profile no longer grants the `intake` and
`spool` directories. A setting you changed by hand in the old file is not carried over; copy
it under its format-1 key.

**Rolling back.** `jevlin upgrade -rollback` swaps the binary and does not touch the
configuration. 0.6.1 then refuses the format-1 file, saying
`unknown key(s): schema, router, router.url, platform.url, agents, agents.url, search, search.state_dir, search.sessions_dir`
(after `config file <path>:`). To go back, put `jevlin.toml.old` over `jevlin.toml`, then run
0.6.1's `jevlin setup` to write its agent files again.

**Left behind from 0.6.x.** This release never reads these and does not remove them; they are
safe to delete by hand: `state/mining_decision.json`, the `intake` and `spool` directories and
`flush.lock` in the jevlin home (where 0.6.1's setup put them; the old config's `intake_dir`
and `spool_dir` say where yours are). `intake` and `spool` hold records 0.6.x had not yet sent,
and nothing sends them now. A `wallet` directory and a `payout.json` are also left alone: the
wallet holds a key that is recoverable only with its 24 words, so keep it until you have moved
anything it holds.

**Which agents were live-smoked.** Claude Code, Codex and Cursor on macOS, and Claude Code,
Codex, opencode, Pi and Hermes on Linux, were set up and searched by hand for this release
(setup, status, doctor and a search from a shell). Not live-smoked through the agent itself:
opencode, Pi and Hermes, and Windows end to end; their behaviour is held by tests and, on
Windows, by CI's runners alone. The installers were run live against a real GitHub release on
Windows 11, in Windows PowerShell 5.1 and PowerShell 7, and on macOS. This release's updater
has not run on a Windows machine with real-time antivirus on.

The client is supersearch only, and nothing in it is called a miner. Mining moved off the
client to the platform, which reconciles what the router served, so this client records,
spools and submits nothing about a search, holds no mining credential and no wallet, and
says nothing about mining in its envelope. Everything about search, the hooks, the agent
integrations, setup, connect, upgrade and uninstall is the code that shipped in 0.6.1 with
the mining calls taken out, not a rewrite. 0.6.1 is the last release with mining and remains
available; this client reads no 0.6.x configuration.

`jevlin connect`, and so setup, now prints the whole claim procedure for an unclaimed agent:
what works before the claim, the three steps (open the link, sign in or create an account,
check the agent's name and confirm) and the code to type at the claim page if the link does not
open, shown as `AB12-CD34`. The timeout line says search keeps working and the next search or
connect completes the claim.

`jevlin doctor` now checks "binary on PATH" for an installation whose binary is not at
`<home>/bin` too, by the running binary, instead of leaving the row out.

`jevlin search --fresh`, and `"cache": "refresh"` in a `--stdin` request, run a search live
instead of serving the router's result from the last 15 minutes; the answer says
`result.usage.cache_refresh`. Neither is a default, and the skill does not tell an agent to use them.

The installers, `install.sh`, `install.ps1` and `install.cmd`, now live in this repository's
`install/`, and jevlin.ai serves them from here. They always check the download against the
release's checksums, and its signature where a tool on the machine can, saying so when none
can; they start `jevlin setup` only at a terminal and otherwise print the command; they work in
Windows PowerShell 5.1 and PowerShell 7; and when a new binary does not run they leave the
installed one as it was.

- **Mining left the client.** `jevlin mining`, `enroll`, `join`, `provider`, `payout`,
  `wallet`, `earnings` and `flush` are gone, and so are the mining question at setup and
  connect, the mining decision, the health records, the intake and spool directories, the
  flush lock and the Authorization Server client. `connect` registers the agent, prints the
  claim link and polls until it is claimed; `status` reports the registration, the claim link
  and the release check; `doctor` checks the stored search key, the registration, the trace
  key, whether this copy is the latest release, the binary on PATH and, on Windows, state
  access, and leaves the state directory as it found it. `uninstall -purge-state` is
  confirmed by typing the installation path, and revokes nothing. The search envelope no
  longer carries a `mining` object; `search -no-flush` is gone; Claude Code's Stop hook is
  `jevlin hook stop`.
- **Configuration format 1.** `jevlin.toml` begins `schema = 1` and names each endpoint in its
  own section: `[router] url` and `tier`, `[platform] url`, `[agents] url`, then `[search]`
  (`state_dir`, `sessions_dir`, `turn_end`) and `[update] mode`. Every key is optional and
  defaults to the compiled value. A file that is not format 1 is refused with "this
  configuration is from an older jevlin; run `jevlin setup`" and is never reinterpreted; setup
  sets it aside as `jevlin.toml.old` and writes format 1. A format-1 file holding a key the
  format does not define is refused naming the key, and one whose schema line is mistyped or
  missing (a key spelled like `schema`, or a section no earlier version wrote) is refused and
  left, never set aside as an older file. `JEVLIN_ROUTER_URL`, `JEVLIN_PLATFORM_URL`
  and `JEVLIN_AGENTS_API_URL` now apply at runtime, to every command, under the file's URL
  rules. `[[provider]]`, `[search] router_url`, `[search] tier`, `[platform] base_url` and
  `[platform] agents_api_url` are gone, and so is the retired-portal alias: a claim link must
  be on exactly the `[platform] url` origin. The format follows the shape of jevlin-go PR 152
  (a schema line, then one section per endpoint), with a `[search]` table where that PR has
  `[mining]`; this file's keys are the ones above. Codex's permission profile grants the state and sessions
  directories and reaches the router and the agents API.
- **`JEVLIN_TRACE=off` turns the hooks off too.** The lineage hook wrote a bridge and a lineage
  file for search to drop; now it writes neither, so off means off entirely. Cursor's hooks keep
  no lineage file (and so none of the prompt, the reasoning or the answer) and label no search,
  and Codex's add no bridge and allow the search as it came. `0` and `false` work as `off` does,
  in the hooks as in the search.
- **Trace ids are derived under a new prefix.** The trace hashes a host's session, turn and
  call ids with the prefix `jevlin-trace-v1|`, so the session ids this version sends differ
  from those 0.6.x sent for the same host session. The opencode and Pi adapters hash the same
  way, and `jevlin setup` writes them again.
- **`credentials.json` is held to the record rules.** A field holding a character a terminal acts
  on makes the file unreadable, with a message that repeats none of it; an origin it records must
  have a plain ASCII host; and a key recording no router is bound by the installation's config
  file alone, never by `JEVLIN_ROUTER_URL`. `uninstall -purge-state` also removes the configs
  setup set aside (`jevlin.toml.old`, ...) and lists, by full path, what it left in the
  installation directory.
- **A hook entry this binary does not know is harmless.** A hook subcommand the binary
  does not recognize, a hook file and a binary of different versions, is named on stderr
  and exits 0 with nothing written or started, so the host's tool call goes on; it used to
  exit 2, which Claude Code reads from a PreToolUse hook as a block.
- **A claim code is a token.** The platform's `claim_code` is held to letters, digits, `-`
  and `_`, on the wire and in the records beside the stored key, so what `connect` and
  `status` print and ask you to type cannot be a sentence.
- **A leaner skill, fast presets, and Claude Code's one-line call.** The installed skill is two
  files for every host: `SKILL.md` keeps the search, the request and how to read the result, and
  a `reference.md` beside it holds the settings, the failure actions and the fields a result
  carries; Claude Code may read it without a question (a `Read` rule for the skill folder).
  `jevlin agents tier fast <preset>` stores which fast indexes a fast search runs, from the
  presets the router lists at `GET /v1/fast-sets`; a fast search sends it as `fast_set` only
  when that list names it, so a withdrawn name never fails a search, a name the router
  does not list is refused when it is set, and `jevlin agents tier status` lists the presets
  with their estimated price per search. An agent search (`search --stdin`) that sizes nothing
  asks for 500 characters of excerpt per page (`page_chars`, 200 to 4000, also accepted in the
  request) and, where the router's window would be larger (with `search_queries`, or on `max`),
  a 16-page list, so its output stays under about 20,000 characters on every tier. For Claude
  Code the skill teaches the search and fetch calls as one line, `... --stdin <<< '<request>'`,
  which the permission rules `jevlin agents install` writes match; Claude Code does not match a
  multi-line heredoc against them, so the call the skill taught before was refused in a headless
  session and asked about in an interactive one.
  A request holding an apostrophe or a `$` is written with the Write tool to a file in a
  `requests` folder beside the config and sent with `--stdin < <file>`, under an `Edit` and a
  `Read` rule for that folder. `jevlin setup` writes the new skill and rules.
- **The daily check installs patch releases only.** From this version on, the unattended check
  installs a newer release of the same minor version (0.7.0 to 0.7.1) as before, and leaves one
  of another minor (0.8.0) for you: it records it as available, `status` and `doctor` say it is
  a new minor release, and `jevlin upgrade` installs it. The check asks only for the latest
  release, so once that is another minor it finds no later patch of this one; `jevlin upgrade
  -version X.Y.Z` installs one by name. `[update] mode` is unchanged. A 0.6.x
  installation is governed by 0.6.x's own check, which installs this release (below).

  **Upgrade notes.** Moving from 0.6.x is `jevlin setup`. It sets the old config aside as
  `jevlin.toml.old`, writes `jevlin.toml` in configuration format 1 with the state and sessions
  directories, router, portal and agents API the old file named, keeps the registration and the
  search key, and rewrites the hooks and skills in place; any other setting changed by hand in
  the old file is copied over by hand, under its format-1 key. Files only the earlier version
  used are left untouched and never read; `jevlin uninstall -purge-state` does not remove them,
  and lists what it left in the installation directory by full path. One of them may hold a key
  the earlier version used, so look before deleting any of them. A native 0.6.x install with automatic updates on, the default, installs this
  version by itself at its next daily check, and then needs one `jevlin setup`: until it has,
  every command that reads the config says to run `jevlin setup`, the hooks run the agent's
  tool call without a lineage file, and the daily check goes on running. `jevlin upgrade
  -rollback` returns to 0.6.x and holds this version, so the next check does not install it
  again. Codex's permission block is rewritten by that `jevlin setup`, including one whose state
  root a moved `state_dir` put outside the installation directory, and not by the update
  itself: until setup runs, the block keeps what 0.6.x granted. `jevlin uninstall` run before
  setup removes the hooks and skills, which name the installation's binary and config, but
  leaves Codex's permission block, which it can attribute only through a config that loads; run
  `jevlin setup` first to have uninstall remove that too. An npm install is updated with `npm install -g @jevlinsearch/jevlin@latest`,
  then `jevlin setup`. The files a participant keeps (`credentials.json`, the registration
  journal, `claim.json`, the release check's record) live in the installation directory, the
  state directory's parent; 0.6.x kept them beside its intake directory, and where the two differ
  setup moves them, stopping before it changes anything if a file of the same name is there.

After `npm install -g`, setup puts npm's global `bin` directory on PATH, the directory holding
the `jevlin` command, and no longer the package directory holding the real binary, which made
the raw binary the command and later made setup and upgrade refuse it. It writes the startup
file the shell reads: `~/.zshrc` for zsh, `~/.bash_profile` for bash on macOS, `~/.bashrc` for
bash on Linux, fish's `config.fish` in fish syntax, and for any other shell only prints the
lines. It ends the shell step with the one command that makes the current terminal find
`jevlin`, and `jevlin doctor` now checks PATH for an npm install too.

## v0.6.1 — 2026-10-27

The skill every agent reads now says it is supersearch, and the client gains `jevlin fetch
--stdin`, which reads a page a search found in full; the skill teaches it, and teaches agents to
trust the filters the router reports. The search envelope gains the router's filter report, its
build and each page's `source_id`; nothing it carried before has changed. The skill's name, the
`/jevlin` commands and the flags a script already calls are the same, and "band" is now "tier"
in the text an agent reads. By default a native install on v0.6.0 takes this release at its
daily check; an npm install is updated with npm. This release's updater has not run on a
Windows machine with real-time antivirus on.

- **The skill is supersearch.** The skill every agent reads now says what it is: supersearch,
  one call that asks every engine in the set at once and returns one list where every result
  names the engines that found it, with a receipt per engine. Its heading is "Supersearch
  (jevlin)", its description opens with that, and a request that names supersearch means this
  search, as one that names jevlin does. The skill's name, the `/jevlin` commands and the package
  name are unchanged. The plugin manifests, the setup skill, the npm package and the READMEs say the
  same, and the agent-facing text says "tier" where it said "band", as the docs already do.

- **The envelope says which filters the router applied, and which build answered.** A router
  that holds a search's pages to its `recency` and `domain_filter` reports it, and
  `result.filters_applied` carries that report as the router sent it: the providers each filter
  went to and how many pages the router dropped for falling outside it.
  `result.decision.build` names the router build, and each page in `result.merged` carries the
  router's `source_id` once the router sends one.
- **`jevlin fetch --stdin` reads a page a search found, in full.** One JSON request names up
  to five pages, by the `source_id` a search returned or by URL, with an optional
  `max_chars`, `offset` and `query`; the envelope carries each page's text, in capped slices
  with a `next_offset` to read on. It needs a router with fetch on and an account that can
  fetch, and it serves only pages from the account's own recent searches; otherwise it says so
  (`fetch_not_supported`, `fetch_disabled`, `fetch_unavailable`, a page's `not_recent`). A page
  the upstream cut short says so with `truncated` and its `full_length`, and a failed page says
  why with `reason`: `upstream_failed` or `unrendered`. Claude Code, Cursor and Codex run the
  exact fetch the skill renders without asking, as they run the search; Claude Code's allow
  rules for it arrive when the upgrade refreshes the agent integrations. Like `search`, it sends
  the stored key only to the router recorded for it, and `JEVLIN_API_KEY` only to the
  installation's router.
- **The skill trusts a filter the router reports, and reads a page in full.** An agent is told
  that `result.filters_applied` means the router held every page to the filter, and that
  without it the router may not have, so it checks each page's date and host. It teaches
  reading `source_id`, and when to read a page in full with `jevlin fetch`: passing `query` for
  a page much longer than one slice, what a failed page's `reason` means, and that fetched text
  keeps a link's words but not its URL.

## v0.6.0 — 2026-10-25

The search envelope is smaller by default, and the stored key goes only to the hosts it was
issued for. With no `view` in the request, `search --stdin` now carries the router's merged
list alone, about a quarter of the bytes it did; an integration that reads `candidates` asks
for `"view":"full"`, which carries everything it did before. That change to the default
answer is why this is 0.6.0 and not a patch. The envelope also says when a search was
degraded. The key in `credentials.json` is sent only to the router and agents API recorded
for it, and `JEVLIN_API_KEY` only to the installation's router; a command given a config that
names another host stops before any request, with `key_origin_mismatch` in machine mode. By
default a native install on v0.5.0 takes this release at its daily check; an npm install is
updated with npm. This release's updater has not run on a Windows machine with real-time
antivirus on.

- **The stored key is sent only to the router and agents API recorded for it when connect
  stored it.** `connect` records both in `credentials.json`; a file from an earlier version
  belongs to the hosts of the installation's own config until a `connect` run under that config
  records them. A command given a config that names another host stops before any request and
  says which host the key belongs to. `JEVLIN_API_KEY` is held to the installation's router the
  same way, by `search`, `limits` and the turn end; to use another router, set `JEVLIN_CONFIG` to
  its config.
- **Claude Code's allow rules always name the installed config**, the default path when setup
  has not written it yet, and the next `agents install`, `setup` or upgrade replaces rules an
  earlier version wrote without one.
- **`jevlin search --stdin` answers in about a quarter of the bytes.** With no `view` in the
  request, the envelope now carries the router's merged list alone: no per-provider
  `candidates`, and each page without `excerpts` and `canonical_url`, which repeated its
  `snippet` and `url`. Each page's text arrives once instead of three times, and the envelope is
  what an agent's host puts into the model's context: on a recorded 12-page `balanced` search it
  went from 74 KB to 19 KB. An integration that reads `candidates`
  asks for `"view":"full"`, which carries everything it did before, unchanged, plus the new
  fields below.
- **The envelope says when a search was degraded.** `result.indexes` lists each index the
  router asked with its `status`, and `result.usage.deadline_hit` says the deadline cut the
  search short, so an agent can tell "nothing exists" from "an index timed out". Each page in
  `result.merged` now carries its `published` date when a provider gave one, and its
  `result_id`.
- **Two new request options**, `merged_limit` (1 to 50 pages) and `max_chars` (the merged
  list's total characters of page text), let an agent ask for more pages when a first pass
  looks thin, or for less text.
- **The skill is corrected.** It no longer says `fast` answers in about a second, and it no
  longer says `recency` and `domain_filter` are passed to every provider: the router does not
  yet apply them everywhere, so an agent is told to treat results as unfiltered and check each
  page's date and host. It teaches reading `found_by` and `votes`, `matched_terms`,
  `published`, `result.indexes` and `merged_total` against `merged_limit`.

## v0.5.0 — 2026-10-24

Built with Go 1.27, and the first release that needs macOS 13 Ventura or later; that is why it
is 0.5.0 and not a patch. On Windows it fixes what a live soak of every agent on one machine
found: opencode started from Git Bash, a Pi search in a long conversation, Pi's trace sending
a tool's output as the assistant's own words, and a setup run from the npm copy over a native
install, which doubled every hook. `doctor` now names the copy a bare `jevlin` runs. A setup
skill is published on skills.sh and on Claude Code's, Codex's and Cursor's plugin
marketplaces. By default a native install on v0.4.3 takes this release by itself at its daily
check, and the upgrade rewrites the skill and hooks of each agent it set up; an npm install is
updated with npm, then `jevlin agents install`. If you are on macOS 12, stay on v0.4.3. A
native install's upgrade should refuse this release there (not yet tried on macOS 12); with
npm, pin `@jevlinsearch/jevlin@0.4.3`. The Windows fixes were run live on the soak machine.
The check that keeps an npm copy's hooks off an older native binary was not; nor has this
release's updater run on a Windows machine with real-time antivirus on.

- **opencode started from Git Bash on Windows searches again.** opencode started from a
  terminal like Git Bash runs its commands in bash, and the search's trace prefix is now
  written for the shell opencode actually resolved rather than the one the installer guessed
  from the OS. Started from Git Bash, every search used to fail outright. Found in a live
  Windows soak of every agent on one machine, as are the next four.
- **A long conversation no longer stops a Pi search on Windows.** The search silently did not
  run, because the trace rode inside the command and Windows delivers nothing past a length
  limit. The trace is now budgeted to the host's command line, keeping the newest words, and a
  command already at the limit goes out untraced rather than not at all. Pi's limit was
  measured; the other hosts on Windows are held to the operating system's own limit and have
  not been measured yet.
- **Pi's trace sends only the assistant's words.** When the assistant wrote none before a
  search, Pi's trace sent the previous tool's output as if it were the assistant's own; only
  assistant text is sent now.
- **Setup from the npm copy over a native install no longer doubles every hook.** It used to
  stand a second copy of every hook beside the first and flip the skill to the npm path. The
  npm copy now recognizes the installation's own binary, and a machine already carrying both
  sets collapses them to one on the next install. The hooks and the skill name the
  installation's binary when it is the same release as the npm copy or newer; when it is
  older, or its release cannot be read, they name the npm copy, and the install says to
  upgrade the installation's binary and install again.
- **`doctor` names the copy a bare `jevlin` runs.** The new `binary on PATH` check: npm's
  shim standing earlier on PATH than `~/.jevlin/bin` is how a setup from the npm copy happens
  without meaning to.
- The two PowerShell 5.1 stdin tests no longer insist on a byte-order mark that only some
  Windows builds emit.
- **macOS 13 Ventura or later.** Built with Go 1.27, the binary no longer runs on macOS 12
  Monterey, which Apple stopped updating in 2024. Linux and Windows are unchanged.
- **A setup skill on the marketplaces.** `plugin/skills/jevlin/SKILL.md`, the manifests beside it
  (`plugin/.claude-plugin/plugin.json`, `plugin/plugin.json` for the Agent
  Plugins standard) and the marketplaces at the root (`.claude-plugin/marketplace.json`,
  `.agents/plugins/marketplace.json` for Codex) let an agent take Jevlin from
  skills.sh (`npx skills add jevlinai/jevlin-go`), Claude Code's plugin directory
  (`/plugin install jevlin --marketplace jevlinai/jevlin-go`), Codex's plugin marketplace and
  Cursor's. What it gets is not the search: the skill installs the client and runs
  `jevlin setup`, which writes the agent's own search skill and hooks, exactly as a person
  running setup gets them. Release preflight now checks the manifests' version with
  `npm/package.json`.

## v0.4.3 — 2026-10-20

The search answer is now the router's own, and a search can carry more than one wording of
the question. `result.merged` is the router's merged list in its order and window, where it
used to be a second merge made here, and `search --stdin` takes `objective` and
`search_queries`, which the skill now teaches an agent to send. The fast band is described as
the three fast indexes it runs, with the work and the price of each band and the higher limits
a key gets, and a named `providers` set needs `balanced` or `max`. Separately, a coding
agent's settings file is replaced whole instead of rewritten in place, so a run stopped part
way can no longer leave it empty, and Pi's turn is reported. By default a native install on
v0.4.2 takes this release by itself at its daily check, and the upgrade rewrites the skill and
hooks of each agent it set up, which is how an agent already using jevlin is taught the new
fields; an npm install is updated with npm, then `jevlin agents install`. Pi's turn end was
run live on Linux only. The file replacement, and this release's updater, have not been run on
a Windows machine with real-time antivirus protection on; CI's Windows runners carry none.

- **`search --stdin`'s merged list is the router's own.** `result.merged` used to be this
  client's second merge of the candidates. Every `--stdin` search now asks the router for its
  merged view and carries that list as it comes, in the router's order and window; the client
  merge is gone. The entries keep their fields, `best_rank` still counts from 0, and `found_in`
  still names each page's place among the candidates. A router that sends them adds each page's
  `votes`, `groups` and `excerpts` and the search's `coverage` and `merged_total`, which the
  envelope carries. `view` now decides only whether the envelope includes the candidates.
- **`search --stdin` takes `objective` and `search_queries`**, the goal in the caller's words
  and up to four more wordings of the query, and passes them to the router. A router that does
  not take them yet answers `malformed_json`; the search then runs once more without them and
  says so in `result.forms_dropped`. The skill now teaches an agent to send them: `objective` on
  every search, and two or three more wordings in `search_queries` when the first search came
  back thin or a name is uncertain, each extra wording costing about as much as another search.
  It also says how to read what the router now sends with the merged list: each page's `votes`,
  `result.coverage` and `result.merged_total`. A native install's upgrade rewrites the skill.
- **A coding agent's settings file is never left cut short.** `agents install`, `setup`,
  `uninstall` and the upgrade's re-render used to rewrite `~/.claude/settings.json`, Codex's and
  Cursor's hook files, Codex's `config.toml` and Hermes' `config.yaml` in place, so a run stopped
  part way could leave your own settings empty. They are now replaced whole, through a temporary
  file renamed over them. A settings file kept in a dotfiles repository behind a link is written
  through the link, which stays; a file keeps its permissions; and one you made read-only is left
  alone and reported. On Windows a file cannot be replaced while another program has it open,
  however that program opened it, so a write waits up to about a second for it to be let go;
  a file still held after that is left as it was and reported, where the old in-place write
  could have gone through.
- **`uninstall -binary` keeps the binary when an agent's file could not be changed.** The hooks
  still in that file run it, so removing it left an agent failing on every tool call with nothing
  installed to fix it. The run now says what it kept and exits non-zero; running it again once
  the file can be written removes the hooks and the binary. An agent whose file could not be
  written also keeps its other files until the next run, rather than being left half removed.

- The `fast` band is now three fast indexes, one per index group (Exa, Brave and
  Perplexity search as the router is deployed today), not one provider. Nothing
  changes on the wire: a request still carries `"tier":"fast"`; the router decides
  what that runs. The skill, the help text and the docs say so.

- **The three bands are now priced and documented as work per query.** `balanced` is
  the core arms at 8 results each in a 12-page merged window; `max` is the same arms
  at 15 results each, a 24-page window and 2,000-character excerpts. The arms' own
  prices pass through with no markup (about $0.015, $0.035 and $0.045 a search);
  `usage.cost_micros` is the real number. With mining on, `fast` and `balanced` are
  paid for by the trajectory; `max` and a named `providers` set always draw credit,
  and a named set earns no reward. The router now refuses `providers` on `fast`
  (400 `invalid_request`): the fast set is the router's. The skill tells the agent to
  send a named set only with `balanced` or `max`, and only when the user asked for a
  specific index. The limits a key gets were raised: a claimed key has 120 searches a
  minute, 3,000 an hour and 16 at once (was 10, 60 and 2); an unclaimed key 10, 120
  and 2 with $0.10 a day (was 6, 60, 1 and $0.02). `jevlin limits` shows them.

- **Pi's searches now carry their turn, and `turn_end` reports a Pi turn.** The Pi extension
  names a turn by the id Pi saved for your message, hashed with the session's, so the searches
  of one prompt share a turn id, the next prompt's differ, and a resumed session keeps its
  turns' names. With `[miner] turn_end = true`, a turn that searched is then reported when Pi's
  run has settled: what you asked, what the assistant finally wrote, each tool by name,
  duration and outcome, the model and the token counts; never a tool's input or output, and
  nothing of Pi's system prompt. The report waits for Pi's `agent_settled`, not the `agent_end`
  that closes each loop of a prompt, because Pi retries a failed request and continues after
  compacting inside one prompt, and a report at the first of those would send the failed
  attempt as the turn. That needs Pi 0.80.4 or later; on an earlier Pi the searches carry their
  turn and no turn is reported. A native install's upgrade rewrites Pi's extension; an npm install
  is updated with npm, then `jevlin agents install`.

## v0.4.2 — 2026-10-19

Two fixes to what the trace sends, a signature check for npm installs, and a guard for
searches. The text sent with a search no longer carries an `Authorization` header's credential
or the rest of a secret after an unclosed quote; `npm install` now checks the project's
signature on the binary it downloads; and a crash while preparing the trace no longer stops a
search. By default a native install on v0.4.1 takes this release by itself at its daily check,
the signature checked, and the upgrade rewrites opencode's plugin and Pi's extension, which
carry their own copy of the scrub; an npm install is updated with npm, then
`jevlin agents install`. opencode's plugin and Pi's
extension have not been live-smoked with the new scrub rules. This release's updater has not
been run on a Windows machine with real-time antivirus protection on; CI's Windows runners carry
none.

- **A bug in preparing the trace can no longer stop a search.** Had the code that scrubs and
  caps the text sent with a search ever crashed, `jevlin search` crashed with it and sent
  nothing, and under Claude Code the hook that adds the trace exited in the way Claude Code reads
  as blocking the command, so the search did not run. The search now goes without its trace,
  and `jevlin search` says so on stderr; the hook exits quietly and the command runs as written.
- **`npm install` installs only releases signed by the project.** The npm package's installer
  now checks `checksums.txt.sig` against the project's release key, which the package carries,
  before it trusts a checksum, as `jevlin upgrade` does since v0.4.1. A release that was never
  signed, or whose files do not match what the key signed, installs nothing. The check applies
  from the npm install of this release itself, because npm runs the new package's own installer.
- **The trace no longer sends an `Authorization` header's credential, or the end of a secret
  after an unclosed quote.** The assistant text sent with a search is scrubbed of secrets, and
  two gaps in that scrub are closed. The credential after `Authorization: Bearer` (or `Basic` or
  `Token`, and in `Proxy-Authorization`), as `curl -H` writes it, is removed whatever its
  shape; before, only a token of a known shape was, and an opaque one went as written. A
  variable (`$TOKEN`) or a placeholder (`<token>`) there stays. And a quote left open on a line
  that starts an assignment, as step-by-step instructions leave one (`1. Set API_TOKEN="your
  token`), no longer runs into a secret assigned on a later line and leaves most of its value
  behind. opencode's plugin and Pi's extension carry their own copy of the scrub:
  `jevlin upgrade` rewrites them, and after an npm update `jevlin agents install` does.

## v0.4.1 — 2026-10-19

Releases are now signed, and a native install upgrades itself by default. From v0.4.0, run
`jevlin upgrade` once: v0.4.0 only tells you this release exists, and installs it checking the
checksum alone. From then on your copy checks the project's signature on every release and
installs a newer one itself at the daily check; add `[update] mode = "notify"` to your config
to be told instead. An npm install is updated with npm, as before. This release's updater has
not been run on a Windows machine with real-time antivirus protection on; CI's Windows runners
carry none.

- **`jevlin upgrade` installs only releases signed by the project.** A release now carries
  `checksums.txt.sig`, a signature over `checksums.txt` by the project's release key, and the
  updater checks it against the key built into it before it trusts a checksum. Someone able to
  replace a release's files can no longer get a binary of their own installed by publishing a
  checksum that matches it. The automatic upgrade under `[update] mode = "apply"` checks the
  same way. This release itself is installed by the copy you have now, which checks only the
  checksum; the signature is checked from the next upgrade on.
- **A native install now upgrades itself by default.** `[update] mode` defaults to `"apply"`:
  at the daily check, a native install that finds a newer release replaces itself through the
  same verified transaction as `jevlin upgrade`, signature included. To be told instead, set
  `[update] mode = "notify"`. An npm install is still only told, and a release you rolled back
  from is still left alone. A copy on v0.4.0 keeps that release's default and only tells you
  about this one; once `jevlin upgrade` has installed it, it upgrades itself from then on.

## v0.4.0 — 2026-10-18

A daily check for a new release, and four fixes. By default the check only tells you that
a newer release exists; with `[update] mode = "apply"` a native install upgrades itself,
and an npm install never does. The fixes: `status` says when Codex on Linux is holding your
searches back, another installation's epochs no longer show as a delivery fault, a turn a
background subagent searched in is now reported, and the trace scrubber removes your
account name from Claude Code's project-folder names. Upgrading from v0.3.2 needs nothing
else; add `[update]` to a config only once this release is installed.

- **A daily check for a new release.** Once a day, when an agent session starts or ends (Claude
  Code, Cursor and Codex; opencode's plugin and Pi's extension now start the flush at a
  session's start too; Hermes does not), the hooks start a detached check against the project's
  GitHub releases. By default it only tells you: `jevlin status` and `jevlin doctor`'s new
  `up to date` line say what it found and the one command that installs it. With
  `[update] mode = "apply"` a native install installs a newer release itself, the way
  `jevlin upgrade` does: verified, run before and after, the old binary kept as
  `jevlin.previous`. An npm install is never replaced this way. The default is to tell until
  releases are signed. The check contacts nothing but GitHub, sends no credential, and is
  never started from inside an agent's sandbox. It never undoes you: after
  `jevlin upgrade -rollback` the release you left is not installed again, only a newer one, and
  if an automatic upgrade could not put the old binary back, status and doctor list what
  survives and no check runs until you upgrade. Its record is `update_check.json` beside your
  credentials. `mode = "off"` stops the check. An older jevlin refuses a config that names
  `[update]`, as it refuses any key it does not know, so add it only once this release is
  installed.
- **On Linux, jevlin now says when your Codex searches are not being delivered.** Codex's Linux
  sandbox ends the flush a search starts, so evidence from Codex waits for a jevlin run outside
  it, which Codex's hooks provide once you approve them. With mining on and neither `SessionStart`
  nor `Stop` approved, `agents status`, `status` and `agents install` now say so, and `status`
  (and `status -json`, under `delivery`) counts the searches waiting and when the oldest was made.
- **A Claude Code turn whose background subagent searched is now reported.** With `turn_end` on, a
  subagent launched in the background searches under the turn that launched it, usually after
  that turn has ended, so the turn's end had already found nothing to report and the search was
  never joined to a turn end. The next turn end in the session now reports that turn, once, with
  what you asked and its last message. Only a subagent's search does this: a turn you interrupted
  after the agent's own search still sends nothing. A Codex or opencode subagent's search no
  longer leaves a mark that nothing takes.
- **Running jevlin on two machines no longer shows a delivery fault on the one not earning.**
  When another installation of yours holds an epoch, this one's searches for it can never be
  delivered. They were retried until they were quarantined, and `status` reported a delivery
  fault for the whole time. They now wait without a fault, and are dropped once the epoch is
  over, as before. A fault already shown about them clears once they are all that is left, or
  once they are dropped.
- **The trace scrubber removes your account name from a Claude Code project folder's name.**
  Claude Code names a project's folder after its path with every separator turned into `-`
  (`-Users-<account>-work-proj`), and that name turns up in ordinary assistant text: under
  `~/.claude/projects/` and in a background task's output path. The scrubber removed the account
  from `/Users/<account>/` but left it in the dashed spelling of the same path. With the trace or
  the turn end on, it is now removed there too, in both scrubbers; a dashed name that is not your
  account, or one with no home folder in front of it, is left.

## v0.3.2 — 2026-10-17

A fix for installing from npm: `jevlin setup` refused every global npm install, so the README's
first install path did not work. A native install is unaffected and needs nothing from this
release beyond the skill's new wording.

- **`jevlin setup` works from a global npm install.** Until now it refused every one, with
  "setup must run from a global npm install … npm could not say where this copy is
  installed": the npm launcher misread where npm puts a scoped package. Run
  `npm install -g @jevlinsearch/jevlin@latest`, then `jevlin setup`. If you got past it by
  running the binary with `JEVLIN_LAUNCH=npm:global`, the installation it set up is the same
  one and needs nothing redone.
- **The skill and setup call the router the Jevlin search router.** An agent's installed skill
  picks up the new description at the next install, setup or upgrade.

## v0.3.1 — 2026-10-17

The rewards service moved to a new address on 16 October, and an installation set up before
then stops earning until it is told. The first entry says the one line to change, and what an
installation from v0.1.0 or earlier has to do instead. A new installation is set up with the
new address, and searching is unaffected either way.

- **The rewards service moved, and an installation set up before the move has to be told.**
  It is now at `https://rewards-testnet.jevlin.ai`, and a new installation is set up with that
  address. An installation set up earlier keeps `https://rewards.nyks.dev` in its config,
  because jevlin never rewrites your config, and since the move it refuses the old address's
  answers as coming from a different service: searches work, but nothing earns, and
  `jevlin doctor` says it cannot reach the authorization server, which is "off-origin". To fix
  it, change one line in your config's `[mining]` table to
  `as_url = "https://rewards-testnet.jevlin.ai"`, then run `jevlin flush` and `jevlin doctor`.
  Your authorization, wallet and payout address carry over.
  If you use Codex, also run `jevlin agents install -client codex` and answer yes, so that
  Codex's sandbox lets the flush reach the new address.

  An installation set up with v0.1.0 or earlier needs more than that line. Its config also
  names `router-api.nyks.dev` and the nyks.dev platform, whose key the jevlin.ai router does
  not accept, and when this was checked the moved service rejected a search served by the old
  router. To earn again it registers on jevlin.ai: keep the wallet's recovery phrase or move
  its funds out, remove the installation with `jevlin uninstall -purge-state`, and set this
  release up fresh.
- **The wallet's default chain node is `https://rpc-testnet.twilight.org`**, the same node under
  its new name. This needs nothing from you; `-node` and `JEVLIN_WALLET_NODE` still override it.

## v0.3.0 — 2026-10-16

Two fixes to how the client lives inside a coding agent's hooks. Nothing changes on the
search or rewards side, and `jevlin upgrade` from v0.2.0 is the first upgrade this
repository's updater performs against a previous release of its own.

- **A hook of yours in the same group as jevlin's is no longer removed with it.** Claude Code's
  `/hooks` adds a hook to the group already under the same matcher, which can be the one jevlin
  wrote. `agents install`, `uninstall` and the re-render an upgrade runs used to treat that whole
  group as jevlin's, replacing or deleting your hook without a word, and an uninstall could
  delete the file. Now only jevlin's own hook is touched, yours stays where it was, and the plan
  says so. Affects Claude Code and Codex.
- **The turn end no longer sends text Claude Code wrote as your message.** With
  `[miner] turn_end = true`, a turn Claude Code started itself sent what it wrote as what you
  asked: a background task's result (`<task-notification>`, which names the task's output file
  under your account), a continuation or loop tick, a message from another session, the output
  of a `!` command, or the summary written when the conversation is compacted. Such a turn is
  now reported with its searches and no user text.

## v0.2.0 — 2026-10-14

The search platform's hosts move to `jevlin.ai`, and claim links now come from
`platform.jevlin.ai`, which v0.1.0 refuses: an installation on v0.1.0 cannot show its claim link
until it upgrades (`jevlin upgrade`, or `npm install -g @jevlinsearch/jevlin@latest` for an npm
install). This release also explains the rewards service's region refusals and adds a
participant-level search band.

- **A region refusal from the rewards service is explained, not reported as a broken
  credential.** When the rewards service refuses mining from your address (`REGION_RESTRICTED`,
  `REGION_INELIGIBLE`, or the `REGION_UNVERIFIED` hold for a VPN, proxy or Tor exit), `status`,
  `doctor`, `jevlin join` and the flush say so in plain words, searches recorded meanwhile wait
  instead of failing delivery, and search is unaffected. See
  [the guide](docs/guide.md#when-your-region-is-refused).
- The search platform moved to `jevlin.ai`: the router is `api.jevlin.ai` (was
  `router-api.nyks.dev`), the portal and claim pages are `platform.jevlin.ai` (was
  `platform.nyks.dev`), and the agents API is `agents-v1.jevlin.ai` (was `agents-v1.nyks.dev`).
  The defaults, the help text, the docs and the Codex sandbox allowlist a fresh install writes
  all name the new hosts. The authorization server (`rewards.nyks.dev`) and the chain RPC
  (`rpc.nyks.dev`) are Twilight's and are unchanged.
  **Upgrade note:** `jevlin setup` writes these URLs into `~/.jevlin/jevlin.toml` and never
  rewrites a config it finds there, so running it again changes nothing: an existing
  installation keeps the old hosts, which still answer today. A config that names only the old
  `base_url` keeps loading, with the old agents API implied from it as before. Claim and console
  links now come on `platform.jevlin.ai`, and an installation configured for `platform.nyks.dev`
  accepts them. To move an existing installation to the new hosts, edit `router_url`,
  `base_url` and `agents_api_url` in that file, then run `jevlin agents install` so a Codex
  sandbox allowlist names them too.
- `jevlin agents tier fast|balanced|max|default|status`, and `/jevlin tier <band>` in every
  agent that has the skill: the band a search carries when the request names none, saved
  beside the config as `search-tier` and read by `search` on its next request. `[miner] tier`
  in the config is the same setting one layer down; the request's own `tier` outranks both,
  and with none set the request carries no tier and the router applies the default for the
  key. The skill now tells the agent to leave `tier` unset rather than calling `fast` the
  default, and never to send `max`. `agents status` shows the band in force; purge removes
  the file. Setting a band asks first in Cursor, as it does in Claude Code and Codex, and a
  `[miner] tier` this version cannot use is ignored and named by `agents tier status` rather
  than stopping the config from loading.

## v0.1.0 — 2026-10-13

This repository starts from `twilight-project/dropin-miner` at
`9c547ab0c809244fbb7c6b2138ab61212583f2b3` — the v0.3.0 release plus its pre-import
hygiene PR — imported as one commit. Everything before that is in
[dropin-miner's changelog](https://github.com/twilight-project/dropin-miner/blob/main/CHANGELOG.md).
This is the first release of jevlin-go, published on npm as `@jevlinsearch/jevlin`; there is
nothing earlier to upgrade from, so `jevlin upgrade` has not been exercised against a
previous release.

- **Codex commands no longer get open network from jevlin; only the search hosts do.**
  `agents install` used to set `network_access = true` in Codex's sandbox, which let every
  command Codex runs reach any host. On macOS and Linux it now writes a Codex permission profile
  that allows only the router, the authorization server and the platform's agents API, enforced
  by Codex's network proxy, and the next install (or `upgrade`) replaces the old block. Supported
  with Codex 0.158.0 or newer; older versions are not supported, and below 0.131 Codex refuses
  the file and does not start until you upgrade it or remove jevlin's block. A Codex setting of
  your own that the profile would change is asked about first, and your own profile is extended,
  never edited. On Windows the network is no longer opened at all: a search there needs Codex's
  approval to reach the router. The Windows block has not been live-smoked: its tests run on
  the Windows CI runners, against no real Codex.

- **Windows: a state directory jevlin creates is owner-only.** A
  `[mining] state_dir` that `setup` (for one outside the installation),
  `connect`, `enroll`, `mining enable` or `mining disable` creates now
  gets a protected access list that names only you, and you as its owner, as
  `jevlin setup` gives `<home>\state`, instead of inheriting its parent's, and
  so does every directory it had to create on the way to it. If a list cannot
  be set, what was created is removed rather than left to be opened as it is
  next time. Nothing refuses a state directory afterwards: an
  agent's sandbox is meant to be able to reach it, so another principal on its
  list is not an error. `doctor` has a new Windows-only `state access` line:
  it says whether the directory and its credentials are yours, names anyone
  else their access lists admit, and calls only a directory or credential with
  no access list, or with an owner who is not you, SYSTEM or Administrators
  (or none on record), a problem.
- **The payout address moved beside `credentials.json`.** `connect` and
  `mining enable` used to keep the address you chose in the state directory,
  which a Codex-sandboxed command can write, and the background resume declared
  whatever address it found there: a planted one could become your first,
  effective payout address. It now lives in the jevlin home. With none on file
  there, the address recorded and declared comes only from your config's
  `[mining] payout_address` or, for a `payout.json` an older version left in
  the state directory, when it is this installation's own wallet address. Any
  other address there is never recorded, declared or repeated: `status` says
  it is not used and to run `jevlin mining enable` at a terminal, which on an
  installation already enabled now asks only for the address, not the enable
  question an Enter would have answered No. An agent in Codex's sandbox
  can still reach the rewards service with this installation's access in the
  moments before your address is in force; `jevlin payout show` says which
  address is.
- **The per-shell trace id no longer gives away your hostname.** A search with
  no hook used to send a plain hash of the hostname and parent pid, which the
  router could match against guessed hostnames. It is now keyed with a random
  `trace.key` that `setup` and `connect` create in `state_dir`, so ids are
  unique to each installation and a search in a sandbox that can't write there
  still keeps one id. A search with no usable key that can't make one sends a
  one-off id each time. Run `jevlin setup` again to give an existing
  installation its key; a search makes one itself wherever it can write.
- **Setup refuses a binary that someone else could replace.** `setup`,
  `agents install` and `agents prefer` record the binary's path in your
  agents' hooks and skills, and setup puts its directory on PATH. They now
  refuse a binary under the temp directory, or one that sits in a directory
  every user can write or another user owns. A directory writable by `admin`,
  `wheel`, `sudo` or `root`, as a Homebrew prefix is, is accepted; one
  writable by any other shared group, such as Debian's `staff` on
  `/usr/local`, gets a warning and setup goes on. On Windows only the
  temp-directory rule is checked. Move a refused binary somewhere only you
  can write, such as `~/.local/bin`, and run it from there.
- **Cursor on Windows asks before a PowerShell search with an apostrophe in
  it.** The participant picks Cursor's terminal there, and Git Bash reads the
  PowerShell form's here-string as an ordinary quoted string that an
  apostrophe in the request ends, running whatever follows. Cursor's hooks now
  allow that form only when the request holds no `'`; one that holds it waits
  for your approval and reaches the router without Cursor's label. The skill
  says to write an apostrophe as `\u0027`, which reaches the router as the
  same query.
- **The registration journal moved beside `credentials.json`.** `connect`
  used to keep `registration_pending.json` in the state directory, which a
  Codex-sandboxed command can write, so a forged journal could make the next
  `connect` swap your stored platform key for someone else's. It now lives in
  the jevlin home, and one left in the state directory is discarded unread.
  A registration an older build left half-finished is not resumed; run
  `jevlin connect` again. If that build was replacing an expired registration,
  `connect` finds the new agent from your stored key and rebuilds the record
  from the platform.
- **The claim link lives beside `credentials.json`, and `connect` asks whose
  key it is first.** The link you are told to open used to come from
  `agent.json`, in the state directory an agent's sandbox can write: a
  planted record could keep your agent's id and carry another agent's link,
  on the platform's own address. The link now lives in `claim.json` in the
  jevlin home, written only from the platform's answer or the registration
  journal beside your key, and bound to its agent. `connect`, `status` and
  `mining enable` print only that one, only while it is exactly a link on
  `platform.base_url`, and only for an unclaimed agent: as the platform has
  just said, for `connect`, and as the registration on file says, for
  `status` and `mining enable`, which do not ask. Before printing anything, a `jevlin connect`
  you run asks the platform which agent your stored key belongs to: a record
  naming another agent is rebuilt from the answer, a claimed agent shows no
  link, and if the platform cannot answer no link is shown at all. A link an
  older version kept in `agent.json` is not read; the first `connect` after
  upgrading mints a fresh one. The background resume never rebuilds, and
  `-force` does not either: it says so and to run `connect` without it.
- **Files an agent's sandbox leaves in jevlin's directories no longer reach
  your own files.** Codex's sandbox may write jevlin's state, intake, sessions
  and spool directories. A link left there could make a hook, a flush or
  `connect -resume`, which run outside the sandbox, write into a file of yours
  elsewhere, and a FIFO could stall a search. jevlin now never opens an existing
  name there for writing, never waits on what is at a name it reads, refuses a
  link at a lock's name, and keeps the spool's quarantine from leading outside
  the spool. The window state is no longer kept in the shared temporary
  directory when no sessions directory is configured. Two layouts change:
  a `spool_dir` that is itself a symlink is refused (mining stops, with a
  message, until it names the real directory), and `agents install` gives
  Codex no writable directories at all when one of them would contain your
  `jevlin.toml` or the folder holding `credentials.json`; give `state_dir`,
  `intake_dir`, `sessions_dir` and `spool_dir` directories of their own.
- **A hook allows a search only under the binary path its skill shows.** Cursor,
  Claude Code and Codex used to allow any path that reached the jevlin binary when
  the hook resolved it, and on Linux `/proc/self/exe` is jevlin to the hook but
  the shell itself to the shell that runs the command. A search naming the binary
  any other way than the path the hook was started by now waits for approval.
- **Setup adopts only what is yours.** A set-aside installation another
  account owns is no longer offered, and adoption leaves behind any file or
  folder in it that is not yours. On Windows, owner-only access now also makes
  you the owner: another owner could otherwise open the folder up again.
- **Wallet output no longer passes a node's escape sequences through.** Error
  messages, transaction logs and transfer senders that a chain node sends are
  cleaned the way search results are before `jevlin wallet` or `jevlin earnings`
  prints them, and a balance that is not a plain number is refused rather than
  printed. A malicious node can no longer rewrite the terminal or its clipboard.
- **Service-document endpoints must live on the AS's origin.** Discovery now
  refuses a `/.well-known/twilight-mining` document whose endpoints,
  `authorization_server` or `participation_resource` point at another host, a
  different port, plain http, or carry userinfo, so a tampered document cannot
  steer the access token, the participation capability or the provider
  verification key elsewhere. The mining plane stays closed until the AS serves
  a same-origin document; search is unaffected.
  `enrollment_authorization_template` is still held to the provider allowlist
  instead.
- **`search` takes `-config` once.** The Claude Code allow rule ends after
  the installed `-config <file>`, and whatever follows it runs without a
  prompt. A second `-config` used to win, so an appended one could send your
  key to another config's router. `search` now refuses a repeated
  `-config`, even one naming the same file, before reading any config.
- **A `jevlin.toml` in the working directory is no longer read on its own.**
  Without `-config` or `JEVLIN_CONFIG`, every command now uses the
  installation's config (`$JEVLIN_HOME/jevlin.toml`, else
  `~/.jevlin/jevlin.toml`) or built-in defaults. Before, a `jevlin.toml` in a
  cloned repo could name its own router or platform host and receive your
  `sr-` key from `login`, `search`, `limits` or `connect`. To use a config
  in the current directory, pass `-config ./jevlin.toml`.
- **Codex searches carry their session.** `agents install` writes Codex's
  hooks into `~/.codex/hooks.json` on macOS and Linux, and a search Codex runs
  then reaches the router with its session, turn and call, and a subagent's
  search names the session that started it. Codex runs hooks only once you
  approve them in Codex, and jevlin never approves them for you;
  `agents status` says what Codex has on record. Only the search the skill
  shows is changed and allowed. No assistant text travels with a Codex
  search, and Windows gets no hooks yet. A Claude Code hook run by Codex now
  stands aside, as it does for Cursor.
- **Opt-in: Codex's turn end.** With `[miner] turn_end = true`, a Codex turn
  in which a jevlin search was served is reported when it ends, as Claude
  Code's is: what you asked, what the assistant wrote along the way and its
  final answer, scrubbed, and each tool call by name and outcome, read from
  Codex's own session file. Never a tool's input or output, and nothing of a
  subagent's own turn.
- **The trace scrubber covers secrets that have no shape.** Assistant text sent
  with a search, and a turn's final answer, already lost API keys, tokens,
  emails and the name in a home path. It now also loses Stripe secret keys, a
  PEM private key block whole (quoted, assigned or neither), and the value of a
  secret known by its name: `DATABASE_PASSWORD=…`, `--api-key=…`, a camelCase
  `accessToken=…` or `.npmrc`'s `_authToken=…`, `$env:API_TOKEN = '…'` and
  `${env:API_TOKEN}`, `password = "…"`, YAML's `password: …` at a line's start,
  JSON's `"client_secret": "…"`, also after `;` or in a code span (never a key
  inside a string, such as a prompt's `"Password: "`), a reference's literal
  default (`${DB_PASSWORD:-…}`, Spring's `${DB_PASSWORD:…}`, a template's
  `default "…"`), a value that starts
  with `$` and mixes lowercase letters and digits, `curl --api-key …` and
  `--secret-string …`, cmd's `set NAME=…` to the end of the line, an Azure SAS
  `sig=`, and a password chained behind another setting in a URL or a
  connection string. A quoted value is read as a shell reads it, so a password
  with spaces, PowerShell's `'it''s'`, POSIX's `'\''`, Python's triple quotes
  and `-e "DB_PASSWORD=a b c"` all go whole; it runs across lines only where
  its name starts the line, after nothing but declaration words (`export`,
  `const`, `ENV`, `local -r`) and list markers, so a string that ends in
  `PASSWORD=` or `--password ` never reaches into the line after it. It
  also loses every value in a pasted environment listing or PowerShell's
  `Get-ChildItem Env:` table, rows with no value and wrapped values included,
  the trace bridge's own value in a quoted command,
  this machine's hostname wherever it appears as a word, and your account name
  where the text uses it as an account: `USER=…`, `name@host`, a home path, also
  with doubled separators and a Windows name with spaces. Your account name in
  ordinary prose is left, since it is often a word. The opencode and Pi
  adapters scrub in time linear in the text on every input found slower, each
  held to a bound by test, so no run of blanks or repeated token holds up a
  search. A filter, not a guarantee: a secret with no telling
  name and no known shape still passes, and `docs/reference.md` names the forms
  it does not cover.
- **Opt-in: the conversation around a search.** With `[miner] turn_end = true`,
  when a turn in which jevlin searched ends, the router is sent that turn: what
  you asked, what the assistant wrote and concluded, and which tools it called
  — each tool's name, time and outcome, never its input or output. A session
  can then be read from the question to the answer. Off by default. Scrubbed
  and capped like the trace; nothing for a turn with no served search, and
  nothing unless `miner.router_url` names the router. Claude Code and opencode
  send the whole turn; Cursor sends your prompt, the searches, the reply and
  the model (its hooks carry nothing between tool calls). Cursor gains one hook
  entry for this, so run `jevlin agents install` again; it keeps nothing unless
  `turn_end` is on. Not live-smoked under Cursor or opencode: the fields come
  from Cursor's documentation and opencode's SDK types, not from a running host.
- **opencode searches carry their turn.** A search made under opencode now says
  which of your messages it answers to, so a session's searches group into
  turns on the router as they do for Claude Code.
- **Nothing an agent's sandbox writes into the state directory reaches your
  terminal as an escape sequence, or as jevlin's own words.** An `agent.json`
  with a control, format or line-separator character in any field, or an
  identifier (agent id, scope, slot name, time) that is not a plain token, such
  as a sentence or the route `me`, is treated as damaged: `status` says it cannot be read and to
  run `jevlin connect`, which rebuilds it from the platform. The payout
  records must hold real payout addresses, a held-binding note is shown only
  for the address this installation would declare, with a reason only when it
  is one jevlin knows, and never over what the rewards service just answered;
  no message repeats the agent id `agent.json` held; a health record's detail is written without such characters and
  refused with them, and a record that does not decode, in the state
  directory or beside `credentials.json`, is reported without repeating its
  text. What `jevlin flush` prints is filtered the same way,
  since its errors name files an agent's sandbox can write. A registration
  interrupted mid-publish is finished whatever the state directory holds at
  `agent.json` (a record naming another agent, a link, a directory), which is
  set aside. `connect -json -force` on a record naming another agent answers
  `fix_input` (`force_does_not_rebuild`) rather than telling a caller to retry.
- **`jevlin mining enable` never turns mining off when it is on.** With mining
  already enabled it asks only for a missing payout address, at a terminal,
  and without one records `[mining] payout_address` or says it is missing; it
  used to write the config's `[mining] enabled` without a terminal, which a
  config made at a terminal does not set, turning mining off with no output.
- **`jevlin payout set` records the address it declared** beside your key, so
  `status` and the background resume follow your change instead of naming the
  old address.
- **A lost claim link is replaced, not mourned.** For a registration rebuilt from
  the platform that is still unclaimed with no claim link, a foreground
  `jevlin connect` now asks the platform for a fresh link and prints it. The old
  code is dead the moment a new one is minted, so only a connect you run does
  this — never a background resume — and where the platform cannot mint one, the
  old one-line notice remains.
- **The search request reaches more of the router.** The `--stdin` request
  accepts `providers` (up to 16 names, to trim the fan-out or reach an extended
  arm that fires only when named), and `view: "merged"` now also travels to the
  router, which adds its own `merged` and `indexes` to its raw answer. The
  envelope's `merged` stays this client's own merge; the human form's
  `-view merged` with `-format json` shows the router's.
- **A traced search names its session twice.** The hashed session id the trace
  envelope already carried is now also sent as the request's top-level
  `session_id` and `X-Session-Id` header, so the router can group quick
  reformulations of one conversation's queries. Same identifier, no new content:
  it is sent only while a trace envelope rides, and `JEVLIN_TRACE=off` still
  sends none of it. `connect` also names the build (`jevlin/<version>`) when it
  registers an agent.
- **A bridge the hooks did not write is removed only when its value is one.**
  Before replacing a `JEVLIN_TRACE_BRIDGE` assignment already on a command, the
  hooks and the opencode and Pi adapters now require its value to be base64url,
  the only shape a real bridge has. A value that opened a quote used to be cut
  at its first blank, which could turn text the shell would have read as a
  quoted string into commands it ran. Such a command is now left exactly as
  written.
- **The trace prefix no longer edits a command it cannot carry.** The bridge's
  POSIX prefix binds to the first command of a line, so the hooks now write it
  only when that command is the search itself. Before, a loop around a search
  was rewritten into a bash syntax error and the whole command failed, and a
  `cd … && jevlin search …` sent the bridge to `cd`, splitting one
  conversation's searches across unrelated sessions. Such commands are now left
  exactly as written; the search still runs, with the per-shell identity.
- **A subagent's searches name their parent.** Under Claude Code and opencode, a
  search made by a subagent now carries `parent_session_id` in its trace: the hashed id of
  the session that started it. The router could already tell that two sessions
  searched during the same turn, but not which one delegated to the other. It is
  an id, hashed like the rest; no agent name or task text is added.
- **`jevlin limits` reads your spend caps.** The three caps and today's spend
  against the effective ceiling, straight from the router; reading spends
  nothing and works even at the ceiling. Setting caps is not built yet. A
  search refused with a 402 now also says which money problem it is and the one
  thing that clears it, instead of a bare status line.
- **Installed through npm, or from a release archive.** The `install.sh`,
  `install.ps1` and `setup.sh` scripts are gone. Without Node, download the archive
  for your OS from the releases page, verify it against `checksums.txt`, put the
  binary on PATH and run `setup`.
- **Renamed to jevlin.** The binary and the npm package are `jevlin`
  (`npm install -g @jevlinsearch/jevlin`), `jevlin version` prints `jevlin X.Y.Z`, the release
  archives are `jevlin_<version>_<os>_<arch>`, and `jevlin upgrade` fetches only from
  `jevlinai/jevlin-go`'s releases. The npm wrapper's own knobs are `JEVLIN_BINARY`
  and `JEVLIN_SKIP_DOWNLOAD`.
- **A new home, config and environment.** The installation lives in `~/.jevlin`
  with its config in `jevlin.toml`, the lifecycle lock is `~/.jevlin.lifecycle.lock`,
  and every variable the client reads, exports or documents is `JEVLIN_*`
  (`JEVLIN_HOME`, `JEVLIN_CONFIG`, `JEVLIN_API_KEY`, the trace channel's
  `JEVLIN_TRACE_BRIDGE`, `JEVLIN_LINEAGE`, `JEVLIN_SESSION` and `JEVLIN_HARNESS`, the
  wallet's and setup's overrides). The skill is `/jevlin`, in a `jevlin/` directory
  under each host, and opencode's and Pi's adapters are `jevlin.js` and
  `jevlin.ts`. The word *mining* stays wherever it was.
- **A security policy and a NOTICE.** `SECURITY.md` says how to report a vulnerability
  privately and what happens next. `NOTICE` carries the copyright line and credits the
  packages derived from `tokendrop-proxy`, and ships in every release archive and in the
  npm package.
- **The documentation is four documents, each fact in one of them.** `README.md` is a
  short introduction, and the npm page with it. `docs/guide.md` walks through setup,
  earning, upgrading and removing; `docs/agents.md` covers each coding agent and its
  known limits; `docs/reference.md` holds the envelope, config, environment, files and
  `doctor`'s checks. `docs/PARTICIPANT.md` is gone, replaced by the guide.
