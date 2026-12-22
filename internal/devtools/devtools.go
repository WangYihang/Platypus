// Package devtools holds the developer tools of a host as the server keeps
// them (#452). The collector reads versions from files and starts no tool.
// There are no findings. Collecting is internal/inventory's job.
package devtools

import (
	"encoding/json"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Tools are what the collector looks for, in its order.
var Tools = []string{
	"python", "node", "go", "rust", "java", "dotnet", "ruby", "php", "perl",
	"git", "docker", "podman", "kubectl", "helm", "terraform",
	"gcc", "clang", "make", "cmake", "ninja",
}

// Tool is one version of a tool.
type Tool struct {
	Tool string `json:"tool" jsonschema:"Such as python, node, go or docker."`
	// Version is empty when no file says it.
	Version string `json:"version" jsonschema:"Empty when no file says it: the tool was not started."`
	Path    string `json:"path" jsonschema:"The program, or the directory of the version."`
	Source  string `json:"source" jsonschema:"package, directory, program (neither explains it), or the name of a version manager such as pyenv or nvm."`
	// Package and PackageVersion are set for the source package.
	Package        string `json:"package,omitempty"`
	PackageVersion string `json:"package_version,omitempty"`
	Arch           string `json:"arch,omitempty"`
	User           string `json:"user" jsonschema:"Whose home it is in; empty for the system."`
	// Default: the plain name of the tool leads here, unless a shell
	// changes PATH.
	Default bool `json:"default" jsonschema:"The plain name of the tool leads here, for the user or the system. A shell can still change PATH."`
}

// Item reads what the collector says about a tool.
func Item(raw json.RawMessage) (*storage.AuditItem, error) {
	t := &Tool{}
	if err := json.Unmarshal(raw, t); err != nil {
		return nil, err
	}
	return &storage.AuditItem{Type: t.Tool, User: t.User, Name: strings.Join([]string{t.Path, t.Tool, t.Version}, " "), Item: t}, nil
}

// Texts are the texts from the host that can be long.
func (t *Tool) Texts() []*string { return []*string{&t.Path} }
