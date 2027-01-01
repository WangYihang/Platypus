package config_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/llm"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Precedence: flag > env > config file > default, checked per layer
// on the same setting.
func TestPrecedence(t *testing.T) {
	file := writeTemp(t, "c.yaml", "external-addr: file:1\ndata-dir: /from/file\n")
	base := map[string]string{"PLATYPUS_CA_KEK": testKEK}

	cases := []struct {
		name string
		argv []string
		env  map[string]string
		want string
	}{
		{"default", []string{"--external-addr", "a:1"}, nil, "./data"},
		{"file over default", []string{"--config", file}, nil, "/from/file"},
		{"env over file", []string{"--config", file}, map[string]string{"PLATYPUS_DATA_DIR": "/from/env"}, "/from/env"},
		{"flag over env", []string{"--config", file, "--data-dir", "/from/flag"}, map[string]string{"PLATYPUS_DATA_DIR": "/from/env"}, "/from/flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := base
			for k, v := range c.env {
				env = withEnv(env, k, v)
			}
			opts, err := parseArgs(t, c.argv, env)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if opts.DataDir != c.want {
				t.Errorf("DataDir = %q; want %q", opts.DataDir, c.want)
			}
		})
	}
}

// The config file satisfies required settings, accepts snake_case
// keys and typed values, and can be named by PLATYPUS_CONFIG.
func TestConfigFileViaEnv(t *testing.T) {
	file := writeTemp(t, "c.yaml", "external_addr: file.example:9443\nresumable-pause: 9s\nca-kek-generate: true\nca-kek-file: /nonexistent/kek\n")
	opts, err := parseArgs(t, nil, map[string]string{"PLATYPUS_CONFIG": file})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.ExternalAddr != "file.example:9443" || opts.ResumablePause.String() != "9s" || !opts.CAKEKGenerate {
		t.Errorf("file values not applied: %+v", opts)
	}
	if opts.Listen != "0.0.0.0:9443" {
		t.Errorf("Listen = %q; derived default should use the file's external-addr", opts.Listen)
	}
}

func TestConfigFileErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key": "external-addr: a:1\nexternal-adr: typo:1\n",
		"config key":  "external-addr: a:1\nconfig: other.yaml\n",
		"not yaml":    "external-addr: [unterminated\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			file := writeTemp(t, "c.yaml", content)
			_, err := parseArgs(t, []string{"--config", file}, map[string]string{"PLATYPUS_CA_KEK": testKEK})
			if _, ok := errors.AsType[*config.FileError](err); !ok {
				t.Fatalf("want *config.FileError, got %v", err)
			}
		})
	}
	_, err := parseArgs(t, []string{"--config", "/nonexistent/c.yaml", "--external-addr", "a:1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "/nonexistent/c.yaml") {
		t.Errorf("missing config file: want error naming the path, got %v", err)
	}
}

// *_FILE variants: value read from the file with the trailing newline
// trimmed; setting both the value and the file is an error.
func TestSecretFiles(t *testing.T) {
	kekFile := writeTemp(t, "kek", testKEK+"\n")
	keyFile := writeTemp(t, "llm", "sk-test\r\n")
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR":    "a:1",
		"PLATYPUS_CA_KEK_FILE":      kekFile,
		"PLATYPUS_LLM_API_KEY_FILE": keyFile,
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.CAKEK != testKEK {
		t.Errorf("CAKEK = %q; want file contents without newline", opts.CAKEK)
	}
	if opts.LLMAPIKey != "sk-test" {
		t.Errorf("LLMAPIKey = %q; want sk-test", opts.LLMAPIKey)
	}
}

func TestSecretFileConflicts(t *testing.T) {
	kekFile := writeTemp(t, "kek", testKEK)
	cases := map[string]map[string]string{
		"ca-kek": {"PLATYPUS_CA_KEK": testKEK, "PLATYPUS_CA_KEK_FILE": kekFile},
		"llm-api-key": {
			"PLATYPUS_CA_KEK": testKEK, "PLATYPUS_LLM_API_KEY": "x", "PLATYPUS_LLM_API_KEY_FILE": kekFile,
		},
		"ca-kek-file missing": {"PLATYPUS_CA_KEK_FILE": "/nonexistent/kek"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseFromEnv(t, withEnv(env, "PLATYPUS_EXTERNAL_ADDR", "a:1"))
			if err == nil || !strings.Contains(err.Error(), "--"+strings.Fields(name)[0]) {
				t.Fatalf("want error naming --%s, got %v", name, err)
			}
		})
	}
}

