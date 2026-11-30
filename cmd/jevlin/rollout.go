package main

// The rollout tag a search can carry: which rollout of a training or
// evaluation run the search belongs to, as the router's rollout routes
// group searches (question, group of rollouts, rollout). The router stores
// it with the search, for an account that keeps content, and changes
// nothing about how the search is served, cached or billed.
//
// A tag is held here to the router's rule before anything is sent, and is
// refused, never dropped and never sent changed: a tag silently lost is a
// rollout silently missing from the router's export, and one silently
// changed is a search counted in a rollout it was not part of. The router
// refuses the same tags with the same code, so the rule is the router's;
// this client is stricter in four places, each refused rather than read one
// way or the other: a key spelled in another case, which the router would
// match; a key or the tag named twice, of which it would keep the last; an
// empty or null group_id, which it reads as no group; and "rollout": null,
// which it reads as no tag. Null is refused as a null as_of is: a field the
// caller wrote asks for a tag, and leaving it out is the untagged search.

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// codeRolloutInvalid is the router's own code for a tag it refuses, and
// this client's for the same tag refused before sending: one vocabulary for
// one rule, whichever side refuses it. A local refusal still exits 2.
const codeRolloutInvalid = "rollout_invalid"

// rolloutIDMax and rolloutIDPattern are the router's rule for each of a
// tag's ids: 1 to 128 characters of [A-Za-z0-9._:-]. The MCP search tool's
// schema carries the same pattern, so a host that checks a schema refuses
// what this client would refuse anyway.
const rolloutIDMax = 128

var rolloutIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// rolloutIDRule is the rule in words, for a refusal.
const rolloutIDRule = "1 to 128 characters of A-Z, a-z, 0-9, '.', '_', ':' and '-'"

// rolloutTag is the tag as it goes on the wire, in the order it is written.
// GroupID is nil when the caller gave no group; a given group is never
// empty, since an empty one is refused before a tag is made.
type rolloutTag struct {
	QuestionID string  `json:"question_id"`
	GroupID    *string `json:"group_id,omitempty"`
	RolloutID  string  `json:"rollout_id"`
}

// rolloutNames is how a caller spelled each id, so a refusal names the
// thing the caller wrote: a key of the --stdin request, or a flag.
type rolloutNames struct{ question, group, rollout string }

var (
	rolloutRequestNames = rolloutNames{`"rollout.question_id"`, `"rollout.group_id"`, `"rollout.rollout_id"`}
	rolloutFlagNames    = rolloutNames{"-rollout-question", "-rollout-group", "-rollout-id"}
)

// check holds every id the tag carries to the router's rule.
func (t *rolloutTag) check(n rolloutNames) *inputError {
	if ierr := checkRolloutID(n.question, t.QuestionID); ierr != nil {
		return ierr
	}
	if t.GroupID != nil {
		if ierr := checkRolloutID(n.group, *t.GroupID); ierr != nil {
			return ierr
		}
	}
	return checkRolloutID(n.rollout, t.RolloutID)
}

// checkRolloutID refuses an id that is not of the router's shape, saying
// what is wrong with it without repeating it: the first character outside
// the set (quoted, so a control or format character is shown escaped), or
// that it is empty or too long.
func checkRolloutID(name, id string) *inputError {
	if rolloutIDPattern.MatchString(id) {
		return nil
	}
	why := "this one is empty"
	if id != "" {
		why = fmt.Sprintf("this one is %d characters long", utf8.RuneCountInString(id))
		for _, r := range id {
			if !rolloutIDPattern.MatchString(string(r)) {
				why = fmt.Sprintf("this one holds %q", r)
				break
			}
		}
	}
	return inputErrorf(codeRolloutInvalid, fmt.Sprintf("%s must be %s; %s", name, rolloutIDRule, why))
}

