package dealcheck

import (
	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	digestA = strings.Repeat("a", 64)
	digestB = strings.Repeat("b", 64)
	digestC = strings.Repeat("c", 64)
)

// pinFile writes a --rules-checker pin file for a checker under the plugin root.
func pinFile(t *testing.T, root, body string) string {
	t.Helper()
	checker := writeLauncher(t, root, "checker", "#!/bin/sh\n", 0o755)
	path := filepath.Join(t.TempDir(), "pin.json")
	require.NoError(t, os.WriteFile(path, []byte(strings.ReplaceAll(body, "CHECKER", checker)), 0o600))
	return path
}

func TestRulesCheckerPinsAPackPerRole(t *testing.T) {
	root := pluginRoot(t)
	var p cli.Profile
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestC+`","roles":{
		"buyer":{"pack":"asg/everyday","definition_digest":"`+digestA+`"},
		"seller":{"pack":"asg/seller","definition_digests":["`+digestB+`","`+digestC+`"]}}}`)))

	buyer, seller := p.RulesChecker.ForRole("buyer"), p.RulesChecker.ForRole("seller")
	assert.Equal(t, "asg/everyday", buyer.Pack)
	assert.Equal(t, []string{digestA}, buyer.PinnedDigests())
	assert.Equal(t, "asg/seller", seller.Pack)
	assert.Equal(t, []string{digestB, digestC}, seller.PinnedDigests())
	assert.Empty(t, p.RulesChecker.MissingRoles())
}

// Swapping one role's pin is a profile update of the pin file alone; the other
// role's pin is untouched and no code changes.
func TestSwappingOneRolesPinNeedsOnlyAProfileUpdate(t *testing.T) {
	root := pluginRoot(t)
	before := `{"command":["CHECKER"],"definition_digest":"` + digestC + `","roles":{"buyer":{"pack":"asg/everyday","definition_digest":"` + digestA + `"},"seller":{"pack":"asg/seller","definition_digest":"` + digestB + `"}}}`
	after := strings.Replace(before, `"asg/seller","definition_digest":"`+digestB, `"asg/seller-next","definition_digest":"`+digestC, 1)

	var p cli.Profile
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, before)))
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, after)))

	assert.Equal(t, "asg/seller-next", p.RulesChecker.ForRole("seller").Pack)
	assert.Equal(t, []string{digestC}, p.RulesChecker.ForRole("seller").PinnedDigests())
	assert.Equal(t, "asg/everyday", p.RulesChecker.ForRole("buyer").Pack)
	assert.Equal(t, []string{digestA}, p.RulesChecker.ForRole("buyer").PinnedDigests())
}

// A profile without roles checks as before: every role falls back to the flat pin.
func TestRolelessRulesCheckerPinIsEveryRolesDefault(t *testing.T) {
	root := pluginRoot(t)
	var p cli.Profile
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestA+`"}`)))
	for _, role := range cli.RulesRoles {
		assert.Equal(t, []string{digestA}, p.RulesChecker.ForRole(role).PinnedDigests(), role)
	}
	assert.Empty(t, p.RulesChecker.MissingRoles())

	// A role not listed falls back to the flat default.
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestA+`","roles":{"seller":{"definition_digest":"`+digestB+`"}}}`)))
	assert.Equal(t, []string{digestA}, p.RulesChecker.ForRole("buyer").PinnedDigests())
	assert.Equal(t, []string{digestB}, p.RulesChecker.ForRole("seller").PinnedDigests())
}

func TestRulesCheckerRolesAreValidated(t *testing.T) {
	root := pluginRoot(t)
	for name, body := range map[string]string{
		"unknown role": `{"command":["CHECKER"],"roles":{"broker":{"pack":"x"}}}`,
		"empty role":   `{"command":["CHECKER"],"roles":{"buyer":{}}}`,
		"bad digest":   `{"command":["CHECKER"],"roles":{"buyer":{"definition_digest":"nope"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var p cli.Profile
			assert.Error(t, PinRulesChecker(&p, pinFile(t, root, body)))
		})
	}
}

// A role that names a pack but no digest keeps the flat digests, so naming a
// pack never loosens the digest check.
func TestRolePackWithoutDigestKeepsTheFlatDigests(t *testing.T) {
	root := pluginRoot(t)
	var p cli.Profile
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestA+`","roles":{"buyer":{"pack":"asg/x"}}}`)))
	buyer := p.RulesChecker.ForRole("buyer")
	assert.Equal(t, "asg/x", buyer.Pack)
	assert.Equal(t, []string{digestA}, buyer.PinnedDigests())
}

// Until the deal plugin checks per role, roles without a flat default would
// run unpinned, so the pin file is refused (remove when a plugin checks per role).
func TestRolesNeedAFlatDefaultUntilTheDealPluginChecksPerRole(t *testing.T) {
	root := pluginRoot(t)
	var p cli.Profile
	err := PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"roles":{"buyer":{"pack":"asg/x","definition_digest":"`+digestA+`"}}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "until a plugin checks per role")
}

// A pin states the pack's kind; only a deal pack is shared with a counterparty.
func TestRulesCheckerPinStatesThePacksKind(t *testing.T) {
	root := pluginRoot(t)
	pin := func(kind string) string {
		body := `{"command":["CHECKER"],"definition_digest":"` + digestA + `"`
		if kind != "" {
			body += `,"kind":"` + kind + `"`
		}
		return pinFile(t, root, body+`}`)
	}
	for kind, shared := range map[string]bool{"deal": true, "conduct": false, "admission": false, "live": false, "after_the_fact": false, "": false} {
		var p cli.Profile
		require.NoError(t, PinRulesChecker(&p, pin(kind)), kind)
		assert.Equal(t, kind, p.RulesChecker.Kind)
		assert.Equal(t, shared, p.RulesChecker.SharesWithCounterparty(), "kind %q", kind)
	}
}

func TestRulesCheckerPinRefusesAnUnknownKind(t *testing.T) {
	root := pluginRoot(t)
	var p cli.Profile
	err := PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestA+`","kind":"share"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "kind must be one of")
	assert.Empty(t, p.RulesChecker.Command, "a refused pin leaves the profile unchanged")
}

// Re-pinning without a kind clears the earlier one: a pin file replaces the whole pin.
func TestRepinningWithoutAKindClearsIt(t *testing.T) {
	root := pluginRoot(t)
	var p cli.Profile
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestA+`","kind":"deal"}`)))
	require.True(t, p.RulesChecker.SharesWithCounterparty())
	require.NoError(t, PinRulesChecker(&p, pinFile(t, root, `{"command":["CHECKER"],"definition_digest":"`+digestA+`"}`)))
	assert.False(t, p.RulesChecker.SharesWithCounterparty())
}