// --ca-kek-generate tolerates a missing --ca-kek-file (the server
// creates it at startup) but needs the file path to be set.
func TestCAKEKGenerate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca.kek")
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR":   "a:1",
		"PLATYPUS_CA_KEK_FILE":     path,
		"PLATYPUS_CA_KEK_GENERATE": "1",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !opts.KEKGeneratePending() || opts.CAKEK != "" {
		t.Errorf("want generation pending and no key yet; pending=%v", opts.KEKGeneratePending())
	}

	_, err = parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR":   "a:1",
		"PLATYPUS_DEV":             "1",
		"PLATYPUS_CA_KEK_GENERATE": "1",
	})
	if err == nil || !strings.Contains(err.Error(), "--ca-kek-file") {
		t.Errorf("generate without file: want error naming --ca-kek-file, got %v", err)
	}
}

// Without any KEK source the server generates <data-dir>/ca.kek on
// first start (and says so); --dev keeps its own fallback.
func TestKEKDefaultsToDataDir(t *testing.T) {
	dir := t.TempDir()
	opts, err := parseArgs(t, []string{"--external-addr", "a:1", "--data-dir", dir}, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !opts.KEKDefaulted() || !opts.CAKEKGenerate || opts.CAKEKFile != opts.CAKEKPath() {
		t.Fatalf("want generate at %s; got file=%q generate=%v defaulted=%v",
			opts.CAKEKPath(), opts.CAKEKFile, opts.CAKEKGenerate, opts.KEKDefaulted())
	}
	dev, err := parseArgs(t, []string{"--external-addr", "a:1", "--dev"}, nil)
	if err != nil {
		t.Fatalf("--dev: %v", err)
	}
	if dev.KEKDefaulted() || dev.CAKEKFile != "" {
		t.Errorf("--dev should keep its own fallback, got file=%q", dev.CAKEKFile)
	}
	explicit, err := parseArgs(t, []string{"--external-addr", "a:1", "--ca-kek", strings.Repeat("ab", 32)}, nil)
	if err != nil || explicit.KEKDefaulted() {
		t.Errorf("explicit --ca-kek: err=%v defaulted=%v", err, explicit.KEKDefaulted())
	}
}

func TestKEKWithData(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "ca.kek")
	key := strings.Repeat("ab", 32)
	for _, file := range []string{outside, filepath.Join(dir, "keys.hex")} {
		if err := os.WriteFile(file, []byte(key), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		args []string
		want bool
	}{
		"by default":        {nil, true},
		"--dev":             {[]string{"--dev"}, true},
		"a file in there":   {[]string{"--ca-kek-file", filepath.Join(dir, "keys.hex")}, true},
		"a file elsewhere":  {[]string{"--ca-kek-file", outside}, false},
		"given as a value":  {[]string{"--ca-kek", key}, false},
		"a value and --dev": {[]string{"--dev", "--ca-kek", key}, false},
	} {
		opts, err := parseArgs(t, append([]string{"--external-addr", "a:1", "--data-dir", dir}, c.args...), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if opts.KEKWithData() != c.want {
			t.Errorf("%s: %v, want %v", name, opts.KEKWithData(), c.want)
		}
	}
}

// Validation reports every problem at once, each naming its setting.
func TestValidationCollectsAllErrors(t *testing.T) {
	_, err := parseArgs(t, []string{
		"--external-addr", ":1",
		"--listen", "0.0.0.0:http",
		"--ca-kek", "deadbeef",
		"--log-level", "loud",
		"--plugin-index", "ftp://x/index.json",
		"--llm-base-url", "not a url",
		"--resumable-pause=-1s",
		"--database-max-connections", "4",
	}, nil)
	if !errors.Is(err, config.ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
	for _, name := range []string{"--external-addr", "--listen", "--ca-kek", "--log-level", "--plugin-index", "--llm-base-url", "--resumable-pause", "--database-max-connections"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s:\n%v", name, err)
		}
	}
}

func TestValidConfigurationsPass(t *testing.T) {
	_, err := parseArgs(t, []string{
		"--external-addr", "platypus.example.com:9443",
		"--log-level", "DEBUG",
		"--plugin-index", "file:///app/data/plugin-marketplace/index.json",
		"--llm-base-url", "http://localhost:11434/v1",
		"--plugin-index-refresh-interval", "0",
	}, map[string]string{"PLATYPUS_CA_KEK": testKEK})
	if err != nil {
		t.Fatal(err)
	}
}

// config print shows every setting by name, redacts secrets, and
// produces YAML that parses back.
func TestPrintRedactsSecrets(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_EXTERNAL_ADDR": "a:1",
		"PLATYPUS_LLM_API_KEY":   "sk-very-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := config.Print(&buf, opts); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "sk-very-secret") || strings.Contains(out, testKEK) {
		t.Fatalf("secret leaked:\n%s", out)
	}
	got := map[string]any{}
	if err := yaml.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("output is not YAML: %v\n%s", err, out)
	}
	want := map[string]any{
		"external-addr": "a:1", "listen": "0.0.0.0:1", "llm-api-key": config.Redacted,
		"ca-kek": config.Redacted, "resumable-pause": "5s",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v; want %v", k, got[k], v)
		}
	}
	if len(got) != len(config.Fields(&config.Options{})) {
		t.Errorf("printed %d settings; want every field", len(got))
	}
}

