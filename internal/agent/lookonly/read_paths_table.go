package lookonly

// This table was seeded from the readers' embedded manifests as they shipped
// and then hardened (see read_paths.go for the design and the hardening rules).
// It is the agent's own bound now, independent of the manifests: editing it
// changes what look-only readers may touch. The lists are a subset of each
// reader's manifest fs.read — under look-only a reader reads less, never more.

var lookOnlyReadPaths = map[string]map[string]readRule{
	"com.platypus.sys-autostart-linux": {
		"collect_autostart": both("/etc/passwd", "/hom?", "/home/*", "/roo?", "/etc/crontab", "/etc/anacrontab", "/etc/cron.*/**", "/var/spool/cron", "/var/spool/at", "/etc/systemd/system", "/etc/systemd/user", "/run/systemd/system", "/run/systemd/user", "/run/systemd/generator", "/run/systemd/generator.early", "/run/systemd/generator.late", "/usr/local/lib/systemd", "/usr/lib/systemd", "/lib/systemd", "/**/.config/systemd/user/**", "/**/.local/share/systemd/user/**", "/etc/rc.local", "/etc/rc.d", "/etc/rc?.d/**", "/etc/init.d", "/etc/runlevels", "/etc/ld.so.preload", "/etc/profile", "/etc/profile.d", "/etc/bash.bashrc", "/etc/bashrc", "/etc/bash.bash_logout", "/etc/zshenv", "/etc/zprofile", "/etc/zshrc", "/etc/zlogin", "/etc/zsh", "/**/.profile", "/**/.bash_profile", "/**/.bash_login", "/**/.bashrc", "/**/.bash_aliases", "/**/.bash_logout", "/**/.zshenv", "/**/.zprofile", "/**/.zshrc", "/**/.zlogin", "/**/.zlogout", "/**/.xprofile", "/**/.xsession", "/**/.xsessionrc", "/**/.xinitrc", "/etc/ssh/sshrc", "/**/.ssh/rc", "/etc/xdg/autostart", "/**/.config/autostart/**", "/etc/sudoers", "/etc/sudoers.d"),
	},
	"com.platypus.sys-containers-linux": {
		"collect_containers": split(
			[]string{"/proc", "/run/docker.pid", "/var/snap/docker/*/run/docker.pid", "/proc/*/comm", "/etc/crictl.yaml", "/run/cri-dockerd.sock"},
			[]string{"/run/docker.pid", "/var/snap/docker/*/run/docker.pid", "/proc/*/comm", "/etc/crictl.yaml", "/run/cri-dockerd.sock"},
		),
	},
	"com.platypus.sys-credential-files-linux": {
		"collect_credential_files": split(
			[]string{"/etc/passwd", "/hom?", "/home/*", "/roo?", "/sr?", "/op?", "/var/ww?", "/**/.aws", "/**/.aws/credentials", "/**/.azure", "/**/.azure/accessTokens.json", "/**/.azure/msal_token_cache.json", "/**/.azure/service_principal_entries.json", "/**/.config", "/**/.config/gcloud", "/**/.config/gcloud/application_default_credentials.json", "/**/.config/gcloud/credentials.db", "/**/.config/gcloud/access_tokens.db", "/**/.aliyun", "/**/.aliyun/config.json", "/**/.config/doctl", "/**/.config/doctl/config.yaml", "/**/.s3cfg", "/**/.config/rclone", "/**/.config/rclone/rclone.conf", "/**/.boto", "/**/.kube", "/**/.kube/config", "/**/.vault-token", "/**/.terraform.d", "/**/.terraform.d/credentials.tfrc.json", "/**/.terraformrc", "/**/.config/containers", "/**/.config/containers/auth.json", "/**/.pypirc", "/**/.cargo", "/**/.cargo/credentials", "/**/.cargo/credentials.toml", "/**/.gem", "/**/.gem/credentials", "/**/.composer", "/**/.composer/auth.json", "/**/.config/composer", "/**/.config/composer/auth.json", "/**/.docker", "/**/.docker/config.json", "/**/.npmrc", "/**/.m2", "/**/.m2/settings.xml", "/**/.gradle", "/**/.gradle/gradle.properties", "/**/.git-credentials", "/**/.config/git", "/**/.config/git/credentials", "/**/.netrc", "/**/.config/gh", "/**/.config/gh/hosts.yml", "/**/.config/glab-cli", "/**/.config/glab-cli/config.yml", "/**/.pgpass", "/**/.mylogin.cnf", "/**/.my.cnf", "/**/.gnupg", "/**/.gnupg/private-keys-v1.d", "/**/.gnupg/private-keys-v1.d/*.key", "/**/.gnupg/secring.gpg", "/**/.msmtprc", "/**/.env", "/**/.env.local", "/**/.env.prod", "/**/.env.production", "/**/.env.staging", "/**/.env.dev", "/**/.env.development", "/**/.env.test", "/etc/kubernete?", "/etc/kubernetes/*.conf", "/etc/kubernetes/pk?", "/etc/kubernetes/pki/*.key", "/etc/kubernetes/pki/etc?", "/etc/kubernetes/pki/etcd/*.key", "/etc/ranche?", "/etc/rancher/k3?", "/etc/rancher/k3s/k3s.yaml", "/var/lib/kubele?", "/var/lib/kubelet/config.json", "/etc/mysq?", "/etc/mysql/debian.cnf", "/etc/postfi?", "/etc/postfix/sasl_passwd", "/etc/postfix/sasl_passwd.db", "/etc/exim?", "/etc/exim4/passwd.client", "/etc/ss?", "/etc/ssl/privat?", "/etc/ssl/private/*", "/etc/pk?", "/etc/pki/tl?", "/etc/pki/tls/privat?", "/etc/pki/tls/private/*", "/etc/letsencryp?", "/etc/letsencrypt/archiv?", "/etc/letsencrypt/archive/*", "/etc/letsencrypt/archive/*/privkey*.pem", "/etc/wireguar?", "/etc/wireguard/*.conf", "/etc/openvp?", "/etc/openvpn/*.key", "/etc/openvpn/clien?", "/etc/openvpn/client/*.key", "/etc/openvpn/serve?", "/etc/openvpn/server/*.key", "/etc/krb5.keytab", "/etc/NetworkManage?", "/etc/NetworkManager/system-connection?", "/etc/NetworkManager/system-connections/*", "/etc/ipsec.secrets", "/etc/pp?", "/etc/ppp/chap-secrets", "/etc/ppp/pap-secrets"},
			[]string{"/etc/passwd"},
		),
	},
	"com.platypus.sys-cron-linux": {
		"list_cron_jobs": both("/etc", "/var/spool/cron"),
	},
	"com.platypus.sys-databases-linux": {
		"report": split(
			[]string{"/proc", "/proc/*/comm", "/run/postgresq?"},
			[]string{"/proc/*/comm", "/run/postgresq?"},
		),
	},
	"com.platypus.sys-devtools-linux": {
		"collect_devtools": both("/etc/passwd", "/hom?", "/var/lib/dpkg/status", "/lib/apk/db/installed", "/usr/lib/apk/db/installed", "/var/lib/pacman/loca?", "/usr/local/sbi?", "/usr/local/sbin/*", "/usr/local/bi?", "/usr/local/bin/*", "/usr/sbi?", "/usr/sbin/*", "/usr/bi?", "/usr/bin/*", "/etc/alternatives/*", "/usr/li?", "/usr/local/go/VERSION", "/usr/lib/golang/VERSION", "/usr/lib/go/VERSION", "/usr/lib/go-*/VERSION", "/usr/share/go-*/VERSION", "/usr/lib/jv?", "/usr/lib/jvm/*", "/usr/lib/jvm/*/release", "/opt/jav?", "/opt/java/*", "/opt/java/*/release", "/usr/share/dotnet/sd?", "/usr/share/dotnet/shared/Microsoft.NETCore.Ap?", "/usr/lib/dotnet/sd?", "/usr/lib/dotnet/shared/Microsoft.NETCore.Ap?", "/usr/lib64/dotnet/sd?", "/usr/lib64/dotnet/shared/Microsoft.NETCore.Ap?", "/**/include/node/node_version.h", "/**/include/python3.*/patchlevel.h", "/**/.pyenv/versions", "/**/.pyenv/version", "/**/.rbenv/versions", "/**/.rbenv/version", "/**/.goenv/versions", "/**/.goenv/version", "/**/.nvm/versions/node", "/**/.nvm/alias/default", "/**/.local/share/fnm/node-versions", "/**/.local/share/fnm/aliases/default", "/**/.volta/tools/image/node", "/**/.volta/tools/user/platform.json", "/**/.rustup/toolchains", "/**/.rustup/settings.toml", "/**/.rustup/toolchains/*/lib/rustlib/multirust-channel-manifest.toml", "/**/.sdkman/candidates/java", "/**/.sdkman/candidates/java/current", "/**/.local/share/uv/python", "/**/.asdf/installs/*", "/**/.local/share/mise/installs/*", "/**/.dotnet/sdk", "/**/.dotnet/shared/Microsoft.NETCore.App", "/**/.tool-versions", "/opt/pyenv/version?", "/opt/rbenv/version?", "/opt/goenv/version?", "/opt/nvm/versions/nod?", "/opt/volta/tools/image/nod?", "/opt/rustup/toolchain?", "/opt/rustup/toolchains/*/lib/rustlib/multirust-channel-manifest.toml", "/opt/sdkman/candidates/jav?", "/opt/asdf/installs/*", "/usr/local/pyenv/version?", "/usr/local/rbenv/version?", "/usr/local/goenv/version?", "/usr/local/nvm/versions/nod?", "/usr/local/volta/tools/image/nod?", "/usr/local/rustup/toolchain?", "/usr/local/rustup/toolchains/*/lib/rustlib/multirust-channel-manifest.toml", "/usr/local/sdkman/candidates/jav?", "/usr/local/asdf/installs/*"),
	},
	"com.platypus.sys-files-read": {
		"list_dir": readRule{anyLook: true},
		"stat":     readRule{anyLook: true},
	},
	"com.platypus.sys-git-repos-linux": {
		"collect_git_repos": split(
			[]string{"/etc/passwd", "/proc/*/mountinfo", "/home", "/root", "/srv", "/opt", "/var/www"},
			[]string{"/etc/passwd", "/proc/*/mountinfo", "/**/.git/config", "/**/.git/HEAD", "/**/.git/packed-refs", "/**/.git/refs/**", "/**/.gitmodules"},
		),
	},
	"com.platypus.sys-hardware-linux": {
		"collect_hardware": both("/proc/cpuinfo", "/proc/meminfo", "/proc/modules", "/proc/cmdline", "/proc/stat", "/proc/vmstat", "/proc/sys/kernel/osrelease", "/proc/sys/kernel/tainted", "/proc/sys/kernel/random/boot_id", "/sys/devices/system/cpu/vulnerabilities", "/sys/devices/system/nod?", "/sys/devices/system/node/node*/cpulist", "/sys/devices/system/node/node*/meminfo", "/sys/devices/system/edac/m?", "/sys/devices/system/edac/mc/mc*/ce_count", "/sys/devices/system/edac/mc/mc*/ue_count", "/sys/devices/virtual/dmi/id/sys_vendor", "/sys/devices/virtual/dmi/id/product_*", "/sys/devices/virtual/dmi/id/board_*", "/sys/devices/virtual/dmi/id/bios_*", "/sys/devices/virtual/dmi/id/chassis_*", "/sys/firmware/dmi/entrie?", "/sys/firmware/dmi/entries/17-*/raw", "/sys/firmware/devicetree/base/model", "/sys/firmware/devicetree/base/serial-number", "/sys/bus/pci/device?", "/sys/bus/pci/devices/*", "/sys/bus/usb/device?", "/sys/bus/usb/devices/*", "/sys/class/bloc?", "/sys/class/block/*", "/sys/devices/**/vendor", "/sys/devices/**/device", "/sys/devices/**/class", "/sys/devices/**/subsystem_vendor", "/sys/devices/**/subsystem_device", "/sys/devices/**/driver", "/sys/devices/**/idVendor", "/sys/devices/**/idProduct", "/sys/devices/**/manufacturer", "/sys/devices/**/product", "/sys/devices/**/serial", "/sys/devices/**/speed", "/sys/devices/**/model", "/sys/devices/**/state", "/sys/devices/**/vpd_pg80", "/sys/devices/**/size", "/sys/devices/**/removable", "/sys/devices/**/ro", "/sys/devices/**/queue/rotational", "/sys/devices/virtual/block/*/dm/name", "/sys/devices/virtual/block/*/md/level", "/sys/devices/**/nvme/nvme*", "/sys/devices/**/nvme/nvme*/hwmon*/temp1_input", "/sys/devices/**/nvme/nvme*/hwmon*/temp1_max", "/sys/devices/virtual/block/*/md", "/sys/devices/virtual/block/*/md/array_state", "/sys/devices/virtual/block/*/md/raid_disks", "/sys/devices/virtual/block/*/md/degraded", "/sys/devices/virtual/block/*/md/sync_action", "/sys/devices/virtual/block/*/md/sync_completed", "/sys/devices/virtual/block/*/md/mismatch_cnt", "/sys/devices/virtual/block/*/md/dev-*/state", "/sys/fs/btrf?", "/sys/fs/btrfs/*/label", "/sys/fs/btrfs/*/devinfo", "/sys/fs/btrfs/*/devinfo/*/missing", "/sys/fs/btrfs/*/devinfo/*/error_stats", "/proc/spl/kstat/zf?", "/proc/spl/kstat/zfs/*/state", "/usr/share/hwdata/pci.ids", "/usr/share/hwdata/usb.ids", "/usr/share/misc/pci.ids", "/usr/share/misc/usb.ids", "/sys/module/*/parameters", "/sys/module/*/parameters/*", "/usr/lib/module?", "/lib/module?", "/run/reboot-required", "/sys/fs/pstor?", "/var/cras?"),
	},
	"com.platypus.sys-info": {
		"sys_info": split(
			[]string{"/proc", "/proc/cpuinfo", "/proc/meminfo", "/proc/loadavg", "/proc/uptime", "/proc/version", "/proc/sys/kernel/hostname", "/proc/sys/kernel/osrelease", "/etc/hostname", "/etc/machine-id", "/etc/os-release", "/etc/timezone", "/usr/lib/os-release"},
			[]string{"/proc/cpuinfo", "/proc/meminfo", "/proc/loadavg", "/proc/uptime", "/proc/version", "/proc/sys/kernel/hostname", "/proc/sys/kernel/osrelease", "/etc/hostname", "/etc/machine-id", "/etc/os-release", "/etc/timezone", "/usr/lib/os-release"},
		),
	},
	"com.platypus.sys-logins-linux": {
		"collect_auth_events": both("/etc/passwd", "/etc/localtime", "/run/utmp", "/var/log/wtmp", "/var/log/wtmp.*", "/var/log/wtmp-*", "/var/log/btmp", "/var/log/btmp.*", "/var/log/btmp-*", "/var/log/auth.log", "/var/log/auth.log.*", "/var/log/auth.log-*", "/var/log/secure", "/var/log/secure.*", "/var/log/secure-*"),
	},
	"com.platypus.sys-net-linux": {
		"list_connections": split(
			[]string{"/proc", "/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/sys/net/ipv4/ip_local_port_range", "/proc/*/status", "/proc/*/cmdline", "/proc/*/cgroup", "/etc/passwd", "/proc/*/fd", "/proc/*/fd/*"},
			[]string{"/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/sys/net/ipv4/ip_local_port_range", "/proc/*/status", "/proc/*/cmdline", "/proc/*/cgroup", "/etc/passwd"},
		),
		"list_listeners": split(
			[]string{"/proc", "/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/sys/net/ipv4/ip_local_port_range", "/proc/*/status", "/proc/*/cmdline", "/proc/*/cgroup", "/etc/passwd", "/proc/*/fd", "/proc/*/fd/*"},
			[]string{"/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/sys/net/ipv4/ip_local_port_range", "/proc/*/status", "/proc/*/cmdline", "/proc/*/cgroup", "/etc/passwd"},
		),
	},
	"com.platypus.sys-net-security-linux": {
		"collect_network_security": split(
			[]string{"/proc", "/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/net/if_inet6", "/proc/*/status", "/proc/*/cgroup", "/proc/*/fd", "/proc/*/fd/*", "/etc/passwd", "/etc/resolv.conf", "/run/systemd/resolve/resolv.conf", "/run/systemd/resolve/stub-resolv.conf", "/run/NetworkManager/resolv.conf", "/run/NetworkManager/no-stub-resolv.conf", "/run/resolvconf/resolv.conf", "/run/netconfig/resolv.conf", "/etc/systemd/resolved.conf", "/etc/systemd/resolved.conf.d", "/etc/?sl", "/etc/ssl/*.pem", "/etc/ssl/*.crt", "/etc/ssl/*.cer", "/etc/ssl/cert?", "/etc/ssl/certs/*.pem", "/etc/ssl/certs/*.crt", "/etc/ssl/certs/*.cer", "/etc/pki/tls/cert?", "/etc/pki/tls/certs/*.pem", "/etc/pki/tls/certs/*.crt", "/etc/pki/tls/certs/*.cer", "/etc/nginx/ss?", "/etc/nginx/ssl/*.pem", "/etc/nginx/ssl/*.crt", "/etc/nginx/ssl/*.cer", "/etc/nginx/cert?", "/etc/nginx/certs/*.pem", "/etc/nginx/certs/*.crt", "/etc/nginx/certs/*.cer", "/etc/apache2/ss?", "/etc/apache2/ssl/*.pem", "/etc/apache2/ssl/*.crt", "/etc/apache2/ssl/*.cer", "/etc/httpd/ss?", "/etc/httpd/ssl/*.pem", "/etc/httpd/ssl/*.crt", "/etc/httpd/ssl/*.cer", "/etc/haproxy/cert?", "/etc/haproxy/certs/*.pem", "/etc/haproxy/certs/*.crt", "/etc/haproxy/certs/*.cer", "/etc/kubernetes/pk?", "/etc/kubernetes/pki/*.crt", "/etc/kubernetes/pki/etc?", "/etc/kubernetes/pki/etcd/*.crt", "/etc/letsencrypt/liv?", "/etc/letsencrypt/archive/*/cert*.pem"},
			[]string{"/proc/net/tcp", "/proc/net/tcp6", "/proc/net/udp", "/proc/net/udp6", "/proc/net/if_inet6", "/proc/*/status", "/proc/*/cgroup", "/etc/passwd", "/etc/resolv.conf", "/run/systemd/resolve/resolv.conf", "/run/systemd/resolve/stub-resolv.conf", "/run/NetworkManager/resolv.conf", "/run/NetworkManager/no-stub-resolv.conf", "/run/resolvconf/resolv.conf", "/run/netconfig/resolv.conf", "/etc/systemd/resolved.conf", "/etc/systemd/resolved.conf.d", "/etc/?sl", "/etc/ssl/*.pem", "/etc/ssl/*.crt", "/etc/ssl/*.cer", "/etc/ssl/cert?", "/etc/ssl/certs/*.pem", "/etc/ssl/certs/*.crt", "/etc/ssl/certs/*.cer", "/etc/pki/tls/cert?", "/etc/pki/tls/certs/*.pem", "/etc/pki/tls/certs/*.crt", "/etc/pki/tls/certs/*.cer", "/etc/nginx/ss?", "/etc/nginx/ssl/*.pem", "/etc/nginx/ssl/*.crt", "/etc/nginx/ssl/*.cer", "/etc/nginx/cert?", "/etc/nginx/certs/*.pem", "/etc/nginx/certs/*.crt", "/etc/nginx/certs/*.cer", "/etc/apache2/ss?", "/etc/apache2/ssl/*.pem", "/etc/apache2/ssl/*.crt", "/etc/apache2/ssl/*.cer", "/etc/httpd/ss?", "/etc/httpd/ssl/*.pem", "/etc/httpd/ssl/*.crt", "/etc/httpd/ssl/*.cer", "/etc/haproxy/cert?", "/etc/haproxy/certs/*.pem", "/etc/haproxy/certs/*.crt", "/etc/haproxy/certs/*.cer", "/etc/kubernetes/pk?", "/etc/kubernetes/pki/*.crt", "/etc/kubernetes/pki/etc?", "/etc/kubernetes/pki/etcd/*.crt", "/etc/letsencrypt/liv?", "/etc/letsencrypt/archive/*/cert*.pem"},
		),
	},
	"com.platypus.sys-pkg-audit-linux": {
		"collect_package_audit": both("/etc/ap?", "/etc/apt/sources.list", "/etc/apt/sources.list.d", "/etc/yum.repos.d", "/etc/yum.conf", "/etc/dnf/dnf.conf", "/etc/dnf/libdnf5.conf.d", "/etc/dnf/repos.override.?", "/usr/share/dnf5/libdnf.conf.d", "/etc/zypp/repos.d", "/etc/zypp/zypp.conf", "/etc/pacman.conf", "/etc/pacman.?", "/etc/pacman.d/*", "/etc/apk/repositories", "/etc/apk/repositories.d", "/etc/apt/trusted.gpg", "/etc/apt/trusted.gpg.d", "/etc/apt/keyrings", "/usr/share/keyrings", "/usr/share/pacman/keyring?", "/usr/share/pacman/keyrings/*-trusted", "/etc/apk/key?", "/etc/apk/keys/*.pub", "/var/lib/apt/lists/partia?", "/var/cache/dn?", "/var/cache/dnf/*/repodata/repomd.xml", "/var/cache/libdnf?", "/var/cache/libdnf5/*/repodata/repomd.xml", "/var/cache/zypp/ra?", "/var/cache/zypp/raw/*/repodata/repomd.xml", "/var/lib/pacman/syn?", "/var/cache/apk/APKINDEX.*", "/var/cache/a?k", "/etc/dnf/automatic.conf", "/etc/systemd/system/timers.target.want?", "/etc/cron.*/opensuse.org-online_update", "/run/reboot-required", "/proc/sys/kernel/osrelease", "/lib/module?", "/lib/modules/*/modules.dep", "/usr/lib/module?", "/usr/lib/modules/*/modules.dep"),
	},
	"com.platypus.sys-procs-linux": {
		"process_list": split(
			[]string{"/proc", "/proc/*/stat", "/proc/*/status", "/proc/*/cmdline", "/proc/*/comm", "/proc/*/cgroup", "/proc/stat", "/proc/uptime", "/proc/meminfo", "/etc/passwd"},
			[]string{"/proc/*/stat", "/proc/*/status", "/proc/*/cmdline", "/proc/*/comm", "/proc/*/cgroup", "/proc/stat", "/proc/uptime", "/proc/meminfo", "/etc/passwd"},
		),
	},
	"com.platypus.sys-security": {
		"security_scan": split(
			[]string{"/proc", "/proc/sys/**", "/proc/modules", "/proc/self/mountinfo", "/proc/*/mountinfo", "/sys/module/**", "/sys/devices/system/cpu/vulnerabilities/**", "/sys/fs/cgroup/**", "/etc", "/usr", "/usr/local", "/bin", "/sbin", "/snap/bin", "/opt"},
			[]string{"/proc/sys/**", "/proc/modules", "/proc/self/mountinfo", "/proc/*/mountinfo", "/sys/module/*/initstate", "/sys/module/*/parameters/*", "/sys/devices/system/cpu/vulnerabilities/**", "/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d/**", "/etc/sysctl.conf", "/etc/sysctl.d/**", "/etc/os-release", "/etc/passwd"},
		),
	},
	"com.platypus.sys-ssh-audit-linux": {
		"collect_ssh_config": split(
			[]string{"/etc/passwd", "/etc/ssh", "/usr/lib/systemd/sshd_config.d/20-systemd-userdb.conf", "/etc/crypto-policies/back-ends/opensshserver.config", "/hom?", "/home/*", "/roo?", "/**/.ssh/**"},
			[]string{"/etc/passwd", "/etc/ssh/ssh_config", "/etc/ssh/ssh_config.d/**", "/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d/**", "/etc/ssh/*.pub", "/usr/lib/systemd/sshd_config.d/20-systemd-userdb.conf", "/etc/crypto-policies/back-ends/opensshserver.config", "/**/.ssh/*.pub", "/**/.ssh/authorized_keys", "/**/.ssh/authorized_keys2", "/**/.ssh/known_hosts", "/**/.ssh/known_hosts2", "/**/.ssh/config", "/**/.ssh/config.d/**"},
		),
		"collect_ssh_keys": split(
			[]string{"/etc/passwd", "/etc/ssh", "/usr/lib/systemd/sshd_config.d/20-systemd-userdb.conf", "/etc/crypto-policies/back-ends/opensshserver.config", "/hom?", "/home/*", "/roo?", "/**/.ssh/**"},
			[]string{"/etc/passwd", "/etc/ssh/ssh_config", "/etc/ssh/ssh_config.d/**", "/etc/ssh/sshd_config", "/etc/ssh/sshd_config.d/**", "/etc/ssh/*.pub", "/usr/lib/systemd/sshd_config.d/20-systemd-userdb.conf", "/etc/crypto-policies/back-ends/opensshserver.config", "/**/.ssh/*.pub", "/**/.ssh/authorized_keys", "/**/.ssh/authorized_keys2", "/**/.ssh/known_hosts", "/**/.ssh/known_hosts2", "/**/.ssh/config", "/**/.ssh/config.d/**"},
		),
	},
	"com.platypus.sys-users-darwin": {
		"list_users": both("/etc/sudoers", "/etc/sudoers.d"),
	},
	"com.platypus.sys-users-linux": {
		"list_users": both("/etc/passwd", "/etc/group", "/etc/sudoers", "/etc/sudoers.d"),
	},
	"com.platypus.sys-web-servers-linux": {
		"report": split(
			[]string{"/proc", "/proc/stat", "/proc/uptime", "/proc/net/tcp", "/proc/net/tcp6", "/proc/*/comm", "/etc/nginx", "/usr/local/nginx/conf", "/etc/caddy", "/etc/**/*.crt", "/etc/**/*.cer", "/etc/**/cert*.pem", "/etc/**/*chain*.pem", "/var/lib/caddy/.local/share/caddy/certificate?", "/var/lib/caddy/.local/share/caddy/certificates/*/*/*.crt", "/run/nginx.pid", "/run/nginx/nginx.pid", "/usr/local/nginx/logs", "/var/cache/ngin?", "/var/cache/nginx/*", "/var/lib/nginx/*", "/var/lib/nginx/tmp/*", "/var/log/**/*.log", "/var/log/**/*.log.1"},
			[]string{"/proc/stat", "/proc/uptime", "/proc/net/tcp", "/proc/net/tcp6", "/proc/*/comm", "/etc/nginx", "/usr/local/nginx/conf", "/etc/caddy", "/etc/**/*.crt", "/etc/**/*.cer", "/etc/**/cert*.pem", "/etc/**/*chain*.pem", "/var/lib/caddy/.local/share/caddy/certificate?", "/var/lib/caddy/.local/share/caddy/certificates/*/*/*.crt", "/run/nginx.pid", "/run/nginx/nginx.pid", "/usr/local/nginx/logs", "/var/cache/ngin?", "/var/cache/nginx/*", "/var/lib/nginx/*", "/var/lib/nginx/tmp/*", "/var/log/**/*.log", "/var/log/**/*.log.1"},
		),
	},
}

