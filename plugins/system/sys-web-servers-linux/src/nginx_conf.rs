//! The configuration of nginx, read as nginx does it: directives with
//! arguments and blocks, and the files that `include` names.

use collector::glob;
use collector::host::{read_file, stat_file, Host};
use collector::text::decode;
use report::{note, read_note, Note};
use std::collections::BTreeSet;

const MAX_FILES: usize = 500;
const MAX_FILE: usize = 1 << 20;
const MAX_DEPTH: usize = 10;
/// nginx itself has no use for more than a few.
const MAX_BLOCKS: usize = 50;

#[derive(Debug, PartialEq)]
pub struct Directive {
    pub name: String,
    pub args: Vec<String>,
    pub block: Vec<Directive>,
}

impl Directive {
    pub fn first(&self) -> &str {
        self.args.first().map_or("", String::as_str)
    }
}

/// all are the directives with their blocks, from the outside in.
pub fn all(tree: &[Directive]) -> Vec<&Directive> {
    tree.iter()
        .flat_map(|d| std::iter::once(d).chain(all(&d.block)))
        .collect()
}

pub struct Reader<'a> {
    pub host: &'a dyn Host,
    /// What the names of included files are relative to.
    pub dir: String,
    pub files: usize,
    /// All that were read, for `nginx -t` reads them too.
    pub paths: BTreeSet<String>,
    pub notes: Vec<Note>,
}

impl Reader<'_> {
    pub fn read(&mut self, path: &str, depth: usize) -> Vec<Directive> {
        self.files += 1;
        if self.files > MAX_FILES || depth > MAX_DEPTH {
            self.too_many(path);
            return Vec::new();
        }
        self.paths.insert(path.to_string());
        let file =
            stat_file(self.host, path).and_then(|s| read_file(self.host, path, s.size, MAX_FILE));
        match file {
            Ok((data, cut)) => {
                if cut {
                    self.notes.push(note(path, "file_cut"));
                }
                let text = decode(&data);
                self.block(&mut Tokens { text: &text, at: 0 }, depth, 0)
            }
            Err(e) => {
                self.notes.push(read_note(path, &e));
                Vec::new()
            }
        }
    }

    /// Once is enough: a file may name thousands.
    fn too_many(&mut self, path: &str) {
        if self.notes.iter().all(|n| n.note != "too_many_files") {
            self.notes.push(note(path, "too_many_files"));
        }
    }

    fn block(&mut self, tokens: &mut Tokens, depth: usize, blocks: usize) -> Vec<Directive> {
        let mut out = Vec::new();
        let mut line: Vec<String> = Vec::new();
        while let Some(token) = tokens.next() {
            let block = match token {
                Token::Word(word) => {
                    line.push(word);
                    continue;
                }
                Token::Close => return out,
                Token::End => Vec::new(),
                Token::Open
                    if blocks >= MAX_BLOCKS
                        || line.first().is_some_and(|n| n.ends_with("_by_lua_block")) =>
                {
                    tokens.skip_code();
                    Vec::new()
                }
                Token::Open => self.block(tokens, depth, blocks + 1),
            };
            let mut args = std::mem::take(&mut line).into_iter();
            let Some(name) = args.next() else { continue };
            let args: Vec<String> = args.collect();
            match (name.as_str(), args.first()) {
                ("include", Some(pattern)) => out.extend(self.include(pattern, depth)),
                _ => out.push(Directive { name, args, block }),
            }
        }
        out
    }

    fn include(&mut self, pattern: &str, depth: usize) -> Vec<Directive> {
        let pattern = absolute(&self.dir, pattern);
        let files = self.expand(&pattern);
        files.iter().flat_map(|f| self.read(f, depth + 1)).collect()
    }

    /// expand finds the files of a pattern, one directory after the other.
    fn expand(&mut self, pattern: &str) -> Vec<String> {
        let mut found = vec![String::new()];
        for part in pattern.split('/').skip(1) {
            let mut next = Vec::new();
            for dir in &found {
                if !part.contains(['*', '?']) {
                    next.push(format!("{dir}/{part}"));
                    continue;
                }
                match self.host.list(dir, 2 * MAX_FILES) {
                    Ok((entries, _)) => {
                        let names = entries.iter().map(|e| &e.name);
                        // As in a shell, a star does not find hidden files.
                        let names = names.filter(|n| !n.starts_with('.') && glob::matches(part, n));
                        next.extend(names.map(|n| format!("{dir}/{n}")));
                    }
                    Err(collector::host::HostError::NotFound) => {}
                    Err(e) => self.notes.push(read_note(dir, &e)),
                }
            }
            if next.len() > MAX_FILES {
                self.too_many(pattern);
                next.truncate(MAX_FILES);
            }
            found = next;
        }
        found
    }
}

pub fn absolute(dir: &str, path: &str) -> String {
    match path.starts_with('/') {
        true => path.to_string(),
        false => format!("{}/{path}", dir.trim_end_matches('/')),
    }
}

enum Token {
    Word(String),
    Open,
    Close,
    End,
}

struct Tokens<'a> {
    text: &'a str,
    at: usize,
}

