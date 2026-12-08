package plugin

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
	"go.ed.linuxfoundation.org/lfed/sdk/iostreams"
)

// Confirm asks the user to confirm prompt. It returns nil when yes is set
// or the user answers y. Without a terminal on stdin it does not ask: it
// returns a usage error that names --yes.
func Confirm(ios *iostreams.IOStreams, yes bool, prompt string) error {
	if yes {
		return nil
	}
	if !ios.IsStdinTTY() {
		return clierr.New(clierr.Usage, "confirmation required; pass --yes")
	}
	fmt.Fprintf(ios.ErrOut, "%s [y/N]: ", prompt)
	line, err := bufio.NewReader(ios.In).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return nil
	}
	return errors.New("aborted")
}
