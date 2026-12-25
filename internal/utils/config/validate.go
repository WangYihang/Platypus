package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/translate"
)

// ErrInvalid wraps every validation failure so callers can tell
// "bad configuration" from I/O errors.
var ErrInvalid = errors.New("invalid configuration")

// Check validates the resolved options and returns all problems at once, each
// with the setting and how to fix it. It is not called Validate, as kong would
// call that before secrets and defaults are resolved.
func (o *Options) Check() error {
	checks := []func() error{
		o.validateExternalAddr,
		o.validateListen,
		o.validateMetricsListen,
		o.validateSTUNListen,
		o.validateDataDir,
		o.validateDatabaseURL,
		o.validateServerCertProject,
		o.validateKEK,
		o.validateLogLevel,
		o.validateMaxRequestSize,
		o.validateLogFile,
		o.validateLLMBaseURL,
		o.validatePluginIndex,
		o.validateReleaseURL,
		o.validateDurations,
		o.validateAgentHostnames,
		o.validateTrustedProxies,
		o.validateProfiling,
		o.validateObjects,
		o.validateCluster,
		o.validateBootstrap,
		o.validateNotifications,
	}
	var errs []error
	for _, check := range checks {
		if err := check(); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%w:\n%w", ErrInvalid, errors.Join(errs...))
}

func (o *Options) validateExternalAddr() error {
	if err := checkHostPort(o.ExternalAddr, true); err != nil {
		return fmt.Errorf("--external-addr (PLATYPUS_EXTERNAL_ADDR) %q: %w; example: platypus.example.com:9443", o.ExternalAddr, err)
	}
	return nil
}

func (o *Options) validateListen() error {
	if err := checkHostPort(o.Listen, false); err != nil {
		return fmt.Errorf("--listen (PLATYPUS_LISTEN) %q: %w; example: 0.0.0.0:9443", o.Listen, err)
	}
	return nil
}

func (o *Options) validateMetricsListen() error {
	addr := o.MetricsAddr()
	if addr == "" {
		return nil
	}
	if err := checkHostPort(addr, false); err != nil {
		return fmt.Errorf("--metrics-listen (PLATYPUS_METRICS_LISTEN) %q: %w; example: 127.0.0.1:9464, or off to disable", o.MetricsListen, err)
	}
	return nil
}

func (o *Options) validateSTUNListen() error {
	if o.STUNListen == "" || o.STUNListen == "off" {
		return nil
	}
	if err := checkHostPort(o.STUNListen, false); err != nil {
		return fmt.Errorf("--stun-listen (PLATYPUS_STUN_LISTEN) %q: %w; example: 0.0.0.0:3478, or off to disable", o.STUNListen, err)
	}
	return nil
}

// checkHostPort accepts HOST:PORT with a numeric port. needHost
// rejects an empty host (agents can't dial ":9443").
func checkHostPort(addr string, needHost bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("must be HOST:PORT")
	}
	if needHost && host == "" {
		return errors.New("host is empty")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("port %q is not a number in 0-65535", port)
	}
	return nil
}

func (o *Options) validateDataDir() error {
	if strings.TrimSpace(o.DataDir) == "" {
		return errors.New("--data-dir (PLATYPUS_DATA_DIR) must not be empty")
	}
	return nil
}

// validateDatabaseURL accepts an empty value (the SQLite default), a
// postgres:// / postgresql:// URL with a host, or a sqlite:/file: SQLite
// selector. The password inside a Postgres URL is not inspected here.
func (o *Options) validateDatabaseURL() error {
	// Fewer would leave none for the web UI while agents connect.
	if n := o.DatabaseMaxConnections; n < 5 {
		return fmt.Errorf("--database-max-connections (PLATYPUS_DATABASE_MAX_CONNECTIONS) %d: at least 5", n)
	}
	raw := strings.TrimSpace(o.DatabaseURL)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("--database-url (PLATYPUS_DATABASE_URL): %w", err)
	}
	switch u.Scheme {
	case "postgres", "postgresql":
		if u.Host == "" {
			return errors.New("--database-url (PLATYPUS_DATABASE_URL): postgres URL needs a host, e.g. postgres://user:pass@db:5432/platypus")
		}
		return nil
	case "sqlite", "file":
		return nil
	default:
		return fmt.Errorf("--database-url (PLATYPUS_DATABASE_URL) %q: scheme must be postgres://, postgresql://, sqlite: or file: (empty uses the SQLite file under --data-dir)", raw)
	}
}

