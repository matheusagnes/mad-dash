// Package resources holds the files the application is built with.
package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var files embed.FS

// Views are the templates of the emails.
var Views, _ = fs.Sub(files, "views")
