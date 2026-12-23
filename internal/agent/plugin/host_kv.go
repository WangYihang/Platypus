package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	extism "github.com/extism/go-sdk"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// host_kv_get / host_kv_put give plugins a tiny per-plugin scratch
// store on disk, scoped to <stateDir>/kv/<key>. Sufficient for caching
// last-seen state across invocations or keeping rolling counters; not
// a database. Backed by a plain file-per-key layout — atomic on rename,
// no compaction, no eviction. A plugin may keep maxKVKeys keys and
// maxKVBytes in all.
//
// Capability gate: CapKV. The validKVKey check is what keeps a
// malicious plugin from escaping the per-plugin namespace via
// "../../etc/passwd".

func (pctx *pluginCtx) hostKVGet(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapKV] {
		returnEnvelope(p, stack, denied("kv"))
		return
	}
	key, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_key: "+err.Error()))
		return
	}
	if !validKVKey(key) {
		returnEnvelope(p, stack, failed("invalid_key"))
		return
	}
	data, err := os.ReadFile(filepath.Join(pctx.stateDir, "kv", key))
	if errors.Is(err, os.ErrNotExist) {
		returnEnvelope(p, stack, okData(nil))
		return
	}
	if err != nil {
		returnEnvelope(p, stack, failed("read: "+err.Error()))
		return
	}
	returnEnvelope(p, stack, envelope{Ok: true, Data: rawJSONString(string(data))})
}

func (pctx *pluginCtx) hostKVPut(_ context.Context, p *extism.CurrentPlugin, stack []uint64) {
	if !pctx.granted[pluginbundle.CapKV] {
		returnEnvelope(p, stack, denied("kv"))
		return
	}
	key, err := readStringArg(p, stack[0])
	if err != nil {
		returnEnvelope(p, stack, failed("read_key: "+err.Error()))
		return
	}
	val, err := readStringArg(p, stack[1])
	if err != nil {
		returnEnvelope(p, stack, failed("read_val: "+err.Error()))
		return
	}
	if !validKVKey(key) {
		returnEnvelope(p, stack, failed("invalid_key"))
		return
	}
	if int64(len(val)) > pctx.maxKVValueSize {
		returnEnvelope(p, stack, failed(fmt.Sprintf("value_too_large: max=%d", pctx.maxKVValueSize)))
		return
	}
	dir := filepath.Join(pctx.stateDir, "kv")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		returnEnvelope(p, stack, failed("mkdir: "+err.Error()))
		return
	}
	kvMu.Lock()
	defer kvMu.Unlock()
	if err := kvRoom(dir, key, int64(len(val)), maxKVKeys, maxKVBytes); err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	if err := writeKVFile(dir, key, val); err != nil {
		returnEnvelope(p, stack, failed(err.Error()))
		return
	}
	returnEnvelope(p, stack, envelope{Ok: true})
}

const (
	maxKVKeys  = 1024
	maxKVBytes = 64 << 20
)

// kvMu makes counting and writing one step: calls of a plugin run at
// once. Puts are rare and small, so all plugins share it.
var kvMu sync.Mutex

// kvRoom says why a value of size bytes for key does not fit in dir
// anymore. A plugin that is over a limit may still replace a value by
// one that is not larger.
func kvRoom(dir, key string, size int64, maxKeys int, maxBytes int64) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read_dir: %w", err)
	}
	keys, total, old := 0, int64(0), int64(-1)
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil {
			continue
		}
		total += fi.Size()
		if strings.HasPrefix(e.Name(), ".") {
			continue // a write under way, or one that a crash left
		}
		keys++
		if e.Name() == key {
			old = fi.Size()
		}
	}
	switch {
	case size <= old:
		return nil
	case old < 0 && keys >= maxKeys:
		return fmt.Errorf("store_full: max %d keys", maxKeys)
	case total-max(old, 0)+size > maxBytes:
		return fmt.Errorf("store_full: max %d bytes in all", maxBytes)
	}
	return nil
}

// writeKVFile replaces dir/key with val atomically. The temp file
// name is unique per write: a plugin's pooled instances can put the
// same key at once, and a shared "<key>.tmp" would let one write
// rename the other's half-written file. Temp names start with "." so
// they can never collide with a valid key.
func writeKVFile(dir, key, val string) error {
	f, err := os.CreateTemp(dir, "."+key+".*.tmp")
	if err != nil {
		return fmt.Errorf("write: %w", err)
	}
	tmp := f.Name()
	_, err = f.WriteString(val)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, key)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename: %w", err)
	}
	return nil
}

// validKVKey rejects any key that would escape the per-plugin state
// dir or break the simple file-per-key storage. Allowed: 1-128 chars
// of [A-Za-z0-9_.-]; rejected: empty, traversal (".." / "/" / leading
// "."), too long.
func validKVKey(k string) bool {
	if k == "" || len(k) > 128 || k == "." || k == ".." || strings.HasPrefix(k, ".") {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}
