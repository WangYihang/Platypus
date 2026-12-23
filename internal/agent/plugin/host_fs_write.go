package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// host_fs_write / mkdir / chmod / rename / delete give plugins
// destructive filesystem access bounded to
// manifest.capabilities.fs.write.paths. Same enforcement model as
// fs.read: capability gate (CapFSWrite) + per-path allowlist + eager
// symlink resolution before the prefix check.
//
// Capability gate: CapFSWrite. The granted set comes from the
// operator-confirmed install or the system-bundle's full grant.
//
// Wire conventions follow host_fs.go: each call takes a single JSON
// request, returns a JSON envelope. The Rust side speaks to all of
// these via #[host_fn("platypus")].

// fsWriteRequest is the JSON shape for write-class operations that
// only need a single target path: mkdir, chmod, delete. Rename
// has its own two-path shape below.
type fsWriteRequest struct {
	Path      string `json:"path"`
	Mode      uint32 `json:"mode,omitempty"`      // mkdir / chmod
	MakeDirs  bool   `json:"mkdirs,omitempty"`    // mkdir: also create missing parents
	Recursive bool   `json:"recursive,omitempty"` // delete: rmtree
	Data      string `json:"data,omitempty"`      // write: file contents (string for JSON; treat as bytes)
}

type fsRenameRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (pctx *pluginCtx) hostFSWrite(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	pctx.runFSWriteCall(p, stack, "write", func(req fsWriteRequest, target string) envelope {
		f, err := createFileChecked(target, true, 0o600, pctx.fsWriteAllowed)
		if err != nil {
			return failed("write: " + err.Error())
		}
		_, err = f.Write([]byte(req.Data))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return failed("write: " + err.Error())
		}
		return envelope{Ok: true}
	})
}

// fsWriteRangeRequest is the JSON shape for streaming-style writers
// that build a destination file from a sequence of byte slices. The
// runtime is stateless: each call opens, seeks, writes, closes.
type fsWriteRangeRequest struct {
	Path     string `json:"path"`
	Offset   int64  `json:"offset"`
	Data     string `json:"data"` // base64-encoded bytes
	Mode     uint32 `json:"mode,omitempty"`
	MakeDirs bool   `json:"mkdirs,omitempty"`
	// Truncate=true creates/truncates the file at offset=0; subsequent
	// chunks (offset>0) leave the existing tail alone. The streaming
	// pattern is "first call: truncate=true offset=0; subsequent
	// calls: truncate=false offset=running".
	Truncate bool `json:"truncate,omitempty"`
}

