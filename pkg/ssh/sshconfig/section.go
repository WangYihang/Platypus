package sshconfig

import (
	"errors"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	// validToken has nothing that a shell reads.
	validToken = regexp.MustCompile(`^([A-Za-z0-9._=-]|%[nhpr])+$`)
	// plain is a word that a POSIX shell takes as it is.
	plain = regexp.MustCompile(`^[\w@%+=:,./-]+$`)
)

func invalid(field, value string) error {
	return errors.New("sshconfig: an SSH configuration cannot have the " + field + " " + strconv.Quote(value))
}

func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

// check refuses what the file or the command line cannot say. The file names a
// program to run, so nothing here is a guess.
func (s Section) check() error {
	if s.Title == "" || hasControl(s.Title) {
		return invalid("Title", s.Title)
	}
	for _, h := range s.Hosts {
		if !ValidName(h) {
			return invalid("host", h)
		}
	}
	if s.User != "" && !ValidName(s.User) {
		return invalid("User", s.User)
	}
	if s.Program == "" && len(s.Hosts) == 0 {
		return nil // it is taken out
	}
	return s.checkCommand()
}

func (s Section) checkCommand() error {
	if s.Program == "" || strings.HasPrefix(s.Program, "-") || !canQuote(s.Program, runtime.GOOS) || isBatch(s.Program, runtime.GOOS) {
		return invalid("Program", s.Program)
	}
	for _, a := range s.Args {
		if !canQuote(a, runtime.GOOS) {
			return invalid("argument", a)
		}
	}
	if len(s.OtherUser) > 0 && s.User == "" {
		return errors.New("sshconfig: OtherUser needs a User")
	}
	for _, t := range slices.Concat(s.Tokens, s.OtherUser) {
		if !validToken.MatchString(t) {
			return invalid("token", t)
		}
	}
	return nil
}

// text is the section as in the file, after its title.
func (s Section) text() string {
	host := "Host " + strings.Join(s.Hosts, " ") + "\n"
	command := "  ProxyCommand " + s.proxyCommand(s.Tokens, runtime.GOOS) + "\n"
	rest := "  StrictHostKeyChecking no\n  UserKnownHostsFile " + os.DevNull + "\n  LogLevel ERROR\n  ServerAliveInterval 30\n"
	if s.User != "" {
		host += "  User " + s.User + "\n"
	}
	if len(s.OtherUser) == 0 {
		return host + command + rest
	}
	// What comes first counts. Host and not Match a second time, as Match takes
	// capitals for small letters, and would take a host of somebody else.
	return host + rest +
		"Match originalhost " + strings.Join(s.Hosts, ",") + " user " + s.User + "\n" + command +
		"Host " + strings.Join(s.Hosts, " ") + "\n  ProxyCommand " + s.proxyCommand(s.OtherUser, runtime.GOOS) + "\n"
}

// proxyCommand is the line that ssh runs. ssh turns %% into % in it.
func (s Section) proxyCommand(tokens []string, system string) string {
	line := quote(s.Program, system)
	for _, a := range s.Args {
		line += " " + quote(a, system)
	}
	line = strings.ReplaceAll(line, "%", "%%")
	for _, t := range tokens {
		line += " " + t
	}
	return line
}

// Windows has two kinds of ssh. That of Microsoft gives the line to CreateProcess
// as it is, without cmd.exe, so | < > & ^ and %NAME% mean nothing there, and the
// program takes the line apart at spaces outside of double quotes (sshconnect.c
// and w32fd.c of PowerShell/openssh-portable, branch latestw_all). That of Git for
// Windows gives it to a POSIX shell. Double quotes are right for both, except for
// $ and `.

func canQuote(word, system string) bool {
	return utf8.ValidString(word) && !hasControl(word) && !strings.Contains(word, `"`) && (system != "windows" || !strings.ContainsAny(word, "$`"))
}

// isBatch says whether Windows would start cmd.exe for the program, which reads
// its arguments in a way of its own.
func isBatch(program, system string) bool {
	program = strings.ToLower(strings.TrimRight(program, ". "))
	return system == "windows" && (strings.HasSuffix(program, ".bat") || strings.HasSuffix(program, ".cmd"))
}

// quote is word as one word of the line, with quotes only where needed.
func quote(word, system string) string {
	if system != "windows" {
		if plain.MatchString(word) {
			return word
		}
		return posixQuote(word)
	}
	if word != "" && !strings.ContainsAny(word, " &()^;,|<>'*?[]{}~#!") {
		return word
	}
	// A backslash before the last quote would take its meaning away.
	end := word[len(strings.TrimRight(word, `\`)):]
	return `"` + word + end + `"`
}

// posixQuote is for two readers: the shell, and before it ssh, which only looks
// whether the quotes of the line are in pairs, and for which a backslash before a
// quote takes its meaning away also inside single quotes.
func posixQuote(word string) string {
	line, backslashes := "'", 0
	for i, r := range word {
		if r != '\\' {
			backslashes = 0
		} else {
			backslashes++
		}
		rest := word[i+utf8.RuneLen(r):]
		switch {
		case r == '\'':
			line += `'\''`
		case backslashes%2 == 1 && (rest == "" || rest[0] == '\''):
			line += `'\\'`
		default:
			line += string(r)
		}
	}
	return line + "'"
}
