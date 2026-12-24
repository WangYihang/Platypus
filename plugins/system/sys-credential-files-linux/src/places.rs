//! Where credentials are kept. A `*` stands for names in one directory. The
//! manifest has each of these files, and each directory on the way to one;
//! a test compares the two.

/// Whether a file of this name is there to hold a credential, or may just as
/// well have none in it.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Holds {
    Always,
    Maybe,
}
use Holds::{Always, Maybe};

pub struct Place {
    pub kind: &'static str,
    pub holds: Holds,
    pub paths: &'static [&'static str],
}

const fn place(kind: &'static str, holds: Holds, paths: &'static [&'static str]) -> Place {
    Place { kind, holds, paths }
}

/// Below each home.
pub const HOME: &[Place] = &[
    place(
        "cloud",
        Always,
        &[
            ".aws/credentials",
            ".azure/accessTokens.json",
            ".azure/msal_token_cache.json",
            ".azure/service_principal_entries.json",
            ".config/gcloud/application_default_credentials.json",
            ".config/gcloud/credentials.db",
            ".config/gcloud/access_tokens.db",
            ".aliyun/config.json",
            ".config/doctl/config.yaml",
            ".s3cfg",
        ],
    ),
    place("cloud", Maybe, &[".config/rclone/rclone.conf", ".boto"]),
    place(
        "cluster",
        Always,
        &[
            ".kube/config",
            ".vault-token",
            ".terraform.d/credentials.tfrc.json",
        ],
    ),
    place("cluster", Maybe, &[".terraformrc"]),
    place(
        "registry",
        Always,
        &[
            ".config/containers/auth.json",
            ".pypirc",
            ".cargo/credentials",
            ".cargo/credentials.toml",
            ".gem/credentials",
            ".composer/auth.json",
            ".config/composer/auth.json",
        ],
    ),
    place(
        "registry",
        Maybe,
        &[
            ".docker/config.json",
            ".npmrc",
            ".m2/settings.xml",
            ".gradle/gradle.properties",
        ],
    ),
    place(
        "git",
        Always,
        &[".git-credentials", ".config/git/credentials", ".netrc"],
    ),
    place(
        "git",
        Maybe,
        &[".config/gh/hosts.yml", ".config/glab-cli/config.yml"],
    ),
    place("database", Always, &[".pgpass", ".mylogin.cnf"]),
    place("database", Maybe, &[".my.cnf"]),
    place(
        "gpg",
        Always,
        &[".gnupg/private-keys-v1.d/*.key", ".gnupg/secring.gpg"],
    ),
    place("mail", Always, &[".msmtprc"]),
];

pub const SYSTEM: &[Place] = &[
    place(
        "cluster",
        Always,
        &[
            "/etc/kubernetes/*.conf",
            "/etc/kubernetes/pki/*.key",
            "/etc/kubernetes/pki/etcd/*.key",
            "/etc/rancher/k3s/k3s.yaml",
        ],
    ),
    place("registry", Always, &["/var/lib/kubelet/config.json"]),
    place("database", Always, &["/etc/mysql/debian.cnf"]),
    place(
        "mail",
        Always,
        &[
            "/etc/postfix/sasl_passwd",
            "/etc/postfix/sasl_passwd.db",
            "/etc/exim4/passwd.client",
        ],
    ),
    place(
        "tls_key",
        Always,
        &[
            "/etc/ssl/private/*",
            "/etc/pki/tls/private/*",
            "/etc/letsencrypt/archive/*/privkey*.pem",
        ],
    ),
    place(
        "network",
        Always,
        &[
            "/etc/wireguard/*.conf",
            "/etc/openvpn/*.key",
            "/etc/openvpn/client/*.key",
            "/etc/openvpn/server/*.key",
            "/etc/krb5.keytab",
        ],
    ),
    // These exist without a secret on hosts that do not use them.
    place(
        "network",
        Maybe,
        &[
            "/etc/NetworkManager/system-connections/*",
            "/etc/ipsec.secrets",
            "/etc/ppp/chap-secrets",
            "/etc/ppp/pap-secrets",
        ],
    ),
];

/// Where applications are, next to the homes.
pub const APP_ROOTS: &[&str] = &["/srv", "/opt", "/var/www"];

/// Names of the files an application reads its settings from, in a home or
/// application root and in each directory directly below. They are asked for
/// by name: listing those directories would take the right to read them.
pub const ENV_FILES: &[&str] = &[
    ".env",
    ".env.local",
    ".env.prod",
    ".env.production",
    ".env.staging",
    ".env.dev",
    ".env.development",
    ".env.test",
];
