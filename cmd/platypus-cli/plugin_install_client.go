package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

// installBody is the JSON the server's inline install route takes
// (internal/api/handler_plugins_install.go installRequest).
type installBody struct {
	PluginID            string   `json:"plugin_id"`
	Version             string   `json:"version"`
	PublisherPubkey     string   `json:"publisher_pubkey"`
	ManifestB64         string   `json:"manifest_b64"`
	WasmB64             string   `json:"wasm_b64"`
	SignatureB64        string   `json:"signature_b64"`
	GrantedCapabilities []string `json:"granted_capabilities"`
}

func newInstallBody(b *pluginBundle, granted []string) installBody {
	enc := base64.StdEncoding.EncodeToString
	return installBody{
		PluginID: b.Info.ID, Version: b.Info.Version, PublisherPubkey: string(b.Pub),
		ManifestB64: enc(b.Manifest), WasmB64: enc(b.Wasm), SignatureB64: enc(b.Sig),
		GrantedCapabilities: granted,
	}
}

// installProgress and installReply mirror the server's response.
type installProgress struct {
	Phase        string `json:"phase"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}

type installReply struct {
	Status   string            `json:"status"`
	PluginID string            `json:"plugin_id"`
	Version  string            `json:"version"`
	Progress []installProgress `json:"progress"`
}

// errorReply is a refusal: {"error"} and, for a build the agent cannot
// run (409), code and missing; for a refused publisher key (409),
// code and key_id.
type errorReply struct {
	Error   string   `json:"error"`
	Code    string   `json:"code"`
	Missing []string `json:"missing"`
	KeyID   string   `json:"key_id"`
}

// httpClient trusts the system roots plus, when caPath is set, the
// PEM certificates in it (a server with a private CA).
func httpClient(caPath string) (*http.Client, error) {
	if caPath == "" {
		return &http.Client{CheckRedirect: followRedirect}, nil
	}
	pem, err := os.ReadFile(caPath)
	if err != nil {
		return nil, fmt.Errorf("read --ca: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("--ca %s: no PEM certificate in it", caPath)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return &http.Client{Transport: tr, CheckRedirect: followRedirect}, nil
}

// protected reports whether what is sent to u cannot be read on the way:
// it is encrypted, or does not leave this machine.
func protected(u *url.URL) bool {
	ip, err := netip.ParseAddr(u.Hostname())
	local := u.Hostname() == "localhost" || err == nil && ip.IsLoopback()
	return u.Scheme == "https" || u.Scheme == "http" && local
}

// followRedirect is what http.Client does by itself, except that it does not
// leave https.
func followRedirect(req *http.Request, via []*http.Request) error {
	switch {
	case len(via) >= 10:
		return errors.New("stopped after 10 redirects")
	case !protected(req.URL):
		return fmt.Errorf("the server redirects to %s, which is not encrypted", req.URL.Redacted())
	}
	return nil
}

// serverURL checks the value of --server and returns it without a slash at
// the end.
func serverURL(server string) (string, error) {
	u, err := url.Parse(strings.TrimRight(server, "/"))
	if err != nil || u.Host == "" || !protected(u) {
		return "", fmt.Errorf("--server %q: want an https:// URL such as https://platypus.example.com; http:// is not encrypted and only works for this machine itself (localhost)", server)
	}
	return u.String(), nil
}

// installURL is the per-agent install route under server.
func installURL(server, project, agent string) (string, error) {
	base, err := serverURL(server)
	if err != nil {
		return "", err
	}
	return base + "/api/v1/projects/" + url.PathEscape(project) +
		"/agents/" + url.PathEscape(agent) + "/plugins", nil
}

// postInstall sends body and returns the agent's progression, or an
// error that says why the server refused.
func postInstall(ctx context.Context, client *http.Client, endpoint, token string, body installBody) (*installReply, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return nil, refusalError(resp.StatusCode, data)
	}
	var out installReply
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("server answered %d with an unreadable body: %w", resp.StatusCode, err)
	}
	return &out, nil
}

// refusalError explains a non-2xx answer from the install route.
func refusalError(status int, data []byte) error {
	var r errorReply
	_ = json.Unmarshal(data, &r)
	if r.Error == "" {
		r.Error = strings.TrimSpace(string(data))
	}
	switch {
	case status == http.StatusConflict && r.Code == "needs_agent_upgrade":
		return fmt.Errorf("the agent is too old for this plugin (missing %s): upgrade the agent, then install again", strings.Join(r.Missing, ", "))
	case status == http.StatusConflict && r.Code == "unsupported_plugin":
		return fmt.Errorf("no agent can run this plugin: it imports %s, which Platypus does not provide", strings.Join(r.Missing, ", "))
	case status == http.StatusConflict && r.Code == "publisher_not_trusted":
		return fmt.Errorf("the server does not trust publisher key %s: ask a server admin to trust it (Plugin publishers), then install again", r.KeyID)
	case status == http.StatusConflict && r.Code == "publisher_key_conflict":
		return fmt.Errorf("the server already knows key id %s with a different key: sign with that key, or generate a new key with platypus-cli plugin keygen", r.KeyID)
	case status == http.StatusUnauthorized:
		return fmt.Errorf("the server refused the token (401): %s", r.Error)
	case status == http.StatusForbidden:
		return fmt.Errorf("not allowed (403): installing plugins needs plugins:manage in the project: %s", r.Error)
	case status == http.StatusNotFound:
		return fmt.Errorf("not found (404): check --project and --agent, and that the agent is connected: %s", r.Error)
	}
	return fmt.Errorf("server answered %d: %s", status, r.Error)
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
func failureError(r *installReply) error {
	for i := len(r.Progress) - 1; i >= 0; i-- {
		p := r.Progress[i]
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
