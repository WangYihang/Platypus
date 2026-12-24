package containers

import (
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func running(set func(*storage.Container)) *storage.Container {
	c := &storage.Container{Runtime: "docker", ID: strings.Repeat("a", 64), Name: "web", State: "running", Command: "hunter2"}
	set(c)
	return c
}

func bind(source string, writable bool) func(*storage.Container) {
	return func(c *storage.Container) {
		c.Mounts = []storage.ContainerMount{{Kind: "bind", Source: source, Destination: "/x", Writable: writable}}
	}
}

func caps(names ...string) func(*storage.Container) {
	return func(c *storage.Container) { c.CapAdd = names }
}

func TestRules(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(*storage.Container)
		want []string
	}{
		"nothing": {func(c *storage.Container) {
			c.CapAdd, c.Security = []string{"CHOWN"}, []string{"seccomp=none", "seccomp=custom", "no-new-privileges"}
		}, nil},
		// Capabilities, devices and confinement are what privileged means.
		"privileged": {func(c *storage.Container) {
			c.Privileged, c.CapAdd, c.Devices, c.Security = true, []string{"ALL"}, []string{"/dev/sda"}, []string{"label=disable"}
		}, []string{"privileged high"}},
		"namespaces":         {func(c *storage.Container) { c.HostNamespaces = []string{"network", "pid", "ipc", "uts"} }, []string{"host_network medium", "host_pid medium", "host_ipc low"}},
		"the worst counts":   {caps("SYS_PTRACE", "SYS_ADMIN", "NET_ADMIN"), []string{"dangerous_capability high", "net_admin low"}},
		"confinement":        {func(c *storage.Container) { c.Security = []string{"apparmor=unconfined", "seccomp=unconfined"} }, []string{"confinement_off medium"}},
		"disk":               {func(c *storage.Container) { c.Devices = []string{"/dev/nvme0n1"} }, []string{"host_device medium"}},
		"another device":     {func(c *storage.Container) { c.Devices = []string{"/dev/net/tun"} }, []string{"host_device low"}},
		"socket":             {bind("/var/run/docker.sock", true), []string{"runtime_socket high"}},
		"socket, read-only":  {bind("/run/containerd/containerd.sock", false), []string{"runtime_socket high"}},
		"socket's directory": {bind("/var/run/", false), []string{"runtime_socket high"}},
		"another socket":     {bind("/run/dbus/system_bus_socket", true), nil},
		"root":               {bind("/", true), []string{"sensitive_mount high"}},
		"root, read-only":    {bind("/", false), []string{"sensitive_mount medium"}},
		"etc":                {bind("/etc/../etc/", true), []string{"sensitive_mount high"}},
		"below etc":          {bind("/etc/nginx", true), []string{"sensitive_mount medium"}},
		"read below etc":     {bind("/etc/nginx", false), nil},
		"etcetera":           {bind("/etcetera", true), nil},
		"shadow":             {bind("/etc/shadow", false), []string{"sensitive_mount medium"}},
		"time":               {bind("/etc/localtime", true), nil},
		"data":               {bind("/srv/data", true), nil},
		"volume": {func(c *storage.Container) {
			c.Mounts = []storage.ContainerMount{{Kind: "volume", Source: "etc", Writable: true}}
		}, nil},
		"stopped": {func(c *storage.Container) {
			c.State, c.Privileged, c.HostNamespaces = "exited", true, []string{"ipc"}
		}, []string{"privileged medium", "host_ipc info"}},
	} {
		ct := running(c.set)
		found := Evaluate(nil, []*storage.Container{ct})
		var got []string
		for _, f := range ct.Flags {
			got = append(got, f.Flag+" "+f.Severity)
		}
		if !slices.Equal(got, c.want) || len(found) != len(c.want) {
			t.Errorf("%s: %v, %d findings; want %v", name, got, len(found), c.want)
		}
		for _, f := range found {
			if !strings.HasPrefix(f.Evidence, "docker web: ") || strings.Contains(f.Evidence, "hunter2") {
				t.Errorf("%s: evidence %q", name, f.Evidence)
			}
		}
	}
	found := Evaluate([]Runtime{{Runtime: "docker", OpenAPI: []string{"http://0.0.0.0:2375"}}}, nil)
	if len(found) != 1 || found[0].Severity != "critical" || found[0].Evidence != "docker listens on http://0.0.0.0:2375" {
		t.Errorf("open API: %+v", found)
	}
}

// Each rule can be found, and says something.
func TestRules_Complete(t *testing.T) {
	for _, r := range ruleset.Rules {
		if r.Title == "" || r.Description == "" || r.Remediation == "" || strings.HasSuffix(r.Title, ".") {
			t.Errorf("%s: %+v", r.ID, r)
		}
	}
	if len(Flags()) != len(ruleset.Rules)-1 || slices.Contains(Flags(), "docker_api_without_tls") {
		t.Errorf("flags = %v", Flags())
	}
}

func TestSortAndUse(t *testing.T) {
	list := []*storage.Container{
		{Name: "a", State: "exited", Runtime: "docker", ContainerDetails: storage.ContainerDetails{ImageID: "1"}},
		{Name: "c", State: "running", Runtime: "docker", ContainerDetails: storage.ContainerDetails{ImageID: "1"}},
		{Name: "b", State: "paused", Runtime: "cri", ContainerDetails: storage.ContainerDetails{ImageID: "x@sha256:9"}},
	}
	images := []*storage.ContainerImage{
		{ID: "2", Runtime: "docker"}, {ID: "3", Runtime: "cri", Tags: []string{"z:1"}, Digests: []string{"x@sha256:9"}}, {ID: "1", Runtime: "docker", Tags: []string{"a:1"}},
	}
	Sort(list, images)
	CountUse(list, images)
	if list[0].Name != "b" || list[1].Name != "c" || list[2].Name != "a" {
		t.Errorf("containers: %s %s %s", list[0].Name, list[1].Name, list[2].Name)
	}
	for i, want := range []struct {
		id   string
		uses int
	}{{"1", 2}, {"3", 1}, {"2", 0}} {
		if images[i].ID != want.id || images[i].Containers != want.uses {
			t.Errorf("image %d = %+v", i, images[i])
		}
	}
}
