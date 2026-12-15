package plugin

const ManifestSchemaVersion = "1"

type Manifest struct {
	SchemaVersion string `json:"schema_version"`

	Name    string `json:"name"`
	Version string `json:"version"`

	Summary string `json:"summary"`

	RequiresLfed string `json:"requires_lfed"`

	// IssuesURL is where users report a bug in the plugin. Serve prints it
	// on the report: line of a crash report when it is set.
	IssuesURL string `json:"issues_url,omitempty"`
}