// The LLM defaults in the struct tags must match the llm package's,
// which still applies them when the server passes empty values.
func TestLLMDefaultsMatchClient(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{"PLATYPUS_EXTERNAL_ADDR": "a:1"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.LLMBaseURL != llm.DefaultBaseURL || opts.LLMModel != llm.DefaultModel {
		t.Errorf("defaults %q/%q drifted from llm %q/%q", opts.LLMBaseURL, opts.LLMModel, llm.DefaultBaseURL, llm.DefaultModel)
	}
}

// Every secret has a <name>-file sibling with a matching _FILE env.
func TestSecretsHaveFileVariants(t *testing.T) {
	byName := map[string]config.Field{}
	fields := config.Fields(&config.Options{})
	for _, f := range fields {
		byName[f.Name] = f
	}
	for _, f := range fields {
		if !f.Secret {
			continue
		}
		file, ok := byName[f.Name+"-file"]
		if !ok || file.Env != f.Env+"_FILE" {
			t.Errorf("secret %s lacks a %s-file / %s_FILE variant", f.Name, f.Name, f.Env)
		}
	}
}

// docs/configuration.md is generated from the option structs; fail
// when someone changes a flag without regenerating it.
func TestReferenceDocUpToDate(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "configuration.md")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != config.Markdown() {
		t.Fatalf("%s is stale; regenerate with: go generate ./internal/utils/config", path)
	}
}

// The Chinese reference is written by hand: without this, a new option
// or a changed default would be missing there unnoticed.
func TestChineseReferenceHasEveryOption(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "zh", "configuration.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	got, want := optionRows(string(raw)), optionRows(config.Markdown())
	for i := range max(len(got), len(want)) {
		g, w := "nothing", "nothing"
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			t.Fatalf("%s, option %d: has %s, want %s (flag, variable, default)", path, i+1, g, w)
		}
	}
}

var codeSpan = regexp.MustCompile("`[^`]*`")

// optionRows returns the flag, variable and default of every row, without
// the words around them, which are translated.
func optionRows(doc string) []string {
	var rows []string
	for line := range strings.Lines(doc) {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cells := strings.SplitN(line, "|", 5)[1:4]
		for i, c := range cells {
			cells[i] = codeSpan.FindString(c)
		}
		rows = append(rows, strings.Join(cells, " | "))
	}
	return rows
}

// --metrics-listen defaults to loopback; an empty value or "off" from
// any source disables the ops listener.
func TestMetricsListen(t *testing.T) {
	file := writeTemp(t, "c.yaml", "metrics-listen: \"\"\n")
	base := map[string]string{"PLATYPUS_CA_KEK": testKEK}
	cases := []struct {
		name string
		argv []string
		env  map[string]string
		want string
	}{
		{"default", nil, nil, "127.0.0.1:9464"},
		{"flag empty", []string{"--metrics-listen", ""}, nil, ""},
		{"flag off", []string{"--metrics-listen", "off"}, nil, ""},
		{"env empty", nil, map[string]string{"PLATYPUS_METRICS_LISTEN": ""}, ""},
		{"env cluster", nil, map[string]string{"PLATYPUS_METRICS_LISTEN": "0.0.0.0:9464"}, "0.0.0.0:9464"},
		{"file empty", []string{"--config", file}, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := withEnv(base, "PLATYPUS_EXTERNAL_ADDR", "a:1")
			for k, v := range c.env {
				env = withEnv(env, k, v)
			}
			opts, err := parseArgs(t, c.argv, env)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got := opts.MetricsAddr(); got != c.want {
				t.Errorf("MetricsAddr = %q; want %q", got, c.want)
			}
			if err := opts.Check(); err != nil {
				t.Errorf("Check: %v", err)
			}
		})
	}

	_, err := parseArgs(t, []string{"--metrics-listen", "nonsense"}, withEnv(base, "PLATYPUS_EXTERNAL_ADDR", "a:1"))
	if err == nil || !strings.Contains(err.Error(), "--metrics-listen") {
		t.Errorf("parse = %v; want a --metrics-listen error", err)
	}
}

