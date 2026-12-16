package dealcheck

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
)

// A deal profile may pin an external rules checker: a command the user
// chose, run at every deal check on the record of what is about to happen. It
// reports a neutral result (external-check-result/v0), and the check seals
// those values as data. Pinning is the user's policy: the command's
// executable must live under a trusted plugin root and is pinned by its
// SHA-256, and the ruleset's definition digest may be pinned too. A pin with
// a protocol is a check plugin, which the core pins (profile update
// --rules-checker).

// rulesCheckerPin is the pin file a deal rules checker is pinned from.
type rulesCheckerPin struct {
	Command []string `json:"command"`
	Timeout string   `json:"timeout,omitempty"`
	// Kind states the pack's kind (RulesKinds), as publish writes it from
	// the pack-source's scope.kind. Only "deal" is shared with a counterparty.
	Kind string `json:"kind,omitempty"`
	// DefinitionDigest and DefinitionDigests pin a set of rulesets: the
	// checker may report any of them.
	DefinitionDigest  string   `json:"definition_digest,omitempty"`
	DefinitionDigests []string `json:"definition_digests,omitempty"`
	// Roles pins a pack and its definition digests per deal role (buyer,
	// seller); the flat digests above stay the default for a role not listed.
	Roles map[string]rulesCheckerRolePin `json:"roles,omitempty"`
}

// rulesCheckerRolePin is one role's pin in the pin file.
type rulesCheckerRolePin struct {
	Pack              string   `json:"pack,omitempty"`
	DefinitionDigest  string   `json:"definition_digest,omitempty"`
	DefinitionDigests []string `json:"definition_digests,omitempty"`
}

// PinRulesChecker reads a pin file and pins its deal rules checker in p: the
// command, the SHA-256 of its executable, the timeout and, when given, the
// rulesets' definition digests. An empty path removes the checker.
func PinRulesChecker(p *cli.Profile, path string) error {
	if path == "" {
		p.RulesChecker = cli.ProfileRulesChecker{}
		return nil
	}
	raw, err := cli.ReadInput(path)
	if err != nil {
		return err
	}
	var pin rulesCheckerPin
	if err = cli.DecodeJSONAs("--rules-checker "+path, raw, &pin); err != nil {
		return err
	}
	if len(pin.Command) == 0 || !filepath.IsAbs(pin.Command[0]) {
		return cli.InputError(`--rules-checker needs {"command": ["/absolute/path/to/checker", "arg", ...]}: the first element an absolute path`)
	}
	if _, err = cli.RulesTimeout(pin.Timeout); err != nil {
		return err
	}
	if pin.Kind != "" && !slices.Contains(cli.RulesKinds, pin.Kind) {
		return cli.InputError("--rules-checker kind must be one of " + strings.Join(cli.RulesKinds, ", ") + ", not " + pin.Kind)
	}
	digests, err := pinnedDigestSet("--rules-checker", pin.DefinitionDigest, pin.DefinitionDigests)
	if err != nil {
		return err
	}
	// Until the plugin that keeps the log checks a role's answer against
	// ForRole's digests, check time still enforces the flat digests alone, so
	// roles without a flat default would run unpinned. Remove this refusal when
	// a plugin checks per role.
	if len(pin.Roles) > 0 && len(digests) == 0 {
		return cli.InputError("--rules-checker roles need a flat definition_digest (or definition_digests) as the default until a plugin checks per role")
	}
	var roles map[string]cli.ProfileRulesRole
	for role, rp := range pin.Roles {
		if !slices.Contains(cli.RulesRoles, role) {
			return cli.InputError("--rules-checker roles keys must be " + strings.Join(cli.RulesRoles, " or ") + ", not " + role)
		}
		ds, err := pinnedDigestSet("--rules-checker roles."+role, rp.DefinitionDigest, rp.DefinitionDigests)
		if err != nil {
			return err
		}
		if rp.Pack == "" && len(ds) == 0 {
			return cli.InputError("--rules-checker roles." + role + " needs a pack or a definition digest")
		}
		if roles == nil {
			roles = map[string]cli.ProfileRulesRole{}
		}
		roles[role] = cli.ProfileRulesRole{Pack: rp.Pack}.WithDigests(ds)
	}
	sum, err := cli.TrustedExecutableDigest(pin.Command[0])
	if err != nil {
		return err
	}
	p.RulesChecker = cli.ProfileRulesChecker{Command: pin.Command, SHA256: sum, Timeout: pin.Timeout, Kind: pin.Kind, Roles: roles}
	// One digest is stored as it was before a set could be pinned, so the
	// profile file reads the same.
	if len(digests) == 1 {
		p.RulesChecker.DefinitionDigest = digests[0]
	} else {
		p.RulesChecker.DefinitionDigests = digests
	}
	return nil
}

// pinnedDigestSet merges a pin's single digest and digest set into one
// deduplicated set, refusing anything but 64 lowercase hex characters.
func pinnedDigestSet(flag, one string, many []string) ([]string, error) {
	var digests []string
	if one != "" {
		if !cli.Hex64.MatchString(one) {
			return nil, cli.InputError(flag + " definition_digest must be 64 lowercase hex characters")
		}
		digests = append(digests, one)
	}
	for _, d := range many {
		switch {
		case slices.Contains(digests, d):
		case !cli.Hex64.MatchString(d):
			return nil, cli.InputError(flag + " definition_digests must each be 64 lowercase hex characters")
		default:
			digests = append(digests, d)
		}
	}
	return digests, nil
}
