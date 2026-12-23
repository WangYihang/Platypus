// Package config is the platypus-server configuration surface.
//
// Every setting is exposed as a --kebab-case CLI flag, a
// PLATYPUS_<UPPER_SNAKE> environment variable and a key in the
// optional YAML config file (--config / PLATYPUS_CONFIG). Precedence
// is flag > env > config file > default. Secret-bearing settings also
// accept a *_FILE variant (Docker / Kubernetes secrets) whose value is
// read from the named file.
//
// The operator-facing reference, docs/configuration.md, is generated
// from the Options struct tags (go generate ./internal/utils/config)
// and a test fails when it drifts.
//
// File conventions (everything under <data_dir>/):
//
//	platypus.db                — SQLite store (auto)
//	ca.kek                     — CA key-encryption-key dev fallback (--dev only)
//	recordings/                — terminal session captures (auto)
//	releases/<channel>/...     — agent release artifacts (operator drops in)
//	cert.pem + key.pem         — custom TLS leaf (optional; otherwise self-signed)
//	release-cache/<version>/   — agent binaries fetched from the release (auto)
//	plugin-artifacts/          — marketplace plugin artefacts (auto)
//
// recordings/, releases/, release-cache/ and plugin-artifacts/ are
// object-store keys: with --objects-backend s3 they live in the bucket
// instead (see ObjectsConfig and internal/objstore).
//
// Anything not in this list is admin-UI policy (TTLs, channels,
// discovery toggles) and lives in the admin_settings DB table, not
// here. Bootstrap configuration vs runtime policy is a deliberate
// split — see internal/settings for the runtime side.
package config

//go:generate go run ./gendoc -o ../../../docs/configuration.md

import (
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/telemetry"
)

