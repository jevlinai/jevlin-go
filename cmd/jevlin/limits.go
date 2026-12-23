package main

// jevlin limits — the spend caps and today's spend, read from the search
// router (GET /v1/limits; the router's skill file, "Spend limits"). The
// skill file names what the answer holds; its shape, the caps nested under
// "limits", is the router's contract, docs/router-contracts/limits.md.
//
// Reading spends nothing and works even when the account is at its ceiling
// or out of credit, which is exactly when a participant runs this.
//
// limits set is POST /v1/limits, a partial update: a window left out stays
// as it is, and 0 clears its cap. It changes the project's money controls,
// so it is for a person: no skill, agent guidance or MCP tool names it.
//
// The request carries the participant's sr- key to the router — the same
// exposure as a search, so the same shape: the origin configured, never
// discovered (invariant 5), same-origin redirects only (invariant 3), the
// body read bounded. The response is the router's product API and is
// decoded permissively (invariant 6); every cap is a pointer because an
// explicit 0 means "no cap" while an absent field means "the router did
// not say", and the machine envelope must not invent one from the other.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jevlinai/jevlin-go/pkg/auth"
)

const limitsTimeout = 30 * time.Second

// limitsWire is as much of GET /v1/limits as this client reads, in the
// router's shape (search-router docs/router-contracts/limits.md): the three
// caps under "limits", today's ledger beside them. The week and month
// windows it also sends are not read. An earlier version read the caps at
// the top level, where the router has never put them, and so reported
// every cap as not reported (issue #192).
type limitsWire struct {
	Limits *limitsCaps  `json:"limits"`
	Today  *limitsToday `json:"today"`
}

// limitsCaps is the three caps, one list for both sides: nested under
// "limits" in the router's answer, embedded (and so flat) in limitsReport.
// A cap is nil when the router did not send it.
type limitsCaps struct {
	DailyMicros   *int64 `json:"daily_micros,omitempty"`
	WeeklyMicros  *int64 `json:"weekly_micros,omitempty"`
	MonthlyMicros *int64 `json:"monthly_micros,omitempty"`
}

// report is the wire answer as this client shows it and as limits -json
// carries it: the caps flat beside today.
func (w limitsWire) report() limitsReport {
	r := limitsReport{Today: w.Today}
	if w.Limits != nil {
		r.limitsCaps = *w.Limits
	}
	return r
}

// limitsReport is what limits -json carries in data and what the table
// shows. The three caps and the three today fields are integer
// micro-dollars (1_000_000 = $1).
type limitsReport struct {
	limitsCaps
	Today *limitsToday `json:"today,omitempty"`
}

type limitsToday struct {
	SpentMicros     *int64 `json:"spent_micros,omitempty"`
	CeilingMicros   *int64 `json:"ceiling_micros,omitempty"`
	RemainingMicros *int64 `json:"remaining_micros,omitempty"`
}

