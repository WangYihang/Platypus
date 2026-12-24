//! The tools that are looked for. In a name, # stands for a version number.

pub struct Known {
    pub name: &'static str,
    /// What it is started as; the first that is there is the default.
    pub programs: &'static [&'static str],
    /// Its program with the version in the name.
    pub versioned: &'static [&'static str],
    /// Packages, and the program each has.
    pub packages: &'static [(&'static str, &'static str)],
}

pub const TOOLS: &[Known] = &[
    Known {
        name: "python",
        programs: &["python3", "python"],
        versioned: &["python#"],
        packages: &[
            ("python#-minimal", "python#"),
            ("python#", "python#"),
            ("python", "python"),
        ],
    },
    Known {
        name: "node",
        programs: &["node", "nodejs"],
        versioned: &["node-#"],
        packages: &[
            ("nodejs#", "node-#"),
            ("nodejs", "node"),
            ("nodejs#", "node"),
        ],
    },
    Known {
        name: "go",
        programs: &["go"],
        versioned: &[],
        // Fedora leaves out the file VERSION.
        packages: &[("golang-bin", "go")],
    },
    Known {
        name: "rust",
        programs: &["rustc"],
        versioned: &["rustc-#"],
        packages: &[
            ("rustc-#", "rustc-#"),
            ("rustc", "rustc"),
            ("rust", "rustc"),
        ],
    },
    Known {
        name: "java",
        programs: &["java"],
        versioned: &[],
        packages: &[],
    },
    Known {
        name: "dotnet",
        programs: &["dotnet"],
        versioned: &[],
        packages: &[],
    },
    Known {
        name: "ruby",
        programs: &["ruby"],
        versioned: &["ruby#"],
        packages: &[("ruby#", "ruby#"), ("ruby", "ruby")],
    },
    Known {
        name: "php",
        programs: &["php"],
        versioned: &["php#"],
        packages: &[
            ("php#-cli", "php#"),
            ("php#", "php#"),
            ("php-cli", "php"),
            ("php", "php"),
        ],
    },
    Known {
        name: "perl",
        programs: &["perl"],
        versioned: &[],
        // With RPM, perl-base can be a small module.
        packages: &[
            ("perl-interpreter", "perl"),
            ("perl-base", "perl"),
            ("perl", "perl"),
        ],
    },
    Known {
        name: "git",
        programs: &["git"],
        versioned: &[],
        packages: &[("git-core", "git"), ("git", "git")],
    },
    Known {
        name: "docker",
        programs: &["docker"],
        versioned: &[],
        packages: &[
            ("docker-ce-cli", "docker"),
            ("docker-cli", "docker"),
            ("docker.io", "docker"),
            ("moby-engine", "docker"),
            ("podman-docker", "docker"),
            ("docker", "docker"),
        ],
    },
    Known {
        name: "podman",
        programs: &["podman"],
        versioned: &[],
        packages: &[("podman", "podman")],
    },
    Known {
        name: "kubectl",
        programs: &["kubectl"],
        versioned: &[],
        packages: &[
            ("kubectl", "kubectl"),
            ("kubernetes-client", "kubectl"),
            ("kubernetes#-client", "kubectl"),
        ],
    },
    Known {
        name: "helm",
        programs: &["helm"],
        versioned: &[],
        packages: &[("helm", "helm")],
    },
    Known {
        name: "terraform",
        programs: &["terraform"],
        versioned: &[],
        packages: &[("terraform", "terraform")],
    },
    Known {
        name: "gcc",
        programs: &["gcc"],
        versioned: &["gcc-#"],
        packages: &[("gcc-#", "gcc-#"), ("gcc", "gcc")],
    },
    Known {
        name: "clang",
        programs: &["clang"],
        versioned: &["clang-#"],
        packages: &[
            ("clang-#", "clang-#"),
            ("clang#", "clang-#"),
            ("clang", "clang"),
        ],
    },
    Known {
        name: "make",
        programs: &["make"],
        versioned: &[],
        packages: &[("make", "make")],
    },
    Known {
        name: "cmake",
        programs: &["cmake"],
        versioned: &[],
        packages: &[("cmake", "cmake")],
    },
    Known {
        name: "ninja",
        programs: &["ninja"],
        versioned: &[],
        packages: &[("ninja-build", "ninja"), ("ninja", "ninja")],
    },
];

/// number is what # stands for in name, "" in a pattern without one.
pub fn number<'a>(pattern: &str, name: &'a str) -> Option<&'a str> {
    let Some((before, after)) = pattern.split_once('#') else {
        return (pattern == name).then_some("");
    };
    let number = name.strip_prefix(before)?.strip_suffix(after)?;
    let digits = number.bytes().all(|c| c.is_ascii_digit() || c == b'.');
    (digits && !number.is_empty()).then_some(number)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn numbers() {
        for (pattern, name, want) in [
            ("python#-minimal", "python3.12-minimal", Some("3.12")),
            ("python#", "python3.12-config", None),
            ("python#", "python", None),
            ("gcc-#", "gcc-13", Some("13")),
            ("gcc-#", "gcc-13-base", None),
            ("git", "git", Some("")),
            ("git", "gitk", None),
        ] {
            assert_eq!(number(pattern, name), want, "{pattern} {name}");
        }
    }
}
