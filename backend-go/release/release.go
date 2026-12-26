// Package release says which release of the product is running.
package release

import "runtime/debug"

// version is set when the image is made: -ldflags "-X app/release.version=1.2.3".
var version string

// Version is the release, the commit for a binary made from a checkout, or "dev".
func Version() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && len(setting.Value) >= 12 {
				return setting.Value[:12]
			}
		}
	}

	return "dev"
}