impl Tokens<'_> {
    fn peek(&self) -> Option<char> {
        self.text[self.at..].chars().next()
    }

    fn take(&mut self) -> Option<char> {
        let c = self.peek()?;
        self.at += c.len_utf8();
        Some(c)
    }

    fn next(&mut self) -> Option<Token> {
        loop {
            match self.take()? {
                c if c.is_whitespace() => {}
                '#' => while self.take().is_some_and(|c| c != '\n') {},
                '{' => return Some(Token::Open),
                '}' => return Some(Token::Close),
                ';' => return Some(Token::End),
                quote @ ('"' | '\'') => return Some(Token::Word(self.quoted(quote))),
                c => return Some(Token::Word(self.word(c))),
            }
        }
    }

    fn quoted(&mut self, quote: char) -> String {
        let mut out = String::new();
        while let Some(c) = self.take() {
            match c {
                c if c == quote => break,
                '\\' => out.extend(self.escaped()),
                c => out.push(c),
            }
        }
        out
    }

    fn word(&mut self, first: char) -> String {
        let mut out = String::new();
        let mut c = first;
        loop {
            match c {
                '\\' => out.extend(self.escaped()),
                // ${name} is no block.
                '$' if self.peek() == Some('{') => {
                    out.push(c);
                    while let Some(c) = self.take() {
                        out.push(c);
                        if c == '}' {
                            break;
                        }
                    }
                }
                c => out.push(c),
            }
            match self.peek() {
                Some(next) if !next.is_whitespace() && !matches!(next, ';' | '{') => c = next,
                _ => return out,
            }
            self.take();
        }
    }

    /// escaped keeps the backslash unless it hides a quote or a space.
    fn escaped(&mut self) -> Vec<char> {
        match self.take() {
            Some(c @ ('"' | '\'' | '\\' | ' ' | ';' | '{' | '}')) => vec![c],
            Some(c) => vec!['\\', c],
            None => Vec::new(),
        }
    }

    /// skip_code passes over a block of Lua, which has braces of its own.
    fn skip_code(&mut self) {
        let mut open = 1;
        while open > 0 {
            match self.take() {
                Some('{') => open += 1,
                Some('}') => open -= 1,
                Some(_) => {}
                None => return,
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::FakeHost;

    fn read(host: &FakeHost) -> (Vec<Directive>, Vec<Note>) {
        let mut reader = Reader {
            host,
            dir: "/etc/nginx".into(),
            files: 0,
            paths: BTreeSet::new(),
            notes: Vec::new(),
        };
        (reader.read("/etc/nginx/nginx.conf", 0), reader.notes)
    }

    #[test]
    fn reads_what_nginx_accepts() {
        let host = FakeHost::new(|_| true)
            .file(
                "/etc/nginx/nginx.conf",
                "user nginx; # a; comment {\nhttp {\n  log_format m '$a \"$b\" ' '${c}d';\n\
                 content_by_lua_block { if x then y = {} end }\n  location ~ \"^/a{2}\\.php$\" { deny all; }\n\
                 include conf.d/*.conf; include mime.types;\n}\n",
            )
            .file("/etc/nginx/conf.d/b.conf", "server_name b;")
            .file("/etc/nginx/conf.d/a.conf", "server_name a www.a;")
            .file("/etc/nginx/conf.d/.a.conf", "server_name hidden;")
            .file("/etc/nginx/conf.d/off", "server_name off;");
        let (tree, notes) = read(&host);
        let seen: Vec<String> = all(&tree)
            .iter()
            .map(|d| format!("{} {}", d.name, d.args.join("|")))
            .collect();
        assert_eq!(
            seen,
            [
                "user nginx",
                "http ",
                "log_format m|$a \"$b\" |${c}d",
                "content_by_lua_block ",
                "location ~|^/a{2}\\.php$",
                "deny all",
                "server_name a|www.a",
                "server_name b",
            ]
        );
        assert_eq!(notes, [note("/etc/nginx/mime.types", "missing")]);
    }

    #[test]
    fn a_file_that_includes_itself_ends() {
        let host = FakeHost::new(|_| true).file("/etc/nginx/nginx.conf", "include nginx.conf;");
        let (tree, notes) = read(&host);
        assert_eq!((tree.len(), notes[0].note), (0, "too_many_files"));
    }

    /// They end the plugin otherwise, for want of memory or stack.
    #[test]
    fn a_configuration_made_to_be_too_much_ends() {
        for text in [
            "a {".repeat(300_000),
            "include nginx.conf;".repeat(50_000),
            "include /*/*/*/*/*/*/*/*;".repeat(100),
        ] {
            let mut host = FakeHost::new(|_| true).file("/etc/nginx/nginx.conf", &text);
            for n in 0..30 {
                host = host.file(&format!("/etc/nginx/{n}/x"), "");
            }
            assert!(read(&host).1.len() < 1000);
        }
    }

    #[test]
    fn half_a_file_is_no_trouble() {
        let text = "http { server { listen \"80\"; x \\; $";
        for end in 0..=text.len() {
            let host = FakeHost::new(|_| true)
                .file("/etc/nginx/nginx.conf", &format!("{}\n", &text[..end]));
            read(&host);
        }
    }
}
