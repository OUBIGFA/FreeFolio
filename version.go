// Package freefolio exposes the build manifest to unbundled Go executables.
package freefolio

import (
	_ "embed"
	"encoding/json"
)

//go:embed mygo.json
var manifest []byte

// SourceVersion returns the version shipped with this source tree.
func SourceVersion() string {
	var config struct{ Version string }
	if err := json.Unmarshal(manifest, &config); err != nil {
		panic(err)
	}
	if config.Version == "" {
		panic("mygo.json is missing the application version")
	}
	return config.Version
}
