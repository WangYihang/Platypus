// Package readyscripts has the scripts that come with the server, to be copied
// into a project (#647). catalog.json says in both languages what each one
// does, scripts has the texts.
package readyscripts

import (
	"embed"
	"encoding/json"
	"fmt"
)

// InBothLanguages is written in every language of the web UI.
type InBothLanguages struct {
	English string `json:"en"`
	Chinese string `json:"zh"`
}

// ReadyScript is one that anybody may copy. It runs with sh.
type ReadyScript struct {
	ID   string          `json:"id"`
	Name InBothLanguages `json:"name"`
	// About says what it does and what it changes on the host.
	About InBothLanguages `json:"about"`
	// Settings: it does nothing useful before its first lines are filled in.
	Settings bool `json:"settings,omitempty"`
	// Systems are those it was tried on.
	Systems []string `json:"systems"`
	Text    string   `json:"text"`
}

//go:embed catalog.json scripts/*.sh
var files embed.FS

// All are the scripts, the most harmless first.
var All = load()

func load() []ReadyScript {
	var out []ReadyScript
	raw, err := files.ReadFile("catalog.json")
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	for i := range out {
		if err != nil {
			break
		}
		raw, err = files.ReadFile("scripts/" + out[i].ID + ".sh")
		out[i].Text = string(raw)
	}
	if err != nil {
		panic(fmt.Sprintf("readyscripts: %v", err))
	}
	return out
}
