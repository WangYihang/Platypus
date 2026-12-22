//! Just enough of shell syntax to say what a command line runs. It is a
//! heuristic for the flags: quotes are dropped, nothing is expanded.

/// One simple command of a line.
#[derive(Debug, Default)]
pub struct Cmd {
    pub words: Vec<String>,
    /// The command whose output it reads: "a | b".
    pub piped_from: Option<usize>,
    /// The command it stands in: "a $(b)", "a <(b)".
    pub inside: Option<usize>,
}

/// Run something else, given as their arguments.
const WRAPPERS: &[&str] = &[
    "sudo", "doas", "env", "nohup", "exec", "nice", "ionice", "setsid", "time", "timeout",
    "command", "builtin", "stdbuf", "chronic", "eval", "if", "then", "else", "elif", "while",
    "until", "do", "!", "{",
];
const INTERPRETERS: &[&str] = &[
    "sh", "bash", "dash", "ash", "zsh", "ksh", "fish", "python", "python2", "python3", "perl",
    "ruby", "php", "node", "lua",
];

pub fn base(word: &str) -> &str {
    word.rsplit('/').next().unwrap_or(word)
}

fn is_interpreter(word: &str) -> bool {
    let name = base(word);
    INTERPRETERS.contains(&name) || name.starts_with("python3.")
}

fn is_assignment(word: &str) -> bool {
    word.split_once('=').is_some_and(|(name, _)| {
        !name.is_empty() && name.chars().all(|c| c.is_ascii_alphanumeric() || c == '_')
    })
}

impl Cmd {
    /// Whether it runs one of these, also as "sh -c x".
    pub fn is(&self, names: &[&str]) -> bool {
        self.runs().iter().any(|p| names.contains(&base(p)))
    }

    /// The word that names what runs, after assignments and wrappers.
    pub fn program(&self) -> Option<&str> {
        self.program_at(0).map(|i| self.words[i].as_str())
    }

    fn program_at(&self, from: usize) -> Option<usize> {
        let mut wrapped = false;
        for (i, w) in self.words.iter().enumerate().skip(from) {
            let option =
                wrapped && (w.starts_with('-') || w.starts_with(|c: char| c.is_ascii_digit()));
            if WRAPPERS.contains(&base(w)) {
                wrapped = true;
            } else if !is_assignment(w) && !option {
                return Some(i);
            }
        }
        None
    }

    /// What runs: the program and, when that is an interpreter, its script
    /// or the program in "sh -c". Files read with source are not in it.
    pub fn runs(&self) -> Vec<&str> {
        let mut out = Vec::new();
        let mut from = 0;
        while let Some(at) = self.program_at(from) {
            out.push(self.words[at].as_str());
            if !is_interpreter(&self.words[at]) {
                break;
            }
            let args = &self.words[at + 1..];
            match args.iter().position(|w| !w.starts_with('-')) {
                Some(n) => from = at + 1 + n,
                None => break,
            }
        }
        out
    }

    /// An interpreter without a script or a program runs its input.
    pub fn runs_its_input(&self) -> bool {
        let Some(at) = self.program_at(0) else {
            return false;
        };
        let mut args = self.words[at + 1..].iter().map(String::as_str);
        is_interpreter(&self.words[at])
            && match args.find(|w| *w != "-" && !is_redirection(w)) {
                None | Some("/dev/stdin") => true,
                // "-s" says so; "-ex" and the like are shell options.
                Some(w) => w.starts_with('-') && !w.contains(['c', 'm']) && !w.starts_with("--"),
            }
    }

    /// Its arguments are run: "sh -c x", "eval x", "source x".
    pub fn runs_its_arguments(&self) -> bool {
        let program = self.program();
        let shell = program.is_some_and(is_interpreter);
        shell || self.is(&["source", "."]) || self.words.iter().any(|w| w == "eval")
    }
}

fn is_redirection(word: &str) -> bool {
    word.starts_with(['>', '<']) || word.ends_with(">&1")
}

/// split returns the commands of a line, in order.
pub fn split(line: &str) -> Vec<Cmd> {
    let mut s = Splitter::default();
    s.cmds.push(Cmd::default());
    let chars: Vec<char> = line.chars().collect();
    let mut i = 0;
    while i < chars.len() {
        let next = chars.get(i + 1).copied().unwrap_or(' ');
        i += s.step(chars[i], next, i.checked_sub(1).map(|p| chars[p]));
    }
    s.end_word();
    s.cmds
}

#[derive(Default)]
struct Splitter {
    cmds: Vec<Cmd>,
    at: usize,
    word: String,
    in_backticks: bool,
}

impl Splitter {
    /// step takes a character and says how many were used.
    fn step(&mut self, c: char, next: char, before: Option<char>) -> usize {
        match (c, next) {
            ('\\', _) => {
                self.word.push(next);
                return 2;
            }
            ('$' | '<' | '>', '(') => {
                self.open();
                return 2;
            }
            ('|', '|') | ('&', '&') => {
                self.start(None);
                return 2;
            }
            ('|', _) => self.start(Some(self.at)),
            // ">&", "&>" and "2>&1" are redirections.
            ('&', _) if before != Some('>') && next != '>' => self.start(None),
            (';' | '\n' | '(', _) => self.start(None),
            (')', _) => self.close(),
            ('`', _) => {
                match self.in_backticks {
                    true => self.close(),
                    false => self.open(),
                }
                self.in_backticks = !self.in_backticks;
            }
            ('\'' | '"', _) => {}
            (c, _) if c.is_whitespace() => self.end_word(),
            _ => self.word.push(c),
        }
        1
    }

    fn end_word(&mut self) {
        if !self.word.is_empty() {
            let word = std::mem::take(&mut self.word);
            self.cmds[self.at].words.push(word);
        }
    }

    fn start(&mut self, piped_from: Option<usize>) {
        self.end_word();
        let inside = self.cmds[self.at].inside;
        self.cmds.push(Cmd {
            piped_from,
            inside,
            ..Default::default()
        });
        self.at = self.cmds.len() - 1;
    }

    fn open(&mut self) {
        // "sh -c x$(y)": the word goes on after the inner command.
        self.end_word();
        self.cmds.push(Cmd {
            inside: Some(self.at),
            ..Default::default()
        });
        self.at = self.cmds.len() - 1;
    }

    fn close(&mut self) {
        self.end_word();
        if let Some(outer) = self.cmds[self.at].inside {
            self.at = outer;
        }
    }
}