func cmdLimits(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	machine := jsonRequested(args)
	if machine {
		stderr = io.Discard
	}
	if len(args) > 0 && args[0] == "set" {
		return limitsSet(args[1:], stdout, stderr, machine, getenv)
	}
	fs := newFlagSet("limits", stderr)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the table")
	if err := fs.Parse(args); err != nil {
		if machine {
			return failLimits(stdout, exitUsage, codeInvalidFlags, actionFixInput, errors.New("the flags could not be parsed"))
		}
		return exitUsage
	}
	if fs.NArg() != 0 {
		if machine {
			return failLimits(stdout, exitUsage, codeUnexpectedArgument, actionFixInput, errors.New("limits takes no arguments"))
		}
		fmt.Fprintln(stderr, "jevlin limits: no arguments; it reads this key's caps and today's spend")
		return exitUsage
	}

	cfg, cfgSource, err := loadConfig(*cfgPath, getenv)
	if err != nil {
		if machine {
			return failLimits(stdout, exitTransport, "config_unreadable", actionFixInput, err)
		}
		fmt.Fprintln(stderr, "jevlin: "+configProblem(cfgSource, err))
		return exitTransport
	}
	if cfg.Search.RouterURL == nil {
		if machine {
			return failLimits(stdout, exitTransport, "no_router_configured", actionFixInput,
				errors.New("no router configured ([router] url)"))
		}
		fmt.Fprintln(stderr, "jevlin: no router configured ([router] url)")
		return exitTransport
	}
	key, keySrc, err := resolveAPIKey(getenv, cfg.Search)
	if err == nil && keySrc == keyFromEnv {
		err = envKeyRefusedFor(*cfgPath, cfg, getenv)
	}
	if err != nil {
		if machine {
			if keyRefusedForOrigin(err) {
				return failLimits(stdout, exitUsage, keyOriginCode, actionFixInput, err)
			}
			return failLimits(stdout, exitClientErr, "credential_unreadable", actionConnect, err)
		}
		fmt.Fprintln(stderr, "jevlin:", err)
		if keyRefusedForOrigin(err) {
			return exitUsage
		}
		return exitClientErr
	}
	if key == "" {
		if machine {
			return failLimits(stdout, exitClientErr, "no_credential", actionConnect,
				errors.New("this installation holds no search credential; run jevlin connect"))
		}
		fmt.Fprintln(stderr, "jevlin: no API key; run jevlin connect, or store one with jevlin login")
		return exitClientErr
	}

	endpoint := strings.TrimRight(cfg.Search.RouterURL.String(), "/") + "/v1/limits"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		if machine {
			return failLimits(stdout, exitTransport, "transport_error", actionRetry, err)
		}
		fmt.Fprintln(stderr, "jevlin: router:", err)
		return exitTransport
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", searchUserAgent+"/"+strings.TrimPrefix(buildVersion(), "v"))
	req.Header.Set("Authorization", "Bearer "+key)
	// The same client shape as the login probe, for the same reason: this
	// request carries the sr- key in Authorization, so redirects are
	// same-origin bounded, never net/http's follow-10 default.
	resp, err := (&http.Client{Timeout: limitsTimeout, CheckRedirect: auth.SameOriginRedirects, Transport: loginProbeTransport}).Do(req)
	if err != nil {
		if machine {
			return failLimits(stdout, exitTransport, "transport_error", actionRetry, err)
		}
		fmt.Fprintln(stderr, "jevlin: router:", err)
		return exitTransport
	}
	defer func() { _ = resp.Body.Close() }()
	raw, bodyErr := readBoundedBody(resp.Body, searchMaxBody)
	if bodyErr != nil {
		if machine {
			return failLimits(stdout, exitServerErr, "invalid_router_response", actionReport, bodyErr)
		}
		fmt.Fprintln(stderr, "jevlin: router answer unusable:", bodyErr)
		return exitServerErr
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		code := "router_rejected"
		if e, ok := decodeSearchHostError(raw); ok {
			if c, isCode := machineCodeLike(e.Code); isCode {
				code = c
			}
		}
		switch {
		case resp.StatusCode >= 500:
			if machine {
				return failLimits(stdout, exitServerErr, code, actionRetry, fmt.Errorf("the router answered HTTP %d", resp.StatusCode))
			}
			fmt.Fprintf(stderr, "jevlin: HTTP %d\n", resp.StatusCode)
			return exitServerErr
		case resp.StatusCode == http.StatusUnauthorized:
			if machine {
				return failLimits(stdout, exitClientErr, code, actionLogin, errors.New("the router refused the key"))
			}
			fmt.Fprintf(stderr, "jevlin: HTTP %d — the router refused the key (from %s); store a valid one with: jevlin login\n", resp.StatusCode, keySrc)
			return exitClientErr
		default:
			if machine {
				return failLimits(stdout, exitClientErr, code, actionReport, fmt.Errorf("the router answered HTTP %d", resp.StatusCode))
			}
			fmt.Fprintf(stderr, "jevlin: HTTP %d\n", resp.StatusCode)
			return exitClientErr
		}
	}

	return showLimits(raw, machine, stdout, stderr)
}

// showLimits prints a caps answer, the router's answer to the read and to the
// write alike.
func showLimits(raw []byte, machine bool, stdout, stderr io.Writer) int {
	var wire limitsWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		if machine {
			return failLimits(stdout, exitServerErr, "invalid_router_response", actionReport, errors.New("the limits response is not JSON"))
		}
		fmt.Fprintln(stderr, "jevlin: the limits response is not JSON:", err)
		return exitServerErr
	}
	report := wire.report()

	if machine {
		emitMachine(stdout, commandEnvelope{
			machineHeader: newMachineHeader("limits", exitOK, "ok", false, actionNone),
			Data:          report,
		})
		return exitOK
	}
	printLimits(stdout, report)
	return exitOK
}

// capFlag is one window's cap for limits set, remembering whether it was
// given: 0 clears the cap, so it is not the flag's absence.
type capFlag struct {
	name  string
	value int64
	given bool
}

func (f *capFlag) String() string { return strconv.FormatInt(f.value, 10) }

