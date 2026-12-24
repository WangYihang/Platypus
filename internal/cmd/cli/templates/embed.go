// Package templates embeds the files of a new plugin project. plugin_new.go
// renders them with text/template and drops the .tmpl suffix.
package templates

import "embed"

// FS is the embedded file system holding every template file. The
// scaffolder reads it via fs.WalkDir so adding a new file only
// requires dropping it under rust/.
//
//go:embed all:rust
var FS embed.FS