// Options is the canonical server configuration surface, populated
// once at startup by kong (see NewParser). All consumers receive a
// pointer to this; nothing else reads env / args directly.
//
// Field order is "what an operator typically sets first" → "rare
// overrides" so the --help output and the generated reference read
// top-down.
//
// Tags beyond kong's own:
//
//	secret:"true"  value is redacted by `config print` and in the docs;
//	               the field has a matching <name>-file sibling.
type Options struct {
	// --- Config file --------------------------------------------------

	Config string `name:"config" env:"PLATYPUS_CONFIG" placeholder:"PATH" help:"Optional YAML config file. Keys are setting names (e.g. external-addr or external_addr). Precedence: flag > env > config file > default."`

	// --- Required / commonly set --------------------------------------

	ExternalAddr string `name:"external-addr" env:"PLATYPUS_EXTERNAL_ADDR" placeholder:"HOST:PORT" help:"Address agents reach (drives TLS cert SAN). For deployments behind NAT or DNS this differs from --listen. Empty: this host's primary IP (localhost when there is no route) and port 9443, or the host and port of --listen, logged at startup; set it explicitly for anything but a first try."`

	DataDir string `name:"data-dir" env:"PLATYPUS_DATA_DIR" default:"./data" placeholder:"PATH" help:"Persistent state root: SQLite DB, recordings, release artifacts, optional TLS cert."`

	// --- Database -----------------------------------------------------

	DatabaseURL string `name:"database-url" env:"PLATYPUS_DATABASE_URL" secret:"true" placeholder:"URL" help:"Server database. Empty (the default) uses the single-file SQLite store at <data-dir>/platypus.db, for single-binary and small deployments. A postgres://user:pass@host:5432/dbname[?sslmode=require] URL uses PostgreSQL instead, for high-availability multi-replica deployments; see docs/database.md. A sqlite:/path or file: URL also selects SQLite explicitly."`

	DatabaseURLFile string `name:"database-url-file" env:"PLATYPUS_DATABASE_URL_FILE" placeholder:"PATH" help:"Read --database-url from this file (trailing newline trimmed), for a Docker/Kubernetes secret that holds the Postgres password inside the URL. Mutually exclusive with --database-url."`

	DatabaseMaxConnections int `name:"database-max-connections" env:"PLATYPUS_DATABASE_MAX_CONNECTIONS" default:"30" placeholder:"N" help:"Most connections this server opens to the database; further queries wait for a free one. With PostgreSQL, all replicas together must stay below its max_connections (100 by default), also while a rolling update runs one more."`

	// --- Network ------------------------------------------------------

	Listen string `name:"listen" env:"PLATYPUS_LISTEN" placeholder:"HOST:PORT" help:"Bind address. Defaults to 0.0.0.0:<port-of-external-addr>."`

	ListenPlain bool `name:"listen-plain" env:"PLATYPUS_LISTEN_PLAIN" help:"Serve plain HTTP (no TLS) on --listen, for a trusted TLS-terminating reverse proxy, Ingress or CDN in front of the server. Agent links and enrollment stay end-to-end encrypted (Noise, pinned server key); the Web UI and API rely on the proxy for TLS. Agent-to-agent mesh links to the server need the server's own TLS and do not work in this mode. Only bind it where nothing but the proxy can connect."`

	ShutdownGrace time.Duration `name:"shutdown-grace" env:"PLATYPUS_SHUTDOWN_GRACE" default:"20s" placeholder:"DURATION" help:"On SIGTERM the server drains: /readyz answers 503 at once, new agent links are refused, agent links are handed over (to the other replicas with --cluster), and in-flight requests, terminals and transfers get this long to finish before they are closed with a \"connection moved\" reason. Keep it below the orchestrator's kill timeout (Kubernetes terminationGracePeriodSeconds, Docker stop timeout) minus about 15 s. See docs/upgrading.md."`

	TrustedProxies []string `name:"trusted-proxy" env:"PLATYPUS_TRUSTED_PROXIES" placeholder:"CIDR" help:"Reverse proxies (IP or CIDR, e.g. 10.0.0.0/8) whose X-Forwarded-For / X-Real-IP headers name the client. The client address drives the login throttle, audit rows and enrollment records. Empty (the default) trusts no proxy: the address of the TCP peer is the client, and forwarded headers are ignored. Set it to the address range of your Ingress controller or load balancer, never to 0.0.0.0/0. Repeatable; comma-separated in the environment."`

	AllowInternalAddress []string `name:"allow-internal-address" env:"PLATYPUS_ALLOW_INTERNAL_ADDRESS" placeholder:"CIDR|HOST" help:"Internal addresses (IP or CIDR, e.g. 10.0.5.20 or 10.0.5.0/24) that the server may connect to for the alert channels of projects, also over plain http://, and for the builds that the plugin index lists. Project admins choose the URL of a channel and the request leaves from the server's network, so by default loopback, private, link-local and other addresses that are not public are refused. Allow the receivers only, not the whole network. With --alert-channel-proxy also full host names, e.g. chat.example.com, that the proxy may be asked for; without a proxy a name does nothing. Repeatable; comma-separated in the environment. See docs/alerts.md."`

	MaxRequestSize int `name:"max-request-size" env:"PLATYPUS_MAX_REQUEST_SIZE" default:"1" placeholder:"MIB" help:"Largest body, in MiB, of a request to the API, from 1 to 1024. A larger one is refused with 413 before it is read. The server holds a body in memory while it works on it. Files written to a host have no limit, as they are passed on as they come; signing in (16 KiB), enrolling an agent and installing a plugin (96 MiB) have limits of their own."`

	AgentHostnames []string `name:"agent-hostname" env:"PLATYPUS_AGENT_HOSTNAMES" placeholder:"HOST" help:"Extra hostnames agents may use to reach this server, besides the host of --external-addr and the loopback names. Agents bind the hostname they dial into the link handshake, and the server refuses hostnames it does not answer for. Repeatable; comma-separated in the environment."`

	// --- External notifications ---------------------------------------

	FeishuWebhook string `name:"feishu-webhook" env:"PLATYPUS_FEISHU_WEBHOOK" secret:"true" placeholder:"URL" help:"Feishu/Lark custom bot webhook URL. When set, approved hosts going online or offline are posted to the group chat. Empty disables external notifications."`

	FeishuWebhookFile string `name:"feishu-webhook-file" env:"PLATYPUS_FEISHU_WEBHOOK_FILE" placeholder:"PATH" help:"Read --feishu-webhook from this file (trailing newline trimmed), e.g. a Docker or Kubernetes secret. Mutually exclusive with --feishu-webhook."`

	FeishuWebhookSecret string `name:"feishu-webhook-secret" env:"PLATYPUS_FEISHU_WEBHOOK_SECRET" secret:"true" placeholder:"SECRET" help:"Optional Feishu custom bot signing secret (the secret shown under 签名校验). Required when the bot has signature verification enabled."`

	FeishuWebhookSecretFile string `name:"feishu-webhook-secret-file" env:"PLATYPUS_FEISHU_WEBHOOK_SECRET_FILE" placeholder:"PATH" help:"Read --feishu-webhook-secret from this file (trailing newline trimmed). Mutually exclusive with --feishu-webhook-secret."`

	WebURL string `name:"web-url" env:"PLATYPUS_WEB_URL" placeholder:"URL" help:"Public base URL of the Web UI, used for one-click host links in external notifications, e.g. https://platypus.example.com. Empty: https://<external-addr>. Set it explicitly behind a TLS-terminating proxy or when the browser URL differs from --external-addr."`

	AlertChannelProxy string `name:"alert-channel-proxy" env:"PLATYPUS_ALERT_CHANNEL_PROXY" secret:"true" placeholder:"[KIND=]URL,..." help:"Proxy that the alert channels of projects send through: http://, https:// or socks5://[user:password@]host:port, for all channels or, as kind=URL, for one kind. Comma-separated. The proxy is asked only for the hosts of known services and for the names in --allow-internal-address; allowed internal addresses are reached directly, and nothing is sent directly when the proxy fails. Empty connects directly: HTTPS_PROXY is not used. See docs/alerts.md."`

	AlertChannelProxyFile string `name:"alert-channel-proxy-file" env:"PLATYPUS_ALERT_CHANNEL_PROXY_FILE" placeholder:"PATH" help:"Read --alert-channel-proxy from this file (trailing newline trimmed), e.g. a Docker or Kubernetes secret. Mutually exclusive with --alert-channel-proxy."`

	TelegramAPIURL string `name:"telegram-api-url" env:"PLATYPUS_TELEGRAM_API_URL" placeholder:"URL" help:"Self-hosted Telegram Bot API server for Telegram alert channels, e.g. http://telegram-bot-api:8081. It is reached directly, also at an internal address and with --alert-channel-proxy set, and gets the bot tokens of all projects. Empty uses https://api.telegram.org."`

	SMTPAddress string `name:"smtp-address" env:"PLATYPUS_SMTP_ADDRESS" placeholder:"HOST:PORT" help:"Mail server that the email channels of projects send through, e.g. mail.example.com:587. Project admins choose the recipients only. It is reached directly, also at an internal address. Empty: no email. See docs/alerts.md."`

	SMTPTLS string `name:"smtp-tls" env:"PLATYPUS_SMTP_TLS" default:"starttls" placeholder:"MODE" help:"How the connection to --smtp-address is encrypted: starttls (usually port 587) or implicit (port 465), both with the certificate checked, or none, for a relay in the same network that needs no account."`

	SMTPUsername string `name:"smtp-username" env:"PLATYPUS_SMTP_USERNAME" placeholder:"NAME" help:"Account at the mail server. Empty sends without one."`

	SMTPPassword string `name:"smtp-password" env:"PLATYPUS_SMTP_PASSWORD" secret:"true" placeholder:"PASSWORD" help:"Password of --smtp-username."`

	SMTPPasswordFile string `name:"smtp-password-file" env:"PLATYPUS_SMTP_PASSWORD_FILE" placeholder:"PATH" help:"Read --smtp-password from this file (trailing newline trimmed), e.g. a Docker or Kubernetes secret. Mutually exclusive with --smtp-password."`

	SMTPFrom string `name:"smtp-from" env:"PLATYPUS_SMTP_FROM" placeholder:"ADDRESS" help:"Sender of the mails, e.g. Platypus <alerts@example.com>. Required with --smtp-address."`

	SMTPHourlyLimit int `name:"smtp-hourly-limit" env:"PLATYPUS_SMTP_HOURLY_LIMIT" default:"200" placeholder:"N" help:"How many mails each project may send in an hour, so that the server cannot be used for spam. A mail to 5 recipients counts as 5. At the limit alerts wait and are sent later."`

	NotifyTitleTemplate string `name:"notify-title-template" env:"PLATYPUS_NOTIFY_TITLE_TEMPLATE" placeholder:"TEMPLATE" help:"Go text/template for external host online/offline notification titles. Empty uses the built-in Chinese title. Available fields and examples: docs/notifications.md."`

	NotifyBodyTemplate string `name:"notify-body-template" env:"PLATYPUS_NOTIFY_BODY_TEMPLATE" placeholder:"TEMPLATE" help:"Go text/template for external host online/offline notification bodies. Empty uses the built-in Chinese body with host, project, system, user, IP and time lines. Available fields and examples: docs/notifications.md."`

	// --- Observability ------------------------------------------------

	MetricsListen string `name:"metrics-listen" env:"PLATYPUS_METRICS_LISTEN" default:"127.0.0.1:9464" placeholder:"HOST:PORT" help:"Internal ops listener (plain HTTP) serving Prometheus /metrics, net/http/pprof under /debug/pprof/ and the /livez and /readyz probes. Keep it off the public network: the default binds loopback only; in Kubernetes bind 0.0.0.0:9464 on a cluster-internal port. Empty or off disables it. The probes are also served on --listen. See docs/observability.md."`

	PyroscopeURL string `name:"pyroscope-url" env:"PLATYPUS_PYROSCOPE_URL" placeholder:"URL" help:"Push continuous profiles (CPU, heap, goroutines, mutex, block) to this Pyroscope endpoint, e.g. http://pyroscope:4040 (also Grafana Cloud Profiles or an Alloy pyroscope.receive_http). Empty disables the push; pprof on --metrics-listen is served either way. Tracing is configured with the standard OTEL_* variables instead. See docs/observability.md."`

	PyroscopeUser string `name:"pyroscope-user" env:"PLATYPUS_PYROSCOPE_USER" placeholder:"USER" help:"HTTP basic-auth user for --pyroscope-url (e.g. the Grafana Cloud stack user id)."`

	PyroscopePassword string `name:"pyroscope-password" env:"PLATYPUS_PYROSCOPE_PASSWORD" secret:"true" placeholder:"PASSWORD" help:"HTTP basic-auth password or API token for --pyroscope-url. Set together with --pyroscope-user."`

	PyroscopePasswordFile string `name:"pyroscope-password-file" env:"PLATYPUS_PYROSCOPE_PASSWORD_FILE" placeholder:"PATH" help:"Read --pyroscope-password from this file (trailing newline trimmed). Mutually exclusive with --pyroscope-password."`

	PyroscopeTenant string `name:"pyroscope-tenant" env:"PLATYPUS_PYROSCOPE_TENANT" placeholder:"ID" help:"Tenant id (X-Scope-OrgID) for a multi-tenant Pyroscope."`

	// --- Mesh overlay -------------------------------------------------

	MeshProjectID string `name:"mesh-project" env:"PLATYPUS_MESH_PROJECT" default:"default" placeholder:"NAME" help:"ID of the project whose CA signs the certificates that the server issues to itself: the one of its own TLS listener and the one of its mesh node. The mesh runs only when it is on in Admin, Settings, Mesh. Most deployments leave this at default."`

	// --- AI agents (MCP) ----------------------------------------------

	MCPEnabled bool `name:"mcp-enabled" env:"PLATYPUS_MCP_ENABLED" default:"true" negatable:"" help:"Serve the Model Context Protocol endpoint /api/v1/mcp, through which AI agents (Claude Code, Cursor, any MCP client) list projects and hosts, list processes and read files with a personal access token, under its owner's roles. --mcp-enabled=false (or --no-mcp-enabled) turns it off. See docs/mcp.md."`

	MCPAllowExec bool `name:"mcp-allow-exec" env:"PLATYPUS_MCP_ALLOW_EXEC" help:"Also offer the exec tool on /api/v1/mcp: an AI agent may then run commands on hosts where the token's owner holds hosts:exec. Off by default. See docs/mcp.md."`

	MCPAllowActions bool `name:"mcp-allow-actions" env:"PLATYPUS_MCP_ALLOW_ACTIONS" help:"Also offer the refresh_host_environment, refresh_command_history, refresh_host_ssh_audit, refresh_auth_events, refresh_host_autostart, refresh_host_containers, refresh_host_credential_files, refresh_host_network_security, refresh_host_package_audit, refresh_host_hardware, refresh_host_developer_tools, refresh_host_git_repositories, refresh_host_file_integrity, refresh_host_neighbours, list_host_listeners and read_host_lists tools on /api/v1/mcp: an AI agent may then collect a host's environment, command history, SSH audit, login events, autostart entries, containers, credential files, network security, updates or hardware now, where the token's owner holds inventory:refresh, or read listening ports, services and packages, where the owner holds rpc:invoke. Off by default. See docs/mcp.md."`

	MCPAllowSecretValues bool `name:"mcp-allow-secret-values" env:"PLATYPUS_MCP_ALLOW_SECRET_VALUES" help:"Let environment variable values, the commands in sshd settings and SSH key options, and names tried in failed logins that may be passwords, through the MCP inventory tools to tokens whose owner holds inventory:secrets. Off by default: over MCP every value is masked, so values never reach the AI model's provider. See docs/mcp.md."`

	// --- Usage statistics ---------------------------------------------

	UsageStatistics bool `name:"usage-statistics" env:"PLATYPUS_USAGE_STATISTICS" default:"true" negatable:"" help:"Let administrators choose, in Admin, Settings, to share a few facts about this server once a week. Nothing is sent before one of them agrees. --usage-statistics=false (or --no-usage-statistics, or the environment variable DO_NOT_TRACK=1) switches it off: nobody is asked and nothing is sent."`

	// --- Background work ----------------------------------------------

	ResumablePause time.Duration `name:"resumable-pause" env:"PLATYPUS_RESUMABLE_PAUSE" default:"5s" placeholder:"DURATION" help:"Default pause between two segments of a resumable plugin job (jobs and schedules may override it per request)."`

	// --- Logging ------------------------------------------------------

	LogLevel string `name:"log-level" env:"PLATYPUS_LOG_LEVEL" default:"info" placeholder:"LEVEL" help:"Minimum log level: debug, info, warn or error (case-insensitive). Lines forwarded by agents follow each project's forwarding level instead."`

	LogFile string `name:"log-file" env:"PLATYPUS_LOG_FILE" placeholder:"PATH" help:"Also write the JSON log to this file (mode 0600), rotated by size. Empty (the default) logs JSON to stdout only, which is what log collectors (Promtail, Alloy, Fluent Bit, Vector) read. See docs/observability.md."`

	LogFileMaxSize int `name:"log-file-max-size" env:"PLATYPUS_LOG_FILE_MAX_SIZE" default:"100" placeholder:"MIB" help:"Rotate --log-file once it would grow past this many MiB."`

	LogFileMaxBackups int `name:"log-file-max-backups" env:"PLATYPUS_LOG_FILE_MAX_BACKUPS" default:"5" placeholder:"N" help:"Rotated --log-file copies to keep (<file>.1 is the newest). 0 keeps none."`

	// --- Plugin marketplace -------------------------------------------

	PluginIndex string `name:"plugin-index" env:"PLATYPUS_PLUGIN_INDEX" placeholder:"URL" help:"Plugin marketplace index URL (https://, http:// or file://). Empty = no marketplace; the Marketplace page says so. It may be on an internal host; what it lists has to be on the same host, at public addresses or at ones in --allow-internal-address, or, for a file:// index, in its directory."`

	PluginIndexRefreshInterval time.Duration `name:"plugin-index-refresh-interval" env:"PLATYPUS_PLUGIN_INDEX_REFRESH_INTERVAL" default:"15m" placeholder:"DURATION" help:"How often the marketplace index is re-fetched. 0 disables the periodic refresh (manual refresh keeps working)."`

	// --- Release downloads ---------------------------------------------

	ReleaseURL string `name:"release-url" env:"PLATYPUS_RELEASE_URL" default:"https://github.com" placeholder:"URL" help:"Where the official release of this server's version is fetched from (<url>/<repo>/releases/download/<version>/): agent binaries for install links and self-upgrade, and the ip2region geo databases. Every file is checked against the release's checksums and their Ed25519 signature before use, and cached under <data-dir>. A mirror with the same layout works. Agent binaries under <data-dir>/releases or embedded in a full build take precedence. off disables downloads."`

	// --- Recording summaries (LLM) ------------------------------------

	LLMBaseURL string `name:"llm-base-url" env:"PLATYPUS_LLM_BASE_URL" default:"https://api.openai.com/v1" placeholder:"URL" help:"OpenAI-compatible API base URL used to summarise terminal recordings."`

	LLMAPIKey string `name:"llm-api-key" env:"PLATYPUS_LLM_API_KEY" secret:"true" placeholder:"KEY" help:"API key for --llm-base-url. Empty disables recording summaries."`

	LLMAPIKeyFile string `name:"llm-api-key-file" env:"PLATYPUS_LLM_API_KEY_FILE" placeholder:"PATH" help:"Read --llm-api-key from this file (trailing newline trimmed). Mutually exclusive with --llm-api-key."`

	LLMModel string `name:"llm-model" env:"PLATYPUS_LLM_MODEL" default:"gpt-4o-mini" placeholder:"NAME" help:"Model name sent to --llm-base-url."`

	// --- Object storage ------------------------------------------------

	ObjectsBackend string `name:"objects-backend" env:"PLATYPUS_OBJECTS_BACKEND" default:"local" enum:"local,s3" placeholder:"BACKEND" help:"Where large files live (terminal recordings, cached agent binaries and release manifests, operator-published agent releases, marketplace plugin artefacts): local keeps them under --data-dir; s3 keeps them in an S3-compatible bucket (AWS S3, MinIO, Cloudflare R2, ...) so several server replicas can share them. Copy existing files across with 'platypus-server objects migrate --to s3' before switching. See docs/object-storage.md."`

	ObjectsS3Endpoint string `name:"objects-s3-endpoint" env:"PLATYPUS_OBJECTS_S3_ENDPOINT" placeholder:"URL" help:"S3 service URL, e.g. https://s3.eu-west-1.amazonaws.com, http://minio:9000 or https://<account>.r2.cloudflarestorage.com. A bare host[:port] means https. Empty is AWS S3."`

	ObjectsS3Region string `name:"objects-s3-region" env:"PLATYPUS_OBJECTS_S3_REGION" placeholder:"REGION" help:"Bucket region (e.g. eu-west-1; auto for R2). Empty lets the client discover it."`

	ObjectsS3Bucket string `name:"objects-s3-bucket" env:"PLATYPUS_OBJECTS_S3_BUCKET" placeholder:"NAME" help:"Bucket for --objects-backend s3. It must exist; the server checks it at startup and does not create it."`

	ObjectsS3Prefix string `name:"objects-s3-prefix" env:"PLATYPUS_OBJECTS_S3_PREFIX" placeholder:"PREFIX" help:"Key prefix inside the bucket, so one bucket can hold several deployments (e.g. platypus/prod)."`

	ObjectsS3PathStyle bool `name:"objects-s3-path-style" env:"PLATYPUS_OBJECTS_S3_PATH_STYLE" help:"Use path-style requests (http://host/bucket/key). MinIO and most self-hosted services need it; AWS S3 and R2 do not."`

	ObjectsS3AccessKeyID string `name:"objects-s3-access-key-id" env:"PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID" placeholder:"ID" help:"Static access key id. With neither this nor --objects-s3-secret-access-key the standard AWS chain is used: AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY, the shared credentials file, then the instance or pod identity (EC2, ECS, EKS IRSA)."`

	ObjectsS3AccessKeyIDFile string `name:"objects-s3-access-key-id-file" env:"PLATYPUS_OBJECTS_S3_ACCESS_KEY_ID_FILE" placeholder:"PATH" help:"Read --objects-s3-access-key-id from this file (trailing newline trimmed). Mutually exclusive with --objects-s3-access-key-id."`

	ObjectsS3SecretAccessKey string `name:"objects-s3-secret-access-key" env:"PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY" secret:"true" placeholder:"KEY" help:"Static secret access key, set together with --objects-s3-access-key-id."`

	ObjectsS3SecretAccessKeyFile string `name:"objects-s3-secret-access-key-file" env:"PLATYPUS_OBJECTS_S3_SECRET_ACCESS_KEY_FILE" placeholder:"PATH" help:"Read --objects-s3-secret-access-key from this file (trailing newline trimmed). Mutually exclusive with --objects-s3-secret-access-key."`

	ObjectsPresignTTL time.Duration `name:"objects-presign-ttl" env:"PLATYPUS_OBJECTS_PRESIGN_TTL" default:"0s" placeholder:"DURATION" help:"With --objects-backend s3, the Download button of a recording fetches it from a presigned bucket URL valid this long (GET /api/v1/projects/:pid/recordings/:id/download_url), so the bytes do not pass through the server. The browser must be able to reach the bucket endpoint. 0 (the default) streams every download through the server. At most 168h."`

	// --- Multiple replicas ----------------------------------------------

	Cluster bool `name:"cluster" env:"PLATYPUS_CLUSTER" help:"Run as one replica of a multi-replica deployment: agents connect to any replica and requests for an agent are forwarded to the replica holding its link, revocations and live events reach every replica, and one elected replica runs the background jobs. Needs --database-url postgres://... and --objects-backend s3 (the server refuses to start otherwise) and --replica-secret. See docs/design/multi-replica.md."`

	ReplicaID string `name:"replica-id" env:"PLATYPUS_REPLICA_ID" placeholder:"ID" help:"This replica's id, unique in the deployment and stable across its restarts (a StatefulSet pod name). Empty: the hostname."`

	ReplicaListen string `name:"replica-listen" env:"PLATYPUS_REPLICA_LISTEN" default:"0.0.0.0:9444" placeholder:"HOST:PORT" help:"With --cluster, where the replica-to-replica channel listens. Other replicas connect here to reach the agents this replica holds. The default is every interface: bind it to a private address (e.g. 10.0.3.7:9444) that only the other replicas reach, never the public network (the channel is authenticated and encrypted with --replica-secret alone)."`

	ReplicaAdvertise string `name:"replica-advertise" env:"PLATYPUS_REPLICA_ADVERTISE" placeholder:"HOST:PORT" help:"With --cluster, the address other replicas dial to reach this one (e.g. the pod IP or its headless-service name and the --replica-listen port). Empty: <hostname>:<port of --replica-listen>."`

	ReplicaSecret string `name:"replica-secret" env:"PLATYPUS_REPLICA_SECRET" secret:"true" placeholder:"SECRET" help:"With --cluster, the secret every replica of the deployment shares (at least 32 bytes; the server refuses to start with less; generate with: openssl rand -hex 32). It authenticates and encrypts the replica channel and signs file-preview URLs so any replica accepts them."`

	ReplicaSecretFile string `name:"replica-secret-file" env:"PLATYPUS_REPLICA_SECRET_FILE" placeholder:"PATH" help:"Read --replica-secret from this file (trailing newline trimmed). Mutually exclusive with --replica-secret."`

	// --- Agent certificates --------------------------------------------

	AgentCertTTL time.Duration `name:"agent-cert-ttl" env:"PLATYPUS_AGENT_CERT_TTL" default:"2160h" placeholder:"DURATION" help:"Lifetime of the certificates agents are issued at enrollment and on renewal (2160h = 90 days; at least 1h). A connected agent renews its certificate over its link once two thirds of the lifetime have passed, keeping its key. An agent offline for longer than the lifetime cannot renew and must be enrolled again with a fresh install command. Changing it affects certificates issued from then on."`

	// --- CA key-encryption-key ----------------------------------------

	CAKEK string `name:"ca-kek" env:"PLATYPUS_CA_KEK" secret:"true" placeholder:"HEX" help:"32-byte CA private-key encryption key, hex-encoded (64 chars; generate with: openssl rand -hex 32). With no --ca-kek, --ca-kek-file or --dev the server creates <data-dir>/ca.kek on first start and warns; production deployments should keep the key off the data volume."`

	CAKEKFile string `name:"ca-kek-file" env:"PLATYPUS_CA_KEK_FILE" placeholder:"PATH" help:"Read --ca-kek from this file (trailing newline trimmed). Mutually exclusive with --ca-kek."`

	CAKEKGenerate bool `name:"ca-kek-generate" env:"PLATYPUS_CA_KEK_GENERATE" help:"When --ca-kek-file does not exist yet, create it (mode 0600) with a fresh random key on first start. Keep that file off the data volume in production: whoever reads both can decrypt every CA private key."`

	Dev bool `name:"dev" env:"PLATYPUS_DEV" help:"Development mode: accepts cross-origin WebSocket upgrades (Vite dev server), falls back to <data-dir>/ca.kek for the CA key and auto-detects <data-dir>/plugin-marketplace/index.json. Never enable in production."`

	SystemPluginsCustomKey bool `name:"system-plugins-custom-key" env:"PLATYPUS_SYSTEM_PLUGINS_CUSTOM_KEY" help:"Accept a system-plugin override under <data-dir>/system-plugins/ whose publisher.pub differs from the system publisher key built into the server and the agents. Without it the server refuses to start with such an override, so a key dropped onto the data volume cannot silently become the trust anchor every agent installs system plugins from. Agents built from this tree pin the built-in key's id, so a custom key needs its own key id. An override signed with the built-in key needs no flag."`

	// --- Unattended first-start provisioning --------------------------

	BootstrapAdminUsername string `name:"bootstrap-admin-username" env:"PLATYPUS_BOOTSTRAP_ADMIN_USERNAME" placeholder:"USERNAME" help:"Username of the first admin created at startup when no human user exists yet. Set together with --bootstrap-admin-password (-file). This skips the Web UI first-admin bootstrap; an existing admin is never modified."`

	BootstrapAdminPassword string `name:"bootstrap-admin-password" env:"PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD" secret:"true" placeholder:"PASSWORD" help:"Password for the startup-created first admin. Used only when the users table has no human account; later restarts do not reset an existing user's password."`

	BootstrapAdminPasswordFile string `name:"bootstrap-admin-password-file" env:"PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD_FILE" placeholder:"PATH" help:"Read --bootstrap-admin-password from this file (trailing newline trimmed), e.g. a Docker or Kubernetes secret. Mutually exclusive with --bootstrap-admin-password."`

	BootstrapProject string `name:"bootstrap-project" env:"PLATYPUS_BOOTSTRAP_PROJECT" placeholder:"SLUG" help:"Slug of a project created at startup if it does not exist yet; an existing project with the same slug is reused. Empty uses the built-in default project (id \"default\") for the bootstrap enrollment token."`

	BootstrapProjectName string `name:"bootstrap-project-name" env:"PLATYPUS_BOOTSTRAP_PROJECT_NAME" placeholder:"NAME" help:"Display name for a project created by --bootstrap-project. Defaults to the slug. Ignored when the project already exists."`

	BootstrapEnrollmentToken string `name:"bootstrap-enrollment-token" env:"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN" secret:"true" placeholder:"TOKEN" help:"Reusable enrollment token registered at startup, in the form plt_<id>.<secret>. The value is the token itself (never logged); an existing row for the same token is reused."`

	BootstrapEnrollmentTokenFile string `name:"bootstrap-enrollment-token-file" env:"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_FILE" placeholder:"PATH" help:"Read --bootstrap-enrollment-token from this file (trailing newline trimmed), e.g. a Docker or Kubernetes secret. Mutually exclusive with --bootstrap-enrollment-token."`

	BootstrapEnrollmentTokenTTL time.Duration `name:"bootstrap-enrollment-token-ttl" env:"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL" default:"0s" placeholder:"DURATION" help:"Lifetime of the startup-registered enrollment token. 0 means no expiry. Ignored when --bootstrap-enrollment-token is empty."`

	BootstrapEnrollmentTokenMaxUses int `name:"bootstrap-enrollment-token-max-uses" env:"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES" default:"0" placeholder:"N" help:"Maximum redemptions of the startup-registered enrollment token. 0 means unlimited. Ignored when --bootstrap-enrollment-token is empty."`

	BootstrapEnrollmentTokenAutoApprove bool `name:"bootstrap-enrollment-token-auto-approve" env:"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE" help:"Have hosts that enroll with the startup-registered enrollment token land approved automatically, skipping manual admin approval. Ignored when --bootstrap-enrollment-token is empty."`

	// Set by Resolve; not settings.
	externalAddrDefaulted bool
	kekDefaulted          bool
}

