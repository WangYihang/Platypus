// Package docs gives the server the API description, swagger.json, which
// /swagger/ shows. `task gen -- swagger` writes that file; this one is by hand.
package docs

import (
	_ "embed"

	"github.com/swaggo/swag"
)

//go:embed swagger.json
var swaggerJSON description

type description string

func (d description) ReadDoc() string { return string(d) }

func init() { swag.Register(swag.Name, swaggerJSON) }
