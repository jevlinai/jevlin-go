package main

import "regexp"

// The tools `jevlin mcp` lists, and their input schemas.
//
// Each schema describes the version-1 request its machine path accepts,
// field for field: the property names are held to wireSearchRequest's and
// wireFetchRequest's json tags, and to decideRequestFields' keys, by
// TestTheToolSchemasAreTheMachineContract, so a field added to the request
// and not here, or here and not to the request, fails a test. The bounds repeat the validators' so a client that
// checks a schema refuses what the machine path would refuse anyway; the
// machine path stays the judge, and its answer is what a call returns.
//
// The descriptions say what to do, not how the router works, and name no
// tier and no price: the user's own tier applies when the agent leaves
// "tier" out, which is what the agent is asked to do.

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func mcpTools() []mcpTool {
	return []mcpTool{
		{
			Name: "search",
			Description: "Search the public web: one call asks several search indexes and returns one de-duplicated list " +
				"in which each page names the indexes that found it. Put other wordings of the same question in " +
				"search_queries rather than making another call, then read the most promising pages with the fetch " +
				"tool by their source_id. Leave tier out and the user's own tier applies. In a training or evaluation " +
				"run, rollout tags the search with the rollout it belongs to.",
			InputSchema: searchInputSchema(),
		},
		{
			Name: "fetch",
			Description: "Read pages from your recent searches in full, up to five per call, each by the source_id a " +
				"search returned or by its url. Set query to the fact you need and each page's text starts at the " +
				"part that matches it. In a training or evaluation run, rollout tags the read with the rollout it " +
				"belongs to, as on the search.",
			InputSchema: fetchInputSchema(),
		},
		{
			Name: "decide",
			Description: "Ask a decision model a set of typed questions about a state you give it; the answer carries " +
				"one answer per question with its confidence. Use decide_models first to see which models this " +
				"router offers.",
			InputSchema: decideInputSchema(),
		},
		{
			Name: "decide_models",
			Description: "List the decision models this router offers: each one's id, which the decide tool takes " +
				"as model, and whether this account can call it.",
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		},
	}
}

// decideInputSchema is jevlin decide --stdin's request. state is any JSON
// value but null, so it has no type; the router judges it and the
// questions, and the client forwards both byte for byte.
func decideInputSchema() map[string]any {
	source := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"source_id"},
		"properties": map[string]any{
			"source_id": stringProp("A page's source_id from a search result."),
		},
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"model", "state", "questions"},
		"properties": map[string]any{
			"version": versionProp(),
			"model": map[string]any{"type": "string", "pattern": decideModelPattern.String(),
				"description": "The model, as vendor/model, from decide_models."},
			"state": map[string]any{"not": map[string]any{"type": "null"},
				"description": "What the questions are about: a string, an object or an array, not null."},
			"questions": map[string]any{"type": "object", "minProperties": 1,
				"additionalProperties": map[string]any{"type": "object"},
				"description":          "Each question by name: an object such as {\"type\": \"noul\", \"instructions\": \"...\"}."},
			"options": map[string]any{"type": "object", "description": "The model's own options."},
			"sources": map[string]any{"type": "array", "items": source, "minItems": 1, "maxItems": fetchPagesMax,
				"description": "Pages from your searches for the model to read, each by its source_id."},
			"max_chars": intProp("Characters of each source page to read.", fetchMaxCharsMin, fetchMaxCharsMax),
		},
	}
}

func stringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func intProp(desc string, minimum int, maximum int) map[string]any {
	p := map[string]any{"type": "integer", "description": desc, "minimum": minimum}
	if maximum > 0 {
		p["maximum"] = maximum
	}
	return p
}

func stringListProp(desc string, maxItems int) map[string]any {
	return map[string]any{"type": "array", "description": desc, "items": map[string]any{"type": "string"}, "maxItems": maxItems}
}

func versionProp() map[string]any {
	return map[string]any{"type": "integer", "description": "The request version; 1, and 1 when left out.", "enum": []int{1}}
}

func searchInputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"query"},
		"properties": map[string]any{
			"version": versionProp(),
			"query": stringProp("What you are looking for, phrased the way a page that answers it would phrase it, " +
				"with the distinctive names, numbers and dates in it."),
			"objective":      stringProp("Experimental and optional: one sentence on what you are trying to find out."),
			"search_queries": stringListProp("Other wordings, searched in the same call and merged into the same list.", searchQueriesMax),
			"tier":           stringProp("Leave it out: the user's own tier applies."),
			"recency": map[string]any{"type": "string", "enum": []string{"day", "week", "month", "year"},
				"description": "Keep pages published within this period; pages with no date are kept."},
			"domain_filter": stringListProp("Bare hostnames, when the answer lives on known sites.", domainFilterMax),
			"max_results":   intProp("Results each index returns.", 1, 25),
			"providers":     stringListProp("Named indexes; only when the user asks for a specific index.", providersMax),
			"view": map[string]any{"type": "string", "enum": []string{"merged", "full"},
				"description": `"merged" (the default) says each page once; "full" adds every index's own answer.`},
			"merged_limit": intProp("How many pages the list holds.", 1, mergedLimitMax),
			"max_chars":    intProp("One character budget for the excerpts of the whole list.", 1, 0),
			"page_chars":   intProp("A cap on each page's excerpt.", pageCharsMin, pageCharsMax),
			"cache": map[string]any{"type": "string", "enum": []string{"default", "refresh"},
				"description": `"refresh" runs the search live rather than from a recent cached result, for questions about what is happening now.`},
			"as_of": stringProp("Optional. An RFC 3339 time with a zone: return the web as it was saved at or before then " +
				"(up to 365 days back). For evaluating or backtesting on questions whose answers came later."),
			"undated": map[string]any{"type": "string", "enum": []string{"keep", "drop"},
				"description": `Only with "as_of". "drop" removes pages no provider dated, which cannot be ` +
					`shown to be from before the cutoff; "keep", the default, keeps them, labeled as undated.`},
			"use":     useSchema(),
			"rollout": rolloutSchema("search"),
			"rollout_handle": managedProp(rolloutHandlePattern,
				"Only in a managed rollout, with tool_id: the handle its create answered."),
			"tool_id": managedProp(toolIDPattern,
				"Only with rollout_handle: this operation's id, the same on every retry of it."),
		},
	}
}

// useSchema is "use" on the search and fetch tools.
func useSchema() map[string]any {
	return map[string]any{"type": "string", "enum": []string{"training", "evaluation", "serving"},
		"description": `Only with "as_of": what the pages are for. Leave it out for the account's default.`}
}

// managedProp is one of the two fields of a managed rollout call.
func managedProp(pattern *regexp.Regexp, desc string) map[string]any {
	return map[string]any{"type": "string", "pattern": pattern.String(), "description": desc}
}

// rolloutSchema is the rollout tag the search and fetch tools take, the same
// on both: an object of exactly the router's three ids, question_id and
// rollout_id required, each held to rolloutIDPattern. what names the call it
// tags, "search" or "read", in the description alone.
func rolloutSchema(what string) map[string]any {
	id := func(desc string) map[string]any {
		return map[string]any{"type": "string", "description": desc, "pattern": rolloutIDPattern.String(),
			"minLength": 1, "maxLength": rolloutIDMax}
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"question_id", "rollout_id"},
		"description": "Optional. Tags this " + what + " with the rollout of a training or evaluation run it belongs to: " +
			"question_id and rollout_id, and group_id for a group of rollouts, each 1 to 128 of A-Z, a-z, 0-9, " +
			"'.', '_', ':' and '-'. Send the same ids on every search and read of one rollout. The tag changes " +
			"nothing about the results; a tag that is not of this shape is refused, never dropped.",
		"properties": map[string]any{
			"question_id": id("The question the rollout answers."),
			"group_id":    id("Optional. The group of rollouts this one belongs to, such as a training step."),
			"rollout_id":  id("The rollout itself, one attempt at the question."),
		},
	}
}

func fetchInputSchema() map[string]any {
	page := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		// With additionalProperties false, one property at least and at most
		// is "exactly one of source_id or url", as validateFetchPages holds
		// it, said in terms every JSON Schema validator reads.
		"minProperties": 1,
		"maxProperties": 1,
		"description":   "Exactly one of source_id or url.",
		"properties": map[string]any{
			"source_id": stringProp("A page's source_id from a search result."),
			"url":       stringProp("An http or https URL from a search result."),
		},
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"pages"},
		"properties": map[string]any{
			"version": versionProp(),
			"pages": map[string]any{"type": "array", "items": page, "minItems": 1, "maxItems": fetchPagesMax,
				"description": "The pages to read."},
			"max_chars": intProp("Characters of each page to return.", fetchMaxCharsMin, fetchMaxCharsMax),
			"offset":    intProp("Where to start reading: a page's next_offset from an earlier fetch.", 0, 0),
			"query":     stringProp("The fact you need; each page's text starts at the part that matches it."),
			"as_of": stringProp("Optional. An RFC 3339 time with a zone: read each page as it was saved at or before then " +
				"(up to 365 days back), the same cutoff as the search that found it."),
			"use":     useSchema(),
			"rollout": rolloutSchema("read"),
			"rollout_handle": managedProp(rolloutHandlePattern,
				"Only in a managed rollout, with tool_id: the handle its create answered."),
			"tool_id": managedProp(toolIDPattern,
				"Only with rollout_handle: this operation's id, the same on every retry of it."),
		},
	}
}
