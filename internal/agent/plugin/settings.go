package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// errPluginChanged refuses settings that were checked for another copy.
var errPluginChanged = errors.New("plugin_changed: the settings are for another version, publisher or permissions")

// Configure gives a plugin its settings of the server, which may hold the
// values of secrets (docs/design/plugin-secrets.md). They are in memory only:
// after a start or another install the plugin has none until the server sends
// them again. No error here quotes them.
//
// The plugin is loaded anew beside the old one. Calls that run end with the
// settings they began with, for at most poolDrainTimeout.
func (r *Registry) Configure(ctx context.Context, req *v2pb.PluginConfigureRequest) error {
	if !r.changes.TryRLock() {
		return ErrFrozen
	}
	defer r.changes.RUnlock()
	given := req.GetConfigJson()
	if len(given) > 0 {
		var object map[string]json.RawMessage
		if json.Unmarshal(given, &object) != nil {
			return errors.New("the settings are no JSON object")
		}
	}

	r.mu.RLock()
	old, ok := r.plugins[req.GetPluginId()]
	var entry CatalogEntry
	var digest string
	if ok {
		entry, digest = old.entry, old.info().GetDigest()
	}
	r.mu.RUnlock()
	switch {
	case !ok:
		return fmt.Errorf("plugin_not_installed: %s", req.GetPluginId())
	case digest == "" || digest != req.GetDigest():
		return errPluginChanged
	case bytes.Equal(old.given, given):
		return nil
	}

	next, err := loadGiven(ctx, r.paths, entry, given, r.resolve, r.options)
	if err != nil {
		return err
	}
	next.logs, next.pctx.logSink = old.logs, old.logs
	r.mu.Lock()
	// The same copy as was compared above, and what was loaded anew is no other:
	// an install may have replaced the files already.
	current := r.plugins[entry.ID] == old && next.info().GetDigest() == digest
	if current {
		next.entry.Enabled = old.entry.Enabled
		r.plugins[entry.ID] = next
	}
	r.mu.Unlock()
	if !current {
		next.close(ctx)
		return errPluginChanged
	}
	go old.close(context.WithoutCancel(ctx)) // waits for the calls that run
	return nil
}

func (r *Registry) replyConfigure(ctx context.Context, stream io.Writer, req *v2pb.PluginConfigureRequest) error {
	out := &v2pb.PluginConfigureResponse{}
	if err := r.Configure(ctx, req); err != nil {
		out.Error, out.Changed = err.Error(), errors.Is(err, errPluginChanged)
		log.L.Warn("plugin.configure.failed", "plugin_id", req.GetPluginId(), "error", out.Error)
	} else {
		log.L.Info("plugin.configure.ok", "plugin_id", req.GetPluginId(), "settings", len(req.GetConfigJson()) > 0)
	}
	resp := &v2pb.PluginMgmtResponse{Result: &v2pb.PluginMgmtResponse_Configure{Configure: out}}
	if err := link.WriteFrame(stream, resp); err != nil {
		return fmt.Errorf("plugin: write configure resp: %w", err)
	}
	return nil
}

// config is what the plugin reads as platypus_config.
func (l *loaded) config() []byte {
	if len(l.given) > 0 {
		return l.given
	}
	return l.entry.ConfigJSON
}

// secretValues are the secrets in the settings of a plugin. cut takes them out
// of what the plugin logs or fails with: help against a slip, not against a
// plugin that wants to pass them on.
type secretValues []string

// minSecretCut is the length from which a secret is cut: a shorter one would
// be found in words that have nothing to do with it.
const minSecretCut = 4

func secretsIn(m *pluginbundle.Manifest, config []byte) secretValues {
	if len(config) == 0 || len(m.Config.SecretFields) == 0 {
		return nil
	}
	var settings any
	if json.Unmarshal(config, &settings) != nil {
		return nil
	}
	var out secretValues
	for _, field := range m.Config.SecretFields {
		v, _ := pluginbundle.SettingAt(settings, field)
		s, _ := v.(string)
		if len(s) < minSecretCut {
			continue
		}
		out = append(out, s)
		// As in a line that quotes the settings.
		if quoted, err := json.Marshal(s); err == nil && string(quoted[1:len(quoted)-1]) != s {
			out = append(out, string(quoted[1:len(quoted)-1]))
		}
	}
	// The longer first: a shorter one may be a part of it.
	slices.SortFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

func (v secretValues) cut(s string) string {
	for _, secret := range v {
		s = strings.ReplaceAll(s, secret, "[secret]")
	}
	return s
}

// cutError is err without the secrets in its text. errors.Is still sees err.
func (v secretValues) cutError(err error) error {
	if err == nil {
		return nil
	}
	if msg := v.cut(err.Error()); msg != err.Error() {
		return &cutError{msg: msg, err: err}
	}
	return err
}

type cutError struct {
	msg string
	err error
}

func (e *cutError) Error() string { return e.msg }
func (e *cutError) Unwrap() error { return e.err }
