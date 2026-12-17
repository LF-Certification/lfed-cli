// These tests fail when CLI docs drift from sdk/clierr:
//   - JSON {"error":...} examples across docs and help topics must match clierr.Print.
//   - The exit-code table in docs/cli-style-guidelines.md must match clierr.Table.

package root

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("expected go.mod at repo root %s: %v", root, err)
	}
	return root
}

func emittedErrorEnvelope(t *testing.T, err error) (topKeys, errorKeys []string, body map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	clierr.Print(&buf, "lfed", err, true)
	return parseErrorEnvelope(t, buf.Bytes())
}

func parseErrorEnvelope(t *testing.T, raw []byte) (topKeys, errorKeys []string, body map[string]any) {
	t.Helper()
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("unmarshal envelope %q: %v", string(raw), err)
	}
	for k := range top {
		topKeys = append(topKeys, k)
	}
	slices.Sort(topKeys)

	body, ok := top["error"].(map[string]any)
	if !ok {
		t.Fatalf("envelope %q: \"error\" field is not an object", string(raw))
	}
	for k := range body {
		errorKeys = append(errorKeys, k)
	}
	slices.Sort(errorKeys)
	return topKeys, errorKeys, body
}

func TestDocumentedErrorEnvelopesMatchCLIPrint(t *testing.T) {
	withRunTop, withRunErrKeys, withRunBody := emittedErrorEnvelope(t, clierr.New(clierr.NotFound, "not found").WithRun("lfed plugin list"))
	withoutRunTop, withoutRunErrKeys, _ := emittedErrorEnvelope(t, clierr.New(clierr.NotFound, "not found"))

	if !slices.Equal(withRunTop, withoutRunTop) {
		t.Fatalf("clierr.Print top-level keys differ: with Run=%v, without Run=%v", withRunTop, withoutRunTop)
	}
	if slices.Equal(withRunErrKeys, withoutRunErrKeys) {
		t.Fatalf("expected clierr.Print with Run and without Run to differ in keys, both=%v", withRunErrKeys)
	}

	knownCodes := make(map[string]bool, len(clierr.Table))
	for _, entry := range clierr.Table {
		if entry.Code != "" {
			knownCodes[string(entry.Code)] = true
		}
	}

	root := repoRoot(t)
	files := []string{
		"README.md",
		"docs/cli-style-guidelines.md",
		"internal/cmd/root/topics.go",
		".agents/skills/verify/SKILL.md",
		".agents/skills/verify/features/plugin-info.md",
		".agents/skills/verify/features/sdk-plugin.md",
	}

	envelopeStart := regexp.MustCompile(`\{\s*"error"\s*:`)

	for _, rel := range files {
		t.Run(rel, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			content := string(data)
			locs := envelopeStart.FindAllStringIndex(content, -1)
			if len(locs) == 0 {
				t.Fatalf("%s: expected at least one documented {\"error\":...} JSON envelope", rel)
			}

			for i, loc := range locs {
				dec := json.NewDecoder(strings.NewReader(content[loc[0]:]))
				var raw json.RawMessage
				if err := dec.Decode(&raw); err != nil {
					t.Errorf("%s: match #%d is not valid JSON: %v", rel, i+1, err)
					continue
				}

				topKeys, errKeys, body := parseErrorEnvelope(t, raw)
				if !slices.Equal(topKeys, withRunTop) {
					t.Errorf("%s: match #%d %s has top-level keys %v, want %v", rel, i+1, string(raw), topKeys, withRunTop)
				}
				if !slices.Equal(errKeys, withRunErrKeys) && !slices.Equal(errKeys, withoutRunErrKeys) {
					t.Errorf("%s: match #%d %s has error keys %v, want %v or %v", rel, i+1, string(raw), errKeys, withRunErrKeys, withoutRunErrKeys)
				}

				for k, v := range body {
					want, ok := withRunBody[k]
					if !ok {
						continue
					}
					if fmt.Sprintf("%T", v) != fmt.Sprintf("%T", want) {
						t.Errorf("%s: match #%d error.%s is %T, want %T", rel, i+1, k, v, want)
						continue
					}
					if k == "code" {
						s := v.(string)
						if s != "..." && !knownCodes[s] {
							t.Errorf("%s: match #%d error.code %q is not in clierr.Table", rel, i+1, s)
						}
					}
				}
			}
		})
	}
}

func TestExitCodeTableMatchesStyleGuidelines(t *testing.T) {
	root := repoRoot(t)
	path := filepath.Join(root, "docs", "cli-style-guidelines.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	docRows := parseExitCodeTable(t, string(data))
	if len(docRows) == 0 {
		t.Fatalf("%s: exit-code table not found or empty", path)
	}

	inTable := make(map[int]clierr.Entry, len(clierr.Table))
	for _, entry := range clierr.Table {
		inTable[entry.Exit] = entry
		gotCode, ok := docRows[strconv.Itoa(entry.Exit)]
		if !ok {
			t.Errorf("exit code %d (%q) from clierr.Table missing from docs/cli-style-guidelines.md", entry.Exit, entry.Code)
			continue
		}
		wantCode := string(entry.Code)
		if wantCode == "" {
			wantCode = "none"
		}
		if gotCode != wantCode {
			t.Errorf("exit code %d in docs/cli-style-guidelines.md has code %q, want %q", entry.Exit, gotCode, wantCode)
		}
	}

	for exitStr, code := range docRows {
		n, err := strconv.Atoi(exitStr)
		if err != nil {
			continue // Non-numeric range rows such as "10+".
		}
		if _, ok := inTable[n]; !ok {
			t.Errorf("numeric exit code %d (%q) in docs/cli-style-guidelines.md is not in clierr.Table", n, code)
		}
	}
}

func parseExitCodeTable(t *testing.T, markdown string) map[string]string {
	t.Helper()
	lines := strings.Split(markdown, "\n")
	rows := make(map[string]string)

	for i := 0; i < len(lines); i++ {
		cells := splitMarkdownRow(lines[i])
		if len(cells) < 3 {
			continue
		}
		if !strings.EqualFold(cells[0], "Exit") || !strings.EqualFold(cells[1], "Code") {
			continue
		}
		if i+1 >= len(lines) || !isMarkdownSeparator(splitMarkdownRow(lines[i+1])) {
			continue
		}
		for j := i + 2; j < len(lines); j++ {
			row := splitMarkdownRow(lines[j])
			if len(row) < 2 {
				break
			}
			exitCell := strings.Trim(row[0], "`")
			codeCell := strings.Trim(row[1], "`")
			if _, exists := rows[exitCell]; exists {
				t.Errorf("duplicate exit code row %q in docs/cli-style-guidelines.md", exitCell)
			}
			rows[exitCell] = codeCell
		}
		return rows
	}
	return rows
}

func splitMarkdownRow(line string) []string {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") || !strings.HasSuffix(trimmed, "|") {
		return nil
	}
	parts := strings.Split(trimmed[1:len(trimmed)-1], "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isMarkdownSeparator(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		stripped := strings.Trim(c, "-:")
		if c == "" || stripped != "" {
			return false
		}
	}
	return true
}
