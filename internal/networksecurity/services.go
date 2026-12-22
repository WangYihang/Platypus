package networksecurity

// What a service on a port means when others reach it.
const (
	plain    = ""
	data     = "data_service_exposed"
	database = "database_exposed"
	clear    = "cleartext_service_exposed"
)

type service struct{ name, flag string }

// services by protocol and port: those with a rule, and the common ones to
// name a listener.
var services = map[string]service{
	"tcp/2375": {"Docker API", data}, "tcp/6379": {"Redis", data}, "tcp/11211": {"Memcached", data}, "udp/11211": {"Memcached", data},
	"tcp/27017": {"MongoDB", data}, "tcp/9200": {"Elasticsearch", data}, "tcp/2379": {"etcd", data}, "tcp/5984": {"CouchDB", data},
	"tcp/10255": {"kubelet, read-only", data}, "tcp/2181": {"ZooKeeper", data},

	"tcp/3306": {"MySQL", database}, "tcp/5432": {"PostgreSQL", database}, "tcp/1433": {"SQL Server", database},
	"tcp/1521": {"Oracle", database}, "tcp/9042": {"Cassandra", database},

	"tcp/23": {"Telnet", clear}, "tcp/21": {"FTP", clear}, "udp/69": {"TFTP", clear},
	"tcp/512": {"rexec", clear}, "tcp/513": {"rlogin", clear}, "tcp/514": {"rsh", clear},

	"tcp/22": {"SSH", plain}, "tcp/25": {"SMTP", plain}, "tcp/53": {"DNS", plain}, "udp/53": {"DNS", plain},
	"udp/67": {"DHCP server", plain}, "udp/68": {"DHCP client", plain}, "tcp/80": {"HTTP", plain}, "tcp/111": {"rpcbind", plain},
	"udp/111": {"rpcbind", plain}, "udp/123": {"NTP", plain}, "tcp/143": {"IMAP", plain}, "udp/161": {"SNMP", plain},
	"tcp/389": {"LDAP", plain}, "tcp/443": {"HTTPS", plain}, "udp/443": {"HTTP/3", plain}, "tcp/445": {"SMB", plain},
	"udp/514": {"syslog", plain}, "tcp/587": {"SMTP submission", plain}, "tcp/631": {"IPP", plain}, "tcp/636": {"LDAPS", plain},
	"tcp/993": {"IMAPS", plain}, "tcp/2049": {"NFS", plain}, "tcp/2376": {"Docker API with TLS", plain}, "tcp/3389": {"RDP", plain},
	"udp/5353": {"mDNS", plain}, "tcp/6443": {"Kubernetes API", plain}, "tcp/10250": {"kubelet", plain}, "udp/51820": {"WireGuard", plain},
}

// operators of public resolvers, and of those that clouds give their hosts.
var operators = map[string]string{
	"8.8.8.8": "Google", "8.8.4.4": "Google", "2001:4860:4860::8888": "Google", "2001:4860:4860::8844": "Google",
	"1.1.1.1": "Cloudflare", "1.0.0.1": "Cloudflare", "2606:4700:4700::1111": "Cloudflare", "2606:4700:4700::1001": "Cloudflare",
	"9.9.9.9": "Quad9", "149.112.112.112": "Quad9", "2620:fe::fe": "Quad9", "2620:fe::9": "Quad9",
	"208.67.222.222": "OpenDNS", "208.67.220.220": "OpenDNS", "2620:119:35::35": "OpenDNS", "2620:119:53::53": "OpenDNS",
	"94.140.14.14": "AdGuard", "94.140.15.15": "AdGuard",
	"223.5.5.5": "AliDNS", "223.6.6.6": "AliDNS", "2400:3200::1": "AliDNS", "2400:3200:baba::1": "AliDNS",
	"119.29.29.29": "DNSPod", "114.114.114.114": "114DNS", "114.114.115.115": "114DNS", "180.76.76.76": "Baidu",
	"67.207.67.2": "DigitalOcean", "67.207.67.3": "DigitalOcean", "168.63.129.16": "Azure",
	"185.12.64.1": "Hetzner", "185.12.64.2": "Hetzner", "2a01:4ff:ff00::add:1": "Hetzner", "2a01:4ff:ff00::add:2": "Hetzner",
	"213.186.33.99": "OVH",
}
