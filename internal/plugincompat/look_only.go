package plugincompat

// lookOnlyRefused are the plugins of Platypus of which a host that is set to
// look only takes no method (#710). The agent decides that itself, in
// internal/agent/lookonly, whose tests compare the two; this spares sending
// them.
var lookOnlyRefused = toSet([]string{
	"com.platypus.sys-command-history-darwin",
	"com.platypus.sys-command-history-linux",
	"com.platypus.sys-command-history-windows",
	"com.platypus.sys-cron-reboot-linux",
	"com.platypus.sys-env-darwin",
	"com.platypus.sys-env-linux",
	"com.platypus.sys-env-windows",
	"com.platypus.sys-file-caps-linux",
	"com.platypus.sys-files-write",
	"com.platypus.sys-home-proof",
	"com.platypus.sys-mounts-linux",
	"com.platypus.sys-process",
})

// RefusesPlugin reports whether the agent would install the plugin of Platypus
// for nothing, as its host is set to look only.
func (s Support) RefusesPlugin(id string) bool {
	return s.HasFeature(FeatureLookOnly) && lookOnlyRefused[id]
}
