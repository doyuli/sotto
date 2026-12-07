//go:build !darwin

package resources

import _ "embed"

//go:embed icons/app/app-icon.png
var UpdaterIcon []byte