func (f *capFlag) Set(s string) error {
	if f.given {
		return fmt.Errorf("-%s may be given only once", f.name)
	}
	n, err := strconv.ParseInt(s, 10, 64)
	// No sign at all: ParseInt reads "-0" and "+5".
	if err != nil || s[0] < '0' || s[0] > '9' {
		return fmt.Errorf("-%s takes a whole number of micro-dollars, 0 or more", f.name)
	}
	f.value, f.given = n, true
	return nil
}

func limitsSet(args []string, stdout, stderr io.Writer, machine bool, getenv func(string) string) int {
	const name = "limits"
	fs := newFlagSet("limits set", stderr)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "path to TOML config file")
	fs.Bool("json", false, "emit one machine envelope instead of the table")
	windows := []struct {
		field string
		flag  *capFlag
	}{
		{"daily_micros", &capFlag{name: "daily-micros"}},
		{"weekly_micros", &capFlag{name: "weekly-micros"}},
		{"monthly_micros", &capFlag{name: "monthly-micros"}},
	}
	for _, w := range windows {
		fs.Var(w.flag, w.flag.name, "the cap, in micro-dollars; 0 clears it")
	}
	if err := fs.Parse(args); err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, runKeysParseErr(err))
	}
	if fs.NArg() != 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeUnexpectedArgument, actionFixInput, nil,
			errors.New("limits set takes no arguments"))
	}
	body := map[string]int64{}
	for _, w := range windows {
		if w.flag.given {
			body[w.field] = w.flag.value
		}
	}
	if len(body) == 0 {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil,
			errors.New("limits set needs -daily-micros, -weekly-micros or -monthly-micros"))
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitUsage, codeInvalidFlags, actionFixInput, nil, err)
	}
	sender, exitCode, code, action, err := newRunKeysSender(*cfgPath, getenv)
	if err != nil {
		return failCmd(name, stdout, stderr, machine, exitCode, code, action, nil, err)
	}
	reply := sender.call(http.MethodPost, "/v1/limits", raw)
	if reply.err != nil {
		return failCmd(name, stdout, stderr, machine, reply.exitCode, reply.code, reply.action, reply.retryAfter, reply.err)
	}
	return showLimits(reply.body, machine, stdout, stderr)
}

func failLimits(stdout io.Writer, exitCode int, code, action string, err error) int {
	emitMachine(stdout, commandEnvelope{
		machineHeader: newMachineHeader("limits", exitCode, code, action == actionRetry, action),
		Error:         clientMessage(err),
	})
	return exitCode
}

// printLimits renders the caps and the day's ledger for a person. A cap
// of 0 is "none" — 0 is the wire's spelling of "no cap on this window",
// a window the participant left uncapped — while a field the router
// omitted entirely is "not reported", because inventing a number the router did not send is
// how a participant budgets against a fiction.
func printLimits(stdout io.Writer, r limitsReport) {
	capOf := func(v *int64) string {
		if v == nil {
			return "not reported"
		}
		if *v == 0 {
			return "none"
		}
		return dollars(*v)
	}
	fmt.Fprintln(stdout, "spend caps (calendar UTC windows):")
	fmt.Fprintln(stdout, "  daily    "+capOf(r.DailyMicros))
	fmt.Fprintln(stdout, "  weekly   "+capOf(r.WeeklyMicros))
	fmt.Fprintln(stdout, "  monthly  "+capOf(r.MonthlyMicros))
	if t := r.Today; t != nil && (t.SpentMicros != nil || t.CeilingMicros != nil || t.RemainingMicros != nil) {
		val := func(v *int64) string {
			if v == nil {
				return "not reported"
			}
			return dollars(*v)
		}
		fmt.Fprintf(stdout, "today: spent %s — effective ceiling %s — remaining %s\n",
			val(t.SpentMicros), val(t.CeilingMicros), val(t.RemainingMicros))
	} else {
		fmt.Fprintln(stdout, "today: not reported")
	}
	fmt.Fprintln(stdout, "(the effective ceiling is the lowest of the credit balance and the caps; day resets at UTC midnight, week on Monday, month on the 1st)")
}

// dollars renders integer micro-dollars exactly: no floats, at least two
// decimals, trailing zeros beyond them trimmed. 1_000_000 = $1.
func dollars(micros int64) string {
	sign := ""
	if micros < 0 {
		sign, micros = "-", -micros
	}
	whole, frac := micros/1_000_000, micros%1_000_000
	s := fmt.Sprintf("%06d", frac)
	for len(s) > 2 && s[len(s)-1] == '0' {
		s = s[:len(s)-1]
	}
	return fmt.Sprintf("%s$%d.%s", sign, whole, s)
}
