//! The tools of the system: from packages, from directories of their own,
//! and programs that neither explains.

use crate::item::{Source, Tool};
use crate::packages::Package;
use crate::tools::{number, Known, TOOLS};
use crate::version::{go, node, numbers, quoted, upstream};
use std::collections::BTreeSet;

/// Where a plain name is looked for, in this order.
pub const PATH: &[&str] = &["/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin"];
const GO: &[&str] = &["/usr/local/go", "/usr/lib/golang", "/usr/lib/go"];
const JAVA: &[&str] = &["/usr/lib/jvm", "/opt/java"];
const DOTNET: &[&str] = &["/usr/share/dotnet", "/usr/lib/dotnet", "/usr/lib64/dotnet"];
/// What is in the directory of .NET, the more useful first.
pub const DOTNET_PARTS: &[(&str, &str)] = &[
    ("dotnet-sdk", "sdk"),
    ("dotnet-runtime", "shared/Microsoft.NETCore.App"),
];
const MAX_NAMES: usize = 20_000;
const MAX_VERSIONS: usize = 200;
const MAX_LINKS: usize = 20;

struct Found {
    /// The program behind all links, or the directory it is in.
    real: String,
    tool: Tool,
}

pub struct System<'s, 'p> {
    src: &'s mut Source<'p>,
    /// What is in each directory of PATH.
    names: Vec<(&'static str, BTreeSet<String>)>,
    found: Vec<Found>,
}

/// tools returns those of the system.
pub fn tools(src: &mut Source, packages: &[Package]) -> Vec<Tool> {
    let mut names = Vec::new();
    for dir in PATH {
        // On merged systems it is another one's second name.
        if !src.is_link(dir) {
            let entries = src.list(dir, MAX_NAMES);
            names.push((*dir, entries.into_iter().map(|e| e.name).collect()));
        }
    }
    let mut system = System {
        src,
        names,
        found: Vec::new(),
    };
    system.directories();
    for known in TOOLS {
        system.packaged(known, packages);
        system.programs(known);
        system.default(known);
    }
    system.found.into_iter().map(|f| f.tool).collect()
}

/// versions are the directories in dir, the newest first.
pub fn versions(src: &mut Source, dir: &str) -> Vec<String> {
    let entries = src.list(dir, MAX_VERSIONS).into_iter();
    // Links are second names, such as 3.12 or latest.
    let real = entries.filter(|e| e.stat.is_dir && !e.name.starts_with('.'));
    let mut names: Vec<_> = real.map(|e| e.name).collect();
    names.sort_by_key(|n| std::cmp::Reverse(numbers(n)));
    names
}

/// read returns the text of a file that has a version in it.
pub fn read(src: &mut Source, path: &str) -> Option<String> {
    let st = src.file(path)?;
    src.text(path, &st)
}

impl System<'_, '_> {
    fn directories(&mut self) {
        let mut roots: Vec<String> = GO.iter().map(|d| d.to_string()).collect();
        let debian = self.src.list("/usr/lib", MAX_NAMES).into_iter();
        let debian = debian.filter(|e| number("go-#", &e.name).is_some());
        roots.extend(debian.map(|e| format!("/usr/lib/{}", e.name)));
        for dir in roots {
            let text = read(self.src, &format!("{dir}/VERSION"));
            if let Some(version) = text.as_deref().and_then(go) {
                self.add("go", version, &dir, &dir);
            }
        }
        for root in JAVA {
            for name in versions(self.src, root) {
                let dir = format!("{root}/{name}");
                let Some(text) = read(self.src, &format!("{dir}/release")) else {
                    continue;
                };
                let version = quoted(&text, "JAVA_VERSION=").unwrap_or_default();
                self.add("java", version, &dir, &dir);
                let arch = quoted(&text, "OS_ARCH=").unwrap_or_default();
                self.last().arch = arch.to_string();
            }
        }
        for root in DOTNET {
            for (tool, part) in DOTNET_PARTS {
                for version in versions(self.src, &format!("{root}/{part}")) {
                    let dir = format!("{root}/{part}/{version}");
                    self.add(tool, &version, &dir, &format!("{root}/dotnet"));
                }
            }
        }
    }

