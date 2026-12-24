package cli

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

func newInstallRequest(b *pluginBundle, granted []string) *api.InstallRequest {
	enc := base64.StdEncoding.EncodeToString
	req := &api.InstallRequest{
		PluginID: b.Info.ID, Version: b.Info.Version, PublisherPubkey: string(b.Pub),
		ManifestB64: enc(b.Manifest), WasmB64: enc(b.Wasm), SignatureB64: enc(b.Sig),
		GrantedCapabilities: []api.CapabilityID{}, // sent even if it is empty
	}
	for _, g := range granted {
		req.GrantedCapabilities = append(req.GrantedCapabilities, api.CapabilityID(g))
	}
	return req
}

// installRefused explains why the server refused an install, where it can say
// more than the server.
func installRefused(err error) error {
	e, ok := errors.AsType[*api.Error](err)
	if !ok {
		return err
	}
	var more struct {
		Missing []string `json:"missing"`
		KeyID   string   `json:"key_id"`
	}
	_ = json.Unmarshal(e.Body, &more)
	missing := strings.Join(more.Missing, ", ")
	var text string
	switch e.Code {
	case api.CodeNeedsAgentUpgrade:
		text = fmt.Sprintf("the agent is too old for this plugin (missing %s): upgrade the agent, then install again", missing)
	case api.CodeUnsupportedPlugin:
		text = fmt.Sprintf("no agent can run this plugin: it imports %s, which Platypus does not provide", missing)
	case api.CodePublisherNotTrusted:
		text = fmt.Sprintf("the server does not trust publisher key %s: ask a server admin to trust it (Plugin publishers), then install again", more.KeyID)
	case api.CodePublisherKeyConflict:
		text = fmt.Sprintf("the server already knows key id %s with a different key: sign with that key, or generate a new key with platypus-cli plugin keygen", more.KeyID)
	case api.CodeNotFound:
		text = "check --project and --agent: " + e.Message
	default:
		return err
	}
	return &explained{text, err}
}

// agentFailureHints explains the agent's install error codes.
var agentFailureHints = map[string]string{
	"signature_mismatch":      "the signature does not match the wasm: it changed after signing, or was signed with a key other than the public key sent",
	"signature_decode_failed": "the signature file is not a minisign signature",
	"publisher_key_conflict": "the agent already trusts a different public key under this key id; " +
		"sign with that key, or generate a new key (new key id) with `platypus-cli plugin keygen`",
	"publisher_key_invalid":     "the public key is not a minisign public key",
	"manifest_changed":          "plugin.yaml changed after signing: sign the plugin again",
	"manifest_not_signed":       "the signature does not cover plugin.yaml: sign the plugin again with `platypus-cli plugin sign --manifest`",
	"manifest_invalid":          "the agent rejected plugin.yaml",
	"capability_overgrant":      "a granted capability is not requested by the manifest",
	"needs_agent_upgrade":       "the agent is too old for this plugin: upgrade the agent",
	"manifest_id_mismatch":      "plugin.yaml names a different plugin id",
	"manifest_version_mismatch": "plugin.yaml names a different version",
}

// failureError is the error for a progression that did not end in
// INSTALLED.
func failureError(r *api.InstallResponse) error {
	for _, p := range slices.Backward(r.Progress) {
		if p.ErrorCode == "" {
			continue
		}
		if hint, ok := agentFailureHints[p.ErrorCode]; ok {
			return fmt.Errorf("install failed (%s): %s: %s", p.ErrorCode, hint, p.ErrorMessage)
		}
		return fmt.Errorf("install failed (%s): %s", p.ErrorCode, p.ErrorMessage)
	}
	if r.Status == "in_progress" {
		return errors.New("the agent stopped reporting before the install finished; check the plugin list and the audit log")
	}
	return fmt.Errorf("install ended with status %q", r.Status)
}
