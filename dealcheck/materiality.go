package dealcheck

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/action-state-group/capsule-cli/cli"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/action-state-group/agent-action-capsule/go/canonical"
)

// materialityPredicateType is the one predicate document type this version
// reads.
const materialityPredicateType = "materiality-predicate/v0"

// materialityPredicate decides which of the agent's own picks are material,
// so that a check pauses for the user's nod on them. It is data: a profile or
// a pack supplies it, capsulectl only evaluates it. Deal computes the facts
// (what the user asked, what the agent picked); the predicate says which
// picks matter.
//
// An attribute the agent picked is material when it matches at least one
// matcher in Material.
type MaterialityPredicate struct {
	Type     string               `json:"type"`
	Name     string               `json:"name"`
	Version  string               `json:"version"`
	Material []materialityMatcher `json:"material"`
	// Digest is the SHA-256 of the document's JCS bytes: which predicate
	// applied, as a record will cite it.
	Digest string `json:"-"`
}

// materialityMatcher matches an attribute by its field: exactly one of Field
// (the whole field, e.g. "quantity" or "conditions.size") or FieldPrefix
// (e.g. "conditions."), the latter optionally narrowed to names containing
// any of NameContainsAny (case-insensitive) after the prefix. ExceptValues
// are values of a matching attribute that are not material.
type materialityMatcher struct {
	Field           string   `json:"field,omitempty"`
	FieldPrefix     string   `json:"field_prefix,omitempty"`
	NameContainsAny []string `json:"name_contains_any,omitempty"`
	ExceptValues    []string `json:"except_values,omitempty"`
}

// parseMaterialityPredicate reads a predicate document strictly: an unknown
// member, another type, a matcher that names no field or both kinds, or an
// empty narrowing word is refused. A predicate that cannot be read never
// falls back to anything.
func ParseMaterialityPredicate(where string, raw []byte) (*MaterialityPredicate, error) {
	refuse := func(why string) error {
		return cli.InputError("materiality predicate " + where + ": " + why)
	}
	var p MaterialityPredicate
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&p); err != nil {
		return nil, refuse(err.Error())
	}
	if decoder.More() {
		return nil, refuse("more than one JSON value")
	}
	switch {
	case p.Type != materialityPredicateType:
		return nil, refuse(fmt.Sprintf("type must be %q", materialityPredicateType))
	case strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Version) == "":
		return nil, refuse("name and version are required")
	case p.Material == nil:
		return nil, refuse(`"material" is required (an empty list means nothing the agent picks is material)`)
	}
	for i, m := range p.Material {
		at := fmt.Sprintf("material[%d]: ", i)
		switch {
		case (m.Field == "") == (m.FieldPrefix == ""):
			return nil, refuse(at + "exactly one of field or field_prefix")
		case m.Field != "" && len(m.NameContainsAny) > 0:
			return nil, refuse(at + "name_contains_any goes with field_prefix")
		}
		for _, w := range append(slices.Clone(m.NameContainsAny), m.ExceptValues...) {
			if strings.TrimSpace(w) == "" {
				return nil, refuse(at + "an empty word")
			}
		}
	}
	var generic any
	if err := cli.DecodeJSONPreserveNumbers("the materiality predicate", raw, &generic); err != nil {
		return nil, refuse(err.Error())
	}
	digest, err := canonical.JSONDigest(generic)
	if err != nil {
		return nil, refuse(err.Error())
	}
	p.Digest = digest
	return &p, nil
}

// builtinMaterialityPrefix addresses a predicate shipped inside capsulectl
// ("builtin:neutral") rather than a file. A profile pins it by that name, so
// the pin holds when capsulectl is upgraded or moved; the digest is still
// checked at every check. A built-in's bytes never change under its name: a
// new version ships under a new name.
const builtinMaterialityPrefix = "builtin:"

//go:embed assets/materiality/*.json
var builtinMaterialityFS embed.FS

// builtinMaterialityNames are the built-in predicates' names, sorted.
func BuiltinMaterialityNames() []string {
	entries, _ := builtinMaterialityFS.ReadDir("assets/materiality")
	names := []string{}
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".json"))
	}
	return names
}

