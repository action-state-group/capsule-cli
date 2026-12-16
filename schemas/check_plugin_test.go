// Package schemas holds the tests of this repository's published check-plugin
// schemas and vectors. The copy of these tests in capsule-evidence reads that
// repository's own files, so a change to these ones is guarded only here
// (capsule-cli#870).
package schemas

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The published vectors (check-plugin-vectors) hold for both the JSON Schemas
// and the parser: valid ones pass both, invalid ones fail the parser (and the
// schema where the schema can express the rule).
func TestCheckPluginVectors(t *testing.T) {
	compile := func(path string) *jsonschema.Schema {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		require.NoError(t, err)
		c := jsonschema.NewCompiler()
		require.NoError(t, c.AddResource(path, doc))
		schema, err := c.Compile(path)
		require.NoError(t, err)
		return schema
	}
	inSchema, outSchema := compile("check-plugin-input-v0.json"), compile("check-plugin-result-v0.json")
	files, err := filepath.Glob("check-plugin-vectors/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	seen := map[string]int{}
	for _, f := range files {
		name := filepath.Base(f)
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		doc, docErr := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		switch {
		case strings.HasPrefix(name, "input-"):
			seen["input"]++
			require.NoError(t, docErr, name)
			assert.NoError(t, inSchema.Validate(doc), name)
			var in cli.CheckInput
			require.NoError(t, cli.DecodeJSON(raw, &in), name)
			again, _ := json.Marshal(in)
			assert.JSONEq(t, string(raw), string(again), name)
		case strings.HasPrefix(name, "result-"):
			seen["result"]++
			require.NoError(t, docErr, name)
			assert.NoError(t, outSchema.Validate(doc), name)
			_, err := cli.ParseCheckAnswer(raw)
			assert.NoError(t, err, name)
		case strings.HasPrefix(name, "invalid-result-"):
			seen["invalid"]++
			_, err := cli.ParseCheckAnswer(raw)
			assert.Error(t, err, name)
			// A JSON Schema cannot express a repeated member: the parser alone refuses it.
			if docErr == nil && !strings.Contains(name, "duplicate") {
				assert.Error(t, outSchema.Validate(doc), name)
			}
		default:
			t.Errorf("vector %s has an unknown prefix", name)
		}
	}
	for _, kind := range []string{"input", "result", "invalid"} {
		assert.Positive(t, seen[kind], "the vectors hold at least one %s case", kind)
	}
}

// The base skill and its agents file carry the one line that tells an agent
// `record action` runs the installed check, and the example plugin ships its
// own skill.
func TestCheckPluginBaseSkillCarriesTheOneLine(t *testing.T) {
	for _, f := range []string{"SKILL.md", "AGENTS.md"} {
		b, err := os.ReadFile(filepath.Join("..", "skills", "capsulectl", f))
		require.NoError(t, err)
		assert.Contains(t, string(b), "it runs the installed check if there is one and records the answer and the action", f)
	}
	_, err := os.Stat("../examples/check-allowlist/SKILL.md")
	assert.NoError(t, err, "the example plugin ships its own skill")
}
