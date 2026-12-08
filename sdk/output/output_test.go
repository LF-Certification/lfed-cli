package output

import (
	"bytes"
	"strings"
	"testing"
)

type row struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

var cols = []Column[row]{
	{Header: "name", Value: func(r row) string { return r.Name }},
	{Header: "count", Value: func(r row) string { return string(rune('0' + r.Count)) }},
}

func TestPrintTableEmptyListPrintsNothing(t *testing.T) {
	for _, tty := range []bool{true, false} {
		var buf bytes.Buffer
		if err := Print(Printer{Out: &buf, Mode: Table, TTY: tty}, []row(nil), cols); err != nil {
			t.Fatal(err)
		}
		if buf.Len() != 0 {
			t.Fatalf("tty=%v: got %q; an empty list MUST print no line", tty, buf.String())
		}
	}
}

func TestPrintTableOnTerminalAlignsColumnsUnderHeader(t *testing.T) {
	var buf bytes.Buffer
	rows := []row{{"a", 1}, {"longer", 2}}
	if err := Print(Printer{Out: &buf, Mode: Table, TTY: true}, rows, cols); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "NAME    COUNT\na       1\nlonger  2\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPrintTablePipedIsTabSeparatedWithoutHeader(t *testing.T) {
	var buf bytes.Buffer
	rows := []row{{"a b", 1}, {"tab\there\nline", 2}}
	if err := Print(Printer{Out: &buf, Mode: Table}, rows, cols); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "a b\t1\ntab here line\t2\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPrintJSONEmptyListIsArray(t *testing.T) {
	var buf bytes.Buffer
	if err := Print(Printer{Out: &buf, Mode: JSON}, []row(nil), cols); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(buf.String()); got != "[]" {
		t.Fatalf("got %q", got)
	}
}

func TestParseMode(t *testing.T) {
	if m, err := ParseMode(""); err != nil || m != Table {
		t.Fatalf("empty: %v %v", m, err)
	}
	for _, bad := range []string{"xml", "yaml"} {
		if _, err := ParseMode(bad); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}

func TestPrintJQSelectsRawString(t *testing.T) {
	var buf bytes.Buffer
	p := Printer{Out: &buf, Mode: JSON, JQ: ".[0].name"}
	if err := Print(p, []row{{"a", 1}, {"b", 2}}, cols); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "a\n" {
		t.Fatalf("got %q", got)
	}
}

func TestPrintValueJQOnStruct(t *testing.T) {
	var buf bytes.Buffer
	p := Printer{Out: &buf, Mode: JSON, JQ: ".x"}
	if err := p.PrintValue(struct {
		X []int `json:"x"`
	}{X: []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "[1,2]\n" {
		t.Fatalf("got %q", got)
	}
}

func TestPrintJQInvalidExpressionErrors(t *testing.T) {
	var buf bytes.Buffer
	p := Printer{Out: &buf, Mode: JSON, JQ: ".["}
	if err := p.PrintValue(map[string]int{"a": 1}); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestPrintOne(t *testing.T) {
	detail := []Column[row]{
		{Header: "name", Value: func(r row) string { return r.Name }},
		{Header: "empty", Value: func(row) string { return "" }},
		{Header: "long header", Value: func(row) string { return "x" }},
	}
	var buf bytes.Buffer
	if err := PrintOne(Printer{Out: &buf, Mode: Table, TTY: true}, row{"a", 1}, detail); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "NAME         a\nLONG HEADER  x\n"; got != want {
		t.Fatalf("terminal = %q, want %q", got, want)
	}
	buf.Reset()
	if err := PrintOne(Printer{Out: &buf, Mode: Table}, row{"a", 1}, detail); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "NAME\ta\nLONG HEADER\tx\n"; got != want {
		t.Fatalf("piped = %q, want %q", got, want)
	}
	buf.Reset()
	if err := PrintOne(Printer{Out: &buf, Mode: JSON}, row{"a", 1}, detail); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(buf.String()); got != "{\n  \"name\": \"a\",\n  \"count\": 1\n}" {
		t.Fatalf("json = %q", got)
	}
}
