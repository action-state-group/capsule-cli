package neutralnames

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// releaseTagPolicy is the tag shape capsule-evidence's capsulectl core takes for
// a release build (plugin_install.go, releaseTagPolicy): a plugin's core_version
// is checked against it only then. A copy, because the core keeps it unexported.
var releaseTagPolicy = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+(\.[0-9A-Za-z]+)*)?$`)

func TestReleaseTagPolicy(t *testing.T) {
	for _, v := range []string{"v0.2.0", "v0.1.0-rc16", "v1.0.0-beta.1", "v10.20.30"} {
		assert.True(t, releaseTagPolicy.MatchString(v), v)
	}
	for _, v := range []string{"0.1.0-dev", "v1.2", "v1.0.0-", "v1.0.0-rc..1", "v1.0.0+build"} {
		assert.False(t, releaseTagPolicy.MatchString(v), v)
	}
}

// release.yml enforces the same tag policy the core uses to decide it is a
// release build.
func TestReleaseWorkflowEnforcesTheTagPolicy(t *testing.T) {
	workflow, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "release.yml"))
	require.NoError(t, err)
	policy := releaseTagPolicy.String()
	policy = policy[1 : len(policy)-1] // without ^ and $
	assert.Contains(t, string(workflow), "grep -Eqx '"+policy+"'")
}
