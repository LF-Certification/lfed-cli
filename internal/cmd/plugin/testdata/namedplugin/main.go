package main

import (
	"github.com/spf13/cobra"

	"go.ed.linuxfoundation.org/lfed/sdk/plugin"
)

// name is set with -ldflags "-X main.name=..." so one source builds several plugins.
var name = "named"

var needs string

func main() {
	m := plugin.Manifest{
		Name:         name,
		Version:      "0.0.1",
		Summary:      "Test plugin for lfed plugin install",
		RequiresLfed: ">=0.1.0 <1",
	}
	if needs != "" {
		m.Prerequisites = []plugin.Prerequisite{{Binary: needs, Why: "renders output", Install: "brew install " + needs}}
	}
	plugin.Serve(&cobra.Command{Use: "lfed-" + name}, m)
}
