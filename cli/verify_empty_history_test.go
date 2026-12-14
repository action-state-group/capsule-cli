package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A well-formed empty-history Bundle reads "no history", never INVALID and
// never an "incomplete" or "couldn't check" line (draft-mih-zhang-agent-
// disclosure-bundle-03 §3.1, capsule-cli#821).
func emptyHistoryBundles(t *testing.T) map[string]map[string]interface{} {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "empty-history", "bundles.json"))
	require.NoError(t, err)
	var bundles map[string]map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &bundles))
	return bundles
}

func verifyBundleValue(t *testing.T, value map[string]interface{}) (map[string]interface{}, error) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "bundle.json")
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	return verifyWithDirectory(t, path, "")
}

func TestVerifyBundleReportsEmptyHistoryAsNoHistory(t *testing.T) {
	bundles := emptyHistoryBundles(t)
	signed := func() map[string]interface{} { return emptyHistoryBundles(t)["signed"] }
	noCose := signed()
	delete(noCose["checkpoint"].(map[string]interface{}), "cose")
	for _, c := range []struct {
		name  string
		value map[string]interface{}
		since string
		say   string
		text  string
	}{
		{"signed checkpoint", bundles["signed"], "", "", ""},
		{"no checkpoint", bundles["no_checkpoint"], "", "This file shows no history.", "no history"},
		{"checkpoint without cose", noCose, "", "This file shows no history.", "no history"},
	} {
		t.Run(c.name, func(t *testing.T) {
			result, err := verifyBundleValue(t, c.value)
			assert.Equal(t, "INCOMPLETE", result["verdict"])
			assert.Equal(t, 3, ExitCode(err), "a script that takes only exit 0 as clean still refuses it")
			history, ok := result["history"].(map[string]interface{})
			require.True(t, ok, "the report carries the history member")
			assert.Equal(t, "none", history["state"])
			assert.Equal(t, "draft-mih-zhang-agent-disclosure-bundle-03", result["checked_against"].(map[string]interface{})["bundle_draft"])
			assert.Equal(t, map[string]interface{}{}, result["record_identity"])
			say, _ := result["say"].(string)
			text := SafeError(err)
			if c.name == "signed checkpoint" {
				since, _ := history["since"].(string)
				require.NotEmpty(t, since, "the signed checkpoint dates the history")
				assert.Contains(t, say, "This file shows no history since 20")
				assert.Contains(t, text, "no history since 20")
			} else {
				assert.NotContains(t, history, "since", "an unsigned checkpoint's own claimed time is never shown")
				assert.Equal(t, c.say, say)
				assert.Equal(t, c.text, text)
			}
			for _, word := range []string{"incomplete", "couldn't check", "INVALID"} {
				assert.NotContains(t, say, word)
				assert.NotContains(t, text, word)
			}
		})
	}
}

func TestVerifyBundleEmptyHistoryFailuresStayFailures(t *testing.T) {
	broken := emptyHistoryBundles(t)["signed"]
	stated := broken["checkpoint"].(map[string]interface{})
	cose := stated["cose"].(string)
	stated["cose"] = cose[:len(cose)-4] + "AAAA"
	null := emptyHistoryBundles(t)["signed"]
	null["checkpoint"].(map[string]interface{})["cose"] = nil
	rooted := emptyHistoryBundles(t)["signed"]
	rooted["disclosures"] = map[string]interface{}{}
	for name, value := range map[string]map[string]interface{}{"broken signature": broken, "null cose": null, "carries disclosures": rooted} {
		t.Run(name, func(t *testing.T) {
			result, err := verifyBundleValue(t, value)
			assert.Equal(t, "INVALID", result["verdict"])
			assert.Equal(t, 1, ExitCode(err))
			assert.NotContains(t, SafeError(err), "no history")
			assert.NotContains(t, result["say"], "no history")
		})
	}
}

func TestVerifyBundleOtherBundlesCarryNoHistoryMember(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "parent-log-witness", "cases.json"))
	require.NoError(t, err)
	var doc struct {
		Cases []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	path := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(path, doc.Cases[0].Bundle, 0o600))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	result, _ := verifyWithDirectory(t, path, "")
	assert.NotContains(t, result, "history")
}
