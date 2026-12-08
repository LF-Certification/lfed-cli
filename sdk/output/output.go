package output

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"go.ed.linuxfoundation.org/lfed/sdk/jq"
)

type Mode string

const (
	Table Mode = "table"
	JSON  Mode = "json"
)

// ParseMode reads a value of LFED_OUTPUT. The empty string is Table.
func ParseMode(s string) (Mode, error) {
	switch Mode(s) {
	case Table, JSON:
		return Mode(s), nil
	case "":
		return Table, nil
	}
	return "", fmt.Errorf("invalid output %q; expected table or json", s)
}

func (m Mode) Structured() bool { return m == JSON }

type Column[T any] struct {
	Header string
	Value  func(T) string
}

type Printer struct {
	Out  io.Writer
	Mode Mode
	JQ   string

	// TTY is true when Out is a terminal. A terminal gets aligned columns
	// and a header line. Any other destination gets one record on each
	// line, tab-separated, with no header, so cut and awk can read it.
	TTY bool
}

// Print prints rows. A table with no rows prints nothing.
func Print[T any](p Printer, rows []T, columns []Column[T]) error {
	if p.Mode.Structured() {
		if rows == nil {
			rows = []T{}
		}
		return p.PrintValue(rows)
	}
	if len(rows) == 0 {
		return nil
	}
	lines := make([][]string, 0, len(rows)+1)
	if p.TTY {
		headers := make([]string, len(columns))
		for i, c := range columns {
			headers[i] = strings.ToUpper(c.Header)
		}
		lines = append(lines, headers)
	}
	for _, row := range rows {
		cells := make([]string, len(columns))
		for i, c := range columns {
			cells[i] = cell(c.Value(row))
		}
		lines = append(lines, cells)
	}
	return p.writeLines(lines)
}

// PrintOne prints one value as a "HEADER  value" line for each column. It
// leaves out a column whose value is "". The JSON mode prints v itself.
func PrintOne[T any](p Printer, v T, columns []Column[T]) error {
	if p.Mode.Structured() {
		return p.PrintValue(v)
	}
	var lines [][]string
	for _, c := range columns {
		if value := c.Value(v); value != "" {
			lines = append(lines, []string{strings.ToUpper(c.Header), cell(value)})
		}
	}
	return p.writeLines(lines)
}

func (p Printer) writeLines(lines [][]string) error {
	if !p.TTY {
		for _, l := range lines {
			if _, err := fmt.Fprintln(p.Out, strings.Join(l, "\t")); err != nil {
				return err
			}
		}
		return nil
	}
	tw := tabwriter.NewWriter(p.Out, 0, 0, 2, ' ', 0)
	for _, l := range lines {
		fmt.Fprintln(tw, strings.Join(l, "\t"))
	}
	return tw.Flush()
}

// cell keeps a value on one line and in one field: a tab or a line break
// in a value would split the record.
var cellReplacer = strings.NewReplacer("\t", " ", "\r\n", " ", "\n", " ", "\r", " ")

func cell(s string) string { return cellReplacer.Replace(s) }

func (p Printer) PrintValue(v any) error {
	if p.JQ != "" {
		doc, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return jq.Evaluate(context.Background(), p.Out, p.JQ, doc)
	}
	return PrintJSON(p.Out, v)
}

func PrintJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
