package judge

import (
	"bytes"
	"strings"
	"testing"

	"github.com/action-state-group/capsule-evidence/capsulectl/cli"
)

// invoke runs the capsulectl tree with this package's groups mounted, as the
// host mounts the plugins, and returns what it printed.
func invoke(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	c := cli.NewCommandWith(judgeCommands(), calibrationCommands())
	var out bytes.Buffer
	c.SetIn(strings.NewReader(input))
	c.SetOut(&out)
	c.SetErr(&out)
	c.SetArgs(args)
	err := c.ExecuteContext(t.Context())
	return out.String(), err
}
