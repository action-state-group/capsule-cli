package neutralnames

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// forbiddenWords are the company and licence phrases the default build must
// not carry: "Action State plugin", "actionstate plugin", "licence", "license",
// and "Action State" itself, all matched case-insensitively. The generic
// plugin subsystem (`plugin ls`, CAPSULECTL_PLUGIN_ROOTS, cli-plugin/v1) is not
// a company plugin and is deliberately not matched.
var forbiddenWords = regexp.MustCompile(`(?i)action state plugin|actionstate plugin|licence|license|action state`)

// dependencyRegistryLine is the one allowed "Action State" match, because this
// repository does not own it: the AAC Go library embeds the registry document,
// and its preamble names the registry's interim change controller. Any other
// match fails the test.
const dependencyRegistryLine = "Change controller: **Action State Group, Inc.** (interim)"

// The binary this repository builds from cmd/capsulectl carries no company or
// licence words (capsule-cli#870: the copy in capsule-evidence reads the
// binary it builds from its own sources, not this one).
func TestDefaultBinaryCarriesNoCompanyOrLicenceWords(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	goTool, err := exec.LookPath("go")
	require.NoError(t, err, "go tool not on PATH")
	out := filepath.Join(t.TempDir(), "core")
	build := exec.Command(goTool, "build", "-trimpath", "-o", out, "../cmd/capsulectl")
	build.Env = append(os.Environ(), "GOFLAGS=")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("default build failed: %v\n%s", err, output)
	}
	binary, err := os.ReadFile(out)
	require.NoError(t, err)

	// The page runtime, and the third-party licence notice it carries, are
	// the presentation plugin's: the core binary holds neither.
	allowed := bytes.Index(binary, []byte(dependencyRegistryLine))
	for _, match := range forbiddenWords.FindAllIndex(binary, -1) {
		inside := allowed >= 0 && match[0] >= allowed && match[1] <= allowed+len(dependencyRegistryLine)
		if !inside {
			start, end := max(0, match[0]-60), min(len(binary), match[1]+60)
			t.Errorf("default build carries %q in %q", binary[match[0]:match[1]], binary[start:end])
		}
	}
}
