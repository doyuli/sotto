//go:build !darwin

package resources

import _ "embed"

//go:embed icons/app/app-icon-windows.png
var UpdaterIcon []byte