// hostFSWriteRange writes one chunk of bytes at a specific offset of
// a destination file. Stateless on the host: each call opens (creating
// and optionally truncating), seeks, writes, closes.
// Per-call overhead is a few syscalls — fine for the 256-KiB-chunk
// pattern these plugins use, and avoids per-plugin file-handle state.
func (pctx *pluginCtx) hostFSWriteRange(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSWrite] {
		returnEnvelope(p, stack, denied("fs.write"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_arg: "+err.Error()))
		return
	}
	var req fsWriteRangeRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("parse_request: "+err.Error()))
		return
	}
	clean, err := pctx.checkFSWritePath(req.Path)
	if err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	if req.MakeDirs {
		// 0o750, not 0o755: the agent usually runs as root, and a
		// directory it creates on a plugin's behalf has no reason to be
		// traversable by every local user. Files inside still get the
		// mode the plugin asked for.
		if err := mkdirChecked(filepath.Dir(clean), 0o750, true, pctx.fsWriteAllowed); err != nil {
			returnEnvelope(p, stack, failed("mkdirs: "+err.Error()))
			return
		}
	}
	mode := os.FileMode(req.Mode) & os.ModePerm
	if mode == 0 {
		mode = 0o644
	}
	f, err := createFileChecked(clean, req.Truncate, mode, pctx.fsWriteAllowed)
	if err != nil {
		returnEnvelope(p, stack, failed("open: "+err.Error()))
		return
	}
	defer f.Close()
	if err := pctx.seekForWrite(f, req.Offset); err != nil {
		returnEnvelope(p, stack, failed("seek: "+err.Error()))
		return
	}
	body, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		returnEnvelope(p, stack, failed("base64: "+err.Error()))
		return
	}
	if _, err := f.Write(body); err != nil {
		returnEnvelope(p, stack, failed("write: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, envelope{Ok: true})
}

// seekForWrite goes to offset, or to the end of f in a stream that appends
// (the plugin, which counts from 0, cannot learn the file's size).
func (pctx *pluginCtx) seekForWrite(f *os.File, offset int64) error {
	whence := io.SeekStart
	if s := pctx.activeStream(); s != nil && s.appendMode {
		offset, whence = 0, io.SeekEnd
	}
	_, err := f.Seek(offset, whence)
	return err
}

func (pctx *pluginCtx) hostFSMkdir(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	pctx.runFSWriteCall(p, stack, "mkdir", pctx.fsMkdir)
}

func (pctx *pluginCtx) fsMkdir(req fsWriteRequest, target string) envelope {
	mode := req.perm()
	if mode == 0 {
		mode = 0o755
	}
	if err := mkdirChecked(target, mode, req.MakeDirs, pctx.fsWriteAllowed); err != nil {
		return failed("mkdir: " + err.Error())
	}
	return envelope{Ok: true}
}

func (pctx *pluginCtx) hostFSChmod(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	pctx.runFSWriteCall(p, stack, "chmod", pctx.fsChmod)
}

func (pctx *pluginCtx) fsChmod(req fsWriteRequest, target string) envelope {
	if err := chmodChecked(target, req.perm(), pctx.fsWriteAllowed); err != nil {
		return failed("chmod: " + err.Error())
	}
	return envelope{Ok: true}
}

// perm is the mode a plugin asked for. Only permission bits count, as in
// the file API of the server.
func (r *fsWriteRequest) perm() os.FileMode { return os.FileMode(r.Mode) & os.ModePerm }

func (pctx *pluginCtx) hostFSDelete(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	pctx.runFSWriteCall(p, stack, "delete", func(req fsWriteRequest, target string) envelope {
		if err := removeChecked(target, req.Recursive, pctx.fsWriteAllowed); err != nil {
			return failed("delete: " + err.Error())
		}
		return envelope{Ok: true}
	})
}

// hostFSRename is its own beast because both `from` and `to` must be
// inside the allowlist. Fail fast if either ends up outside; renaming
// `/etc/foo` → `/tmp/bar` is a way to exfiltrate a file out of the
// allowlist's reach if we only checked one side.
func (pctx *pluginCtx) hostFSRename(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapFSWrite] {
		returnEnvelope(p, stack, denied("fs.write"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_request: "+err.Error()))
		return
	}
	var req fsRenameRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	from, err := pctx.checkFSWritePath(req.From)
	if err != nil {
		returnEnvelope(p, stack, failed("from: "+err.Error()))
		return
	}
	to, err := pctx.checkFSWritePath(req.To)
	if err != nil {
		returnEnvelope(p, stack, failed("to: "+err.Error()))
		return
	}
	if err := renameChecked(from, to, pctx.fsWriteAllowed); err != nil {
		returnEnvelope(p, stack, failed("rename: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, envelope{Ok: true})
}

// runFSWriteCall is the boilerplate-saver for the three single-path
// write ops: capability check → request decode → path allowlist
// check → run the operation. Centralised so each per-op function
// stays focused on the actual filesystem call.
func (pctx *pluginCtx) runFSWriteCall(p *extism.CurrentPlugin, stack []uint64, op string,
	apply func(req fsWriteRequest, resolvedPath string) envelope) {
	if !pctx.granted[pluginbundle.CapFSWrite] {
		returnEnvelope(p, stack, denied("fs.write"))
		return
	}
	raw, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_request: "+err.Error()))
		return
	}
	var req fsWriteRequest
	if err := json.Unmarshal([]byte(raw), &req); err != nil {
		returnEnvelope(p, stack, failed("decode_request: "+err.Error()))
		return
	}
	target, err := pctx.checkFSWritePath(req.Path)
	if err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	returnEnvelope(p, stack, apply(req, target))
	_ = op // reserved for per-op audit logging when we wire it
	_ = fmt.Sprintf
}

// checkFSWritePath mirrors checkFSReadPath but against the fs.write
// allowlist. Resolves symlinks eagerly so a symlink under an allowed
// dir pointing outside it cannot be used as a write portal. For
// not-yet-existing targets (mkdir, write to a new file), the deepest
// existing ancestor is what we resolve — the new entries inherit its
// allowlist position. A final component that is a link which does not
// resolve stays unresolved: it can be deleted or renamed as a link, but
// the *Checked functions refuse to write or chmod through it.
func (pctx *pluginCtx) checkFSWritePath(path string) (string, error) {
	if pctx.manifest.Capabilities.FSWrite == nil {
		return "", errors.New("capability_denied: fs.write (no manifest spec)")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("path_not_absolute")
	}
	resolved, err := resolveForCreate(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	if pctx.fsWriteAllowed(resolved) {
		return resolved, nil
	}
	return "", errors.New("capability_denied: path_not_in_allowlist")
}

// fsWriteAllowed reports whether an already-resolved absolute path is
// covered by the manifest's fs.write allowlist.
func (pctx *pluginCtx) fsWriteAllowed(resolved string) bool {
	for _, allowed := range pctx.manifest.Capabilities.FSWrite.Paths {
		if pctx.fsWriteAllowedEntry(resolved, allowed) {
			return true
		}
	}
	return false
}

// fsWriteAllowedEntry matches one allowlist entry. A leading "~" is
// expanded against the resolved agent home. Only the home prefix is
// resolved through symlinks; the tail below home is re-attached
// un-followed so a symlink at ~/.platypus pointing outside home
// cannot turn the allowlist into its target. Literal entries resolve
// every existing ancestor (including a not-yet-created allowed dir
// below a symlinked home or /var) with resolveForCreate.
func (pctx *pluginCtx) fsWriteAllowedEntry(resolved, allowed string) bool {
	if pluginbundle.IsHomeRelativePath(allowed) || allowed == "~" {
		home, err := pluginHomeDir()
		if err != nil {
			return false
		}
		resolvedHome := filepath.Clean(home)
		if rh, err := resolveForCreate(resolvedHome); err == nil {
			resolvedHome = rh
		}
		return matchEntry(resolvedHome, func(home string) bool {
			if allowed == "~" {
				return pathHasPrefix(resolved, home)
			}
			rest := filepath.FromSlash(allowed[2:])
			return pathHasPrefix(resolved, filepath.Clean(filepath.Join(home, rest)))
		})
	}
	allowedClean, err := resolveForCreate(filepath.Clean(allowed))
	if err != nil {
		allowedClean = filepath.Clean(allowed)
	}
	return matchEntry(allowedClean, func(entry string) bool { return pathHasPrefix(resolved, entry) })
}