// LogFileConfig is the optional rotating log file.
func (o *Options) LogFileConfig() log.FileConfig {
	return log.FileConfig{
		Path:       o.LogFile,
		MaxBytes:   int64(o.LogFileMaxSize) << 20,
		MaxBackups: o.LogFileMaxBackups,
	}
}

// MetricsAddr is the ops listener address, or "" when disabled
// (--metrics-listen empty or "off").
func (o *Options) MetricsAddr() string {
	if o.MetricsListen == "off" {
		return ""
	}
	return o.MetricsListen
}

// Profiling is the Pyroscope push configuration for this server.
func (o *Options) Profiling(service, version string) telemetry.Profiling {
	return telemetry.Profiling{
		URL: o.PyroscopeURL, User: o.PyroscopeUser, Password: o.PyroscopePassword, Tenant: o.PyroscopeTenant,
		Service: service, Version: version,
		URLSetting:  "--pyroscope-url (PLATYPUS_PYROSCOPE_URL)",
		UserSetting: "--pyroscope-user (PLATYPUS_PYROSCOPE_USER)",
		AuthSetting: "--pyroscope-password (PLATYPUS_PYROSCOPE_PASSWORD or _FILE)",
	}
}

// DBPath is the SQLite database path: always <data_dir>/platypus.db.
// Centralised so call sites don't accidentally derive different paths.
func (o *Options) DBPath() string { return joinPath(o.DataDir, "platypus.db") }