// Pyroscope push settings: off by default, the password from a
// *_FILE secret, and bad combinations refused with the setting named.
func TestPyroscopeSettings(t *testing.T) {
	base := map[string]string{"PLATYPUS_CA_KEK": testKEK, "PLATYPUS_EXTERNAL_ADDR": "a:1"}
	opts, err := parseArgs(t, nil, base)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Profiling("platypus-server", "v").Enabled() {
		t.Error("profiling push on by default")
	}

	pwFile := writeTemp(t, "pw", "s3cret\n")
	env := withEnv(withEnv(withEnv(withEnv(base,
		"PLATYPUS_PYROSCOPE_URL", "https://profiles.example.net"),
		"PLATYPUS_PYROSCOPE_USER", "123456"),
		"PLATYPUS_PYROSCOPE_PASSWORD_FILE", pwFile),
		"PLATYPUS_PYROSCOPE_TENANT", "team-a")
	opts, err = parseArgs(t, nil, env)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	p := opts.Profiling("platypus-server", "v1")
	if !p.Enabled() || p.Password != "s3cret" || p.User != "123456" || p.Tenant != "team-a" || p.Service != "platypus-server" {
		t.Errorf("Profiling = %+v", p)
	}

	for name, bad := range map[string]map[string]string{
		"bad url":       {"PLATYPUS_PYROSCOPE_URL": "pyroscope:4040"},
		"user only":     {"PLATYPUS_PYROSCOPE_URL": "http://p:4040", "PLATYPUS_PYROSCOPE_USER": "u"},
		"creds, no url": {"PLATYPUS_PYROSCOPE_USER": "u", "PLATYPUS_PYROSCOPE_PASSWORD": "p"},
		"both secrets":  {"PLATYPUS_PYROSCOPE_PASSWORD": "p", "PLATYPUS_PYROSCOPE_PASSWORD_FILE": pwFile},
	} {
		env := base
		for k, v := range bad {
			env = withEnv(env, k, v)
		}
		if _, err := parseArgs(t, nil, env); err == nil || !strings.Contains(err.Error(), "pyroscope") {
			t.Errorf("%s: parse = %v; want a pyroscope error", name, err)
		}
	}
}

func TestWebURL(t *testing.T) {
	for given, want := range map[string]string{"": "https://a:1", "https://ui.example.com/": "https://ui.example.com"} {
		opts, err := parseFromEnv(t, map[string]string{"PLATYPUS_EXTERNAL_ADDR": "a:1", "PLATYPUS_WEB_URL": given})
		if err != nil || opts.WebURL != want {
			t.Errorf("%q gives %q, %v; want %q", given, opts.WebURL, err, want)
		}
	}
	if _, err := parseFromEnv(t, map[string]string{"PLATYPUS_WEB_URL": "not-a-url"}); err == nil {
		t.Error("not a URL, and taken")
	}
}

// A server that still has the settings of the removed bot starts and names them.
func TestOldBotSettings(t *testing.T) {
	opts, err := parseFromEnv(t, map[string]string{"PLATYPUS_NOTIFY_BODY_TEMPLATE": "{{.Bogus}}"})
	if err != nil || opts.OldBotSettings() != nil {
		t.Fatalf("without an address: %v, %v", opts.OldBotSettings(), err)
	}
	opts, err = parseFromEnv(t, map[string]string{"PLATYPUS_FEISHU_WEBHOOK_FILE": "/not/there"}) // and the template above
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(opts.OldBotSettings(), " "); got != "--feishu-webhook-file --notify-body-template" {
		t.Errorf("named %q", got)
	}
}

