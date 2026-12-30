package lookonly

import (
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// TestStreamVerdict_Exhaustive fails if the server gains a StreamType that
// nobody classified here: the design says a request not on the list is
// refused, also one a later version adds, so every type must be a deliberate
// entry rather than fall through by accident.
func TestStreamVerdict_Exhaustive(t *testing.T) {
	for num, name := range v2pb.StreamType_name {
		if _, ok := streamVerdicts[v2pb.StreamType(num)]; !ok {
			t.Errorf("StreamType %s (%d) is not classified in streamVerdicts; "+
				"add it as Allow, Refuse or Inspect per docs/design/look-only.md", name, num)
		}
	}
	// And nothing classified that is not a real type (guards a typo).
	for st := range streamVerdicts {
		if _, ok := v2pb.StreamType_name[int32(st)]; !ok {
			t.Errorf("streamVerdicts has %d, which is not a StreamType", st)
		}
	}
}

func TestStreamVerdict_KeyRows(t *testing.T) {
	cases := []struct {
		t    v2pb.StreamType
		want Verdict
	}{
		{v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN, Refuse},
		{v2pb.StreamType_STREAM_TYPE_SSH, Refuse},
		{v2pb.StreamType_STREAM_TYPE_AS_USER, Refuse},
		{v2pb.StreamType_STREAM_TYPE_FILE_WRITE, Refuse},
		{v2pb.StreamType_STREAM_TYPE_FILE_READ, Refuse},
		{v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, Refuse},
		{v2pb.StreamType_STREAM_TYPE_TCP_CONNECT, Refuse},
		{v2pb.StreamType_STREAM_TYPE_RELAY_HOSTS, Refuse},
		{v2pb.StreamType_STREAM_TYPE_DIRECT, Refuse},
		{v2pb.StreamType_STREAM_TYPE_DROP_PLACE, Refuse},
		{v2pb.StreamType_STREAM_TYPE_AGENT_END, Refuse},
		{v2pb.StreamType_STREAM_TYPE_PLUGIN_STREAM, Refuse},
		{v2pb.StreamType_STREAM_TYPE_RPC, Inspect},
		{v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, Inspect},
		{v2pb.StreamType_STREAM_TYPE_DISK_SPACE, Allow},
		{v2pb.StreamType_STREAM_TYPE_AGENT_UPGRADE, Allow},
		{v2pb.StreamType_STREAM_TYPE_LINK_DRAIN, Allow},
		{v2pb.StreamType_STREAM_TYPE_LINK_ARRIVALS, Allow},
		{v2pb.StreamType_STREAM_TYPE_SERVER_ADDRESSES, Allow},
		{v2pb.StreamType_STREAM_TYPE_HOST_METRICS, Allow},
		{v2pb.StreamType_STREAM_TYPE_LOG_FORWARD, Allow},
		{v2pb.StreamType_STREAM_TYPE_CERT_RENEW, Allow},
	}
	for _, c := range cases {
		if got := StreamVerdict(c.t); got != c.want {
			t.Errorf("StreamVerdict(%s) = %v, want %v", c.t, got, c.want)
		}
	}
}

func TestStreamVerdict_UnknownRefuses(t *testing.T) {
	if got := StreamVerdict(v2pb.StreamType(9999)); got != Refuse {
		t.Fatalf("an unknown StreamType must Refuse, got %v", got)
	}
}

func TestRPCMethodVerdict(t *testing.T) {
	allow := []string{"list_dir", "stat", "sys_info", "process_list", "security_scan", "list_security_checks", "list_config_auditors", "neighbours"}
	// config_audit leaks fragments of the secrets it finds (its match field).
	refuse := []string{"exec", "delete", "rename", "mkdir", "chmod", "connect_check", "config_audit"}
	for _, m := range allow {
		if v, known := RPCMethodVerdict(m); !known || v != Allow {
			t.Errorf("RPCMethodVerdict(%q) = (%v, known=%v), want (Allow, true)", m, v, known)
		}
	}
	for _, m := range refuse {
		if v, known := RPCMethodVerdict(m); !known || v != Refuse {
			t.Errorf("RPCMethodVerdict(%q) = (%v, known=%v), want (Refuse, true)", m, v, known)
		}
	}
	if v, known := RPCMethodVerdict("plugin_call"); !known || v != Inspect {
		t.Errorf("RPCMethodVerdict(plugin_call) = (%v, known=%v), want (Inspect, true)", v, known)
	}
	if v, known := RPCMethodVerdict("a_method_added_later"); known || v != Refuse {
		t.Errorf("an unknown RPC method must Refuse and be unknown, got (%v, known=%v)", v, known)
	}
}

func TestPluginCallAllowed_KeyRows(t *testing.T) {
	allow := [][2]string{
		{"com.platypus.sys-info", "sys_info"},
		{"com.platypus.sys-procs-linux", "process_list"},
		{"com.platypus.sys-systemd-linux", "list_units"},
		{"com.platypus.sys-files-read", "list_dir"},
		{"com.platypus.sys-files-read", "stat"},
		{"com.platypus.sys-journald-linux", "query"},
		{"com.platypus.sys-ssh-audit-linux", "collect_ssh_keys"},
		{"com.platypus.sys-credential-files-linux", "collect_credential_files"},
		{"com.platypus.sys-config-audit", "list_config_auditors"},
		{"com.platypus.sys-mounts-darwin", "list_mounts"},
	}
	refuse := [][2]string{
		{"com.platypus.sys-process", "exec"},
		{"com.platypus.sys-files-write", "delete"},
		{"com.platypus.sys-files-read", "file_contents"},
		{"com.platypus.sys-files-read", "read"},
		{"com.platypus.sys-files-read", "hash_files"},
		{"com.platypus.sys-env-linux", "collect_env"},
		{"com.platypus.sys-command-history-linux", "collect_history"},
		{"com.platypus.sys-file-caps-linux", "list_file_caps"},
		{"com.platypus.sys-systemd-linux", "unit_action"},
		// show_unit runs `systemctl show`, whose Environment= carries secrets.
		{"com.platypus.sys-systemd-linux", "show_unit"},
		// config_audit's match field returns fragments of the secrets it finds.
		{"com.platypus.sys-config-audit", "config_audit"},
		// list_mounts returns fstab options verbatim (CIFS/SMB password=).
		{"com.platypus.sys-mounts-linux", "list_mounts"},
		{"com.platypus.sys-home-proof", "write_proof"},
		{"com.platypus.sys-cron-reboot-linux", "install_reboot"},
		// A plugin of somebody else is refused whole.
		{"com.example.whatever", "anything"},
	}
	for _, c := range allow {
		if !PluginCallAllowed(c[0], c[1]) {
			t.Errorf("PluginCallAllowed(%q, %q) = false, want true", c[0], c[1])
		}
	}
	for _, c := range refuse {
		if PluginCallAllowed(c[0], c[1]) {
			t.Errorf("PluginCallAllowed(%q, %q) = true, want false", c[0], c[1])
		}
	}
}

func TestPluginAllowed(t *testing.T) {
	if !PluginAllowed("com.platypus.sys-info") {
		t.Error("sys-info must be an installable, callable plugin under look-only")
	}
	// sys-process has only exec, which is refused, so no method is allowed and
	// the plugin is not one to install.
	if PluginAllowed("com.platypus.sys-process") {
		t.Error("sys-process has no allowed method; it must not be installable under look-only")
	}
	if PluginAllowed("com.example.whatever") {
		t.Error("a third-party plugin must not be installable under look-only")
	}
}

func TestMgmtVerdict(t *testing.T) {
	cases := map[string]Verdict{
		"install":   Inspect,
		"list":      Allow,
		"get_logs":  Allow,
		"uninstall": Refuse,
		"enable":    Refuse,
		"configure": Refuse,
		"something": Refuse,
	}
	for op, want := range cases {
		if got := MgmtVerdict(op); got != want {
			t.Errorf("MgmtVerdict(%q) = %v, want %v", op, got, want)
		}
	}
}

func TestRefuseMessage_NamesLiftingCommand(t *testing.T) {
	msg := RefuseMessage()
	if want := "look-only off"; !contains(msg, want) {
		t.Errorf("RefuseMessage should name the lifting command %q: %q", want, msg)
	}
	if !contains(msg, RefuseCode) {
		t.Errorf("RefuseMessage should carry the code %q: %q", RefuseCode, msg)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