// DatabaseDSN is the URL/path passed to storage.OpenURL: the configured
// --database-url when set (a postgres:// or sqlite: URL), otherwise the
// default SQLite file at <data-dir>/platypus.db. Centralised so every
// entry point (serve, link-key, the migration tool) opens the same store.
func (o *Options) DatabaseDSN() string {
	if o.DatabaseURL != "" {
		return o.DatabaseURL
	}
	return o.DBPath()
}

// RecordingDir is the directory under which terminal session
// recordings are written. Always <data_dir>/recordings.
func (o *Options) RecordingDir() string { return joinPath(o.DataDir, "recordings") }

// CertPath / KeyPath name the optional custom TLS leaf locations.
// When both files exist at startup the ingress uses them; otherwise
// it self-issues a leaf from the project CA.
func (o *Options) CertPath() string { return joinPath(o.DataDir, "cert.pem") }
func (o *Options) KeyPath() string  { return joinPath(o.DataDir, "key.pem") }

// CAKEKPath is the --dev on-disk fallback for the KEK. When --dev is
// set and no --ca-kek / --ca-kek-file is given, the server reads (or
// auto-generates) the KEK from this path.
func (o *Options) CAKEKPath() string { return joinPath(o.DataDir, "ca.kek") }

// ReleasesDir is the on-disk root for agent release artifacts. Used
// by the future local-file distributor (commit 3); the current S3
// distributor doesn't read from here.
func (o *Options) ReleasesDir() string { return joinPath(o.DataDir, "releases") }