    /// packaged goes by the packages with the longest number in the name
    /// first: python3 or gcc can be a package that only requires another.
    fn packaged<'k>(&mut self, known: &Known, packages: &'k [Package]) {
        let mut having = Vec::new();
        for (pattern, program) in known.packages {
            let of = |p: &'k Package| Some((number(pattern, &p.name)?, *program, p));
            having.extend(packages.iter().filter_map(of));
        }
        having.sort_by_key(|(number, ..)| std::cmp::Reverse(number.len()));
        for (number, program, p) in having {
            // A package installs nothing below /usr/local.
            let name = program.replace('#', number);
            let mut dirs = self.names.iter().filter(|(dir, _)| !dir.contains("local"));
            let Some((dir, _)) = dirs.find(|(_, names)| names.contains(&name)) else {
                continue;
            };
            let path = format!("{dir}/{name}");
            let real = self.real(&path);
            if self.at(&real).is_some() {
                continue;
            }
            self.add(known.name, upstream(&p.version), &path, &real);
            let tool = self.last();
            tool.source = "package";
            tool.package = p.name.clone();
            tool.package_version = p.version.clone();
            tool.arch = p.arch.clone();
        }
    }

    /// programs adds what no package and no directory has.
    fn programs(&mut self, known: &Known) {
        let patterns = || known.programs.iter().chain(known.versioned);
        let mut paths = Vec::new();
        for (dir, names) in &self.names {
            let known = names
                .iter()
                .filter(|n| patterns().any(|p| number(p, n).is_some()));
            paths.extend(known.map(|n| format!("{dir}/{n}")));
        }
        for path in paths {
            let real = self.real(&path);
            if self.at(&real).is_none() {
                let version = self.beside(known.name, &real).unwrap_or_default();
                self.add(known.name, &version, &real, &real);
                self.last().source = "program";
            }
        }
    }

    /// beside looks for the version in the headers installed with a program.
    fn beside(&mut self, tool: &str, real: &str) -> Option<String> {
        let (prefix, name) = real.rsplit_once("/bin/")?;
        match tool {
            "node" => node(&read(
                self.src,
                &format!("{prefix}/include/node/node_version.h"),
            )?),
            "python" => {
                let text = read(self.src, &format!("{prefix}/include/{name}/patchlevel.h"))?;
                quoted(&text, "#define PY_VERSION ").map(|v| v.trim_end_matches('+').to_string())
            }
            _ => None,
        }
    }

    fn default(&mut self, known: &Known) {
        let first = known.programs.iter().find_map(|name| {
            let (dir, _) = self.names.iter().find(|(_, names)| names.contains(*name))?;
            Some(format!("{dir}/{name}"))
        });
        let at = first.and_then(|path| {
            let real = self.real(&path);
            self.at(&real)
        });
        if let Some(at) = at {
            self.found[at].tool.default = true;
        }
    }

    fn at(&self, real: &str) -> Option<usize> {
        let has = |f: &Found| {
            let rest = real.strip_prefix(f.real.as_str());
            rest.is_some_and(|r| r.is_empty() || r.starts_with('/'))
        };
        self.found.iter().position(has)
    }

    fn add(&mut self, tool: &'static str, version: &str, path: &str, real: &str) {
        self.found.push(Found {
            real: real.to_string(),
            tool: Tool {
                tool,
                version: version.to_string(),
                path: path.to_string(),
                source: "directory",
                ..Default::default()
            },
        });
    }

    fn last(&mut self) -> &mut Tool {
        &mut self.found.last_mut().expect("just added").tool
    }

    /// real follows the links in a path as far as the plugin may see them.
    fn real(&self, path: &str) -> String {
        let parts = |p: &str| p.split('/').rev().map(str::to_string).collect::<Vec<_>>();
        let (mut done, mut todo, mut links) = (String::new(), parts(path), 0);
        while let Some(part) = todo.pop() {
            match part.as_str() {
                "" | "." => continue,
                ".." => {
                    done.truncate(done.rfind('/').unwrap_or(0));
                    continue;
                }
                _ => {}
            }
            let next = format!("{done}/{part}");
            let link = self.src.link(&next).filter(|_| links < MAX_LINKS);
            match link {
                Some(target) => {
                    links += 1;
                    if target.starts_with('/') {
                        done.clear();
                    }
                    todo.extend(parts(&target));
                }
                None => done = next,
            }
        }
        done
    }
}