// noFSMethods are look-only-allowed methods that never touch the fs host
// functions (command/exec, network, or static metadata).
var noFSMethods = map[string]map[string]bool{
	"com.platypus.sys-config-audit":      {"list_config_auditors": true},
	"com.platypus.sys-disk-darwin":       {"list_filesystems": true},
	"com.platypus.sys-disk-linux":        {"list_filesystems": true},
	"com.platypus.sys-disk-windows":      {"list_filesystems": true},
	"com.platypus.sys-firewall-darwin":   {"list_firewall_rules": true},
	"com.platypus.sys-firewall-linux":    {"list_firewall_rules": true, "firewall_state": true},
	"com.platypus.sys-firewall-windows":  {"list_firewall_rules": true},
	"com.platypus.sys-journald-linux":    {"query": true},
	"com.platypus.sys-log-darwin":        {"query": true},
	"com.platypus.sys-log-windows":       {"query": true},
	"com.platypus.sys-mounts-darwin":     {"list_mounts": true},
	"com.platypus.sys-mounts-windows":    {"list_mounts": true},
	"com.platypus.sys-net-darwin":        {"list_listeners": true, "list_connections": true},
	"com.platypus.sys-net-windows":       {"list_listeners": true, "list_connections": true},
	"com.platypus.sys-pkg-audit-windows": {"collect_package_audit": true},
	"com.platypus.sys-pkg-darwin":        {"list_installed": true, "list_upgradable": true},
	"com.platypus.sys-pkg-linux":         {"list_installed": true, "list_upgradable": true, "pending_updates": true, "changed_files": true, "config_checksums": true},
	"com.platypus.sys-pkg-windows":       {"list_installed": true, "list_upgradable": true},
	"com.platypus.sys-procs-darwin":      {"process_list": true},
	"com.platypus.sys-procs-windows":     {"process_list": true},
	"com.platypus.sys-security":          {"list_security_checks": true},
	"com.platypus.sys-security-windows":  {"security_scan": true, "list_security_checks": true},
	"com.platypus.sys-services-darwin":   {"list_units": true},
	"com.platypus.sys-services-windows":  {"list_units": true},
	"com.platypus.sys-systemd-linux":     {"list_units": true, "collect_services": true},
	"com.platypus.sys-tasks-windows":     {"list_tasks": true},
	"com.platypus.sys-users-windows":     {"list_users": true},
}