func (o *Options) validateServerCertProject() error {
	if strings.TrimSpace(o.ServerCertProject) == "" {
		return errors.New("--server-cert-project (PLATYPUS_SERVER_CERT_PROJECT) must not be empty")
	}
	return nil
}

// validateKEK enforces the KEK source policy:
//
//  1. --ca-kek / --ca-kek-file: must decode to 32 bytes.
//  2. --ca-kek-generate: needs --ca-kek-file to say where to write.
//  3. --dev: falls back to <data-dir>/ca.kek.
//  4. otherwise refuse: silently writing the key next to the database
//     it protects would defeat sealing the CA private keys.
func (o *Options) validateKEK() error {
	if o.CAKEKGenerate && o.CAKEKFile == "" {
		return errors.New("--ca-kek-generate (PLATYPUS_CA_KEK_GENERATE) needs --ca-kek-file (PLATYPUS_CA_KEK_FILE) to name where the key is written")
	}
	if o.CAKEK != "" {
		if err := cryptobox.ValidateKEK(o.CAKEK); err != nil {
			return errors.New("--ca-kek (PLATYPUS_CA_KEK, or the contents of --ca-kek-file) must be 64 hex characters (32 bytes); generate one with: openssl rand -hex 32")
		}
		return nil
	}
	if o.KEKGeneratePending() || o.Dev {
		return nil
	}
	return errors.New("CA key-encryption-key missing: set PLATYPUS_CA_KEK (or --ca-kek) to 64 hex characters from `openssl rand -hex 32`, " +
		"or mount it as a file and set PLATYPUS_CA_KEK_FILE; add PLATYPUS_CA_KEK_GENERATE=1 to have the server create that file on first start")
}

func (o *Options) validateLogLevel() error {
	switch strings.ToLower(o.LogLevel) {
	case "debug", "info", "warn", "error":
		return nil
	}
	return fmt.Errorf("--log-level (PLATYPUS_LOG_LEVEL) %q: must be one of debug, info, warn, error", o.LogLevel)
}

func (o *Options) validateMaxRequestSize() error {
	if n := o.MaxRequestSize; n < 1 || n > 1024 {
		return fmt.Errorf("--max-request-size (PLATYPUS_MAX_REQUEST_SIZE) %d: must be from 1 to 1024 (MiB)", n)
	}
	return nil
}

func (o *Options) validateLogFile() error {
	if o.LogFileMaxSize < 1 {
		return fmt.Errorf("--log-file-max-size (PLATYPUS_LOG_FILE_MAX_SIZE) %d: must be at least 1 (MiB)", o.LogFileMaxSize)
	}
	if o.LogFileMaxBackups < 0 {
		return fmt.Errorf("--log-file-max-backups (PLATYPUS_LOG_FILE_MAX_BACKUPS) %d: must not be negative", o.LogFileMaxBackups)
	}
	return nil
}

func (o *Options) validateLLMBaseURL() error {
	if err := checkURL(o.LLMBaseURL, "http", "https"); err != nil {
		return fmt.Errorf("--llm-base-url (PLATYPUS_LLM_BASE_URL) %q: %w", o.LLMBaseURL, err)
	}
	return nil
}

func (o *Options) validatePluginIndex() error {
	if o.PluginIndex == "" {
		return nil
	}
	if err := checkURL(o.PluginIndex, "http", "https", "file"); err != nil {
		return fmt.Errorf("--plugin-index (PLATYPUS_PLUGIN_INDEX) %q: %w", o.PluginIndex, err)
	}
	return nil
}

func (o *Options) validateReleaseURL() error {
	if o.ReleaseURL == "" || o.ReleaseURL == "off" {
		return nil
	}
	if err := checkURL(o.ReleaseURL, "http", "https"); err != nil {
		return fmt.Errorf("--release-url (PLATYPUS_RELEASE_URL) %q: %w; or off to disable downloads", o.ReleaseURL, err)
	}
	return nil
}

// SMTP is the mail server, nil without one.
func (o *Options) SMTP() *notify.SMTP {
	if o.SMTPAddress == "" {
		return nil
	}
	return &notify.SMTP{Address: o.SMTPAddress, TLS: o.SMTPTLS, Username: o.SMTPUsername, Password: o.SMTPPassword, From: o.SMTPFrom}
}

