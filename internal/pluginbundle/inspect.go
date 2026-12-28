package pluginbundle

import (
	"errors"
	"fmt"
)

// BundleInfo is what an operator needs to see before installing a
// plugin built outside the marketplace: who it claims to be,
// which publisher key signed it and what it asks for. The web UI's
// "Install from files" dialog and `platypus-cli plugin install` both
// read it.
type BundleInfo struct {
	ID               string            `json:"plugin_id"`
	Name             string            `json:"name"`
	Version          string            `json:"version"`
	Author           string            `json:"author"`
	Description      string            `json:"description"`
	Entry            string            `json:"entry"`
	SigFile          string            `json:"sig_file"`
	ManifestKeyID    string            `json:"manifest_key_id"`
	PublisherKeyID   string            `json:"publisher_key_id,omitempty"`
	Capabilities     []CapabilityScope `json:"capabilities"`
	RequiresFeatures []string          `json:"requires_features,omitempty"`
	// OSTargets and ArchTargets are the systems it is for, as Go names them
	// (linux, amd64). Absent: it does not say.
	OSTargets   []string `json:"os_targets,omitempty"`
	ArchTargets []string `json:"arch_targets,omitempty"`
	// SecretFields are JSON pointers of the settings that take a secret of the
	// project: the plugin can read the value of each that it is given.
	SecretFields []string `json:"secret_fields,omitempty"`
	// Translations are by language code, such as zh.
	Translations map[string]ManifestText `json:"translations,omitempty"`
}

// CapabilityScope is one requested capability family with the
// manifest's upper bound on it (paths, commands or hosts), the shape
// the capability confirmation dialog renders.
type CapabilityScope struct {
	Family   string   `json:"family"`
	Paths    []string `json:"paths,omitempty"`
	Commands []string `json:"commands,omitempty"`
	Hosts    []string `json:"hosts,omitempty"`
}

// ErrPublisherKeyIDMismatch marks a bundle whose manifest names a
// different publisher key than the public key supplied with it.
var ErrPublisherKeyIDMismatch = errors.New("plugin: manifest signature.key_id does not match the publisher public key")

// InspectBundle parses and validates manifest and, when pubkey is not
// empty, checks that the manifest's signature.key_id names that key.
// It verifies nothing cryptographically: the agent checks the
// signature at install time.
func InspectBundle(manifest, pubkey []byte) (*BundleInfo, error) {
	m, err := ParseManifest(manifest)
	if err != nil {
		return nil, err
	}
	if err := m.CheckTexts(); err != nil {
		return nil, fmt.Errorf("plugin: %w", err)
	}
	info := &BundleInfo{
		ID: m.ID, Name: m.Name, Version: m.Version, Author: m.Author.Name,
		Description: m.Description, Entry: m.Runtime.Entry, SigFile: m.Signature.SigFile,
		ManifestKeyID: m.Signature.KeyID, Capabilities: m.CapabilityScopes(),
		RequiresFeatures: m.RequiresFeatures, SecretFields: m.Config.SecretFields,
		Translations: m.Translations,
		OSTargets:    m.Runtime.OSTargets, ArchTargets: m.Runtime.ArchTargets,
	}
	if len(pubkey) == 0 {
		return info, nil
	}
	pk, keyID, err := LoadPublicKeyFromBytes(pubkey)
	if err != nil {
		return nil, err
	}
	info.PublisherKeyID = keyID
	if !KeyIDMatches(m.Signature.KeyID, pk) {
		return info, fmt.Errorf("%w: the manifest names %q, the public key is %s",
			ErrPublisherKeyIDMismatch, m.Signature.KeyID, keyID)
	}
	info.ManifestKeyID = keyID // a manifest may spell the same id in the other byte order
	return info, nil
}

// CapabilityScopes lists DeclaredCapabilities with each family's
// declared scope.
func (m *Manifest) CapabilityScopes() []CapabilityScope {
	c := m.Capabilities
	out := make([]CapabilityScope, 0, len(AllCapabilityIDs))
	for _, id := range m.DeclaredCapabilities() {
		s := CapabilityScope{Family: string(id)}
		switch id {
		case CapExec:
			s.Commands = c.Exec.Commands
		case CapCommands:
			s.Commands = c.Commands.Lines()
		case CapProcess:
			s.Commands = c.Process.Commands
		case CapFSRead:
			s.Paths = c.FSRead.Paths
		case CapFSWrite:
			s.Paths = c.FSWrite.Paths
		case CapNetHTTP:
			s.Hosts = c.NetHTTP.Hosts
		case CapNetDial:
			s.Hosts = c.NetDial.Targets
		case CapNetListen:
			s.Hosts = c.NetListen.Binds
		}
		out = append(out, s)
	}
	return out
}
