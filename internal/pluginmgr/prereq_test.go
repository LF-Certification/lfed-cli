package pluginmgr

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	sdkplugin "go.ed.linuxfoundation.org/lfed/sdk/plugin"
)

func TestMissingPrerequisites(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "present"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	reqs := []sdkplugin.Prerequisite{{Binary: "absent-b"}, {Binary: "present"}, {Binary: "absent-a", Install: "x"}}
	want := []sdkplugin.Prerequisite{{Binary: "absent-b"}, {Binary: "absent-a", Install: "x"}}
	if got := MissingPrerequisites(reqs); !reflect.DeepEqual(got, want) {
		t.Errorf("MissingPrerequisites = %+v, want %+v", got, want)
	}
	if got := MissingPrerequisites(reqs[1:2]); got != nil {
		t.Errorf("MissingPrerequisites(present) = %+v, want nil", got)
	}
}

func TestValidateRejectsPrerequisiteWithoutBinary(t *testing.T) {
	m := sdkplugin.Manifest{SchemaVersion: "1", Name: "demo", Version: "0.1.0", Summary: "Demo", RequiresLfed: ">=0.1.0",
		Prerequisites: []sdkplugin.Prerequisite{{Binary: "jq"}, {Why: "no binary"}}}
	err := validate(m, "0.1.0", nil)
	if err == nil || !strings.Contains(err.Error(), "prerequisites[1].binary is empty") {
		t.Errorf("validate = %v", err)
	}
	m.Prerequisites[1].Binary = "kubectl"
	if err := validate(m, "0.1.0", nil); err != nil {
		t.Errorf("validate = %v", err)
	}
}
