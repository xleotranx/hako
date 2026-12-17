// Hako is a Mac app that builds small apps from a description.
package main

import (
	"github.com/xleotranx/hako/internal/plugins/apps"

	"github.com/xleotranx/wada-kit/plugins/inspector"
	"github.com/xleotranx/wada-kit/plugins/settings"
	"github.com/xleotranx/wada-kit/shell"
)

func main() {
	shell.Run(shell.App{
		Name: "Hako", Folder: "hako", Env: "HAKO",
		Width: 1040, Height: 720, MinWidth: 720, MinHeight: 480,
	}, apps.New, inspector.New, settings.New)
}