// Startup bootstrap settings: password secret file support, pair
// validation, project slug rules, and 0 meaning "no limit" (allowed).
func TestBootstrapConfig(t *testing.T) {
	const token = "plt_aaaaaaaaaaaaaaaaaaaa.aaaaaaaaaaaaaaaaaaaa"
	pwFile := writeTemp(t, "admin.pw", "s3cret\n")
	opts, err := parseFromEnv(t, map[string]string{
		"PLATYPUS_BOOTSTRAP_ADMIN_USERNAME":                "admin",
		"PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD_FILE":           pwFile,
		"PLATYPUS_BOOTSTRAP_PROJECT":                       "acme",
		"PLATYPUS_BOOTSTRAP_PROJECT_NAME":                  "Acme",
		"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN":              token,
		"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL":          "0s",
		"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES":     "0",
		"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_AUTO_APPROVE": "1",
	})
	if err != nil {
		t.Fatalf("parse bootstrap env: %v", err)
	}
	if opts.BootstrapAdminPassword != "s3cret" {
		t.Errorf("BootstrapAdminPassword = %q; want file content", opts.BootstrapAdminPassword)
	}
	if opts.BootstrapProject != "acme" || opts.BootstrapProjectName != "Acme" ||
		opts.BootstrapEnrollmentToken != token || opts.BootstrapEnrollmentTokenTTL != 0 ||
		opts.BootstrapEnrollmentTokenMaxUses != 0 || !opts.BootstrapEnrollmentTokenAutoApprove {
		t.Errorf("bootstrap options not parsed: %+v", opts)
	}

	bad := map[string]map[string]string{
		"password without username": {"PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD": "x"},
		"username without password": {"PLATYPUS_BOOTSTRAP_ADMIN_USERNAME": "admin"},
		"reserved username":         {"PLATYPUS_BOOTSTRAP_ADMIN_USERNAME": "system", "PLATYPUS_BOOTSTRAP_ADMIN_PASSWORD": "x"},
		"bad project slug":          {"PLATYPUS_BOOTSTRAP_PROJECT": "Bad Slug"},
		"name without project":      {"PLATYPUS_BOOTSTRAP_PROJECT_NAME": "Acme"},
		"legacy bool token":         {"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN": "true"},
		"malformed token":           {"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN": "plt_onlyid"},
		"negative ttl":              {"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN": token, "PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL": "-1s"},
		"negative max uses":         {"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN": token, "PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_MAX_USES": "-1"},
		"ttl without token flag":    {"PLATYPUS_BOOTSTRAP_ENROLLMENT_TOKEN_TTL": "1h"},
	}
	for name, env := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := parseFromEnv(t, withEnv(env, "PLATYPUS_EXTERNAL_ADDR", "a:1"))
			if err == nil {
				t.Fatalf("expected validation error for %s", name)
			}
		})
	}
}

// A configuration can switch the usage statistics off, and never on.
func TestUsageStatistics(t *testing.T) {
	for _, c := range []struct {
		argv []string
		env  map[string]string
		want string
	}{
		{nil, nil, ""},
		{nil, map[string]string{"PLATYPUS_USAGE_STATISTICS": "off"}, "usage_statistics"},
		{[]string{"--usage-statistics=off"}, nil, "usage_statistics"},
		{nil, map[string]string{"DO_NOT_TRACK": "1"}, "do_not_track"},
		{nil, map[string]string{"DO_NOT_TRACK": "true"}, "do_not_track"},
		{nil, map[string]string{"DO_NOT_TRACK": "yes please"}, "do_not_track"},
		{nil, map[string]string{"DO_NOT_TRACK": "0"}, ""},
		{nil, map[string]string{"DO_NOT_TRACK": "False"}, ""},
		{nil, map[string]string{"DO_NOT_TRACK": "", "PLATYPUS_USAGE_STATISTICS": ""}, ""},
		{nil, map[string]string{"DO_NOT_TRACK": "0", "PLATYPUS_USAGE_STATISTICS": "off"}, "usage_statistics"},
	} {
		env := map[string]string{"PLATYPUS_CA_KEK": testKEK}
		for k, v := range c.env {
			env[k] = v
		}
		opts, err := parseArgs(t, append([]string{"--external-addr", "a:1"}, c.argv...), env)
		if err != nil || opts.UsageStatisticsOffBy() != c.want {
			t.Errorf("%v %v: %q, %v", c.argv, c.env, opts.UsageStatisticsOffBy(), err)
		}
	}
	for _, v := range []string{"on", "yes", "true", "1", "OFF"} {
		if _, err := parseArgs(t, []string{"--external-addr", "a:1", "--usage-statistics", v}, map[string]string{"PLATYPUS_CA_KEK": testKEK}); err == nil || !strings.Contains(err.Error(), "only off can be set") {
			t.Errorf("%s: %v", v, err)
		}
	}
}
