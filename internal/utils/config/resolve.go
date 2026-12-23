package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"

	"github.com/WangYihang/Platypus/internal/notify"
	"github.com/WangYihang/Platypus/internal/utils/secretfile"
)

// PostParse resolves derived values and *_FILE secrets, then
// validates the result. Called once after kong has parsed flags, env
// and the config file, so the rest of the program sees a
// fully-resolved, known-good struct.
func (o *Options) PostParse() error {
	if err := o.Resolve(); err != nil {
		return err
	}
	return o.Check()
}

// Resolve fills derived defaults that depend on other fields and
// loads every *_FILE secret. It has no side effects beyond reading
// files and must run exactly once per parse.
func (o *Options) Resolve() error {
	o.resolveExternalAddr()
	o.resolveWebURL()
	o.resolveKEKDefault()
	o.resolveUsageStatistics()
	if err := o.resolveListen(); err != nil {
		return err
	}
	if err := o.resolveCAKEK(); err != nil {
		return err
	}
	key, err := secretfile.Resolve("--llm-api-key", o.LLMAPIKey, o.LLMAPIKeyFile)
	if err != nil {
		return err
	}
	o.LLMAPIKey = key
	feishuWebhook, err := secretfile.Resolve("--feishu-webhook", o.FeishuWebhook, o.FeishuWebhookFile)
	if err != nil {
		return err
	}
	o.FeishuWebhook = feishuWebhook
	feishuSecret, err := secretfile.Resolve("--feishu-webhook-secret", o.FeishuWebhookSecret, o.FeishuWebhookSecretFile)
	if err != nil {
		return err
	}
	o.FeishuWebhookSecret = feishuSecret
	channelProxy, err := secretfile.Resolve(notify.ProxyFlag, o.AlertChannelProxy, o.AlertChannelProxyFile)
	if err != nil {
		return err
	}
	o.AlertChannelProxy = channelProxy
	smtpPassword, err := secretfile.Resolve("--smtp-password", o.SMTPPassword, o.SMTPPasswordFile)
	if err != nil {
		return err
	}
	o.SMTPPassword = smtpPassword
	pw, err := secretfile.Resolve("--pyroscope-password", o.PyroscopePassword, o.PyroscopePasswordFile)
	if err != nil {
		return err
	}
	o.PyroscopePassword = pw
	adminPW, err := secretfile.Resolve("--bootstrap-admin-password", o.BootstrapAdminPassword, o.BootstrapAdminPasswordFile)
	if err != nil {
		return err
	}
	o.BootstrapAdminPassword = adminPW
	bootstrapToken, err := secretfile.Resolve("--bootstrap-enrollment-token", o.BootstrapEnrollmentToken, o.BootstrapEnrollmentTokenFile)
	if err != nil {
		return err
	}
	o.BootstrapEnrollmentToken = bootstrapToken
	if err := o.resolveDatabaseURL(); err != nil {
		return err
	}
	if err := o.resolveReplica(); err != nil {
		return err
	}
	return o.resolveObjectsSecrets()
}

// resolveDatabaseURL loads --database-url-file.
func (o *Options) resolveDatabaseURL() error {
	dbURL, err := secretfile.Resolve("--database-url", o.DatabaseURL, o.DatabaseURLFile)
	if err != nil {
		return err
	}
	o.DatabaseURL = dbURL
	return nil
}

// resolveObjectsSecrets loads the S3 credential *_FILE settings.
func (o *Options) resolveObjectsSecrets() error {
	id, err := secretfile.Resolve("--objects-s3-access-key-id", o.ObjectsS3AccessKeyID, o.ObjectsS3AccessKeyIDFile)
	if err != nil {
		return err
	}
	o.ObjectsS3AccessKeyID = id
	secret, err := secretfile.Resolve("--objects-s3-secret-access-key", o.ObjectsS3SecretAccessKey, o.ObjectsS3SecretAccessKeyFile)
	if err != nil {
		return err
	}
	o.ObjectsS3SecretAccessKey = secret
	return nil
}

// DefaultPort is the port of the derived --external-addr default without
// --listen.
const DefaultPort = "9443"

// ExternalAddrDefaulted is set by Resolve when --external-addr was not
// given and the server picked one; main logs it so the operator knows
// which address install links will carry.
func (o *Options) ExternalAddrDefaulted() bool { return o.externalAddrDefaulted }

