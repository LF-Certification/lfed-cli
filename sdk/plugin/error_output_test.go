package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func TestPluginFlagErrorOutputMode(t *testing.T) {
	for _, tc := range []struct {
		output, jq string
		args       []string
		json       bool
	}{
		{"table", "", []string{"--bogus", "--json"}, true},
		{"json", "", []string{"--bogus", "--json=false"}, false},
		{"table", ".", []string{"--bogus", "--jq="}, false},
	} {
		for _, reexec := range []string{"", "/usr/local/bin/lfed"} {
			t.Run(strings.Join(tc.args, " ")+"/"+reexec, func(t *testing.T) {
				t.Setenv("LFED_OUTPUT", tc.output)
				t.Setenv("LFED_JQ", tc.jq)
				t.Setenv("LFED_REEXEC", reexec)
				root := tree()
				var stderr bytes.Buffer
				root.SetErr(&stderr)
				args := append([]string{"targets", "list"}, tc.args...)
				code := run(context.Background(), root, Manifest{Name: "demo"}, args)
				if code != clierr.ExitUsage || !strings.Contains(stderr.String(), "unknown flag: --bogus") || json.Valid(stderr.Bytes()) != tc.json {
					t.Errorf("exit %d, stderr %q; want usage error, JSON %t", code, stderr.String(), tc.json)
				}
			})
		}
	}
}
