package pluginmgr

import (
	"os/exec"

	sdkplugin "go.ed.linuxfoundation.org/lfed/sdk/plugin"
)

func MissingPrerequisites(reqs []sdkplugin.Prerequisite) []sdkplugin.Prerequisite {
	var missing []sdkplugin.Prerequisite
	for _, req := range reqs {
		if _, err := exec.LookPath(req.Binary); err != nil {
			missing = append(missing, req)
		}
	}
	return missing
}
