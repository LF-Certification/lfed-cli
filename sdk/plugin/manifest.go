package plugin

const ManifestSchemaVersion = "1"

type Manifest struct {
	SchemaVersion string `json:"schema_version"`

	Name    string `json:"name"`
	Version string `json:"version"`

	Summary string `json:"summary"`

	RequiresLfed string `json:"requires_lfed"`

	// Prerequisites lists the executables the plugin needs on PATH.
	Prerequisites []Prerequisite `json:"prerequisites,omitempty"`

	// IssuesURL is where users report a bug in the plugin. Serve prints it
	// on the report: line of a crash report when it is set.
	IssuesURL string `json:"issues_url,omitempty"`
}

// Prerequisite is an executable a plugin needs on PATH.
type Prerequisite struct {
	Binary  string `json:"binary"`
	Why     string `json:"why,omitempty"`
	Install string `json:"install,omitempty"`
}
