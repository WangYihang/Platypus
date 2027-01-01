package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (r *release) checkGitHub(ctx context.Context) {
	out, err := r.read(ctx, "gh", "api", "repos/"+repo, "--jq", ".permissions.push")
	if err != nil || out != "true" {
		r.problem("gh auth login, as the owner of "+repo, "gh may not write to %s: %v", repo, err)
		return
	}
	// A fine-grained token has no such line; what it may do was just asked.
	out, err = r.read(ctx, "gh", "api", "-i", "user")
	if scopes, ok := scopesOf(out); err == nil && ok && !slices.Contains(scopes, "repo") {
		r.problem("gh auth refresh -s repo", "the login of gh has no scope repo")
	}
	// The desktop packages come after the release is public. Where the setting is
	// off, GitHub answers 404.
	out, err = r.read(ctx, "gh", "api", "repos/"+repo+"/immutable-releases", "--jq", ".enabled")
	if err == nil && out == "true" {
		r.problem("Settings → General → Releases, turn it off", "release immutability is on, and GitHub would refuse the desktop packages later")
	}
	r.checkPush(ctx)
}

func scopesOf(answer string) ([]string, bool) {
	for line := range strings.Lines(answer) {
		name, value, _ := strings.Cut(line, ":")
		if strings.EqualFold(name, "X-Oauth-Scopes") {
			return splitScopes(value), true
		}
	}
	return nil, false
}

func splitScopes(s string) []string {
	return strings.FieldsFunc(s, func(c rune) bool { return c == ',' || c == ' ' || c == '\r' || c == '\n' })
}

// checkRegistries: docker and helm have a token each, which may be the same.
// Only GitHub knows what it may do, and without this a wrong one would show
// after an hour of building.
func (r *release) checkRegistries(ctx context.Context) {
	dir := r.getenv("DOCKER_CONFIG")
	if dir == "" {
		dir = filepath.Join(r.getenv("HOME"), ".docker")
	}
	dockerFile := filepath.Join(dir, "config.json")
	r.checkPackagesToken(ctx, "docker", "docker login ghcr.io -u WangYihang", dockerFile)
	helmFile, err := r.read(ctx, "helm", "env", "HELM_REGISTRY_CONFIG")
	if err != nil {
		return // helm does not work, which is reported
	}
	r.checkPackagesToken(ctx, "helm", "helm registry login ghcr.io -u WangYihang", helmFile, dockerFile)
}

func (r *release) checkPackagesToken(ctx context.Context, program, login string, files ...string) {
	todo := login + "\nwith a token that has the scope write:packages"
	token, err := r.registryToken(ctx, files)
	if err != nil {
		r.problem(todo, "%s has no login for ghcr.io: %v", program, err)
		return
	}
	a, err := r.get(ctx, r.at.api+"/user", "Authorization", "Bearer "+token)
	switch {
	case err != nil:
		r.problem("try it again", "GitHub did not say what the token of %s may do: %v", program, err)
	case a.status == http.StatusUnauthorized:
		r.problem(todo, "the token of %s for ghcr.io has expired or was deleted", program)
	case a.status != http.StatusOK || !slices.Contains(splitScopes(a.header.Get("X-Oauth-Scopes")), "write:packages"):
		r.problem(todo, "the token of %s for ghcr.io may not write packages", program)
	}
}

// dockerConfig is the file in which docker and helm keep their logins, or the
// name of the key store that has them.
type dockerConfig struct {
	Auths       map[string]struct{ Auth string }
	CredsStore  string
	CredHelpers map[string]string
}

// registryToken reads the login for ghcr.io: the first that one of the files has.
func (r *release) registryToken(ctx context.Context, files []string) (string, error) {
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var config dockerConfig
		if err := json.Unmarshal(data, &config); err != nil {
			return "", err
		}
		if token := r.storedToken(ctx, config); token != "" {
			return token, nil
		}
	}
	return "", errors.New("not logged in")
}

func (r *release) storedToken(ctx context.Context, config dockerConfig) string {
	store := config.CredHelpers["ghcr.io"]
	if store == "" {
		store = config.CredsStore
	}
	if store != "" {
		out, err := r.do(ctx, command{args: []string{"docker-credential-" + store, "get"}, stdin: "ghcr.io", secret: true})
		var login struct{ Secret string }
		if err == nil && json.Unmarshal([]byte(out), &login) == nil && login.Secret != "" {
			return login.Secret
		}
	}
	for _, name := range []string{"ghcr.io", "https://ghcr.io"} {
		raw, err := base64.StdEncoding.DecodeString(config.Auths[name].Auth)
		if _, token, ok := strings.Cut(string(raw), ":"); err == nil && ok && token != "" {
			return token
		}
	}
	return ""
}

// checkClients: the version is free, or there already, and npm knows who asks.
func (r *release) checkClients(ctx context.Context) {
	if major(r.version) < 2 {
		r.problem("take a version from v2.1.0 on", "there is no client of %s", r.version)
		return
	}
	pypi, err := r.onPyPI(ctx)
	if err != nil {
		r.problem("try it again later: https://status.python.org", "PyPI does not answer: %v", err)
	}
	npm, err := r.onNPM(ctx)
	if err != nil {
		r.problem("try it again later: https://status.npmjs.org", "npm does not answer: %v", err)
	}
	r.packages.npmTag = npm.tag
	if r.state.tagThere.commit == "" {
		if len(pypi) > 0 {
			r.problem("take the next version: this one can never be uploaded again", "PyPI has %s %s already, and it is not tagged", pkg, r.bare)
		}
		if npm.there != nil {
			r.problem("take the next version: this one can never be uploaded again", "npm has %s %s already, and it is not tagged", pkg, r.bare)
		}
	}
	if npm.there == nil {
		r.checkNPMLogin(ctx, npm)
	}
}

func (r *release) checkNPMLogin(ctx context.Context, known npmPackage) {
	if out, err := r.read(ctx, "npm", "config", "get", "registry"); err == nil && strings.TrimRight(out, "/") != strings.TrimRight(r.at.npm, "/") {
		r.problem("npm config delete registry, and look at .npmrc and npm_config_registry", "npm uses the registry %s, not %s", out, r.at.npm)
	}
	user, err := r.npmUser(ctx)
	if err != nil {
		r.problem("npm login", "npm is not logged in: %v", err)
		return
	}
	if len(known.owners) > 0 && !slices.Contains(known.owners, user) {
		r.problem("npm login, as "+strings.Join(known.owners, " or "), "npm is logged in as %s, who may not publish %s", user, pkg)
	}
}

func (r *release) npmUser(ctx context.Context) (string, error) {
	return r.read(ctx, "npm", "whoami", "--registry="+r.at.npm)
}
