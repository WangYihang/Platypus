// Package pluginindex is the format of the marketplace index and its
// signature (docs/design/plugin-directory.md), for the server and for the
// command that signs.
package pluginindex

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/website"
	"github.com/WangYihang/Platypus/pkg/version"
)

// Address is where the official index is served. Empty in a build without a
// website: such a server does not offer the directory.
func Address() string {
	if website.Address == "" {
		return ""
	}
	return website.Address + "/plugins/index.json"
}

// SignatureSuffix added to the file name of an index is that of its
// signature.
const SignatureSuffix = ".minisig"

// comment is the trusted comment of the signature of an index. The key
// signs plugins too, whose comments start with "platypus-plugin:", so
// neither signature can be used for the other.
const comment = "platypus-index:1"

// Entry is one plugin version in an index.
type Entry struct {
	PluginID       string `json:"plugin_id"`
	Version        string `json:"version"`
	Name           string `json:"name"`
	Author         string `json:"author,omitempty"`
	License        string `json:"license,omitempty"`
	Homepage       string `json:"homepage,omitempty"`
	Description    string `json:"description,omitempty"`
	LatestVersion  string `json:"latest_version"`
	PublisherKeyID string `json:"publisher_key_id"`
	// PublisherPubkeyB64 is the base64 of the publisher's minisign .pub
	// file. Nothing can be installed without it.
	PublisherPubkeyB64 string `json:"publisher_pubkey_b64,omitempty"`
	// The addresses may be relative to that of the index.
	WasmURL            string   `json:"wasm_url"`
	SignatureURL       string   `json:"signature_url"`
	ManifestURL        string   `json:"manifest_url,omitempty"`
	WasmSHA256Hex      string   `json:"wasm_sha256_hex"`
	ManifestSHA256Hex  string   `json:"manifest_sha256_hex,omitempty"`
	SignatureSHA256Hex string   `json:"signature_sha256_hex,omitempty"`
	Capabilities       []string `json:"capabilities"`
	Tags               []string `json:"tags,omitempty"`
	OSTargets          []string `json:"os_targets,omitempty"`
	Repository         string   `json:"repository,omitempty"`
	// Translations of the name and the description, by language code.
	Translations map[string]pluginbundle.ManifestText `json:"translations,omitempty"`
}

// Withdrawn is a version that must not be used any more.
type Withdrawn struct {
	PluginID string `json:"plugin_id"`
	Version  string `json:"version"`
	Reason   string `json:"reason"`
}

// Index is the whole file.
type Index struct {
	// GeneratedAt is also the serial number: a server refuses a signed
	// index older than the last one it accepted.
	GeneratedAt int64       `json:"generated_at_unix"`
	Plugins     []Entry     `json:"plugins"`
	Withdrawn   []Withdrawn `json:"withdrawn,omitempty"`
}

// ErrSignature: the index is not signed by the key, or was changed.
var ErrSignature = errors.New("the plugin index is not signed by Platypus, or was changed")

// SystemKey is the key that signs the official index: the one of the
// built-in plugins, compiled into every server.
func SystemKey() minisign.PublicKey {
	pk, _, err := pluginbundle.LoadPublicKeyFromBytes([]byte(pluginbundle.SystemPublisherKey))
	if err != nil {
		panic("pluginindex: the compiled-in key: " + err.Error())
	}
	return pk
}

// Verify returns the index in data if signature, a .minisig file, is one
// of pk over an index, and its content follows the rules of Check.
func Verify(pk minisign.PublicKey, data, signature []byte) (*Index, error) {
	sig, err := pluginbundle.LoadSignatureFromBytes(signature)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSignature, err)
	}
	if ok, err := pk.Verify(data, sig); err != nil || !ok {
		return nil, fmt.Errorf("%w: %v", ErrSignature, err)
	}
	if got := strings.TrimPrefix(sig.TrustedComment, "trusted comment: "); got != comment {
		return nil, fmt.Errorf("%w: the signature is for %q", ErrSignature, got)
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("index parse: %w", err)
	}
	if err := idx.Check(); err != nil {
		return nil, err
	}
	return &idx, nil
}

// Sign returns the file of idx and its signature.
func Sign(sk pluginbundle.SecretKey, idx *Index) (data, signature []byte, err error) {
	if data, err = json.MarshalIndent(idx, "", "  "); err != nil {
		return nil, nil, err
	}
	data = append(data, '\n')
	sig, err := pluginbundle.Sign(sk, data, comment)
	if err != nil {
		return nil, nil, err
	}
	signature = []byte(pluginbundle.EncodeSignature(sig))
	if _, err := Verify(sk.PublicKey(), data, signature); err != nil {
		return nil, nil, err
	}
	return data, signature, nil
}