func (o *Options) validateSMTP() error {
	server := o.SMTP()
	if server == nil {
		if o.SMTPUsername != "" || o.SMTPFrom != "" {
			return errors.New("--smtp-username and --smtp-from do nothing without --smtp-address (PLATYPUS_SMTP_ADDRESS)")
		}
		return nil
	}
	if o.SMTPHourlyLimit < 1 {
		return fmt.Errorf("--smtp-hourly-limit (PLATYPUS_SMTP_HOURLY_LIMIT) %d: must be at least 1", o.SMTPHourlyLimit)
	}
	return server.Check()
}

// checkURL requires an absolute URL with one of the given schemes.
func checkURL(raw string, schemes ...string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	for _, s := range schemes {
		if u.Scheme == s && (u.Host != "" || s == "file") {
			return nil
		}
	}
	return fmt.Errorf("must be an absolute %s URL", strings.Join(schemes, "/"))
}

func (o *Options) validateDurations() error {
	var errs []error
	if o.ResumablePause < 0 {
		errs = append(errs, fmt.Errorf("--resumable-pause (PLATYPUS_RESUMABLE_PAUSE) %s: must not be negative", o.ResumablePause))
	}
	if o.AgentCertTTL < pki.MinAgentCertTTL {
		errs = append(errs, fmt.Errorf("--agent-cert-ttl (PLATYPUS_AGENT_CERT_TTL) %s: must be at least %s; example: 2160h (90 days)", o.AgentCertTTL, pki.MinAgentCertTTL))
	}
	return errors.Join(errs...)
}

// validateTrustedProxies accepts IP addresses and CIDR ranges, and
// refuses a range that trusts every address.
func (o *Options) validateTrustedProxies() error {
	var errs []error
	for _, p := range o.TrustedProxies {
		p = strings.TrimSpace(p)
		if ip := net.ParseIP(p); ip != nil {
			continue
		}
		_, n, err := net.ParseCIDR(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("--trusted-proxy (PLATYPUS_TRUSTED_PROXIES) %q: not an IP address or CIDR range; example: 10.0.0.0/8", p))
			continue
		}
		if ones, _ := n.Mask.Size(); ones == 0 {
			errs = append(errs, fmt.Errorf("--trusted-proxy (PLATYPUS_TRUSTED_PROXIES) %q trusts every address, so any client could set its own address; name the proxies' range instead", p))
		}
	}
	return errors.Join(errs...)
}

// validateAgentHostnames accepts bare hostnames or IP literals: no
// scheme, path, port or whitespace.
func (o *Options) validateAgentHostnames() error {
	for _, h := range o.AgentHostnames {
		if strings.TrimSpace(h) == "" || strings.ContainsAny(h, " \t/@") {
			return fmt.Errorf("--agent-hostname (PLATYPUS_AGENT_HOSTNAMES) %q: must be a bare hostname or IP address, e.g. platypus.example.com", h)
		}
		if _, _, err := net.SplitHostPort(h); err == nil {
			return fmt.Errorf("--agent-hostname (PLATYPUS_AGENT_HOSTNAMES) %q: drop the port; give the hostname only", h)
		}
	}
	return nil
}

// validateProfiling checks the Pyroscope push settings (the
// service name and version do not matter here).
func (o *Options) validateProfiling() error {
	return o.Profiling("", "").Validate()
}

// bootstrapProjectSlugPattern mirrors the projects API's slug rule so
// an invalid --bootstrap-project fails at startup rather than silently
// producing an unusable project.
var bootstrapProjectSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func (o *Options) validateBootstrap() error {
	errs := []error{
		o.validateBootstrapAdmin(),
		o.validateBootstrapProject(),
		o.validateBootstrapToken(),
	}
	return errors.Join(errs...)
}

func (o *Options) validateBootstrapAdmin() error {
	username := strings.TrimSpace(o.BootstrapAdminUsername)
	if username == "" && o.BootstrapAdminPassword == "" {
		return nil
	}
	if username == "" {
		return errors.New("--bootstrap-admin-username (PLATYPUS_BOOTSTRAP_ADMIN_USERNAME) is required when --bootstrap-admin-password is set")
	}
	if username == "system" {
		return errors.New("--bootstrap-admin-username (PLATYPUS_BOOTSTRAP_ADMIN_USERNAME) must not be the reserved name \"system\"")
	}
	if o.BootstrapAdminPassword == "" {
		return errors.New("--bootstrap-admin-password (PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD or _FILE) is required when --bootstrap-admin-username is set")
	}
	return nil
}

