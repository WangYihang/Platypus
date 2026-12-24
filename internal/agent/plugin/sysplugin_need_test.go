package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
)

// functionsOf lists the host functions each capability opens.
var functionsOf = map[pluginbundle.CapabilityID][]string{
	pluginbundle.CapKV:        {"host_kv_get", "host_kv_put"},
	pluginbundle.CapSysInfo:   {"host_uname", "host_home_dir"},
	pluginbundle.CapExec:      {"host_exec"},
	pluginbundle.CapCommands:  {"host_command"},
	pluginbundle.CapFSRead:    {"host_fs_read", "host_fs_read_range", "host_fs_listdir", "host_fs_listdir_page", "host_fs_stat", "host_fs_readlink"},
	pluginbundle.CapFSWrite:   {"host_fs_write", "host_fs_write_range", "host_fs_mkdir", "host_fs_chmod", "host_fs_delete", "host_fs_rename"},
	pluginbundle.CapNetHTTP:   {"host_http"},
	pluginbundle.CapProcess:   {"host_process_spawn", "host_process_relay", "host_process_kill"},
	pluginbundle.CapNetDial:   {"host_net_dial", "host_net_relay", "host_net_close"},
	pluginbundle.CapNetListen: {"host_net_listen", "host_net_accept", "host_net_close"},
}

// A built-in plugin asks for no capability whose functions it does not
// import.
func TestSystemPluginsAskForWhatTheyUse(t *testing.T) {
	wasms, err := filepath.Glob("../../server/sysplugins/embedded/system-plugins/*/*/*.wasm")
	if err != nil || len(wasms) == 0 {
		t.Skip("system plugins are not staged")
	}
	for _, path := range wasms {
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "plugin.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		m, err := pluginbundle.ParseManifest(raw)
		if err != nil {
			t.Fatal(err)
		}
		wasm, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		imports, err := plugincompat.ParseImports(wasm)
		if err != nil {
			t.Fatal(err)
		}
		used := map[string]bool{}
		for _, i := range imports {
			used[i.Name] = true
		}
		for _, c := range m.DeclaredCapabilities() {
			if c == pluginbundle.CapLog { // every plugin has it
				continue
			}
			fns, known := functionsOf[c]
			if !known {
				t.Errorf("%s: no functions listed for %s", m.ID, c)
			}
			uses := false
			for _, f := range fns {
				uses = uses || used[f]
			}
			if !uses {
				t.Errorf("%s asks for %s and uses none of its functions", m.ID, c)
			}
		}
	}
}
