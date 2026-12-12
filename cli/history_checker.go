package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A plugin may declare a checker for the card a served History answer
// carries (docs/PLUGINS.md, History checkers). The cli-plugin/v1 handshake
// carries it as an optional member that an older capsulectl ignores:
//
//	"history_checkers": [{"token": "standard_history/1"}]
//
// For a token a checker is declared for, `verify --history` hands the reply's
// card bytes to `<launcher> history-check <token>` on stdin and reads one
// answer from stdout. The checker, not the core, decides whether the card is
// acceptable: the core keeps its own signature, binding and verdict logic and
// prints the checker's property rows without naming them.
//
// The answer decides ACCEPTED, so a checker loads only from the built-in
// plugin roots, never from roots CAPSULECTL_PLUGIN_ROOTS names, and is
// executed from the resolved path the trust check judged at dispatch. A
// token declared by two launchers, a declaration the core cannot read, and a
// checker that fails or answers invalidly all leave the card not checked:
// never accepted, and never handed to the built-in check.
const (
	historyCheckerSchema  = "history-checker-result/v0"
	historyCheckerCommand = "history-check"

	HistoryCheckAccept     = "accept"
	HistoryCheckRefuse     = "refuse"
	HistoryCheckNotChecked = "not_checked"

	historyCheckerMaxOutput = 1 << 20
)

// historyCheckerTimeout bounds one checker run; a test shortens it.
var historyCheckerTimeout = 10 * time.Second

// historyCardDecision is what checking a card came to: the decision, the
// property rows to print, and (for the built-in check) its own wording.
type historyCardDecision struct {
	Decision   string
	Properties map[string]string
	// finding is the line a refusal adds to the report; empty for the
	// checker's own words, which the core does not choose.
	finding string
	notRun  []string
}

func notCheckedCard() historyCardDecision {
	return historyCardDecision{Decision: HistoryCheckNotChecked}
}

// historyChecker is a launcher that declared a checker: the path discovery
// found it by and the resolved path the trust check judged.
type historyChecker struct {
	path    string
	checked string
}

// historyCheckerResolution is what discovery found for one token: a checker,
// or that the token cannot be checked (two launchers declare it, or a
// declaration for it is unreadable). A token with neither has no declaration
// at all, which is the only case the built-in check may take.
type historyCheckerResolution struct {
	checker  *historyChecker
	unusable bool
}

// parseHistoryCheckers reads a handshake's history_checkers member. It
// returns the routed tokens declared and the routed tokens a malformed entry
// names. An absent or null member declares nothing; a member that is not an
// array, or an entry that names no token, cannot be attributed to a token, so
// it makes every routed token unusable. A token the core does not route is
// ignored.
func parseHistoryCheckers(raw json.RawMessage) (declared, invalid []string) {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, historyCheckerTokens
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		var members map[string]json.RawMessage
		if json.Unmarshal(entry, &members) != nil {
			return nil, historyCheckerTokens
		}
		var token string
		if json.Unmarshal(members["token"], &token) != nil {
			return nil, historyCheckerTokens
		}
		if !isHistoryCheckerToken(token) {
			continue
		}
		if len(members) != 1 {
			invalid = append(invalid, token)
		} else if !seen[token] {
			seen[token] = true
			declared = append(declared, token)
		}
	}
	return declared, invalid
}

func isHistoryCheckerToken(token string) bool {
	for _, t := range historyCheckerTokens {
		if t == token {
			return true
		}
	}
	return false
}

// historyCheckersMember is a plugin's own handshake member for the tokens it
// checks (PluginMetadata.HistoryCheckers).
func historyCheckersMember(tokens []string) json.RawMessage {
	if len(tokens) == 0 {
		return nil
	}
	entries := make([]map[string]string, 0, len(tokens))
	for _, t := range tokens {
		entries = append(entries, map[string]string{"token": t})
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return nil
	}
	return raw
}