// decodeRolloutTag reads the "rollout" of a --stdin request: an object of
// question_id and rollout_id, and group_id when the rollout has a group,
// each a string of the router's shape. The keys are read as JSON tokens,
// so a spelling with an escape is the same key, as it is to the router; a
// key the router would match only by ignoring case, another key, a key
// named twice, null and every other type are refused.
func decodeRolloutTag(raw json.RawMessage) (*rolloutTag, *inputError) {
	if isJSONNull(raw) {
		return nil, inputErrorf(codeRolloutInvalid,
			`"rollout" must not be null: give {"question_id": "...", "rollout_id": "..."}, or leave it out for an untagged search`)
	}
	notAnObject := inputErrorf(codeRolloutInvalid,
		`"rollout" must be an object: {"question_id": "...", "group_id": "..." (optional), "rollout_id": "..."}`)
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, notAnObject
	}
	ids := map[string]string{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, notAnObject
		}
		key, _ := t.(string)
		switch key {
		case "question_id", "group_id", "rollout_id":
		default:
			return nil, inputErrorf(codeRolloutInvalid, fmt.Sprintf(
				`"rollout" carries %q; its keys are question_id, group_id and rollout_id, spelled exactly`, boundedKey(key)))
		}
		if _, seen := ids[key]; seen {
			return nil, inputErrorf(codeRolloutInvalid, fmt.Sprintf(`"rollout" names %s more than once; send one`, key))
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, notAnObject
		}
		var s string
		if isJSONNull(v) || json.Unmarshal(v, &s) != nil {
			return nil, inputErrorf(codeRolloutInvalid, fmt.Sprintf(`"rollout.%s" must be a string of %s`, key, rolloutIDRule))
		}
		ids[key] = s
	}
	question, hasQuestion := ids["question_id"]
	rollout, hasRollout := ids["rollout_id"]
	if !hasQuestion || !hasRollout {
		return nil, inputErrorf(codeRolloutInvalid, `"rollout" needs both question_id and rollout_id; group_id is optional`)
	}
	tag := &rolloutTag{QuestionID: question, RolloutID: rollout}
	if g, ok := ids["group_id"]; ok {
		tag.GroupID = &g
	}
	if ierr := tag.check(rolloutRequestNames); ierr != nil {
		return nil, ierr
	}
	return tag, nil
}

// refuseRepeatedRollout refuses a --stdin request, a search's or a read's,
// that names "rollout" more than once at its top level: encoding/json keeps
// the last of two, so the request would go out with one of the tags, chosen
// by position, and be counted in a rollout its caller may not have meant.
// The keys are read as JSON tokens (topLevelKeyCount), so an escaped
// spelling is the same key.
func refuseRepeatedRollout(raw []byte) *inputError {
	if topLevelKeyCount(raw, "rollout") > 1 {
		return inputErrorf(codeRolloutInvalid, `"rollout" is named more than once; send one tag`)
	}
	return nil
}

// boundedKey is a key the caller wrote, cut to a bound for a message: the
// envelope is what a model reads.
func boundedKey(key string) string {
	const max = 64
	if utf8.RuneCountInString(key) > max {
		return string([]rune(key)[:max]) + "…"
	}
	return key
}

// rolloutFlagAmongWords is the rollout flag one of the query words names,
// with one dash or two and with or without "=value", as "-rollout-id", or
// false when none does. The flag package stops at the first word that is not
// a flag, so a rollout flag written after the query words is one more word to
// search for: the search would go out untagged, with the ids in its query.
// The words after a "--" among them are text, as "--" is itself, and are
// never read as a flag; nor are any words after the "--" that ended the
// flags (parsedPastDelimiter), which the caller asks first.
func rolloutFlagAmongWords(words []string) (string, bool) {
	for _, w := range words {
		if w == "--" {
			break
		}
		name, _, _ := strings.Cut(w, "=")
		bare := strings.TrimPrefix(strings.TrimPrefix(name, "-"), "-")
		if bare == name {
			continue
		}
		switch bare {
		case "rollout-question", "rollout-group", "rollout-id":
			return "-" + bare, true
		}
	}
	return "", false
}

// parsedPastDelimiter reports whether fs, having parsed args without error,
// stopped at an explicit "--" rather than at the first word that is not a
// flag. It walks args as flag.FlagSet.Parse does, so a "--" that is a flag's
// value ("-tier --") is that value and not the delimiter: a flag with
// "=value" or a boolean flag is one word, any other flag two.
func parsedPastDelimiter(fs *flag.FlagSet, args []string) bool {
	for i := 0; i < len(args); i++ {
		s := args[i]
		if len(s) < 2 || s[0] != '-' {
			return false
		}
		if s == "--" {
			return true
		}
		name := strings.TrimPrefix(strings.TrimPrefix(s, "-"), "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			return false
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		i++
	}
	return false
}

// rolloutTagOfFlags is the tag the command line's -rollout-question,
// -rollout-group and -rollout-id give, or nil when none of them is given.
// The two required ids go together, and a flag given is a value asked for:
// an empty one is refused, never taken for the flag's absence.
func rolloutTagOfFlags(question, group, rollout *onceString) (*rolloutTag, *inputError) {
	if !question.set && !group.set && !rollout.set {
		return nil, nil
	}
	if !question.set || !rollout.set {
		return nil, inputErrorf(codeRolloutInvalid,
			"-rollout-question and -rollout-id tag a search together; -rollout-group is optional beside them")
	}
	tag := &rolloutTag{QuestionID: question.value, RolloutID: rollout.value}
	if group.set {
		g := group.value
		tag.GroupID = &g
	}
	if ierr := tag.check(rolloutFlagNames); ierr != nil {
		return nil, ierr
	}
	return tag, nil
}
