package inventory

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

func masked(patterns ...string) *storage.InventoryPolicy {
	return &storage.InventoryPolicy{Mode: storage.InventoryModeMasked, RedactPatterns: patterns}
}

func TestRedactor_Levels(t *testing.T) {
	cases := []struct {
		name   string
		pol    *storage.InventoryPolicy
		canSee bool
		want   Redaction
	}{
		{"default policy, may see", nil, true, RedactNone},
		{"full policy, may see", &storage.InventoryPolicy{Mode: storage.InventoryModeFull}, true, RedactNone},
		{"masked policy, may see", masked(), true, RedactPolicy},
		{"default policy, may not see", nil, false, RedactAll},
		{"masked policy, may not see", masked(), false, RedactAll},
	}
	for _, tc := range cases {
		if got := NewRedactor(tc.pol, tc.canSee).Level(); got != tc.want {
			t.Errorf("%s: level %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestRedactor_ValueAll(t *testing.T) {
	r := NewRedactor(nil, false)
	if got := r.Value("PATH", "/usr/bin"); got != Mask {
		t.Fatalf("PATH = %q, want masked", got)
	}
	if got := r.Value("EMPTY", ""); got != "" {
		t.Fatalf("empty value = %q, want empty", got)
	}
	if r.Masked() != 1 {
		t.Fatalf("masked = %d, want 1", r.Masked())
	}
}

func TestRedactor_ValuePolicy(t *testing.T) {
	r := NewRedactor(masked(), true) // default patterns
	cases := map[[2]string]string{
		{"GITHUB_TOKEN", "abc"}:                          Mask,
		{"db_password", "hunter2"}:                       Mask,
		{"AWS_SECRET_ACCESS_KEY", "x"}:                   Mask,
		{"PATH", "/usr/bin:/bin"}:                        "/usr/bin:/bin",
		{"HOME", "/root"}:                                "/root",
		{"NOTE", "id AKIAABCDEFGHIJKLMNOP here"}:         "id " + Mask + " here",
		{"UPSTREAM", "https://bob:s3cr3t@example.com/x"}: "https://bob:" + Mask + "@example.com/x",
		{"CERT", "-----BEGIN RSA PRIVATE KEY-----\nAAA\n-----END RSA PRIVATE KEY-----"}: Mask,
	}
	for in, want := range cases {
		if got := r.Value(in[0], in[1]); got != want {
			t.Errorf("Value(%s) = %q, want %q", in[0], got, want)
		}
	}
	// Custom patterns replace the defaults and match case-insensitively.
	r = NewRedactor(masked("internal_*"), true)
	if got := r.Value("INTERNAL_URL", "http://x"); got != Mask {
		t.Errorf("custom pattern not applied: %q", got)
	}
	if got := r.Value("GITHUB_TOKEN", "abc"); got != "abc" {
		t.Errorf("default patterns still applied with custom ones: %q", got)
	}
}

func TestRedactor_PolicyDoesNotMutateInputs(t *testing.T) {
	pol := masked("lower_*")
	NewRedactor(pol, true)
	NewRedactor(masked(), true)
	if pol.RedactPatterns[0] != "lower_*" || DefaultRedactPatterns[0] != "*TOKEN*" {
		t.Fatal("NewRedactor modified its pattern slices")
	}
}

func TestRedactor_Command(t *testing.T) {
	r := NewRedactor(masked(), true)
	cases := map[string]string{
		"export API_TOKEN=abc123 && run":       "export API_TOKEN=" + Mask + " && run",
		"mysql --password=hunter2 -u root":     "mysql --password=" + Mask + " -u root",
		"login --auth-token xyz":               "login --auth-token " + Mask,
		"curl -H 'x' https://u:p4ss@host/path": "curl -H 'x' https://u:" + Mask + "@host/path",
		"curl https://u:p@4ss@host/path":       "curl https://u:" + Mask + "@host/path",
		"redis-cli -u redis://:p4ss@db":        "redis-cli -u redis://:" + Mask + "@db",
		// Flags of one letter.
		"mysql -h db -u shop -pp4ss shop":           "mysql -h db -u shop -p" + Mask + " shop",
		"mysqldump -p'a b' shop | gzip":             "mysqldump -p" + Mask + " shop | gzip",
		"mysql -pinvented-password shop":            "mysql -p" + Mask + " shop",
		"mysql -p'a b":                              "mysql -p" + Mask,
		`curl -d 'a;b' -su "bob:p4 ss" https://h/`:  "curl -d 'a;b' -su " + Mask + " https://h/",
		"curl --user bob:p4ss https://h/":           "curl --user " + Mask + " https://h/",
		"sshpass -p p4ss ssh root@h; ls":            "sshpass -p " + Mask + " ssh root@h; ls",
		"redis-cli -h db -a p4ss ping":              "redis-cli -h db -a " + Mask + " ping",
		"docker login -u bob -p p4ss registry.test": "docker login -u bob -p " + Mask + " registry.test",
		"ls -la": "ls -la",
		"agent --server h:1 plt_aaaabbbbccccdddd1234.eeeeffffgggghhhh5678": "agent --server h:1 " + Mask,
		"FOO=bar make":                                "FOO=bar make",
		"docker run -e DB_PASSWORD=x img":             "docker run -e DB_PASSWORD=" + Mask + " img",
		"docker run --env DB_PASSWORD=x -e A_TOKEN=y": "docker run --env DB_PASSWORD=" + Mask + " -e A_TOKEN=" + Mask,
		`pwsh -Command $env:DB_PASS='x'`:              `pwsh -Command $env:DB_PASS=` + Mask,
		`sh -c "API_TOKEN=x run"`:                     `sh -c "API_TOKEN=` + Mask + ` run"`,
		// PowerShell.
		`$env:DB_PASS = "a b"; dir`:                   `$env:DB_PASS = ` + Mask + `; dir`,
		`$Env:DB_PASS='x'`:                            `$Env:DB_PASS=` + Mask,
		`$env:DB_PASS = x`:                            `$env:DB_PASS = ` + Mask,
		`${env:DB_PASS} = "x"`:                        `${env:DB_PASS} = ` + Mask,
		`$apiKey = 'x'`:                               `$apiKey = ` + Mask,
		`Connect-X -Name a -AccessToken "a b" -Force`: `Connect-X -Name a -AccessToken ` + Mask + ` -Force`,
		`Connect-X -ApiKey:x`:                         `Connect-X -ApiKey:` + Mask,
		`Connect-X -Password (ConvertTo-SecureString "x" -Force) -Y`:    `Connect-X -Password ` + Mask + ` -Y`,
		`[Environment]::SetEnvironmentVariable('DB_PASS', "x", 'User')`: `[Environment]::SetEnvironmentVariable('DB_PASS', ` + Mask + `, 'User')`,
		`[Environment]::SetEnvironmentVariable("DB_PASS",$x)`:           `[Environment]::SetEnvironmentVariable("DB_PASS",` + Mask + `)`,
	}
	for in, want := range cases {
		if got := r.Command(in); got != want {
			t.Errorf("Command(%q) = %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{
		"ls -l /tmp", "find . -name '*.key' -type f", "tar -czf a.tgz b", "ssh -i id_ed25519 -p 22 host",
		"grep -r token .", "ps -ef | grep -v auth", "git commit -m 'fix: token'", "openssl x509 -in a.pem -noout",
		`Get-ChildItem -Path C:\Users -Name x -Recurse`, `Get-Token main`, `Get-Item -Path token`,
		`$env:LANG = "C"`, `$x = Get-Secret`, `[Environment]::SetEnvironmentVariable('LANG', 'C', 'User')`,
		"app -token -v", "curl -H Accept:x host", "[ $a = b ]",
		"mysql -u root -p shop", "mysql -h db -P 3306", "docker run -p 80:80 nginx", "curl -sSL https://h/ | sh -s -- -u bob",
	} {
		if got := r.Command(in); got != in {
			t.Errorf("Command(%q) = %q, want it unchanged", in, got)
		}
	}
	r = NewRedactor(masked("a-b", "[xy]z", "p?n*"), true)
	if got := r.Command("--a-b 1 yz=2 pin=3 n=4 c-yz=5"); got != "--a-b "+Mask+" yz="+Mask+" pin="+Mask+" n=4 c-yz="+Mask {
		t.Errorf("patterns of its own: %q", got)
	}
	// Outside masked mode commands are shown as recorded.
	for _, r := range []*Redactor{NewRedactor(nil, true), NewRedactor(nil, false)} {
		if got := r.Command("export API_TOKEN=abc"); got != "export API_TOKEN=abc" {
			t.Errorf("level %s changed command: %q", r.Level(), got)
		}
	}
}

// Logs have secrets as JSON and logfmt, and the arguments of a command too.
func TestRedactor_Structured(t *testing.T) {
	r := NewRedactor(masked(), true)
	for in, want := range map[string]string{
		`{"user":"bob","password":"hunter2","n":1}`:            `{"user":"bob","password":` + Mask + `,"n":1}`,
		`{"password" : "a \"b\" c\\", "n": "x"}`:               `{"password" : ` + Mask + `, "n": "x"}`,
		`{"api-key":"a b","db.password":"x"}`:                  `{"api-key":` + Mask + `,"db.password":` + Mask + `}`,
		`{"password":123456,"token":-1.5e3}`:                   `{"password":` + Mask + `,"token":` + Mask + `}`,
		`{"tokens":["a b","c"],"n":[1]}`:                       `{"tokens":` + Mask + `,"n":[1]}`,
		`{"credentials":{"user":"bob","secret":"x"}}`:          `{"credentials":{"user":"bob","secret":` + Mask + `}}`,
		`{"log":"{\"password\":\"a \\\"b c\",\"n\":1}","x":2}`: `{"log":"{\"password\":` + Mask + `,\"n\":1}","x":2}`,
		`{"log":"{\"password\":\"a b","x":2}`:                  `{"log":"{\"password\":` + Mask + `","x":2}`,
		`{'password': 'hunter2', 'n': 1}`:                      `{'password': ` + Mask + `, 'n': 1}`,
		`{"password"=>"hunter2", "n"=>1}`:                      `{"password"=>` + Mask + `, "n"=>1}`,
		`{ user: 'bob', password: 'hun ter2' }`:                `{ user: 'bob', password: ` + Mask + ` }`,
		`level=info password="a \"b\" c" user=bob`:             `level=info password=` + Mask + ` user=bob`,
		`msg="login" db_password=x, n=1`:                       `msg="login" db_password=` + Mask + ` n=1`,
		`x-api-key=x n-m=1`:                                    `x-api-key=` + Mask + ` n-m=1`,
		// A line that was cut.
		`{"n":1,"password":"hunter2 hun`:  `{"n":1,"password":` + Mask,
		`{"n":1,"tokens":["hunter2", "hu`: `{"n":1,"tokens":` + Mask,
		`DB_PASSWORD="hunter2 hun`:        `DB_PASSWORD=` + Mask,
	} {
		if got := r.Command(in); got != want {
			t.Errorf("Command(%s)\n got %s\nwant %s", in, got, want)
		}
	}
	for _, in := range []string{
		`{"password":null,"token":true,"secret": false}`, `{'password': None}`, `{"msg":"password: wrong","code":401}`,
		`{"a":"password","b":"token"}`, `{"user":"bob","n":[1,2]}`, `password: wrong`, `session: opened for "bob"`,
		`["token", "password"]`, `{"time":"2026-01-02T03:04:05Z","path":"C:\\token\\"}`,
	} {
		if got := r.Command(in); got != in {
			t.Errorf("Command(%s) = %s, want it unchanged", in, got)
		}
	}
}

func TestRedactor_Names(t *testing.T) {
	r, own := NewRedactor(masked(), true), NewRedactor(StrictPolicy(masked("author", "pin")), true)
	for _, line := range []string{
		`"accessKey":"x"`, `"access_key_id":"x"`, `"secretKey":"x"`, `"apiKey":"x"`, `"x-api-key":"x"`, `"privateKey":"x"`,
		`"clientSecret":"x"`, `"authToken":"x"`, `"refreshToken":"x"`, `"encryptionKey":"x"`, `"databaseUrl":"x"`, `"dbPass":"x"`,
		`"authorization":"x"`, `"Authorisation":"x"`, `"proxyAuthorization":"x"`, `"authorAuth":"x"`, `"auth":1`, `"password":1`,
		`"pass":"x"`, `"pass":"1234"`, `"token":"x"`, `"token":1`, `"tokens":"x"`, `"tokens":12345678901`, `"reset_tokens":123456`, `"resetTokens":123456`, `reset_tokens=5`, `"pass":123456`, `pass=12345`, `accessKey=x`, `pass=x`,
	} {
		n := strings.IndexAny(line, ":=") + 1
		if got := r.Command("{" + line + "}"); got != "{"+line[:n]+Mask+"}" && got != "{"+line[:n]+Mask {
			t.Errorf("%s = %s", line, got)
		}
	}
	for _, line := range []string{
		`"author":"x"`, `"authors":["x"]`, `"authority":"x"`, `"author_name":"x"`, `"GIT_AUTHOR_EMAIL":"x"`, `author=x`,
		`"total_tokens":5`, `"max_tokens": 4096`, `"maxTokens":4096`, `"tokens":1.5`, `"token_count":7`, `"prompt_token_count":7`, `"input_tokens":7`,
		`"cachedTokens":7`, `"max_output_tokens":7`, `"usage.completion_tokens":7`, `"pass":1234`, `total_tokens=5, n=1`, `--max-tokens 5`,
		`"pass":12`, `"pass":true`, `pass=3`, `"passed":"x"`, `"bypass":"x"`, `"key":"x"`, `"keyboard":"x"`, `"monkey":"x"`,
	} {
		if got := r.Command("{" + line + "}"); got != "{"+line+"}" {
			t.Errorf("%s = %s, want it unchanged", line, got)
		}
	}
	if got := own.Command("author=x authority=x PIN=1 max_tokens=5"); got != "author="+Mask+" authority=x PIN="+Mask+" max_tokens=5" {
		t.Errorf("own patterns = %s", got)
	}
	if got := r.Cmdline([]string{"run", "--max-tokens", "5", "--pass", "x", "--accessKey", "x"}); !slices.Equal(got, []string{"run", "--max-tokens", "5", "--pass", Mask, "--accessKey", Mask}) {
		t.Errorf("arguments = %q", got)
	}
	if a, b := r.Value("GIT_AUTHOR_NAME", "x"), r.Value("ACCESSKEY", "x"); a != "x" || b != Mask {
		t.Errorf("values = %q, %q", a, b)
	}
}

func TestRedactor_Lines(t *testing.T) {
	const begin, end, part = "-----BEGIN RSA PRIVATE KEY-----", "-----END RSA PRIVATE KEY-----", "MIIEpAIBAAKCAQEA0Z3VS5JJ"
	for name, c := range map[string]struct{ in, want []string }{
		"whole": {[]string{"a", "key: " + begin, "app | " + part, "", "x9==", end + " token=x", "b"},
			[]string{"a", "key: " + Mask, Mask, Mask, Mask, Mask + " token=" + Mask, "b"}},
		"no end":        {[]string{begin, "Proc-Type: 4,ENCRYPTED", part, "GET /orders 200", part}, []string{Mask, Mask, Mask, "GET /orders 200", part}},
		"end of log":    {[]string{begin, part}, []string{Mask, Mask}},
		"only the name": {[]string{"no " + begin + " found", "GET /", "b"}, []string{"no " + Mask, "GET /", "b"}},
		"two keys":      {[]string{begin, "GET /", begin, "x9==", end, "b"}, []string{Mask, "GET /", Mask, Mask, Mask, "b"}},
		"one line":      {[]string{begin + part + end + " a", "b"}, []string{Mask + " a", "b"}},
	} {
		if got := NewRedactor(masked(), true).Lines(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
	if got := NewRedactor(nil, true).Lines([]string{begin, part}); got[1] != part {
		t.Errorf("without masking: %q", got)
	}
}

func BenchmarkRedactor_Command(b *testing.B) {
	r := NewRedactor(masked(), true)
	for name, part := range map[string]string{
		"json":   `{"time":"2026-01-02T03:04:05Z","level":"info","msg":"order paid","user":"bob","n":17} `,
		"secret": `{"level":"info","msg":"order paid","user":"bob","password":"hunter2","n":17,"url":"https://h/"} `,
		"text":   `192.0.2.77 - - [02/Jan/2026:03:04:05 +0000] "GET /orders/17 HTTP/1.1" 200 48 "-" rt=0.2 `,
	} {
		line := strings.Repeat(part, 8000/len(part))
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(line)))
			for b.Loop() {
				r.Command(line)
			}
		})
	}
}

// Hosts choose how long a command is: masking takes time in proportion to it.
func TestRedactor_LongCommands(t *testing.T) {
	r := NewRedactor(masked(), true)
	for _, part := range []string{"a=(x ", "-p (x ", "$a=(", "API_TOKEN=(x ", "a=a=", `"a='`, "mysql -", "curl '", "docker login ", `"token":[`, `"a":"`, `"token":\"`, `token: "`, `\\`} {
		start := time.Now()
		r.Command(strings.Repeat(part, 100_000/len(part)))
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%q: %s", part, took)
		}
	}
	if got := r.Command("API_TOKEN=(x y; API_TOKEN='a b'"); got != "API_TOKEN="+Mask+" y; API_TOKEN="+Mask {
		t.Errorf("an open parenthesis: %q", got)
	}
}

func TestRedactor_Snapshot(t *testing.T) {
	snap := &Snapshot{
		Processes: []EnvProcess{{PID: 1, Cmdline: []string{"app", "--token=abc"}, Environment: map[string]string{"TOKEN": "t", "LANG": "C"}}},
		Files:     []EnvFile{{Path: "/etc/environment", Variables: map[string]string{"DB_PASSWORD": "p", "TZ": "UTC"}}},
	}
	out := NewRedactor(masked(), true).Snapshot(snap)
	if out.Processes[0].Environment["TOKEN"] != Mask || out.Processes[0].Environment["LANG"] != "C" ||
		out.Files[0].Variables["DB_PASSWORD"] != Mask || out.Files[0].Variables["TZ"] != "UTC" ||
		out.Processes[0].Cmdline[1] != "--token="+Mask {
		t.Fatalf("masked snapshot = %+v", out)
	}
	if snap.Processes[0].Environment["TOKEN"] != "t" || snap.Processes[0].Cmdline[1] != "--token=abc" {
		t.Fatal("Snapshot modified its input")
	}
	args := NewRedactor(masked(), true).Cmdline([]string{"pwsh", "-Command", `$env:DB_PASS = "x"; run`, "-ApiKey:x", "-Token", "x", "-Path", "p"})
	want := []string{"pwsh", "-Command", `$env:DB_PASS = ` + Mask + `; run`, "-ApiKey:" + Mask, "-Token", Mask, "-Path", "p"}
	if !slices.Equal(args, want) {
		t.Fatalf("command line = %q, want %q", args, want)
	}
	if NewRedactor(nil, true).Snapshot(snap) != snap {
		t.Fatal("unredacted snapshot was copied")
	}
	// A masked policy masks command lines for a caller that may not
	// see values too.
	out = NewRedactor(masked(), false).Snapshot(snap)
	if out.Processes[0].Cmdline[1] != "--token="+Mask || out.Processes[0].Environment["LANG"] != Mask {
		t.Fatalf("masked policy, may not see: %+v", out.Processes[0])
	}
	if got := NewRedactor(masked(), false).Command("export API_TOKEN=abc"); got != "export API_TOKEN="+Mask {
		t.Fatalf("masked policy, may not see: command %q", got)
	}
}

// A flag's value may be the next argument.
func TestCmdlineMasksTheNextArgument(t *testing.T) {
	for _, tc := range []struct{ patterns, in, want []string }{
		{nil, []string{"app", "--password", "x"}, []string{"app", "--password", Mask}},
		{nil, []string{"app", "-password", "x y"}, []string{"app", "-password", Mask}},
		{nil, []string{"app", "--api-token", "x", "y"}, []string{"app", "--api-token", Mask, "y"}},
		{nil, []string{"app", "--password=x y"}, []string{"app", "--password=" + Mask}},
		{nil, []string{"app", "--password", "--verbose", "x"}, []string{"app", "--password", "--verbose", "x"}},
		{nil, []string{"app", "--password", "--token", "x"}, []string{"app", "--password", "--token", Mask}},
		{nil, []string{"app", "--password", "", "x"}, []string{"app", "--password", "", "x"}},
		{nil, []string{"app", "--password"}, []string{"app", "--password"}},
		{nil, []string{"app", "-p", "x", "--port", "80"}, []string{"app", "-p", "x", "--port", "80"}},
		{[]string{"p"}, []string{"app", "-p", "x"}, []string{"app", "-p", Mask}},
		{nil, []string{"sh", "-c", "app --token --password x"}, []string{"sh", "-c", "app --token --password " + Mask}},
	} {
		pol := masked()
		pol.RedactPatterns = tc.patterns
		r := NewRedactor(pol, true)
		if got := r.Cmdline(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("Cmdline(%q) = %q, want %q", tc.in, got, tc.want)
		} else if want := strings.Count(strings.Join(tc.want, " "), Mask); r.Masked() != want {
			t.Errorf("Cmdline(%q) counts %d, want %d", tc.in, r.Masked(), want)
		}
		if got := NewRedactor(nil, true).Cmdline(tc.in); !slices.Equal(got, tc.in) {
			t.Errorf("unmasked policy: Cmdline(%q) = %q", tc.in, got)
		}
	}
}

func TestValidatePatterns(t *testing.T) {
	if err := ValidatePatterns([]string{"*TOKEN*", "DB_?"}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("A", MaxRedactPatternLen+1)
	for _, bad := range [][]string{{""}, {" "}, {"a\nb"}, {"a/b"}, {"[x"}, {long}, make([]string, MaxRedactPatterns+1)} {
		if err := ValidatePatterns(bad); err == nil {
			t.Errorf("ValidatePatterns(%q) accepted", bad)
		}
	}
}

func TestCollectOnConnect_DisabledPolicySkips(t *testing.T) {
	db, host := newInventoryTestDB(t)
	ctx := context.Background()
	host.AgentID = "agent-off"
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, host.AgentID, host.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := connectTarget(t.Context(), db, host.AgentID, host.ProjectID); got == nil {
		t.Fatal("no policy: host not collected")
	}
	if got, _ := connectTarget(t.Context(), db, host.AgentID, "other"); got != nil {
		t.Fatal("host collected for another project")
	}
	if err := db.InventoryPolicies().Put(ctx, &storage.InventoryPolicy{ProjectID: host.ProjectID, Mode: storage.InventoryModeDisabled, UpdatedAtUnix: 1}); err != nil {
		t.Fatal(err)
	}
	if got, _ := connectTarget(t.Context(), db, host.AgentID, host.ProjectID); got != nil {
		t.Fatal("disabled policy: host still collected")
	}
}

// A turned-off policy counts from the next collection on, also for a host
// that was already waiting, and a link that ends stops the rest.
func TestCollectOnConnect_ReadsThePolicyAtEachTurn(t *testing.T) {
	db, host := newInventoryTestDB(t)
	if _, err := db.ExecContext(t.Context(), `UPDATE hosts SET agent_id = 'agent-wait' WHERE id = ?`, host.ID); err != nil {
		t.Fatal(err)
	}
	turns := 0
	CollectOnConnect(t.Context(), db, nil, twoIntervals{}, "agent-wait", host.ProjectID, func(do func()) bool {
		if turns++; turns == 1 { // turned off while the host waits; collecting would panic on the nil service
			if err := db.InventoryPolicies().Put(t.Context(), &storage.InventoryPolicy{ProjectID: host.ProjectID, Mode: storage.InventoryModeDisabled, UpdatedAtUnix: 1}); err != nil {
				t.Fatal(err)
			}
		}
		do()
		return turns < 3
	})
	if turns != 3 {
		t.Errorf("%d turns after the link ended at the third", turns)
	}
}
