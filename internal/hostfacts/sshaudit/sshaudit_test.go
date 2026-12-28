package sshaudit

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

func effective(source string, kv ...string) Effective {
	e := Effective{Source: source}
	for i := 0; i < len(kv); i += 2 {
		origin := "sshd"
		if source == SourceDerived {
			origin = "config"
		}
		k, isDefault := strings.CutPrefix(kv[i], "?")
		if isDefault {
			origin = "default"
		}
		e.Settings = append(e.Settings, EffectiveSetting{Keyword: k, Value: kv[i+1], Origin: origin})
	}
	return e
}

func sshdAudit(kv ...string) *Audit {
	return &Audit{Config: Config{Effective: effective(SourceSSHD, kv...)}}
}

func account(edit func(a *Account)) *Audit {
	a := &Account{
		User: "bob", UID: new(uint32(1000)), Home: "/home/bob",
		HomeDir: DirState{Status: DirStatusOK, Owned: Owned{Mode: 0o750, UID: new(uint32(1000))}},
		SSHDir:  DirState{Status: DirStatusOK, Owned: Owned{Mode: 0o700, UID: new(uint32(1000))}},
	}
	edit(a)
	return &Audit{Accounts: []*Account{a}}
}

func authorized(user, options string) *storage.SSHKey {
	k := &storage.SSHKey{
		Kind: storage.SSHKeyAuthorized, User: user, Path: "/home/" + user + "/.ssh/authorized_keys", Line: 3,
		KeyType: "ssh-ed25519", Bits: 256, Fingerprint: "SHA256:k",
	}
	for o := range strings.FieldsSeq(options) {
		name, value, has := strings.Cut(o, "=")
		opt := storage.SSHKeyOption{Name: name, Known: name != "frob"}
		if has {
			opt.Value = &value
		}
		k.Options = append(k.Options, opt)
	}
	return k
}

func keyWith(edit func(k *storage.SSHKey)) *storage.SSHKey {
	k := authorized("bob", "")
	edit(k)
	return k
}

const ps, pn = "passwordauthentication", "permitrootlogin"

