// Package sshconfig adds hosts to a person's SSH configuration that ssh reaches
// through a program of yours (ProxyCommand). It keeps them in a file of its own in
// ~/.ssh, and puts one Include line at the top of ~/.ssh/config.
//
// # Security
//
// The file names a program that ssh runs, so everything in it is checked: what
// could begin another line or end a quote is an error, and nothing is written.
//
// The hosts are written with StrictHostKeyChecking no and without a list of known
// hosts. That is right only if your program makes sure itself that it talks to the
// right machine, as for package sshserve, whose host key is new each time. Do not
// use it for a plain TCP connection.
package sshconfig

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// File is the file of one program in the folder .ssh.
type File struct {
	// Name is its name, such as example_config: a ValidName that does not end with a
	// dot, so no path. Names that SSH uses itself, such as config, known_hosts and
	// id_*, are refused.
	Name string
	// Head is the text at its top, such as who wrote it and how to take it out.
	// Each line is a comment or empty.
	Head string
	// Mark begins each section, before its title. Empty: "# Hosts of ". Keep it
	// the same between versions of your program, or it does not find its sections.
	Mark string
	// Dir is the folder. Empty: .ssh in the home of the user.
	Dir string
}

// Section is a group of hosts that are reached in the same way.
type Section struct {
	// Title tells it from the others, such as "shop at example.com". One line.
	Title string
	// Hosts are the names, each of which must pass ValidName.
	Hosts []string
	// User is the name that ssh gives the server. Empty: that of the person.
	User string
	// Program is the path of the program that ssh runs for each connection.
	Program string
	// Args are its arguments, as they are: each is quoted for this system. A
	// control character or a double quote is an error, as the file cannot have it.
	// So are $ and ` on Windows, which no quoting keeps from every ssh there, and a
	// Program that is a batch file.
	Args []string
	// Tokens are more arguments, in which ssh puts something for %n (the name
	// that was typed), %h, %p and %r (the user): "%n" or "--user=%r". Beside that
	// they have only letters, digits and . _ = -
	//
	// %r is what somebody typed or a URL named, and ssh before 9.6 puts it before a
	// shell without a check (CVE-2023-51385).
	Tokens []string
	// OtherUser, if set, takes the place of Tokens when the person gave ssh another
	// user than User, which then must be set: ssh root@web-01. ssh itself compares
	// them. The program does not get the name, but your server does, in the SSH
	// protocol: as Request.User in package sshserve.
	//
	// ssh takes capitals for small letters there. So with a host WEB in one section
	// and web in another, both with OtherUser, ssh USER@web with User written out
	// runs the program of the section that comes first.
	OtherUser []string
}

// Use says where a name is in use.
type Use int

const (
	// ByUser: in the configuration of the user, or a file that it includes.
	ByUser Use = iota + 1
	// BySection: in another section of the file.
	BySection
)

// ValidName says whether name can be a host in the file: letters, digits, dots,
// underscores and hyphens, the first a letter or digit. Neither ssh nor a shell
// reads such a name as something else.
func ValidName(name string) bool { return validName.MatchString(name) }

// Taken are the names that lead elsewhere already, for the section with this title:
// those of the user and of the other sections. Patterns such as *.example.com are
// not in it.
func (f File) Taken(title string) (map[string]Use, error) {
	f, err := f.checked()
	if err != nil {
		return nil, err
	}
	_, taken, err := f.others(title)
	return taken, err
}

// Set writes s in place of the section with the same title and keeps the others. A
// section without hosts is taken out. It also writes the Include line, if that is
// not there. An error is returned, and nothing written, if a field is not valid
// or a name is Taken.
//
// A file is replaced as a whole and keeps its mode; a symbolic link stays one. Two
// programs that call Set at the same time can lose the section of one.
func (f File) Set(s Section) error {
	f, err := f.checked()
	if err != nil {
		return err
	}
	if err := s.check(); err != nil {
		return err
	}
	sections, taken, err := f.others(s.Title)
	if err != nil {
		return err
	}
	for _, h := range s.Hosts {
		if taken[h] != 0 {
			return errors.New("sshconfig: the name " + h + " is in use already")
		}
	}
	text := f.Head + strings.Join(sections, "")
	if len(s.Hosts) > 0 {
		text += "\n" + f.Mark + s.Title + "\n" + s.text()
	}
	return f.write(text)
}

// Remove takes out the Include line and deletes the file. It is no error if they
// are not there.
func (f File) Remove() error {
	f, err := f.checked()
	if err != nil {
		return err
	}
	return f.remove()
}

// checked is f with what is empty filled in.
func (f File) checked() (File, error) {
	if !ValidName(f.Name) || strings.HasSuffix(f.Name, ".") || usedBySSH(f.Name) {
		return f, invalid("Name", f.Name)
	}
	if f.Mark == "" {
		f.Mark = "# Hosts of "
	}
	if !strings.HasPrefix(f.Mark, "#") || hasControl(f.Mark) {
		return f, invalid("Mark", f.Mark)
	}
	if f.Head != "" && !strings.HasSuffix(f.Head, "\n") {
		f.Head += "\n"
	}
	for line := range strings.Lines(f.Head) {
		line = strings.TrimSuffix(line, "\n")
		if line != "" && !strings.HasPrefix(line, "#") || hasControl(line) || strings.HasPrefix(line, f.Mark) {
			return f, invalid("Head", line)
		}
	}
	if f.Dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return f, err
		}
		f.Dir = filepath.Join(home, ".ssh")
	}
	return f, nil
}

// usedBySSH says whether SSH itself has a file with this name, also on a system
// for which capitals are the same as small letters.
func usedBySSH(name string) bool {
	name = strings.ToLower(name)
	return slices.Contains([]string{"config", "authorized_keys", "authorized_keys2", "environment", "rc"}, name) ||
		strings.HasPrefix(name, "known_hosts") || strings.HasPrefix(name, "id_")
}