func (o *Options) validateBootstrapProject() error {
	var errs []error
	if o.BootstrapProject != "" && !bootstrapProjectSlugPattern.MatchString(o.BootstrapProject) {
		errs = append(errs, fmt.Errorf("--bootstrap-project (PLATYPUS_BOOTSTRAP_PROJECT) %q: slug must match %s", o.BootstrapProject, bootstrapProjectSlugPattern.String()))
	}
	if o.BootstrapProjectName != "" && o.BootstrapProject == "" {
		errs = append(errs, errors.New("--bootstrap-project-name (PLATYPUS_BOOTSTRAP_PROJECT_NAME) requires --bootstrap-project (PLATYPUS_BOOTSTRAP_PROJECT)"))
	}
	return errors.Join(errs...)
}

func (o *Options) validateBootstrapToken() error {
	var errs []error
	raw := strings.TrimSpace(o.BootstrapEnrollmentToken)
	if raw != "" {
		if err := validateBootstrapEnrollmentToken(raw); err != nil {
			errs = append(errs, fmt.Errorf("--bootstrap-enrollment-token (PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN): %w", err))
		}
	}
	if o.BootstrapEnrollmentTokenTTL < 0 {
		errs = append(errs, fmt.Errorf("--bootstrap-enrollment-token-ttl (PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL) %s: must not be negative (0 means no expiry)", o.BootstrapEnrollmentTokenTTL))
	}
	if o.BootstrapEnrollmentTokenMaxUses < 0 {
		errs = append(errs, fmt.Errorf("--bootstrap-enrollment-token-max-uses (PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES) %d: must not be negative (0 means unlimited)", o.BootstrapEnrollmentTokenMaxUses))
	}
	if raw == "" && (o.BootstrapEnrollmentTokenTTL != 0 || o.BootstrapEnrollmentTokenMaxUses != 0 || o.BootstrapEnrollmentTokenAutoApprove) {
		errs = append(errs, errors.New("--bootstrap-enrollment-token-ttl/max-uses/auto-approve require --bootstrap-enrollment-token (PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN=plt_...)"))
	}
	return errors.Join(errs...)
}

func validateBootstrapEnrollmentToken(raw string) error {
	if _, err := enrollment.Parse(raw); err != nil {
		return errors.New("must be a valid plt_<id>.<secret> token (use a token generated for Platypus)")
	}
	return nil
}

func (o *Options) validateNotifications() error {
	if err := checkURL(strings.TrimSpace(o.WebURL), "http", "https"); err != nil {
		return fmt.Errorf("--web-url (PLATYPUS_WEB_URL): %w", err)
	}
	if err := notify.ValidatePresenceTemplates(o.NotifyTitleTemplate, o.NotifyBodyTemplate); err != nil {
		return fmt.Errorf("--notify-title-template (PLATYPUS_NOTIFY_TITLE_TEMPLATE) / --notify-body-template (PLATYPUS_NOTIFY_BODY_TEMPLATE): %w", err)
	}
	if _, known := translate.Parse(o.NotifyLanguage); !known {
		return fmt.Errorf("--notify-language (PLATYPUS_NOTIFY_LANGUAGE) must be %s or %s", translate.English, translate.Chinese)
	}
	if _, err := notify.ParseAllowed(o.AllowInternalAddress); err != nil {
		return fmt.Errorf("%s (PLATYPUS_ALLOW_INTERNAL_ADDRESS): %w", notify.AllowFlag, err)
	}
	if _, err := notify.ParseProxies(o.AlertChannelProxy); err != nil {
		return fmt.Errorf("%s (PLATYPUS_ALERT_CHANNEL_PROXY): %w", notify.ProxyFlag, err)
	}
	if o.TelegramAPIURL != "" {
		if err := checkURL(o.TelegramAPIURL, "http", "https"); err != nil {
			return fmt.Errorf("--telegram-api-url (PLATYPUS_TELEGRAM_API_URL): %w", err)
		}
	}
	if err := o.validateSMTP(); err != nil {
		return err
	}
	webhook := strings.TrimSpace(o.FeishuWebhook)
	if webhook == "" {
		if strings.TrimSpace(o.FeishuWebhookSecret) != "" {
			return errors.New("--feishu-webhook-secret (PLATYPUS_FEISHU_WEBHOOK_SECRET) requires --feishu-webhook (PLATYPUS_FEISHU_WEBHOOK)")
		}
		return nil
	}
	if err := checkURL(webhook, "http", "https"); err != nil {
		return fmt.Errorf("--feishu-webhook (PLATYPUS_FEISHU_WEBHOOK): %w", err)
	}
	return nil
}
