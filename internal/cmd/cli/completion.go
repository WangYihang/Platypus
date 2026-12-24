package cli

import (
	"context"
	"embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alecthomas/kong"

	"github.com/WangYihang/Platypus/internal/cmd/cli/profile"
	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
)

//go:embed completion
var completionScripts embed.FS

type completionCmd struct {
	Shell string `arg:"" enum:"bash,zsh,fish,powershell" help:"bash, zsh, fish or powershell."`
}

func (*completionCmd) Help() string {
	return "The first lines of the output say where to put it."
}

func (c *completionCmd) Run(rc *runContext) error {
	script, err := completionScripts.ReadFile("completion/" + c.Shell)
	if err != nil {
		return err
	}
	_, err = rc.out.Write(script)
	return err
}

// completeCommand is what the scripts ask: it takes the words before the
// cursor. The last one is not finished and has a dot at its end, as some
// shells do not pass on an empty word.
const completeCommand = "__complete"

// completeWait: a shell waits for the answer.
const completeWait = 3 * time.Second

// harmless is a name that no shell reads as anything else, and we not as a
// flag. Hosts choose theirs, and the shell puts it on the command line as it is.
var harmless = regexp.MustCompile(`^[\pL\pN_][\pL\pN_.@-]*$`)

func harmlessOnly(names []string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return !harmless.MatchString(name) })
}

func (rc *runContext) complete(root *kong.Node, words []string) int {
	if len(words) == 0 {
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(rc, completeWait)
	defer cancel()
	current := strings.TrimSuffix(words[len(words)-1], ".")
	for _, word := range candidates(ctx, root, words[:len(words)-1], current) {
		if strings.HasPrefix(word, current) {
			_, _ = fmt.Fprintln(rc.out, word)
		}
	}
	return 0
}

// candidates are the words that may follow before.
func candidates(ctx context.Context, node *kong.Node, before []string, current string) []string {
	conn := &connection{}
	if kong.ApplyDefaults(conn) != nil { // from the environment
		return nil
	}
	positionals := 0
	for len(before) > 0 {
		word := before[0]
		before = before[1:]
		if word == "--" {
			return nil // a command for a host
		}
		if strings.HasPrefix(word, "-") {
			var open *kong.Flag
			if open, before = conn.readFlag(node, word, before); open != nil {
				return valuesOf(ctx, conn, open.Value)
			}
		} else if child := findChild(node, word); child != nil {
			node = child
		} else {
			positionals++
		}
	}
	switch {
	case strings.HasPrefix(current, "-"):
		return flagNames(node)
	case len(node.Children) > 0:
		return childNames(node)
	case len(node.Positional) == 0:
		return nil
	}
	return valuesOf(ctx, conn, node.Positional[min(positionals, len(node.Positional)-1)])
}

// readFlag reads the flag word, and its value from after if it is there. It
// returns the flag if its value is what comes next.
func (c *connection) readFlag(node *kong.Node, word string, after []string) (open *kong.Flag, rest []string) {
	flag, value, hasValue := findFlag(node, word)
	switch {
	case flag == nil || flag.IsBool():
		return nil, after
	case !hasValue && len(after) == 0:
		return flag, nil
	case !hasValue:
		value, after = after[0], after[1:]
	}
	c.take(flag.Name, value)
	return nil, after
}

// take keeps a flag that says which hosts to ask for.
func (c *connection) take(name, value string) {
	switch name {
	case "profile":
		c.Profile = given(value)
	case "project":
		c.Project = given(value)
	}
}

func findChild(node *kong.Node, name string) *kong.Node {
	if i := slices.IndexFunc(node.Children, func(c *kong.Node) bool { return c.Name == name }); i >= 0 {
		return node.Children[i]
	}
	return nil
}

func childNames(node *kong.Node) []string {
	var names []string
	for _, c := range node.Children {
		if !c.Hidden {
			names = append(names, c.Name)
		}
	}
	return names
}

func findFlag(node *kong.Node, word string) (flag *kong.Flag, value string, hasValue bool) {
	name, value, hasValue := strings.Cut(word, "=")
	for _, group := range node.AllFlags(true) {
		for _, f := range group {
			if name == "--"+f.Name || f.Short != 0 && name == "-"+string(f.Short) {
				return f, value, hasValue
			}
		}
	}
	return nil, "", false
}

func flagNames(node *kong.Node) []string {
	var names []string
	for _, group := range node.AllFlags(true) {
		for _, f := range group {
			names = append(names, "--"+f.Name)
		}
	}
	return names
}

// valuesOf are the values of a flag or an argument, if they are known: those of
// its enum, or what its tag complete says: host, profile, or a list.
func valuesOf(ctx context.Context, conn *connection, v *kong.Value) []string {
	if v.Enum != "" {
		return v.EnumSlice()
	}
	switch what := v.Tag.Get("complete"); what {
	case "":
		return nil
	case "host":
		return harmlessOnly(hostNames(ctx, conn))
	case "profile":
		store, err := profile.Open()
		if err != nil {
			return nil
		}
		return harmlessOnly(store.Names())
	default:
		return strings.Split(what, ",")
	}
}

// hostNames says nothing about an error: it would be in the middle of a
// command line.
func hostNames(ctx context.Context, conn *connection) []string {
	client, err := conn.client()
	if err != nil {
		return nil
	}
	var names []string
	for h, err := range client.Hosts(ctx, platypus.Filter{}) {
		if err != nil {
			break
		}
		names = append(names, h.Name)
	}
	return names
}
