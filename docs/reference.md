# Reference

Values to look up. The [guide](guide.md) explains what to do with them; [agents.md](agents.md)
says what is written into each agent.

## Commands

| command | flags | what it does |
|---|---|---|
| `search` | `--stdin`, `-tier fast\|balanced\|max`, `-format json\|model`, `-view merged`, `--fresh`, `--as-of time`, `--undated keep\|drop`, `--use training\|evaluation\|serving`, `--rollout-question id`, `--rollout-group id`, `--rollout-id id`, `-timeout d` (default 1m0s), `-config file` | One web search. `--stdin` for agents ([the request](#the---stdin-request)); `<query words>` for a person ([the human form](#the-human-form-and-powershell)). `--fresh` skips the router's cache, as `"cache": "refresh"` does in a request; `--as-of` makes it a [dated search](#dated-search-and-dated-reads), as `"as_of"` does, and `--undated drop` then leaves out the pages no engine dated; `--use` says what a dated search's pages are for, as `"use"` does; `--rollout-question`, `--rollout-group` and `--rollout-id` give it a [rollout tag](#rollout-tags), as `"rollout"` does. |
| `fetch` | `--stdin` (required), `-timeout d` (default 1m0s), `-config file` | The full text of pages a search returned, for agents ([Reading a page in full](#reading-a-page-in-full)). |
| `decide` | `--stdin` or `--models` (exactly one, required), `-timeout d` (default 1m0s), `-config file` | Typed questions about a state, answered by a decision model, for agents; `--models` lists the models ([Asking a decision model](#asking-a-decision-model)). |
| `mcp` | `-log`, `-config file` | `search --stdin`, `fetch --stdin`, `decide --stdin` and `decide --models` as MCP tools, over stdio, for a host that registers it ([MCP server](#mcp-server)). |
| `agents install\|status\|uninstall` | `-client name` (repeatable), `-config file`; `install` and `uninstall` also `-dry-run` and `-yes` | Sets up, reports or removes the skills and hooks of each agent. `-yes` answers **Proceed?**, never a question about a Codex setting of yours. |
| `agents prefer on\|off\|status` | `-config file` | Whether this search or the agent's own is the default, in every agent with a skill. |
| `agents tier fast [preset]\|balanced\|max\|default\|status` | `-config file` | The tier every search carries unless the request names one; `default` unsets it. After `fast`, a preset name picks which fast indexes run, and a preset named alone is taken as `fast <preset>` when the router lists it; `status` lists the router's presets with its estimate for each. |
| `setup` | `-home dir`, `-yes`, `-dry-run`, `-no-profile`, `-no-agents`, `-with id` (repeatable) | Everything after the binary ([guide, Setup](guide.md#setup)). `-yes` answers the profile and agents questions, terminal or not, and **Use it?** only at a terminal; never Codex's **Switch?**. Without `-yes` or a terminal it leaves the profile and agents alone and prints the command for each. `-dry-run` lists every file it would write or move. `-no-profile` leaves the shell profile (Windows: user environment) alone; `-no-agents` skips detection; `-with` sets up `claude`, `codex`, `cursor`, `opencode`, `pi` or `hermes`, found or not. |
| `uninstall` | `-home dir`, `-binary`, `-purge-state`, `-dry-run`, `-yes` | Removes what setup wrote for one installation; `-binary` also its binary, `-purge-state` also its registration, key and config, confirmed by typing the installation path at a terminal, which `-yes` never answers ([guide](guide.md#removing-it-and-coming-back)). |
| `upgrade` | `-version X.Y.Z`, `-rollback`, `-home dir`; `-auto` and `-config file` are the daily check's | Replaces a native binary with a verified release, never an older one; `-rollback` puts back `jevlin.previous` with no network. Rolled back to a release older than 0.7.0 on a format-1 config with `jevlin.toml.old` beside it, it says that release cannot read the config and where setup put the older one, and moves nothing. `-auto` is the daily check the hooks start: a patch release of this copy's own minor is installed, a new minor only recorded ([guide, Upgrading](guide.md#upgrading)). |
| `connect` | `-name name`, `-json`, `-force`, `-config file`; `-resume` is internal | Registers with the search platform, prints the claim link and code, polls until claimed. `-force` overwrites a stored key that belongs to another registration. `-resume` is the one poll a search starts in the background. |
| `login` | `-key-env VAR`, `-no-verify`, `-show`, `-forget`, `-config file` | Stores a key you already have, read from stdin (or `-key-env`) and checked against the router without spending unless `-no-verify`; `-show` says where a search would get its key, `-forget` removes the file. |
| `status` | `-json`, `-config file` | What this installation has and has not completed. |
| `doctor` | `-json`, `-config file` | Whether this installation is ready to search, check by check ([Doctor's checks](#doctors-checks)). |
| `limits` | `-json`, `-config file`; `set [-daily-micros n] [-weekly-micros n] [-monthly-micros n]` | This key's daily, weekly and monthly spend caps and today's spend, ceiling and remainder, read from the router. Reading spends nothing. `limits set` changes the project's own caps and needs a key with the `limits` scope (or no scopes): only the windows named are sent, one left out stays as it is, `0` clears a cap, at least one is required and none is negative. It prints what `limits` prints. No skill, agent guidance or MCP tool names it. |
| `run-keys` | `mint -as-of time -expires-at time -out file [-searches n] [-reads n] [-spend-micros n] [-scopes search,read] [-group-id id] [-label text]`, `list`, `revoke <id>`, each with `-json` and `-config file` | A run's own pinned key: every search or page read it makes is served at one cutoff, inside its budgets, until it expires. **The minted key goes to the file named by `-out` and nowhere else** — created owner-only (`0600`) before the request is sent, never an existing file or a symlink, removed again if the mint is refused, and never printed or stored in `credentials.json`. Give it to a run through the environment: `JEVLIN_API_KEY="$(cat ./run.key)" jevlin search -as-of … <query>`. At least one budget is required, each `1` or more; a budget **left out** is bounded only by the other budgets and the project's own limits, and `-scopes` is how to forbid a kind of call. `-expires-at` is at most 30 days ahead and no later than the minting key's own expiry. Minting needs a key issued with the `keys:mint` scope, which no key holds by default; `JEVLIN_API_KEY=… jevlin run-keys mint …` supplies one for a single command. **A deployment that does not serve run keys** answers all three routes `404 unknown_route`, reported as `report`, not something a different input fixes. |
| `account`, `fast-sets` | `-json`, `-config file` | What the router knows about this key and its project; the fast presets it offers and the default. Both spend nothing. |
| `rollouts` | `summary` and `export` `[-question-id id] [-group-id id] [-since time] [-until time] [-limit n] [-cursor text] [-view managed [-rollout-handle rh_…]]` (`summary` also `-run-key id`, `export` also `-rollout-id id`); `outcome set -question-id id -rollout-id id -answer json -outcome json [-group-id id] [-reward n] [-resolved-at time] [-rollout-handle rh_…]`; `outcome delete`; `managed create` and `managed delete` | A training or evaluation run's rollouts: what the router kept of its tagged searches and reads, their outcomes, and [managed rollouts](#managed-rollouts). `export` prints the router's NDJSON, each line the same JSON the router sent: a character a terminal acts on or hides, such as U+009B or a direction override, is written as its `\u` escape, and what no valid line holds (a raw control character, a byte that is not UTF-8) as U+FFFD. A page over 128 MiB, or still arriving after 5 minutes, is refused (export one rollout with `-rollout-id`, or ask for a smaller `-limit`), and so is an empty answer. |
| `traces` | `list [-limit n] [-before x] [-since time] [-until time]`, `get <trace-id>`, each with `-json` and `-config file` | Reads back the searches the router stored for the whole project, queries and results included: a page of summaries newest first, or one stored response. Needs a key with the `read` scope; spends nothing. No skill, agent guidance or MCP tool names it. |
| `feedback` | `-trace-id id -type name [-url u] [-provider p]`, `-json`, `-config file` | One event about one of your own searches (`POST /v1/feedback`): `result.fetched`, `result.cited`, `result.rejected`, `query.reformulated`, `session.abandoned`, `answer.accepted`, `judge.agree` or `judge.disagree`. The `result.*` types need `-url`. The router refuses a type it does not know and a trace it no longer keeps; a `202` is success. |
| `version`, `help` | `help <command>`, `help config` | The version (`dev` for a source build), and the help: `jevlin help` lists the commands, `jevlin help <command>` (or `jevlin <command> -h`) shows one command's usage, flags and examples, and `jevlin help config` says which config a command reads and what it holds. |
| `hook`, `turn-end` | | Internal: what the agents' hooks run. |

A command that reads the config takes `-config <file>`; `setup`, `upgrade` and `uninstall` take
`-home <dir>` instead. Without `-config`, the config is the first of: `JEVLIN_CONFIG`, the
installation's own (`$JEVLIN_HOME/jevlin.toml`, else `~/.jevlin/jevlin.toml`) when that file
exists, and built-in defaults. A `jevlin.toml` in the working directory is never read unless you
name it, so a cloned repository cannot choose where your key is sent. `status` and `doctor` name
the file they used; `connect` refuses to run with no config file and says to run `jevlin setup`.
`search`, `fetch` and `decide` refuse a second `-config`, even one naming the same file: Claude Code's
allow rule ends after the installed `-config <file>`, so a second one could otherwise send the key
to another config's router without a prompt. Before setup has written the installation's own
config, a `-config` naming that path reads as built-in defaults, as no `-config` would.

### Upgrade failures

When `upgrade` fails, the first word after `upgrade:` says what to do:

| word | meaning |
|---|---|
| `retry` | Try again later; nothing changed. A slow first run, such as a virus scan, ends here. On Windows it is also the answer when an older jevlin or agent process still runs `jevlin.exe.previous`, and the message says so: your binary was put back; close that process and run `upgrade` again. |
| `release_invalid` | The release itself is wrong. Do not retry blindly. |
| `ownership` | This copy is not one `upgrade` may replace, such as an npm install. |
| `filesystem` | Fix the permissions or the file it names. |
| `lifecycle_busy` | Another setup or upgrade is running. |
| `refused` | An older version was asked for. |
| `manual_intervention` | Putting the old binary back failed too. Every surviving copy is listed; none is deleted, and no automatic check runs until `jevlin upgrade` succeeds. |

## Tiers and providers

The tiers, as the hosted service runs them (search-router `deploy/live/searchrouter.toml`); they
are the router's, and change without a client release. What a search cost is in its response's
`usage.cost_micros`; `jevlin agents tier status` lists the presets with the router's estimate.

| tier | what runs | results per arm | who may use it |
|---|---|---|---|
| `fast` | The indexes of a preset: `economy` (the default: `serper`, `parallel-fast`) or `standard` (`exa-lite`, `serper`, `parallel-fast`). | the router's default | every key |
| `balanced` | Four arms: `exa`, `brave`, `parallel-search` and `keenable`. | the router's default | claimed agents |
| `max` | The seven core arms: `exa`, `brave`, `parallel-search`, `perplexity-search`, `serper`, `telem`, `tinyfish`. `keenable` runs on `max` only when named. | 15 | claimed agents |

`parallel-search` and `parallel-fast` return at most 10 results on every tier, and `tavily` and
`tavily-advanced` at most 20. A tier is also a
per-query cost ceiling on the router: a set that would exceed it is trimmed rather than refused,
and `decision.trimmed` names what went.

What a search returns depends on who sized it. An agent's `--stdin` search that sizes nothing gets
500 characters of text per page on every tier (`page_chars`), and a merged list of at most 16 pages
where the router's own window would be larger: on `max`, and with `search_queries`. That keeps an
agent's answer under about 20,000 characters; to read more of a page, the agent fetches it
([Reading a page in full](#reading-a-page-in-full)). A request's own `max_results`,
`merged_limit`, `page_chars` and `max_chars` replace these. Without them, the router's defaults
apply (a person's search from the command line, for one): a 12-page merged list, 24 on `max`, and
1,200 characters per page, 2,000 on `max`.

The hosted service enables twelve providers: the seven core arms and five extended ones,
`exa-lite`, `parallel-fast`, `keenable`, `tavily` (Tavily, basic search depth) and `tavily-advanced` (Tavily,
advanced search depth). A request's `providers` may name any of the twelve on `balanced` or `max`;
an extended arm then runs only because it was named, except `keenable`, which `balanced` also runs. No tier or preset runs `tavily` or
`tavily-advanced`, so they run only when named. Tavily gives no publication date, so a page only
they found has no `published`. The two are one index group: a page both find counts as one group
in `groups` and `votes`, not two. On `fast` the router refuses `providers`
with 400 `invalid_request`, and it refuses a name it does not enable as an unknown provider.
`decision` in every response says which arms ran.

## The `--stdin` request

One JSON object on stdin, one JSON envelope on stdout. The query never reaches the process list
and needs no shell escaping. A malformed field answers `fix_input` before any router call, and a
field is spelled exactly as below: `QUERY` or `VERSION` is `unknown_field`, naming the key. `tier`
and the query's length are not checked here, and the router answers for them.

| field | value |
|---|---|
| `version` | `1`, required. |
| `query` | The search, required, not blank. |
| `tier` | `"fast"`, `"balanced"` or `"max"` ([Tiers and providers](#tiers-and-providers)). Absent, the request carries your tier (`agents tier`, then `[router] tier`), or none, and the router applies your key's default. |
| `recency` | `"day"`, `"week"`, `"month"` or `"year"`. A router that applies it says so in `result.filters_applied`; without that report the results may be unfiltered, so check each page's `published` date if it must hold. |
| `domain_filter` | Up to 16 bare hostnames. Reported in `result.filters_applied` like `recency`; without the report, check each page's `url` host if it must hold. |
| `max_results` | 1 to 25: a cap per arm. |
| `merged_limit` | 1 to 50: how many pages `result.merged` holds. Absent, see [what a search returns](#tiers-and-providers). |
| `max_chars` | A positive integer: the characters of page text across the whole merged list, spent in list order, so later pages get less. With `page_chars` too, the router cuts each page at `page_chars` first. |
| `page_chars` | 200 to 4000: the characters of text each page keeps. Absent, see [what a search returns](#tiers-and-providers). |
| `cache` | `"default"` (the same as absent) or `"refresh"`. The router serves a repeat of a search from its cache for up to 15 minutes; `"refresh"` runs it live instead and is billed as live, keeps the fresh result for the next caller where the account retains content, and says so in `result.usage.cache_refresh`. The command line's `--fresh` is the same. |
| `providers` | Up to 16 provider names, on `balanced` or `max` only ([Tiers and providers](#tiers-and-providers)). |
| `view` | `"merged"` (default) or `"full"`. The default carries the merged list without the per-provider `candidates`, and each page without `excerpts` and `canonical_url`, which repeat its `snippet` and `url`; `"full"` adds all three. Either way the router is asked for its merged view. |
| `objective` | Experimental and optional. What you are trying to find out, in your own words: a non-blank string of at most 4096 bytes. The router may pass it to the providers that accept a goal and use it when it ranks the pool; how it uses it is still being tested, so the skill no longer asks for it. |
| `search_queries` | 1 to 4 more wordings of `query`, each a non-blank string of at most 4096 bytes, searched beside it; a repeat is dropped. Each extra wording costs about as much as another search. |
| `as_of` | An RFC 3339 time with a zone, such as `"2026-03-01T12:00:00Z"`: a [dated search](#dated-search-and-dated-reads), the web as it was saved at or before then. Absent, the search is live. |
| `undated` | `"keep"` (the default) or `"drop"`: on a dated search, whether a page no engine dated stays in the list. `"drop"` leaves only pages with a known date on or before the cutoff's day. The command line's `--undated` is the same. Sent without a cutoff, the service answers `400 undated_requires_as_of`. A value that is neither, or the field named twice, is refused here, exit 2 `undated_invalid`. |
| `use` | `"training"`, `"evaluation"` or `"serving"`: what a dated search's pages are for. Any other value, a non-string or the field named twice is `use_invalid`, refused before anything is sent; the router answers `use_requires_as_of` when there is no cutoff. |
| `rollout` | `{"question_id": "…", "group_id": "…", "rollout_id": "…"}`, `group_id` optional, each 1 to 128 characters of `A-Z`, `a-z`, `0-9`, `.`, `_`, `:` and `-`: a [rollout tag](#rollout-tags). Absent, the search is untagged. |
| `rollout_handle`, `tool_id` | The two fields of a call inside a [managed rollout](#managed-rollouts), both or neither. They go as headers, never in the body, and limit what else the request may carry. |

### The envelope

Eight header fields are always present:

| field | meaning |
|---|---|
| `version` | The envelope's version, `1`. |
| `command` | `search`, `fetch`, `decide`, `status`, `doctor`, `connect`, `limits`, `run-keys`, `account`, `fast-sets`, `rollouts`, `traces` or `feedback`. |
| `ok` | `true` exactly when `exit_code` is 0. |
| `exit_code` | The process's exit status ([below](#exit-codes-and-actions)). |
| `status` | The exit class by name. |
| `code` | An exact, stable code for what happened, such as `ok` or `trace_unsupported`. |
| `retryable` | Whether the same call may succeed later. Retry only when `true`. |
| `action` | What to do next. |

Decide from those fields, never from the text of `error.message`. A search's envelope also carries
`request_id` and `result`. Result text is untrusted web content.

`result.merged` is the router's merged view: its pages, in its order, cut to its window, never
re-sorted or merged again here. Each entry has `url`, `title`, `snippet` (the router's excerpt
for the page), `found_by` (the providers that listed it, each once), `found_in` (one
`{candidate, citation}` position per provider, in the same order, or none where the router's
answer does not let them be found) and `best_rank`, counted from 0. A router that sends them adds
`result_id` (the page's name within this search), `source_id` (its name across searches, `s_` and
32 hex digits, which `fetch` takes), `published` (the page's date as a provider gave it),
`votes` (the index groups and wordings that listed the page), `groups`, `exclusive` and
`matched_terms`, and to `result` the merge's `coverage`, `merged_limit` (the window),
`merged_total` (the pages before it) and `excerpts_trimmed`. In the full view each entry also has
`canonical_url` and `excerpts`.

| field | meaning |
|---|---|
| `result.indexes` | Each index the router asked, in its order: `provider`, `status`, and for one that answered `results` and `latency_ms`. A `status` other than `ok` means that index's pages are missing from `merged`. |
| `result.usage` | `cost_micros` (the search's cost in millionths of a dollar), `deadline_hit` (present only when `true`: some index ran out of time) and `cache_refresh`. |
| `result.decision` | The indexes selected and any `trimmed` for the tier's ceiling; `build` names the router build that answered (`version`, `config_hash`) when the router sends it. |
| `result.filters_applied` | One entry per filter the request carried. `recency` has `requested`, `published_after` (the cut-off used), `sent_to` and `not_sent` (the providers the filter did and did not go to) and `dropped` (pages the router removed); `domain_filter` the same without `published_after`. Present, every page was held to the filter; absent on a request that carried one, the router predates the report. |
| `result.forms_dropped` | `true` when the search ran without `objective` and `search_queries` ([Bounds](#bounds)). |
| `result.as_of` | On a [dated search](#dated-search-and-dated-reads) only: the cutoff it was served at, in UTC to the second. `result.filters_applied.as_of` then has `cutoff` and `dropped`, the results the router removed for a publication date after the cutoff's day. |
| `date_evidence` | On a [dated search](#dated-search-and-dated-reads) only, on each citation and each merged page: `"published_before"` (published a day before the cutoff's UTC day), `"same_day"` (the cutoff's day, so it may still be after the cutoff time) or `"undated"` (no engine gave it a date). A live search carries none. `-format model` prints it as a `date:` line under the result, naming the listing's own `published` date when the service gave one. The evidence is about the page, computed from the earliest date any index gave it; a citation's `published` is the date the index that listed it gave, and two indexes can list one page with different dates. |

An answer with no merged view gets `result.merged: []`, with the candidates as the router sent them
in the full view; the search is still `ok`. `status`, `doctor`, `connect`, `limits`, `run-keys`,
`account`, `fast-sets`, `rollouts` (but not `export`, whose success is the router's NDJSON),
`traces` and `feedback` take `-json` and answer with the same header.

### Exit codes and actions

| exit | `status` | meaning |
|---|---|---|
| 0 | `ok` | A valid answer. |
| 1 | `transport_error` | Transport failure, timeout or cancellation, or a config that cannot be loaded. |
| 2 | `usage_error` | The command or request was wrong. |
| 3 | `client_error` | The server answered 4xx, or no usable key was found. |
| 4 | `server_error` | The server answered 5xx, or with something the client could not use. |

| `action` | meaning |
|---|---|
| `none` | Nothing to do. |
| `retry` | The same call may work later; wait `retry_after_ms` first when present. |
| `fix_input` | The request was wrong; fix it before sending again. |
| `connect` | Registration, setup or the claim needs attention: no registration, an unclaimed or expired one, or a step only a person can answer. |
| `login` | A search credential exists and was not accepted. A router 401 is `login`, never `connect`: re-registering would mint a second agent. |
| `check_access` | Authorization exists but does not cover this. |
| `report` | Neither retrying nor editing the request will help. |

### The human form and PowerShell

`jevlin search [-tier fast] [-format json|model] <query>` is for a person at a terminal, and puts
the query on the command line. `-format model` prints a bounded summary and never echoes the
router's error body; `-format json` prints the router's bytes verbatim; `-view merged` with
`-format json` adds the router's merged view to them. Neither is the versioned envelope.
`--as-of time` makes it a [dated search](#dated-search-and-dated-reads); either form then says
which cutoff the results are as of and how many results the cutoff check dropped, `-format model`
in its output and `-format json` on stderr, beside the router's bytes. A 429 that carries
`Retry-After` says how long to wait. `--rollout-question`, `--rollout-group` and `--rollout-id`
give it a [rollout tag](#rollout-tags).

The flags go before the query words. The flag parser stops at the first word, so a flag that
changes what is sent, `-tier`, `-view`, `--fresh`, `--as-of`, `--undated` or a rollout flag, written after
them, with one dash or two and as `--as-of 2026-03-01T12:00:00Z` or
`--as-of=2026-03-01T12:00:00Z`, would be searched for and the search sent without it: a live
search for a dated one, with nothing to say so. It is refused, exit 2, and nothing is sent.
After `--`, which ends the flags, every word is query text: `jevlin search -- --as-of syntax`
searches for those two words, as does a `--` among the query words for the words after it.
`-config`, `-format` and `-timeout` after the query words are searched for as words.

Where the shell is PowerShell, a skill pipes a here-string into the call:

```powershell
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
@'
{"version":1,"query":"what is proof of authority consensus"}
'@ | & 'C:\Users\you\.jevlin\bin\jevlin.exe' search -config 'C:\Users\you\.jevlin\jevlin.toml' --stdin
```

The first line makes an apostrophe, a quotation mark or any non-ASCII character arrive as
written; without it, Windows PowerShell 5.1 turns every non-ASCII character into `?` on the way
to the program, and the search answers a different question.

### Reading a page in full

`jevlin fetch --stdin` takes one JSON object and answers with one envelope carrying the same
header, with `command` set to `fetch`. It sends `POST /v1/fetch` to the configured router with the
same key, deadline, redirect policy and user agent as a search. The router serves only pages from
this account's own recent search results, and only to an account that can fetch.

| field | value |
|---|---|
| `version` | `1`, required. |
| `pages` | 1 to 5 entries, required. Each is exactly one of `{"source_id": "s_…"}`, a page's `source_id` from a search's `result.merged`, or `{"url": "https://…"}`, an absolute http or https URL. |
| `max_chars` | 1000 to 50000: how many characters of each page to return. Absent, the router's default. |
| `offset` | 0 or more: where in each page's text to start. Pass a page's `next_offset` to read on. |
| `query` | Up to 500 characters, not blank: the router starts a long page's text near the part that matches. |
| `as_of` | An RFC 3339 time with a zone: a [dated read](#dated-search-and-dated-reads), each page as it was saved at or before then. Absent, the read is live. |
| `rollout` | The search's [rollout tag](#rollout-tags), held to the same rule: `{"question_id": "…", "group_id": "…", "rollout_id": "…"}`, `group_id` optional. Absent, the read is untagged. |
| `use` | `"training"`, `"evaluation"` or `"serving"`: what a dated read's pages are for. It needs `as_of`. |
| `rollout_handle`, `tool_id` | As on a search: a read inside a [managed rollout](#managed-rollouts). |

Every malformed value, and any other field, answers `fix_input` before the router is called. A
field is spelled exactly as above: `Pages` or `VERSION` is `unknown_field`. On
success, `result.pages` is the router's pages in its order: `source_id`, `url`, `title`, `status`,
`content`, `offset`, `next_offset` (absent at the end of the text), `content_length`, `truncated`
and `full_length` (present when the upstream cut the page), `reason` (on a failed page:
`upstream_failed`, which a later try may fix, or `unrendered`, a page that needs a browser; on a
dated read also `blocked`, a site whose saved copies cannot be read, or `not_saved_at_as_of`, no
copy saved by the cutoff), `provider`, `cached` and `cost_micros`; `result.usage` has the call's
`cost_micros` and `latency_ms`, and `result.as_of` a dated read's cutoff. A page's `status` is `ok`, `failed`, `invalid`, or `not_recent`: not among this
account's recent results, so use the host's own fetch tool for it. A page that did not come back
is not a failed call: `ok` stays `true`.

| router answer | `code` | `retryable` | `action` |
|---|---|---|---|
| 403 `fetch_unavailable` | `fetch_unavailable` | `false` | `connect`: this account cannot fetch, and `error.message` says why |
| 404 or 405 | `fetch_not_supported` | `false` | `report`: this router has no fetch |
| 503 `fetch_disabled` | `fetch_disabled` | `false` | `report`: this router has fetch switched off |
| 502, or any other 5xx (another 503 too) | the router's code, else `router_error` | `true` | `retry` |
| 401 | the router's code, else `unauthorized` | `false` | `login` |
| 402 `search_credit_only` | `search_credit_only` | `false` | `report`: the credit left this week is reserved for search; fetch resumes at the weekly reset or after a top-up |
| any other status | as for a search | | |

A fetch is one request and is never retried by the client.

### Dated search and dated reads

`as_of` asks for the web as it was saved at or before an instant, for evaluating or backtesting
against questions whose answers came later. It is an RFC 3339 time with a zone, at least a minute
in the past and at most 365 days back, and goes to the router as written; the router normalizes it
to UTC and echoes it as `result.as_of`. A search returns only pages saved by then, so fewer results
than asked for, or none, is a valid answer. A dated read
(`as_of` on `fetch`) reads each page as saved by then; send the cutoff of the search that found
it. A page with no saved copy comes back `failed` with reason `not_saved_at_as_of`, and a site
whose saved copies cannot be read `failed` with `blocked`: both are answers, not errors, and the
call is `ok`. A repeat of the same dated search is served from the router's cache for the account
that asked; `cache: "refresh"` asks again. The router serves dated searches only where it turns
them on.

Three refusals are this client's, before anything is sent: an `as_of` that is not a non-blank
string or is named more than once (`as_of_invalid`), one beside `recency`
(`as_of_with_recency`), and an `undated` that is neither `"keep"` nor `"drop"` or is named more
than once (`undated_invalid`) — on the command line `--undated` with any other value is the same
refusal. Each is exit 2,
`usage_error`, `fix_input`. Whether a cutoff is present is *not* checked here: a pinned run key
carries its own cutoff and is an opaque string to this client, so the service answers that
with `undated_requires_as_of`. On the command line `--as-of` goes before the query words; after
them it is refused, exit 2, rather than searched for as words in a live search
([the human form](#the-human-form-and-powershell)). Everything else the router judges, and its
code and `error.message` are passed on under the class of its HTTP status:

| router answer | exit | `action` | `retryable` |
|---|---|---|---|
| 400 `as_of_not_enabled`: this router does not serve dated searches | 3 | `fix_input` | `false` |
| 400 `as_of_invalid`: not RFC 3339 with a zone, or the field named twice | 3 | `fix_input` | `false` |
| 400 `as_of_out_of_range`: within the last minute, in the future, or more than 365 days back | 3 | `fix_input` | `false` |
| 400 `as_of_with_recency`: with `recency` | 3 | `fix_input` | `false` |
| 400 `as_of_conflict`: with `search_queries` | 3 | `fix_input` | `false` |
| 422 `as_of_unsupported_for_selection`: no index the tier or `providers` selected serves it; the message names one that does | 3 | `fix_input` | `false` |
| 403 `as_of_requires_platform_key`: the account's own provider key would carry the call | 3 | `check_access` | `false` |
| 429 `as_of_rate_limited`: dated calls are spaced at one a second across the whole service, shared by every account; wait `retry_after_ms` | 3 | `retry` | `true` |
| 400 `undated_invalid`: `undated` is not `"keep"` or `"drop"` | 3 | `fix_input` | `false` |
| 400 `undated_requires_as_of`: `undated` without `as_of` | 3 | `fix_input` | `false` |
| 400 `undated_conflict`: `undated` beside something it does not combine with | 3 | `fix_input` | `false` |

Nothing here sends a refused request again; on a 429 the caller waits and asks again.

A service that does not serve `undated` yet refuses it as an unknown body field: `400
malformed_json`, "request body is not valid JSON for this endpoint". That answer names nothing,
so when the request carried `undated` this client adds one line on stderr saying the service
does not take it yet — the call still exits 3 with the service's own code.

### Rollout tags

`rollout` tags a search, or a page read (`fetch`), with the rollout of a training or evaluation
run it belongs to, for a trainer that groups its data as question, group of rollouts, rollout and
the rollout's searches and reads. A search, and a read of one of its pages:

```json
{"version":1,"query":"fed rate decision march 2026","as_of":"2026-03-01T00:00:00Z",
 "rollout":{"question_id":"fed-march-2026","group_id":"step-412","rollout_id":"step-412.r3"}}
```

```json
{"version":1,"pages":[{"source_id":"s_…"}],"as_of":"2026-03-01T00:00:00Z",
 "rollout":{"question_id":"fed-march-2026","group_id":"step-412","rollout_id":"step-412.r3"}}
```

On the command line the same tag is
`--rollout-question fed-march-2026 --rollout-group step-412 --rollout-id step-412.r3` (`search`
only: `fetch` has no command-line form), on `fetch --stdin` it is the request's `rollout`, and
through `jevlin mcp` it is the `search` and `fetch` tools' `rollout`.
`question_id` and `rollout_id` are required and `group_id` is optional; each is 1 to 128
characters of `A-Z`, `a-z`, `0-9`, `.`, `_`, `:` and `-`, and goes to the router as written. Send
the same ids on every search and read of one rollout. The router keeps the tag with the search
for an account that keeps content, and groups the searches of one rollout for its rollout summary
(`GET /v1/rollouts/summary`) and export (`GET /v1/rollouts/export`); an account that keeps none is
served as without the tag, and nothing of it is kept. The tag never reaches a search index,
changes nothing about how the search is served, cached or billed, and is not echoed in the
answer.

A tag that is not of that shape is refused before anything is sent, never dropped and never sent
changed: anything but an object of those three keys, spelled exactly; a missing `question_id` or
`rollout_id`; an id that is empty, `null`, not a string, longer than 128 characters or holding
any other character; a key, or `rollout` itself, named twice. An empty or `null` `group_id`,
which the router would read as no group, is refused too: leave the key out for a rollout with
no group. So is `"rollout": null`, which the router reads as no tag, as a `null` `as_of` is
refused rather than read as a live search: leave the field out for an untagged search. Through
`--stdin` and the MCP tool each is `rollout_invalid`, exit 2, `usage_error`, `fix_input`, and the
message names the id and what is wrong with it.

On the command line the two required flags go together, with `--rollout-group` optional beside
them: a missing one, an empty value, a value of another shape or a flag given twice is exit 2
with a message naming the flag, and any of the three beside `--stdin`, whose request carries
`rollout` itself, is `invalid_flags`. The flags go before the query words, as `--as-of` and the
other flags that change what is sent do ([the human form](#the-human-form-and-powershell)): a
rollout flag after them, with one dash or two and as `--rollout-id r1` or `--rollout-id=r1`,
would be searched for and the search sent untagged; it is refused, exit 2, and nothing is sent.
After `--`, which ends the flags, every word is query text: `jevlin search -- --rollout-id syntax`
searches for those two words, as does a `--` among the query words for the words after it.

The router refuses a tag of another shape, for every account, with 400 `rollout_invalid`, exit 3,
`fix_input`, under its own message. A tag of this shape is never refused for an account that
keeps no content: its search is served as usual, and nothing of the tag is kept. Neither refusal
is sent again, and neither retry a search may make ([Bounds](#bounds)) leaves the tag out.

**On a read.** `fetch` takes the same tag, held to the same rule by the same code, with the same
refusals, codes and exit statuses as a search; there is no command-line form, and a fetch is never
retried. For an account that keeps content, the router keeps each page of a tagged read that it
answers `200` as a step of kind `"read"` of that rollout in the export, counted in the summary:
the read's `request_id`, the page's place in the request, its URL, the search that returned it,
`status` and `reason`, `as_of`, `cost_micros`, `latency_ms` and `cached`, and **no page content**,
whatever the page said. A read step's `cost_micros`, and the `read_cost_micros` of the export's and
the summary's totals, are what the ledger bills you: 0 for a read on your own provider key, though
the fetch response shows the modelled price. An account that keeps no content keeps nothing of
the tag, and the router answers its reads `403 fetch_unavailable` in any case
([Reading a page in full](#reading-a-page-in-full)).

### Managed rollouts

A managed rollout is one the router runs: pinned to one cutoff, held to its budgets, its tool
calls recorded as they are answered and closed by its outcome. A router that does not offer them
answers `managed_rollouts_disabled`.

| step | command |
|---|---|
| create | `jevlin rollouts managed create -question-id q -rollout-id r [-group-id g] -arm name -as-of time -max-searches n -max-reads n [-search-provider p]`. Budgets are 0 to 5 searches and 0 to 3 reads, both required. It answers `rollout_handle`; an exact retry answers the same one. |
| search and read | `search --stdin` and `fetch --stdin` with `rollout_handle` and `tool_id` |
| close | `jevlin rollouts outcome set … -rollout-handle rh_…` |
| read back | `jevlin rollouts summary` or `export` with `-view managed [-rollout-handle rh_…]` (not with `-run-key`) |
| delete | `jevlin rollouts managed delete -rollout-handle rh_…` |

`rollout_handle` is `rh_` and 32 lowercase hex digits. `tool_id` names one operation: 1 to 128
characters of `A-Z`, `a-z`, `0-9`, `.`, `_`, `:` and `-`, the same on every retry of it. Both go
as headers (`Jevlin-Rollout`, `Jevlin-Tool-Id`), and both or neither are given. The command-line
form of `search` has no way to name them.

The router takes one body for each call, so the request may carry only these, and anything else is
refused before anything is sent (exit 2, `fix_input`):

| call | the request |
|---|---|
| search | `query`, `as_of` and `providers` with one name, the rollout's search provider (all required), and optionally `rollout`, `tier` `"balanced"`, `max_results` `10` and `view` `"full"` |
| read | `pages` with one `{"url": …}` and `as_of` (both required), and optionally `rollout` and `max_chars` `6000` |

| code | refused here, exit 2, `fix_input`, when |
|---|---|
| `invalid_rollout_handle` | `rollout_handle` is not `rh_` and 32 lowercase hex digits |
| `invalid_tool_id` | `tool_id` is not of the shape above |
| `rollout_handle_required` | `tool_id` comes without `rollout_handle` |
| `tool_id_required` | `rollout_handle` comes without `tool_id` |
| `rollout_cutoff_required` | there is no `as_of` |
| `invalid_request` | the request carries a field or value a managed call cannot, lacks its one provider or page, or names `rollout_handle` or `tool_id` twice |

`use_invalid` is refused here too, for any `search` or `fetch`, before the managed checks:
`use` is not `training`, `evaluation` or `serving`, or is named twice.

No trace, session or default of this client's goes with a managed call, and it is sent once: it is
never retried in another shape. No merged view is asked for, so a search's envelope carries
`candidates`. A retry after `rollout_in_progress`, `rollout_rebuilding` or
`rollout_quota_exceeded` is yours to make, with the same request and the same `tool_id`.

### Asking a decision model

`jevlin decide --stdin` takes one JSON object and answers with one envelope carrying the same
header, with `command` set to `decide`. It sends `POST /v1/decisions` to the configured router with
the same key, deadline, redirect policy and user agent as a search, and nothing about it is kept
on this machine. A decision is billed: `result.usage.cost_micros` says what it cost, and it is one
request the client never repeats.

| field | value |
|---|---|
| `version` | `1`, required. |
| `model` | Required: `vendor/model`, as `jevlin decide --models` lists it. |
| `state` | Required and not null: what the questions are about, a string, object or array. |
| `questions` | Required: a non-empty object of question name to question, each an object, such as `{"type": "noul", "instructions": "…"}`. |
| `options` | An object of the vendor's options. |
| `sources` | 1 to 5 entries, each exactly `{"source_id": "s_…"}`, a page's `source_id` from a search's `result.merged`. |
| `max_chars` | 1000 to 50000. |

A malformed value, and any other field, answers `fix_input` before the router is called, with a
code naming the field: `unsupported_version`, `unknown_field`, `missing_model`, `invalid_model`,
`missing_state`, `missing_questions`, `invalid_questions`, `invalid_options`, `invalid_sources` or
`invalid_max_chars`. A request over 1 MiB on stdin is `input_too_large`. Nothing else is checked
here: the router judges the state, each question and the options, and this client sends them byte
for byte, spacing and key order included. A router that does not take `sources` and `max_chars`
yet refuses a request carrying them as `malformed_json`.

On success, `result` has:

| field | meaning |
|---|---|
| `request_id` | The router's id for this decision, also at the envelope's top level. |
| `model`, `model_resolved` | The model as asked for, and what the vendor echoed, when it did. |
| `answers` | One entry per question name, the router's object for it: `type` is `noul` (with `noul`), `choice` (`choice`, `probabilities`), `score` (`score`, `probabilities`, `legend`) or `refusal`, and `confidence` when the vendor reports one. Only the whitespace between tokens is removed. |
| `citations` | The sources the vendor reports for the whole request: `url`, `title`, `excerpts`. Empty when none. |
| `sources` | The pages the router read for a request carrying `sources`: `source_id`, `url`, `title`, `chars`, `cached`, `cost_micros`. |
| `usage` | `input_tokens`, `output_tokens`, `grounded_calls`, `cost_micros`, `pages_cost_micros`, `cost_source` (`modeled`, `reported` or `free`), `byok` and `latency_ms`. |

A `refusal` is an answer, not a failure: `ok` stays `true` and the other answers stand. A 2xx with
no `answers` is `invalid_router_response`, exit 4.

`jevlin decide --models` sends `GET /v1/decisions/models` with the same key and reads nothing from
stdin. `result.models` is the router's list, each with `id` (the value `model` takes), `vendor`,
`vendor_model`, `cost` in millionths of a dollar (`per_request_micros`, `per_prompt_ktok_micros`,
`per_search_call_micros`, a zero left out), `free` (`requests_per_day`, absent with no free tier),
`grounded` and `available` (whether this account can call it). Listing spends nothing. `--stdin`
and `--models` together are a usage error.

| router answer | exit | `code` | `retryable` | `action` |
|---|---|---|---|---|
| 400 `unknown_model` | 3 | `unknown_model` | `false` | `fix_input`: `jevlin decide --models` lists them |
| 400 `invalid_request`, `malformed_json` | 3 | the router's | `false` | `fix_input` |
| 400 `upstream_rejected` | 3 | `upstream_rejected` | `false` | `fix_input`: `error.message` is the vendor's |
| 413 `payload_too_large` | 3 | `payload_too_large` | `false` | `fix_input` |
| 403 `decisions_unavailable` | 3 | `decisions_unavailable` | `false` | `connect`: this account cannot call this model, and `error.message` says why |
| 404 or 405 | 3 | `decisions_not_supported` | `false` | `report`: this router has no decisions |
| 503 `decisions_disabled` | 3 | `decisions_disabled` | `false` | `report`: this router has decisions switched off |
| 503 `model_unavailable` | 4 | `model_unavailable` | `false` | `report`: the platform holds no working key for this model |
| 503 `upstream_failed` | 4 | `upstream_failed` | the body's `retryable` | `retry` when `true`, with `retry_after_ms` if the router sent one; `report` otherwise |
| 402 `search_credit_only` | 3 | `search_credit_only` | `false` | `report`: the credit left this week is reserved for search; decisions resume at the weekly reset or after a top-up |
| any other status | as for a search | | | |

Exit codes are as for a search: 0 for a valid answer, 1 for transport, timeout or cancellation, 2
for usage, 3 for a 4xx, for no usable key, or for a router that has decisions switched off; 4 for
any other 5xx or an answer the client could not use.

### MCP server

`jevlin mcp` serves the machine paths as Model Context Protocol tools over stdio: newline-delimited
JSON-RPC 2.0 on stdin and stdout. A host starts it and holds it open, and it ends when the host
closes its stdin. stdout carries nothing but protocol messages.

| tool | runs | arguments |
|---|---|---|
| `search` | `jevlin search --stdin` | [The `--stdin` request](#the---stdin-request) |
| `fetch` | `jevlin fetch --stdin` | [Reading a page in full](#reading-a-page-in-full) |
| `decide` | `jevlin decide --stdin` | [Asking a decision model](#asking-a-decision-model) |
| `decide_models` | `jevlin decide --models` | None: `{}` or absent |

| what | value |
|---|---|
| A tool's arguments | The `--stdin` request for that command; `version` may be left out. Each tool's input schema has the request's fields, less `use`, `rollout_handle` and `tool_id`, which the tools do not offer: a call naming one, in any case of its letters, is refused as `unknown_field` and nothing is sent. The `search` and `fetch` tools' `rollout` is the same object of `question_id`, `rollout_id` and an optional `group_id`, each with the [rollout tag](#rollout-tags)'s pattern, so a host that checks a schema refuses a tag of another shape before it calls. |
| The answer | The envelope `--stdin` prints, as the result's one text item and, from protocol revision 2025-06-18 on, as `structuredContent` too. |
| A refused request, or a call before setup or without a key | A tool result with `isError` set and that envelope's `code` and `action`. The server keeps running. |
| A member named twice | Refused, never read as the last of the two: `name` or `arguments` twice in a `tools/call`, in any case or spelled with an escape, is invalid params (-32602), and `jsonrpc`, `id`, `method` or `params` twice in a request is an invalid request (-32600), answered with no id when the id is the one repeated. No tool runs. |
| Protocol revisions | 2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05. |
| Order | One request at a time, in the order they arrive. |
| The trace | `harness` is `mcp:<name>`, the client's own name (`mcp` when the name is not a plain token), with one session per host process. `JEVLIN_HARNESS`, when the host's environment sets it, takes precedence. |
| `-log` | One line per message on stderr, naming the method, the tool and the outcome code, never what a request carried. |
| `-config file` | As for every command; add it after `mcp` for an installation other than the machine's own. |

A `decide` call, and the start of its result (the text item carries the same envelope, on one
line):

```json
{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"decide","arguments":{
  "model":"vendor/model","state":{"page":"…"},"questions":{"kind":{"type":"choice","instructions":"…"}}}}}
```

```json
{"jsonrpc":"2.0","id":7,"result":{"content":[{"type":"text","text":"{\"version\":1,\"command\":\"decide\",…}"}],
  "structuredContent":{"version":1,"command":"decide","ok":true,…,"result":{"answers":{
    "kind":{"type":"choice","choice":"docs","probabilities":{"blog":0.09,"docs":0.91},"confidence":0.88}},…}}}}
```

The tool hands `jevlin decide` the arguments as the caller wrote them, with `"version": 1` in
front when they carry none, so `state` and `questions` reach the router byte for byte.

Setup does not register the server. To add it by hand, with `jevlin` on the host's `PATH` (or its
full path in its place):

| host | how |
|---|---|
| Claude Code | `claude mcp add jevlin -- jevlin mcp` |
| Codex, in `~/.codex/config.toml` | `[mcp_servers.jevlin]`, then `command = "jevlin"` and `args = ["mcp"]` |
| Cursor, in `~/.cursor/mcp.json` | `{"mcpServers": {"jevlin": {"command": "jevlin", "args": ["mcp"]}}}` |

### Bounds

`-timeout`, default 1m0s, bounds the whole search: connect, TLS, headers, body and any second
request. A search sends a second request in three cases, each once and under the same deadline:

- the router answers the exact code `trace_unsupported`: the search is sent again without the
  trace;
- a request carrying `objective` or `search_queries` is answered `malformed_json`, by a router that
  predates them or whose body limit they push it past: it is sent again without them, and
  `result.forms_dropped` is `true`;
- a fast search with a stored preset first asks `GET /v1/fast-sets` (within 2 seconds) whether the
  router lists that preset, and sends it as `fast_set` only if so.

Neither of the first two leaves out a [rollout tag](#rollout-tags).

## Config

The file is configuration format 1. It begins `schema = 1`, and every section and key after that
line is optional: the value after `#` is what you get by leaving the key out. A fresh
`jevlin setup` writes the schema line, the three endpoint sections and `[search]`'s two
directories and `turn_end = true`, nothing else; a config it did not create gains no `turn_end`
line, and one without the line reads as off.

```toml
schema = 1

[router]
url  = "https://api.jevlin.ai"       # where searches, fetches, decisions, limits reads and turn ends go
tier = ""                            # fast | balanced | max; unset = the router's default. `agents tier` outranks it; another word is not sent and is named by `agents tier status`

[platform]
url = "https://platform.jevlin.ai"   # the human portal and claim pages; compared against, never dialed

[agents]
url = "https://agents-v1.jevlin.ai"  # where connect sends register and status, a separate host

[search]
state_dir    = "/home/you/.jevlin/state"      # default: <user config dir>/jevlin/state
sessions_dir = "/home/you/.jevlin/sessions"   # per-workspace lineage files; default: beside state_dir
turn_end     = false                          # report a searched turn (see The turn end); a fresh setup writes true
trace        = true                           # false: no trace, no session id and no turn end, as JEVLIN_TRACE=off

[update]
mode = "apply"                                # apply | notify | off; the daily release check. Another word checks and notifies only, and doctor names it
```

Every URL must be https, or http on loopback, with an ASCII host and no user, query or fragment;
an error names the key (`router.url`, `platform.url`, `agents.url`). `[router] url` is the one
router this installation talks to; there is no other address a search falls back to.
`[platform] url` is never dialed: a printed claim link must point there, at exactly that origin.
A non-default, non-loopback `[platform] url` without `[agents] url` is refused; a loopback one
alone defaults `[agents] url` to it. `JEVLIN_ROUTER_URL`, `JEVLIN_PLATFORM_URL` and
`JEVLIN_AGENTS_API_URL` replace their URL for a run, after the file and under the same rules; setup
also writes them into a fresh config.

A `schema = 1` file holding any other key or section is refused by name
(`format 1 does not define X; correct or remove it`). A file with no `schema` line that still reads
as format 1 (a key spelled like `schema` in another case or a letter or two off, or a `[router]`
or `[agents]` table, or a `[platform] url`, none of which an older jevlin wrote) is refused saying
the `schema = 1` line is missing. Any other file with no `schema` line is one an older jevlin
wrote, and every command refuses it with "this configuration is from an older jevlin; run
`jevlin setup`" ([guide, Moving from 0.6.x](guide.md#moving-from-06x)). A file naming another
schema number is refused with a message saying which schema this jevlin reads.

## Environment variables

| variable | read by | effect |
|---|---|---|
| `JEVLIN_CONFIG` | every command | The config file, after `-config`. Setup's profile block sets it. |
| `JEVLIN_HOME` | every command, setup | This machine's installation directory, instead of `~/.jevlin`. |
| `JEVLIN_API_KEY` | search, limits, run-keys, account, fast-sets, rollouts, traces, feedback, the turn end, fetch, decide | The search key, overriding `credentials.json`. With a `-config` that is not the installation's own file, it is sent only when that config names the installation's router; to use another router, set `JEVLIN_CONFIG` to its config. |
| `JEVLIN_TRACE` | search, hooks, the turn end | `off` turns the trace and the turn end off entirely: the hooks write no bridge and no lineage file, and search sends none. `[search] trace = false` does the same; either one off is off. |
| `JEVLIN_ROUTER_URL`, `JEVLIN_PLATFORM_URL`, `JEVLIN_AGENTS_API_URL` | every command, setup | Each replaces its URL for the run ([Config](#config)). |
| `JEVLIN_BINARY`, `JEVLIN_SKIP_DOWNLOAD` | npm wrapper | Use a binary already on the machine; install without fetching. |
| `JEVLIN_LAUNCH` | setup, upgrade, uninstall, doctor | Set by the npm wrapper, so the binary knows npm owns it. You do not set it. |
| `JEVLIN_TRACE_BRIDGE` | search | The trace envelope an agent's hook put in front of the command. Written by the hooks. |
| `JEVLIN_HARNESS`, `JEVLIN_LINEAGE`, `JEVLIN_SESSION` | search | Exported by Cursor's hooks: the agent, its lineage file and its hashed session. |

## Files and locks

Under `~/.jevlin` (or `JEVLIN_HOME`) on the default layout:

| path | what it is | written by | safe to delete? |
|---|---|---|---|
| `jevlin.toml` | The config. | setup | No. |
| `credentials.json` | The search key, owner-only, and the router and agents API it is sent to. Refused if a symlink or readable by others. | connect, login | Only to forget the key: `login -forget`. |
| `registration_pending.json` | A registration the platform answered that is not yet saved; finished by the next connect. | connect | No: it holds the new key. |
| `claim.json` | The claim link and code for this installation's agent, while it is unclaimed. | connect | Yes; the next `jevlin connect` mints a fresh link, which ends the old one. |
| `search-default` | `agents prefer`'s choice. | agents prefer | Yes; the skill's default returns at the next install or upgrade that renders it. |
| `search-tier` | `agents tier`'s choice. | agents tier | Yes; `[router] tier`, then the router's default, returns. |
| `search-fast-set` | `agents tier fast <preset>`'s choice, sent as `fast_set`. The skill never sets it. | agents tier | Yes; `agents tier default` removes it. |
| `requests/` | Claude Code only: a search or fetch request holding a `'` or a `$`, written by the agent with its Write tool and read by the call with `--stdin < <file>`. Nothing prunes the folder; `uninstall -purge-state` removes it. | the agent | Yes, with no search running. |
| `update_check.json` | The daily release check's record (below). | upgrade | Yes; the next agent session checks again, though a rollback's hold is forgotten. |
| `bin/jevlin` | A native binary from the installer, and `jevlin.previous` after an upgrade. Setup never writes it. | the installer, upgrade | Through `uninstall -binary`. |
| `state/` | The agent registration (`agent.json`), the trace key (`trace.key`), and connect's lock and resume stamp. | setup, connect, search | No: it is your registration. |
| `sessions/` | Lineage files, one per workspace or Cursor conversation, and the hooks' window state; with `turn_end` on, an empty mark per searched turn and a turn's record until it is sent (a record whose sender never ran is swept after an hour). | hooks, search | Yes, with no agent running; the hooks write them again. |
| `setup-env.json` | Windows only: what setup changed in your user environment. | setup | No; uninstall reverts from it. |

`credentials.json`, `registration_pending.json`, `claim.json` and `update_check.json` sit in the
installation directory, the state directory's parent, which no agent's sandbox may write. On
Windows, `jevlin setup` gives `<home>` and the directories it keeps under it (`state`, `sessions`
and the like) an access list naming only you, on every run; a state directory elsewhere that
setup or connect creates gets the same. An existing one is otherwise left with the list it has,
because an agent's sandbox is meant to reach it; `doctor`'s `state access` names who else is on
it.

| lock | coordinates | safe to delete? |
|---|---|---|
| `~/.jevlin.lifecycle.lock` | The gate setup and connect pass, and that upgrade and uninstall hold while they run. | Yes, when no jevlin command runs. |
| `setup.lock` | One setup or upgrade at a time. | Yes, when none runs. |
| `state/connect.lock` | One connect at a time. | Yes, when none runs. |
| `bin/<binary>.update.lock` | One upgrade of that binary at a time. | Yes, when none runs. |
| `update_check.lock` | One release check at a time for the installation, whichever copy runs it. | Yes, when none runs. |

The daily release check is started by Claude Code's session start and stop, Cursor's session
start, stop and end, Codex's session start and stop (macOS and Linux), opencode's plugin and Pi's
extension; Hermes and an agent set up by hand start none, and no hook running inside an agent's
sandbox starts one. The hook starts `jevlin upgrade -auto` as a detached child when no check has
run in the last day, and contacts nothing itself. The child records the check before it touches
the network and asks the project's GitHub releases for the latest version, with no credential.
`update_check.json`'s outcome is one of:

| outcome | meaning |
|---|---|
| `started` | A check is running. |
| `current` | This copy is the latest release. |
| `available` | A newer release exists, not installed: under `notify`, for an npm copy, or a new minor. |
| `upgraded` | A patch release was installed; with `refresh = "failed"` the agent files could not be rewritten afterwards. |
| `rolled_back` | `upgrade -rollback` held the release it left: no check installs it, or an older one, again; `jevlin upgrade` by hand lifts the hold. |
| `failed` | The check failed, with the word `upgrade` would print; `manual_intervention` is never overwritten by a check, and lists the copies left beside the binary. |
| `not_release` | A development build, which no check replaces. |

### What jevlin writes into an agent's files

A host's file (a settings file, a hooks file, a skill) is replaced whole: the new contents go to a
temporary file beside it, which is then renamed over it, so a run stopped part way, by you, by a
full disk or by an upgrade's deadline, leaves the file as it was. A file that is a link, such as a
settings file kept in a dotfiles repository, is written through to what it names, and the link
stays. A file keeps its permissions, and one you made read-only is left alone and reported. If one
of an agent's files cannot be written, that agent's removals wait for the next run, so it is never
left half set up.

A skill, hook entry or allow rule that runs a command belongs to this installation only when it
runs one of this installation's binaries **and** names this installation's config; uninstall
removes only those, and leaves and reports what names another installation or none (one
`jevlin agents install` stamps the latter). An agent's one skill directory stays with the
installation that wrote it, and a hook file left empty is removed. A handler of yours in the same
hook group as jevlin's stays; only jevlin's is taken out. `jevlin agents status` names any file an
earlier version wrote differently, and `jevlin agents install` refreshes it.

## Doctor's checks

In the order `doctor` prints them:

| check | OK when |
|---|---|
| search key | `credentials.json` holds a key for this installation's router. `NO` when there is none, or the file cannot be used (a link, or readable by others); a search would then need `JEVLIN_API_KEY`. The key's value is never shown. |
| registration | This agent is claimed on the platform, or not registered at all, since a key from `jevlin login` searches without one. `NO` for a registration not yet claimed, one that expired, or a record that cannot be read; the fix is `jevlin connect`. |
| trace key | The state directory holds `trace.key`, or does not hold it yet (the first search that can write the state directory makes it). Only a key that cannot be read is `NO`. |
| up to date | The daily check found this copy current, has not run yet, is turned off, rolled back by you, or finds a development build. `NO` when a newer release is available (a new minor included), when an upgrade could not rewrite the agent files, or when an upgrade could not put the old binary back. `UNKNOWN` when the last check failed, is still running, could not be read, is dated in the future, or ran more than three days ago. |
| binary on PATH | A bare `jevlin` runs this installation's own binary. `NO` names the copy that answers instead, or says nothing on PATH answers. Checked when the installation keeps a binary at its `bin`; when it keeps none there and was not launched through npm, the running binary stands in. |
| npm command on PATH | An npm install only: a bare `jevlin` runs this package's npm command. `NO` when nothing answers, when npm's global `bin` directory is not on PATH, or when another copy stands earlier on it. |
| state access | Windows only: the state directory and its credentials have an access list and an owner, who is you, SYSTEM or Administrators. Anyone else the list names is shown, and is `OK`: an agent's sandbox is expected there. |

`NO` is a fact and a successful diagnosis; `UNKNOWN` is the absence of one. `doctor` exits 0 unless
every check came back `UNKNOWN` (exit 1), the config cannot be loaded (exit 1), or a flag is wrong
(exit 2). Every check is local: `up to date` reads the record the daily check left. It opens
existing state only and creates nothing.

## The trace

See [privacy.md, The trace](privacy.md#the-trace), with the scrub rules.

## The turn end

See [privacy.md, The turn end](privacy.md#the-turn-end).

## Security notes

### Credentials

`login` reads an sr- key from stdin or `-key-env VAR`, never an argument, checks it against the
router without spending, and writes `credentials.json` as `0600`, as `connect` does. No key ever
goes into a command line or an agent's config.

The stored key is sent only to the router and the agents API recorded for it when `connect` stored
it, whichever config a command is given. `connect` records both origins (scheme, host and port) in
`credentials.json`, from the registration it finished, and `login` the router its config names. A
file an earlier version wrote without them belongs to the origins of the installation's own config
(`JEVLIN_CONFIG`, else `$JEVLIN_HOME/jevlin.toml` or `~/.jevlin/jevlin.toml`), never of a
`-config` that names another file, and only a `connect` run under the installation's own config
writes them down: if you run with another config, run `connect` once with `JEVLIN_CONFIG` set to
it. A command whose config names another origin stops before any request, with
`key_origin_mismatch` and `fix_input` in machine mode, naming both origins.

The profile `agents install` writes for Codex makes the state and sessions directories writable
and nothing else, so a sandboxed command can read the key, as any process running as you can, but
cannot replace it, finish a registration or change where a claim link points.

## Building from source

```bash
make build      # bin/jevlin
make verify     # build, vet and lint (each incl. Windows), tidy, race, vuln, cross-compile
make quick RUN=TestName   # vet, lint and only the named tests, while you work
```

Go 1.27 or newer; the tests also need Node.js (CI uses 22) to run the embedded opencode plugin.
Without a clone, `go install github.com/jevlinai/jevlin-go/cmd/jevlin@latest` builds the latest
release's source into `$(go env GOPATH)/bin`, or `GOBIN` when it is set.

A source build reports its version as `dev` (`make build` adds the commit), so it is never
replaced: the daily check records `not_release`, and `jevlin upgrade` refuses it. For updates,
install a release archive or the npm package instead. Run `jevlin setup` from where the binary
will stay, because your agents' skills and hooks name its path.
