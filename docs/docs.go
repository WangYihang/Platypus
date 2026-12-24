// Package docs gives the server the API description, swagger.json, which
// /swagger/doc.json answers and Help shows. `task gen -- swagger` writes that
// file; this one is by hand.
package docs

import _ "embed"

//go:embed swagger.json
var SwaggerJSON []byte