var (
	// idFormat: the GitHub account of the publisher is part of the id. No
	// plugin of Platypus itself can have such an id.
	idFormat      = regexp.MustCompile(`^io\.github\.[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	versionFormat = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	fileFormat    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// Check says what is wrong with a signed index. It guards against a
// mistake of whoever signs, and keeps the rules in one place.
func (idx *Index) Check() error {
	if idx.GeneratedAt <= 0 {
		return errors.New("the plugin index has no date")
	}
	seen, plugins := map[string]bool{}, map[string][]*Entry{}
	for i := range idx.Plugins {
		e := &idx.Plugins[i]
		if err := e.check(); err != nil {
			return fmt.Errorf("plugin index: %s %s: %w", e.PluginID, e.Version, err)
		}
		k := e.PluginID + " " + e.Version
		if seen[k] {
			return fmt.Errorf("plugin index: %s is listed twice", k)
		}
		seen[k] = true
		plugins[e.PluginID] = append(plugins[e.PluginID], e)
	}
	for id, versions := range plugins {
		if err := checkVersions(versions); err != nil {
			return fmt.Errorf("plugin index: %s %w", id, err)
		}
	}
	return checkWithdrawn(idx.Withdrawn, seen)
}

// checkVersions looks at all versions of one plugin.
func checkVersions(versions []*Entry) error {
	latest := slices.MaxFunc(versions, func(a, b *Entry) int { return version.Compare(a.Version, b.Version) }).Version
	for _, e := range versions {
		if e.PublisherPubkeyB64 != versions[0].PublisherPubkeyB64 {
			return errors.New("has two publisher keys")
		}
		if e.LatestVersion != latest {
			return fmt.Errorf("%s: the latest version is %s, not %s", e.Version, latest, e.LatestVersion)
		}
	}
	return nil
}

func checkWithdrawn(withdrawn []Withdrawn, seen map[string]bool) error {
	for _, w := range withdrawn {
		k := w.PluginID + " " + w.Version
		switch {
		case !idFormat.MatchString(w.PluginID) || !versionFormat.MatchString(w.Version) || strings.TrimSpace(w.Reason) == "":
			return fmt.Errorf("plugin index: withdrawn %s: needs an id, a version and a reason", k)
		case seen[k]:
			return fmt.Errorf("plugin index: %s is both listed and withdrawn, or withdrawn twice", k)
		}
		seen[k] = true
	}
	return nil
}

func (e *Entry) check() error {
	if !idFormat.MatchString(e.PluginID) {
		return errors.New("the id has to be io.github.<account>.<plugin>")
	}
	if !versionFormat.MatchString(e.Version) {
		return errors.New("the version has to be three numbers")
	}
	if err := pluginbundle.CheckTexts(e.Name, e.Author, e.Description, e.Translations); err != nil {
		return err
	}
	for what, sum := range map[string]string{"wasm": e.WasmSHA256Hex, "manifest": e.ManifestSHA256Hex, "signature": e.SignatureSHA256Hex} {
		if b, err := hex.DecodeString(sum); err != nil || len(b) != 32 {
			return fmt.Errorf("no sha256 of the %s", what)
		}
	}
	for _, u := range []string{e.WasmURL, e.ManifestURL, e.SignatureURL} {
		if name, ok := strings.CutPrefix(u, e.PluginID+"/"+e.Version+"/"); !ok || !fileFormat.MatchString(name) {
			return fmt.Errorf("the address %q has to be %s/%s/<file>", u, e.PluginID, e.Version)
		}
	}
	file, err := base64.StdEncoding.DecodeString(e.PublisherPubkeyB64)
	if err != nil {
		return fmt.Errorf("publisher key: %w", err)
	}
	pk, id, err := pluginbundle.LoadPublicKeyFromBytes(file)
	switch {
	case err != nil:
		return fmt.Errorf("publisher key: %w", err)
	case id == pluginbundle.SystemPublisherKeyID():
		return errors.New("the key of the built-in plugins cannot be a publisher's")
	case !pluginbundle.KeyIDMatches(e.PublisherKeyID, pk):
		return fmt.Errorf("publisher_key_id is %s, the key is %s", e.PublisherKeyID, id)
	}
	return nil
}

// SignatureURL is the address of the signature of the index at u.
func SignatureURL(u string) (string, error) {
	if strings.HasPrefix(u, "file://") {
		return u + SignatureSuffix, nil // a path, whatever characters it has
	}
	at, err := url.Parse(u)
	if err != nil {
		return "", err
	}
	at.Path += SignatureSuffix
	if at.RawPath != "" {
		at.RawPath += SignatureSuffix
	}
	return at.String(), nil
}

// Resolve makes the relative addresses in idx absolute, for an index that
// was read from base. One that is no address stays as it is: installing it
// says so.
func (idx *Index) Resolve(base string) {
	from, err := url.Parse(base)
	if err != nil {
		return
	}
	for i := range idx.Plugins {
		e := &idx.Plugins[i]
		for _, u := range []*string{&e.WasmURL, &e.ManifestURL, &e.SignatureURL} {
			ref, err := url.Parse(*u)
			switch {
			case err != nil || *u == "" || ref.IsAbs():
			case from.Scheme == "file":
				*u = base[:strings.LastIndex(base, "/")+1] + *u // a path, as above
			default:
				*u = from.ResolveReference(ref).String()
			}
		}
	}
}
