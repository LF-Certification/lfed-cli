package root

import (
	"encoding/json"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func TestFlagErrorOutputMode(t *testing.T) {
	dir := installEcho(t)
	for _, tc := range []struct {
		args []string
		json bool
	}{
		{[]string{"auth", "status", "--bogus", "--json"}, true},
		{[]string{"auth", "status", "--json", "--bogus"}, true},
		{[]string{"auth", "status", "--bogus", "--json=TRUE"}, true},
		{[]string{"auth", "status", "--json", "--bogus", "--json=0"}, false},
		{[]string{"auth", "status", "--bogus", "--jq", ".", "--json=false"}, true},
		{[]string{"auth", "status", "--bogus", "--", "--json"}, false},
		{[]string{"auth", "status", "--bogus", "-qc", "--json"}, false},
		{[]string{"plugin", "search", "x", "--bogus", "--catalog", "--json"}, false},
		{[]string{"--bogus=1", "echo", "--json"}, false}, // The plugin owns --json.
		{[]string{"--bogus", "value", "echo", "--json"}, false},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runLfed(t, dir, tc.args...)
			if code != clierr.ExitUsage || stdout != "" || !strings.Contains(stderr, "unknown flag: --bogus") {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			if tc.json {
				if !json.Valid([]byte(stderr)) || !strings.Contains(stderr, `"code":"USAGE"`) {
					t.Errorf("want a JSON usage error, got %q", stderr)
				}
			} else if !strings.HasPrefix(stderr, "lfed: ") {
				t.Errorf("want a plain usage error, got %q", stderr)
			}
		})
	}
}