// discoverHistoryCheckers scans the built-in plugin roots, never the roots
// CAPSULECTL_PLUGIN_ROOTS names, and returns what each token resolves to. It
// looks at every launcher before any name is deduplicated, so a launcher that
// shadows another's name cannot hide its declaration; one launcher seen twice
// (a root linked into another) counts once.
func discoverHistoryCheckers() map[string]historyCheckerResolution {
	found := map[string]historyCheckerResolution{}
	roots := PresentationRoots()
	seen := map[string]bool{}
	mark := func(token string, c *historyChecker) {
		r := found[token]
		if r.checker != nil || r.unusable || c == nil {
			found[token] = historyCheckerResolution{unusable: true}
			return
		}
		found[token] = historyCheckerResolution{checker: c}
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			base := entry.Name()
			name := strings.TrimPrefix(base, pluginLauncherPrefix)
			if !strings.HasPrefix(base, pluginLauncherPrefix) || strings.HasSuffix(base, ".d") || name == "" {
				continue
			}
			path := filepath.Join(root, base)
			checked, err := checkedTrustedPathUnder(path, roots)
			if err != nil || seen[checked] {
				continue
			}
			seen[checked] = true
			info, err := pluginMetadataAs(checked, path, name)
			if err != nil {
				continue
			}
			declared, invalid := parseHistoryCheckers(info.HistoryCheckers)
			for _, token := range invalid {
				mark(token, nil)
			}
			for _, token := range declared {
				mark(token, &historyChecker{path: path, checked: checked})
			}
		}
	}
	return found
}

// checkHistoryCard hands a card to the checker declared for its token. With
// no declaration at all it uses fallback (the built-in check, which part 2 of
// capsule-cli#833 removes); with none, or when anything goes wrong, the card
// is not checked.
func checkHistoryCard(token string, card []byte, fallback func(string, []byte) (historyCardDecision, error)) (historyCardDecision, error) {
	switch r := discoverHistoryCheckers()[token]; {
	case r.checker != nil:
		return runHistoryChecker(r.checker, token, card), nil
	case r.unusable:
		return notCheckedCard(), nil
	case fallback != nil:
		return fallback(token, card)
	}
	return notCheckedCard(), nil
}

// runHistoryChecker runs the checker on card. It never errors: a checker
// that cannot answer leaves the card not checked.
func runHistoryChecker(c *historyChecker, token string, card []byte) historyCardDecision {
	// The launcher is judged again now, and must still be the one that made
	// the declaration, so a path that lost its trust or was swapped since
	// discovery runs nothing.
	checked, err := checkedTrustedPathUnder(c.path, PresentationRoots())
	if err != nil || checked != c.checked {
		return notCheckedCard()
	}
	ctx, cancel := context.WithTimeout(context.Background(), historyCheckerTimeout)
	defer cancel()
	cmd := launcherCommand(ctx, checked, c.path, historyCheckerCommand, token)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	cmd.Stdin = bytes.NewReader(card)
	stdout := &capWriter{n: historyCheckerMaxOutput}
	cmd.Stdout = stdout
	KillGroupOnCancel(cmd)
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil || stdout.overflow {
		return notCheckedCard()
	}
	d, err := parseHistoryCheckerAnswer(stdout.buf.Bytes())
	if err != nil {
		return notCheckedCard()
	}
	return d
}

// parseHistoryCheckerAnswer reads a checker's answer strictly: one JSON
// object with exactly the members schema, decision and properties, no member
// repeated, one of the three decisions, and properties an object of strings.
func parseHistoryCheckerAnswer(raw []byte) (historyCardDecision, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := checkNoDuplicateMembers(d); err != nil {
		return historyCardDecision{}, err
	}
	if _, err := d.Token(); err != io.EOF {
		return historyCardDecision{}, errors.New("more than one JSON value")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || len(top) != 3 {
		return historyCardDecision{}, errors.New("not an object of schema, decision and properties")
	}
	var schema string
	var out historyCardDecision
	if json.Unmarshal(top["schema"], &schema) != nil || schema != historyCheckerSchema {
		return out, errors.New("wrong schema")
	}
	if json.Unmarshal(top["decision"], &out.Decision) != nil {
		return out, errors.New("decision is not a string")
	}
	switch out.Decision {
	case HistoryCheckAccept, HistoryCheckRefuse, HistoryCheckNotChecked:
	default:
		return out, errors.New("unknown decision")
	}
	if !bytes.HasPrefix(bytes.TrimSpace(top["properties"]), []byte("{")) || json.Unmarshal(top["properties"], &out.Properties) != nil {
		return out, errors.New("properties is not an object of strings")
	}
	return out, nil
}