// KEKDefaulted reports whether Resolve fell back to generating the KEK
// at <data-dir>/ca.kek because no KEK source was configured.
func (o *Options) KEKDefaulted() bool { return o.kekDefaulted }

// DefaultWebURL is the Web UI address without --web-url.
func (o *Options) DefaultWebURL() string { return "https://" + o.ExternalAddr }

// resolveWebURL trims the Web UI base URL and defaults it to the
// server's public HTTPS address when unset.
func (o *Options) resolveWebURL() {
	o.WebURL = strings.TrimRight(strings.TrimSpace(o.WebURL), "/")
	if o.WebURL == "" {
		o.WebURL = o.DefaultWebURL()
	}
}

// resolveExternalAddr derives --external-addr when it is empty: the
// address of the interface that routes to the internet, else
// localhost, on DefaultPort. This lets a bare `platypus-server` start;
// install links then point at that address until it is set explicitly.
// With --listen it is the port of that, and its host unless that means
// every interface: nothing listens elsewhere.
func (o *Options) resolveExternalAddr() {
	if o.ExternalAddr != "" {
		return
	}
	// A --listen that is no HOST:PORT is refused by validateListen.
	host, port, _ := net.SplitHostPort(o.Listen)
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = DetectHost()
	}
	if port == "" || port == "0" {
		port = DefaultPort
	}
	o.ExternalAddr = net.JoinHostPort(host, port)
	o.externalAddrDefaulted = true
}

// DetectHost returns the IP of the interface the kernel would use to
// reach the public internet, or "localhost". Dialing UDP only selects
// a route; no packet is sent.
func DetectHost() string {
	conn, err := net.Dial("udp", "192.0.2.1:9") // TEST-NET-1, never answered
	if err != nil {
		return "localhost"
	}
	defer func() { _ = conn.Close() }()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP.IsUnspecified() || addr.IP.IsLoopback() {
		return "localhost"
	}
	return addr.IP.String()
}

// resolveKEKDefault makes a bare start work: with no --ca-kek,
// --ca-kek-file or --dev, the KEK is generated at <data-dir>/ca.kek
// (mode 0600) on first start and reused afterwards. main warns about
// it, as the key then sits next to the database it protects.
func (o *Options) resolveKEKDefault() {
	if o.CAKEK != "" || o.CAKEKFile != "" || o.Dev {
		return
	}
	o.CAKEKFile = o.CAKEKPath()
	o.CAKEKGenerate = true
	o.kekDefaulted = true
}

// resolveUsageStatistics follows DO_NOT_TRACK, which other programs know too.
func (o *Options) resolveUsageStatistics() {
	switch strings.ToLower(os.Getenv("DO_NOT_TRACK")) {
	case "", "0", "false":
	default:
		o.UsageStatistics = false
	}
}

// resolveListen defaults --listen to 0.0.0.0:<external port>.
// Operators behind a reverse proxy (where external port != bind port)
// set --listen explicitly; everyone else gets the same port on both
// sides.
func (o *Options) resolveListen() error {
	if o.Listen != "" {
		return nil
	}
	_, port, err := net.SplitHostPort(o.ExternalAddr)
	if err != nil {
		return fmt.Errorf("--external-addr must be host:port: %w", err)
	}
	o.Listen = "0.0.0.0:" + port
	return nil
}

// resolveCAKEK loads --ca-kek-file into CAKEK. With --ca-kek-generate
// a missing file is not an error: the server creates it on first
// start (see KEKGeneratePending).
func (o *Options) resolveCAKEK() error {
	if o.KEKGeneratePending() {
		return nil
	}
	kek, err := secretfile.Resolve("--ca-kek", o.CAKEK, o.CAKEKFile)
	if err != nil {
		return err
	}
	o.CAKEK = kek
	return nil
}

// KEKGeneratePending reports whether --ca-kek-generate is set and the
// --ca-kek-file it names does not exist yet, i.e. the server must
// create the key at startup.
func (o *Options) KEKGeneratePending() bool {
	if !o.CAKEKGenerate || o.CAKEKFile == "" || o.CAKEK != "" {
		return false
	}
	_, err := os.Stat(o.CAKEKFile)
	return errors.Is(err, fs.ErrNotExist)
}