// loadMaterialityPredicate reads the predicate ref names: a built-in
// ("builtin:NAME") or a file path. It returns nil when none is configured
// (ref empty): the check then fails safe.
func LoadMaterialityPredicate(ref string) (*MaterialityPredicate, error) {
	if ref == "" {
		return nil, nil
	}
	if name, ok := strings.CutPrefix(ref, builtinMaterialityPrefix); ok {
		// A name is one path element: "x/../neutral" names no built-in.
		raw, err := []byte(nil), fs.ErrNotExist
		if name != "" && !strings.ContainsAny(name, `/\`) {
			raw, err = builtinMaterialityFS.ReadFile(path.Join("assets/materiality", name+".json"))
		}
		if err != nil {
			return nil, cli.InputError(fmt.Sprintf("no built-in materiality predicate %q; built-in: %s%s", name, builtinMaterialityPrefix, strings.Join(BuiltinMaterialityNames(), ", "+builtinMaterialityPrefix)))
		}
		return ParseMaterialityPredicate(ref, raw)
	}
	raw, err := cli.ReadInput(ref)
	if err != nil {
		return nil, err
	}
	return ParseMaterialityPredicate(ref, raw)
}

// pinMateriality sets p's materiality predicate to the one ref names (a
// built-in, kept by its name, or a file, kept by its absolute path), pinned
// by its digest, or removes it when ref is empty. Only the user does this
// (deal init, profile update): which picks pause is policy.
func PinMateriality(p *cli.Profile, ref string) error {
	if ref == "" {
		p.Materiality.Predicate, p.Materiality.Digest = "", ""
		return nil
	}
	if !strings.HasPrefix(ref, builtinMaterialityPrefix) {
		abs, err := filepath.Abs(ref)
		if err != nil {
			return err
		}
		ref = abs
	}
	predicate, err := LoadMaterialityPredicate(ref)
	if err != nil {
		return err
	}
	p.Materiality.Predicate, p.Materiality.Digest = ref, predicate.Digest
	return nil
}

// pinnedMateriality is the predicate a check of p evaluates: the one p
// pins, refused unless it still has the pinned digest; nil when p pins none
// (the check fails safe). Nothing about the check run can choose another.
func PinnedMateriality(p cli.Profile) (*MaterialityPredicate, error) {
	m := p.Materiality
	switch {
	case m.Predicate == "" && m.Digest == "":
		return nil, nil
	case m.Predicate == "" || m.Digest == "":
		return nil, cli.InputError("the profile's materiality predicate is not pinned: set it with `capsulectl --profile " + p.Name + " profile update --materiality FILE` (the user's to run)")
	}
	// A built-in has no file to go missing: one this capsulectl does not
	// ship, or ships with other bytes, refuses below.
	if !strings.HasPrefix(m.Predicate, builtinMaterialityPrefix) {
		if _, err := os.Stat(m.Predicate); errors.Is(err, fs.ErrNotExist) {
			return nil, cli.InputError("materiality predicate file missing (" + m.Predicate + "): re-pin it with `capsulectl --profile " + p.Name + " profile update --materiality FILE`, which is the user's to run")
		}
	}
	predicate, err := LoadMaterialityPredicate(m.Predicate)
	if err != nil {
		return nil, err
	}
	if predicate.Digest != m.Digest {
		return nil, cli.InputError("materiality predicate changed since it was pinned (" + m.Predicate + "): re-pin it with `capsulectl --profile " + p.Name + " profile update --materiality FILE`, which is the user's to run")
	}
	return predicate, nil
}

// dealMateriality is which predicate decided a check's pauses on the agent's
// picks: its name, version and digest, or digest "none" when no predicate
// was configured and every pick paused (fail safe).
type DealMateriality struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Digest  string `json:"digest"`
}

func (p *MaterialityPredicate) Ref() DealMateriality {
	if p == nil {
		return DealMateriality{Digest: "none"}
	}
	return DealMateriality{Name: p.Name, Version: p.Version, Digest: p.Digest}
}

// material reports whether an attribute the agent picked is material. With
// no predicate configured (p nil) every pick is: the check fails safe, and
// the user is asked about everything the agent chose on its own.
func (p *MaterialityPredicate) IsMaterial(a MaterialityAttribute) bool {
	if p == nil {
		return true
	}
	for _, m := range p.Material {
		if m.matches(a) {
			return true
		}
	}
	return false
}

func (m materialityMatcher) matches(a MaterialityAttribute) bool {
	switch {
	case m.Field != "":
		if a.Field != m.Field {
			return false
		}
	default:
		name, ok := strings.CutPrefix(a.Field, m.FieldPrefix)
		if !ok {
			return false
		}
		if len(m.NameContainsAny) > 0 {
			hit := false
			for _, w := range m.NameContainsAny {
				hit = hit || strings.Contains(strings.ToLower(name), strings.ToLower(w))
			}
			if !hit {
				return false
			}
		}
	}
	for _, v := range m.ExceptValues {
		if a.Value == v {
			return false
		}
	}
	return true
}

// MaterialityAttribute is one attribute of what is about to happen, and its value.
type MaterialityAttribute struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Value string `json:"value"`
	// Delegated marks the agent's pick of what the user handed it to
	// choose: its own, under the user's words, and never a pause.
	Delegated bool `json:"delegated,omitempty"`
}
