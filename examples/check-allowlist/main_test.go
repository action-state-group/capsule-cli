package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The example is the contract's reference plugin: built and run as a person
// pins it, it answers each action with the decision its flags name, and every
// answer is one the host's strict parser accepts (capsule-cli#870: the host's
// own tests run a plugin built from capsule-evidence's copy of the example).
func buildExample(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the example")
	}
	out := filepath.Join(t.TempDir(), "allowlist")
	build := exec.Command("go", "build", "-o", out, ".")
	build.Env = append(os.Environ(), "GOFLAGS=")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, output)
	}
	return out
}

func input(action string) string {
	return `{"schema":"check-plugin-input/v0","action":{"name":"` + action + `","payload_digest":"sha256:` + string(bytes.Repeat([]byte("a"), 64)) + `","argv_digest":"sha256:` + string(bytes.Repeat([]byte("b"), 64)) + `"},"identity":{"operator":"alice","developer":"acme-agent-team"}}`
}

func TestExampleAnswersEachActionWithItsDecision(t *testing.T) {
	bin := buildExample(t)
	for _, c := range []struct{ action, decision, code string }{
		{"send", "allow", "on_allow_list"},
		{"wire", "ask_human", "needs_person"},
		{"delete", "refuse", "not_on_allow_list"},
	} {
		t.Run(c.action, func(t *testing.T) {
			cmd := exec.Command(bin, "--allow", "send", "--ask", "wire")
			cmd.Stdin = bytes.NewReader([]byte(input(c.action)))
			out, err := cmd.Output()
			require.NoError(t, err)
			answer, err := cli.ParseCheckAnswer(out)
			require.NoError(t, err, string(out))
			assert.Equal(t, c.decision, answer.Decision)
			require.Len(t, answer.Reasons, 1)
			assert.Equal(t, c.code, answer.Reasons[0].Code)
			assert.Equal(t, "allowlist", answer.Plugin.Name)
		})
	}
}

func TestExampleRefusesAnInputThatIsNotACheckInput(t *testing.T) {
	bin := buildExample(t)
	for name, body := range map[string]string{
		"not json":     "not json",
		"wrong schema": `{"schema":"other/v1","action":{"name":"send"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(bin, "--allow", "send")
			cmd.Stdin = bytes.NewReader([]byte(body))
			out, err := cmd.Output()
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit)
			assert.Equal(t, 2, exit.ExitCode())
			assert.Empty(t, out, "no answer is printed for an input the plugin cannot read")
		})
	}
}

func TestExampleAnswersTheContractsInputVectors(t *testing.T) {
	bin := buildExample(t)
	files, err := filepath.Glob("../../schemas/check-plugin-vectors/input-*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		require.NoError(t, err)
		cmd := exec.Command(bin)
		cmd.Stdin = bytes.NewReader(raw)
		out, err := cmd.Output()
		require.NoError(t, err, filepath.Base(f))
		answer, err := cli.ParseCheckAnswer(out)
		require.NoError(t, err, filepath.Base(f))
		assert.Equal(t, "refuse", answer.Decision, "%s: nothing is on an empty allow-list", filepath.Base(f))
	}
}
