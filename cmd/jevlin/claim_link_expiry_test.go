package main

// A claim code past its expiry is dead on the claim page, so a foreground
// `jevlin connect`, the one place a refusal sends a person for the link,
// treats it as no link: it takes the re-mint path a lost or off-origin
// link takes, and never prints the dead one again. The expiry is the claim
// record's, as the platform issued the code; a record that keeps none
// takes the platform's answer for the current code (GET /v1/agents/me);
// with neither, the stored link is printed as before. All identifiers are
// synthetic.

import (
	"strings"
	"testing"

	"github.com/jevlinai/jevlin-go/pkg/auth"
)

const (
	expiredAt = "2020-01-01T00:00:00Z"
	validAt   = "2099-01-01T00:00:00Z"
	oldCode   = "OLD1-CODE"
)

// registeredForExpiry is a foreground connect's finished, unclaimed
// registration against the stub platform, whose stored claim link is then
// replaced by an on-origin one for the same agent, OLD1-CODE, with the
// expiry given ("" records none).
func registeredForExpiry(t *testing.T, expiresAt string) (platform *stubPlatform, cfgPath, stateDir, oldURL string) {
	t.Helper()
	withShortConnectTimings(t)
	platform = newStubPlatform(t)
	cfgPath, stateDir = connectConfig(t, platform.srv.URL, "")
	if code, _, errOut := runConnect(t, cfgPath, nil); code != exitOK {
		t.Fatalf("setup connect exited %d, stderr=%s", code, errOut)
	}
	reg, ok := loadAgent(t, stateDir)
	if !ok || reg.Status != "unclaimed" {
		t.Fatalf("setup registration: %+v ok=%v", reg, ok)
	}
	oldURL = platform.srv.URL + "/claim/" + oldCode
	if err := saveClaim(mustLoadConfig(t, cfgPath).Search, auth.ClaimBootstrap{
		AgentID: reg.AgentID, ClaimURL: oldURL, ClaimCode: oldCode, ClaimExpiresAt: expiresAt,
	}); err != nil {
		t.Fatal(err)
	}
	return platform, cfgPath, stateDir, oldURL
}

func TestForegroundConnectReMintsAnExpiredClaimLink(t *testing.T) {
	platform, cfgPath, stateDir, oldURL := registeredForExpiry(t, expiredAt)
	before := platform.claimCodeCallCount()

	code, out, errOut := runConnect(t, cfgPath, nil)
	if code != exitOK {
		t.Fatalf("connect exited %d, stderr=%s", code, errOut)
	}
	if strings.Contains(out+errOut, oldCode) || strings.Contains(out+errOut, oldURL) {
		t.Fatalf("connect printed the expired claim link: stdout=%q stderr=%q", out, errOut)
	}
	freshURL := platform.srv.URL + "/claim/MINT-01"
	if !strings.Contains(out, "This agent is registered.") || !strings.Contains(out, freshURL) {
		t.Fatalf("connect did not mint and print a fresh link in place of the expired one: stdout=%q", out)
	}
	if got := platform.claimCodeCallCount(); got != before+1 {
		t.Fatalf("claim-code calls %d -> %d, want exactly one", before, got)
	}
	reg, _ := loadAgent(t, stateDir)
	if claim := storedClaim(t, cfgPath, reg.AgentID); claim.ClaimURL != freshURL || claim.ClaimCode != "MINT-01" {
		t.Fatalf("the fresh link was not persisted: %+v", claim)
	}
}

// With no way to mint, the expired link is still not printed, in the text
// or in connect -json, and the wait does not point at steps above.
func TestAnExpiredClaimLinkIsNotPrintedWhenNoFreshOneCanBeMinted(t *testing.T) {
	platform, cfgPath, _, oldURL := registeredForExpiry(t, expiredAt)
	platform.setClaimCodeRouteDisabled(true)

	code, out, errOut := runConnect(t, cfgPath, nil)
	if code != exitOK {
		t.Fatalf("connect exited %d, stderr=%s", code, errOut)
	}
	if strings.Contains(out+errOut, oldCode) || strings.Contains(out+errOut, oldURL) {
		t.Fatalf("connect printed the expired claim link: stdout=%q stderr=%q", out, errOut)
	}
	if !strings.Contains(out, unclaimedNoLinkMessage) || strings.Contains(out, claimTimeoutMessage) {
		t.Fatalf("connect without a fresh link: stdout=%q", out)
	}

	code, out, errOut = runConnect(t, cfgPath, nil, "-json")
	if code != exitOK {
		t.Fatalf("connect -json exited %d, stderr=%s", code, errOut)
	}
	data := dataOf(t, decodeCommandEnvelope(t, out, "connect"))
	if _, has := data["claim_url"]; has || strings.Contains(out, oldCode) {
		t.Fatalf("connect -json carries the expired claim link: %s", out)
	}
}

func TestForegroundConnectReusesAClaimLinkStillValid(t *testing.T) {
	platform, cfgPath, _, oldURL := registeredForExpiry(t, validAt)
	before := platform.claimCodeCallCount()

	code, out, errOut := runConnect(t, cfgPath, nil)
	if code != exitOK {
		t.Fatalf("connect exited %d, stderr=%s", code, errOut)
	}
	if !strings.Contains(out, oldURL) {
		t.Fatalf("connect did not print the stored link still valid: stdout=%q", out)
	}
	if got := platform.claimCodeCallCount(); got != before {
		t.Fatalf("a valid link was re-minted: claim-code calls %d -> %d", before, got)
	}
}

// A claim record that keeps no expiry takes the platform's answer for the
// current code: an expired one is re-minted, a valid one printed. With
// neither, nothing is known, and the stored link is printed as before.
func TestAClaimRecordWithNoExpiryTakesThePlatformsAnswer(t *testing.T) {
	for _, tc := range []struct {
		name      string
		platforms string // the claim_expires_at /v1/agents/me sends; "" sends none
		remint    bool
	}{
		{"the platform says expired", expiredAt, true},
		{"the platform says valid", validAt, false},
		{"neither records one", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			platform, cfgPath, _, oldURL := registeredForExpiry(t, "")
			platform.setMeClaimExpiresAt(tc.platforms)
			before := platform.claimCodeCallCount()

			code, out, errOut := runConnect(t, cfgPath, nil)
			if code != exitOK {
				t.Fatalf("connect exited %d, stderr=%s", code, errOut)
			}
			minted := platform.claimCodeCallCount() - before
			switch {
			case tc.remint && (minted != 1 || strings.Contains(out+errOut, oldURL) || !strings.Contains(out, platform.srv.URL+"/claim/MINT-01")):
				t.Fatalf("an expired code was not replaced: minted %d, stdout=%q stderr=%q", minted, out, errOut)
			case !tc.remint && (minted != 0 || !strings.Contains(out, oldURL)):
				t.Fatalf("the stored link was not printed as before: minted %d, stdout=%q", minted, out)
			}
		})
	}
}

// Minting kills the old code, so only a deliberate foreground connect may
// do it, expired code or not.
func TestResumeNeverReMintsAnExpiredClaimLink(t *testing.T) {
	platform, cfgPath, _, _ := registeredForExpiry(t, expiredAt)
	before := platform.claimCodeCallCount()
	if code, _, errOut := runConnect(t, cfgPath, nil, "-resume"); code != exitOK {
		t.Fatalf("connect -resume exited %d, stderr=%s", code, errOut)
	}
	if got := platform.claimCodeCallCount(); got != before {
		t.Fatalf("-resume reached the claim-code route: calls %d -> %d", before, got)
	}
}