// TestRules has a case per rule: what it says, how severe, and the
// evidence. The other rules must stay silent unless listed.
func TestRules(t *testing.T) {
	root := &Account{User: "root", UID: new(uint32(0)), Home: "/root"}
	hostKey := &storage.SSHKey{Kind: storage.SSHKeyHost, Path: "/etc/ssh/ssh_host_rsa_key.pub", Fingerprint: "SHA256:h"}
	shared := storage.SharedKeys{
		storage.SSHKeyHost:       {"SHA256:h": {Hosts: 2, Example: "db"}},
		storage.SSHKeyAuthorized: {"SHA256:far": {Hosts: 7, Example: "web"}},
	}
	key := "bob:/home/bob/.ssh/authorized_keys:3"
	for name, c := range map[string]struct {
		audit *Audit
		keys  []*storage.SSHKey
		// want is "rule severity confidence evidence" per finding.
		want []string
	}{
		"nothing known": {audit: &Audit{Config: Config{Effective: Effective{Source: "none"}}}},
		"a sound host": {
			audit: sshdAudit(pn, "no", ps, "no", "permitemptypasswords", "no", "kbdinteractiveauthentication", "no", "usepam", "yes",
				"strictmodes", "yes", "logingracetime", "120", "maxauthtries", "6", "gatewayports", "no", "loglevel", "INFO",
				"ciphers", "chacha20-poly1305@openssh.com,aes256-ctr,aes256-gcm@openssh.com", "kexalgorithms", "curve25519-sha256,diffie-hellman-group14-sha256",
				"macs", "hmac-sha2-256-etm@openssh.com,umac-128@openssh.com", "pubkeyacceptedalgorithms", "ssh-ed25519,rsa-sha2-256"),
			keys: []*storage.SSHKey{authorized("bob", `from=10.0.0.0/8 command=x cert-authority principals=bob`)},
		},
		"empty passwords": {audit: sshdAudit("permitemptypasswords", "yes", ps, "yes"), want: []string{
			"permit_empty_passwords critical high /etc/ssh/sshd_config: permitemptypasswords yes (as sshd -T prints it); /etc/ssh/sshd_config: passwordauthentication yes (as sshd -T prints it)",
			"password_authentication medium high /etc/ssh/sshd_config: passwordauthentication yes (as sshd -T prints it)",
		}},
		"empty passwords without passwords": {audit: sshdAudit("permitemptypasswords", "yes", ps, "no"), want: []string{
			"permit_empty_passwords medium high ",
		}},
		"root with a password": {audit: sshdAudit(pn, "yes", ps, "yes"), want: []string{
			"root_password_login high high ", "password_authentication medium high ",
		}},
		"root yes, no passwords": {audit: sshdAudit(pn, "yes", ps, "no"), want: []string{"root_login medium high "}},
		"root by key":            {audit: sshdAudit(pn, "without-password", ps, "no"), want: []string{"root_login info high "}},
		"PAM":                    {audit: sshdAudit("kbdinteractiveauthentication", "yes", "usepam", "yes"), want: []string{"keyboard_interactive low high "}},
		"single settings": {
			audit: sshdAudit("protocol", "2,1", "strictmodes", "no", "hostbasedauthentication", "yes", "permituserenvironment", "LANG",
				"gatewayports", "clientspecified", "logingracetime", "0", "maxauthtries", "10", "permittunnel", "ethernet",
				"x11forwarding", "yes", "loglevel", "QUIET"),
			want: []string{
				"protocol_1 critical high ", "strict_modes_off high high ", "hostbased_authentication medium high ",
				"permit_user_environment medium high ", "gateway_ports medium high ", "login_grace_time_unlimited medium high ",
				"max_auth_tries low high ", "permit_tunnel low high ", "x11_forwarding low high ", "log_level_quiet low high ",
			},
		},
		"derived": {
			audit: &Audit{Config: Config{
				Effective: effective(SourceDerived, "strictmodes", "no", "?"+ps, "yes", "ciphers", "3des-cbc"),
				Settings:  []Setting{{Keyword: "strictmodes", Value: "no", File: "/etc/ssh/sshd_config.d/x.conf", Line: 4}},
			}},
			want: []string{
				"password_authentication medium low /etc/ssh/sshd_config: passwordauthentication yes (not set, the documented default)",
				"strict_modes_off high medium /etc/ssh/sshd_config.d/x.conf:4: strictmodes no",
			},
		},
		"match blocks": {
			audit: &Audit{Config: Config{
				Effective:     effective(SourceSSHD, ps, "no", pn, "no"),
				EffectiveRoot: effective(SourceSSHD, ps, "no", pn, "no"),
				MatchBlocks:   []MatchBlock{{File: "/f", Line: 8, Match: []string{"Address 10.0.0.0/8"}}, {File: "/f", Line: 20, Match: []string{"User a"}}},
				Settings: []Setting{
					{Keyword: ps, Value: "yes", File: "/f", Line: 9, Match: []string{"Address 10.0.0.0/8"}},
					{Keyword: pn, Value: "yes", File: "/f", Line: 10, Match: []string{"Address 10.0.0.0/8"}},
					{Keyword: ps, Value: "yes", File: "/f", Line: 21, Match: []string{"User a"}, Shadowed: true},
				},
			}},
			want: []string{
				"root_password_login high medium /f:10: permitrootlogin yes (in Match Address 10.0.0.0/8); /f:9: passwordauthentication yes (in Match Address 10.0.0.0/8)",
				"password_authentication medium medium /f:9: passwordauthentication yes (in Match Address 10.0.0.0/8)",
			},
		},
		"root differs": {
			audit: &Audit{Config: Config{
				Effective: effective(SourceSSHD, ps, "no", pn, "no"), EffectiveRoot: effective(SourceSSHD, ps, "yes", pn, "yes"),
			}},
			want: []string{"root_password_login high high "},
		},
		"algorithms": {
			audit: func() *Audit {
				a := sshdAudit("ciphers", "aes128-cbc,3des-cbc,aes128-ctr", "kexalgorithms", "diffie-hellman-group14-sha1", "macs", "hmac-sha1,umac-64@openssh.com",
					"hostkeyalgorithms", "ssh-rsa,ssh-ed25519")
				a.Config.Settings = []Setting{{Keyword: "ciphers", Value: "+3des-cbc", File: "/f", Line: 2}}
				return a
			}(),
			want: []string{
				"weak_ciphers medium high /f:2: ciphers allows aes128-cbc, 3des-cbc",
				"weak_kex low high /etc/ssh/sshd_config: kexalgorithms (not set, sshd's default) allows diffie-hellman-group14-sha1",
				"weak_macs info high ", "weak_signature_algorithms low high ",
			},
		},
		"sshd files": {
			audit: &Audit{Config: Config{
				Files: []File{
					{Path: "/a", Mode: 0o664, UID: new(uint32(0))}, {Path: "/b", Mode: 0o644, UID: new(uint32(7))},
					{Path: "/c", Mode: 0o644},
				},
				Settings:           []Setting{{Keyword: "authorizedkeyscommand", Value: "/bin/x --token hunter2", File: "/a", Line: 5}},
				ExternalKeySources: []KeySource{{Keyword: "authorizedkeyscommand", Value: "/bin/x --token hunter2"}, {Keyword: "trustedusercakeys", Value: "/ca"}},
				Warnings:           []Warning{{Code: "private_key_in_config", Path: "/a"}},
				PrivateHostKeys: []File{
					{Path: "/k1", Mode: 0o640, UID: new(uint32(0))}, {Path: "/k2", Mode: 0o644, UID: new(uint32(0))},
					{Path: "/k3", Mode: 0o600},
				},
				HostKeys: []HostKey{{Path: "/p", Type: "ssh-dss", Bits: new(int64(1024)), Fingerprint: "SHA256:d"}, {Path: "/q", Type: "ssh-rsa", Bits: new(int64(3072))}},
			}},
			want: []string{
				"config_file_permissions high high /a: writable by its group (mode 0664)\n/b: owned by uid 7 (mode 0644)",
				"external_key_sources info high /a:5: authorizedkeyscommand is set\n/etc/ssh/sshd_config: trustedusercakeys is set",
				"private_key_in_config high high /a",
				"host_private_key_permissions high high /k2: accessible by everyone (mode 0644)\n/k1: accessible by its group (mode 0640)",
				"weak_host_key high high /p: ssh-dss 1024 bits SHA256:d",
			},
		},
		"host key only open to its group": {
			audit: &Audit{Config: Config{PrivateHostKeys: []File{{Path: "/k1", Mode: 0o640}}}},
			want:  []string{"host_private_key_permissions info high "},
		},
		"a sound account": {audit: account(func(a *Account) {
			a.AuthorizedKeysFiles = []File{{Path: "/f", Mode: 0o644, UID: new(uint32(0))}}
			a.PrivateKeys = []PrivateKey{{Path: "/k", Mode: 0o600, UID: new(uint32(1000)), Encrypted: new(true)}}
		})},
		"an account with everything open": {
			audit: account(func(a *Account) {
				a.HomeDir.Mode, a.SSHDir.Mode = 0o777, 0o770
				a.AuthorizedKeysFiles = []File{{Path: "/f", Mode: 0o600, UID: new(uint32(5))}}
				a.InvalidKeyLines = []InvalidKeys{{File: "/f", Line: 2, LastLine: 2, Count: 1, Reason: "no key"}, {File: "/f", Line: 5, LastLine: 9, Count: 3, Reason: "bad"}}
				a.PrivateKeys = []PrivateKey{{Path: "/k", Mode: 0o644, Encrypted: new(false)}, {Path: "/l"}}
				a.Warnings = []Warning{{Code: "private_key_in_config", Path: "/home/bob/.ssh/config"}}
			}),
			want: []string{
				"private_key_in_config high high bob:/home/bob/.ssh/config",
				"invalid_key_lines low high bob:/f:2: no key\nbob:/f:5 (3 lines up to 9): bad",
				"authorized_keys_permissions high high bob:/f: owned by uid 5 (mode 0600)",
				"ssh_dir_permissions medium high bob:/home/bob/.ssh: writable by its group (mode 0770)",
				"home_dir_permissions medium high bob:/home/bob: writable by everyone (mode 0777)",
				"private_key_permissions high high bob:/k: accessible by everyone (mode 0644)",
				"unencrypted_private_key medium high bob:/k",
			},
		},
		"home of an account without .ssh, unknown uid": {audit: account(func(a *Account) {
			a.HomeDir.Mode, a.SSHDir.Status = 0o777, "missing"
			a.UID = nil
			a.AuthorizedKeysFiles = []File{{Path: "/f", Mode: 0o600, UID: new(uint32(5))}}
		})},
		"keys": {
			audit: &Audit{Accounts: []*Account{root}},
			keys: []*storage.SSHKey{
				keyWith(func(k *storage.SSHKey) { k.KeyType, k.Bits, k.Fingerprint = "ssh-rsa", 1024, "SHA256:rsa" }),
				keyWith(func(k *storage.SSHKey) { *k = *authorized("bob", "cert-authority"); k.Fingerprint = "SHA256:ca" }),
				keyWith(func(k *storage.SSHKey) { *k = *authorized("bob", "from=::/0,10.0.0.1 environment=A=b frob=hunter2") }),
				authorized("root", "no-pty"), keyWith(func(k *storage.SSHKey) { *k = *authorized("root", ""); k.Truncated = true }),
				keyWith(func(k *storage.SSHKey) { k.Fingerprint = "SHA256:far" }), keyWith(func(k *storage.SSHKey) { k.Fingerprint = "SHA256:far" }),
				hostKey,
			},
			want: []string{
				"shared_host_key high high /etc/ssh/ssh_host_rsa_key.pub: SHA256:h is also on 2 other host(s), such as db",
				"weak_authorized_key high high " + key + ": ssh-rsa 1024 bits SHA256:rsa",
				"root_key_unrestricted info high root:/home/root/.ssh/authorized_keys:3: SHA256:k",
				"cert_authority_without_principals low high " + key + ": SHA256:ca",
				"key_from_matches_everyone low high " + key,
				"key_sets_environment low high " + key,
				"unknown_key_option low high " + key + `: option "frob"`,
				"shared_authorized_key_users low high " + key + ", root:/home/root/.ssh/authorized_keys:3: SHA256:k",
				"shared_authorized_key_hosts info high " + key + ": SHA256:far is also on 7 other host(s), such as web",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := Evaluate(c.audit, c.keys, shared)
			if len(got) != len(c.want) {
				for _, f := range got {
					t.Logf("%s %s: %s", f.CheckID, f.Severity, f.Evidence)
				}
				t.Fatalf("%d findings; want %d", len(got), len(c.want))
			}
			for i, f := range got {
				line := fmt.Sprintf("%s %s %s %s", strings.TrimPrefix(f.CheckID, CheckPrefix), f.Severity, f.Confidence, f.Evidence)
				if strings.HasSuffix(c.want[i], " ") && strings.HasPrefix(line, c.want[i]) {
					line = c.want[i]
				}
				if line != c.want[i] {
					t.Errorf("finding %d:\n got  %q\n want %q", i, line, c.want[i])
				}
				if f.Evidence == "" || f.Remediation == "" || f.Title == "" || f.Category != Category {
					t.Errorf("%s: incomplete finding %+v", f.CheckID, f)
				}
				for _, l := range strings.Split(f.Evidence, "\n") {
					if _, known := translate.Chinese.Detail(l); !known && strings.Contains(l, " (") && !strings.HasSuffix(f.CheckID, "invalid_key_lines") {
						t.Errorf("no Chinese for %q", l)
					}
				}
				if strings.Contains(f.Evidence, "hunter2") {
					t.Errorf("%s: evidence holds a value that may be secret", f.CheckID)
				}
				if noted := strings.Contains(f.Description, "Confidence:"); noted != (f.Confidence != ConfidenceHigh) {
					t.Errorf("%s: confidence %s, description %q", f.CheckID, f.Confidence, f.Description)
				}
			}
		})
	}
}

func TestEvidenceIsBounded(t *testing.T) {
	a := account(func(a *Account) {
		for i := range 50 {
			a.InvalidKeyLines = append(a.InvalidKeyLines, InvalidKeys{File: "/a\nforged:1: line", Line: i, LastLine: i, Reason: strings.Repeat("é", 400)})
		}
	})
	got := Evaluate(a, nil, nil)
	if len(got) != 1 {
		t.Fatalf("%d findings", len(got))
	}
	lines := strings.Split(got[0].Evidence, "\n")
	if len(lines) != hostaudit.MaxEvidence+1 || lines[hostaudit.MaxEvidence] != "... and 30 more" || len(lines[0]) > hostaudit.MaxEvidenceLine+10 {
		t.Errorf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
}

// A hit of a rule that is not in Rules would be dropped.
func TestRulesAreUnique(t *testing.T) {
	var ids []string
	for _, r := range Rules {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	if n := len(slices.Compact(ids)); n != len(Rules) {
		t.Errorf("%d rules, %d ids", len(Rules), n)
	}
	for _, r := range settingRules {
		if !slices.Contains(ids, r.rule) {
			t.Errorf("%s is not in Rules", r.rule)
		}
	}
}
