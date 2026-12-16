package config

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/alecthomas/kong"
	"gopkg.in/yaml.v3"
)

// FileError reports a problem with the config file itself (unreadable,
// not YAML, unknown keys). Callers can errors.As it out of kong's
// parse error to print it without the usage text.
type FileError struct {
	Path string
	Err  error
}

func (e *FileError) Error() string { return fmt.Sprintf("config file %s: %v", e.Path, e.Err) }
func (e *FileError) Unwrap() error { return e.Err }

// configFlag is the name of the flag that selects the config file. It
// cannot itself be set from the file.
const configFlag = "config"

// NewParser builds the kong parser for target, which must be an
// *Options or a pointer to a struct embedding Options. The parser
// reads the optional YAML config file named by --config /
// PLATYPUS_CONFIG and applies it below flags and env vars:
// flag > env > config file > default.
func NewParser(target any, extra ...kong.Option) (*kong.Kong, error) {
	all := append([]kong.Option{kong.Resolvers(&fileResolver{})}, extra...)
	return kong.New(target, all...)
}

// fileResolver feeds kong values from the YAML config file. The file
// is loaded lazily on the first Resolve call: by then kong has parsed
// argv and env, so the --config value is final.
type fileResolver struct {
	once   sync.Once
	values map[string]any
	err    error
}

func (r *fileResolver) Validate(*kong.Application) error { return nil }

func (r *fileResolver) Resolve(ctx *kong.Context, _ *kong.Path, flag *kong.Flag) (any, error) {
	r.once.Do(func() { r.values, r.err = loadConfigFile(configPath(ctx), knownFlags(ctx)) })
	if r.err != nil {
		return nil, r.err
	}
	// kong asks resolvers about every flag not given on the command
	// line, including ones it already filled from env. Skip those so
	// env keeps precedence over the file.
	if envSet(flag.Envs) {
		return nil, nil
	}
	v, ok := r.values[flag.Name]
	if !ok {
		return nil, nil
	}
	return v, nil
}

func envSet(envs []string) bool {
	for _, e := range envs {
		if os.Getenv(e) != "" {
			return true
		}
	}
	return false
}

// configPath returns the --config value. kong only copies flag values
// into the target struct after resolvers have run, so ask the context
// (which covers both argv and env) rather than the struct.
func configPath(ctx *kong.Context) string {
	for _, flag := range ctx.Model.Flags {
		if flag.Name == configFlag {
			s, _ := ctx.FlagValue(flag).(string)
			return s
		}
	}
	return ""
}

// knownFlags lists the application-level flag names a config file
// may set (everything except --help and --config itself).
func knownFlags(ctx *kong.Context) map[string]bool {
	known := map[string]bool{}
	for _, flag := range ctx.Model.Flags {
		known[flag.Name] = flag.Name != "help" && flag.Name != configFlag
	}
	return known
}

// loadConfigFile parses path into a flag-name → value map. Keys may
// use dashes or underscores. Unknown keys are an error so a typo does
// not silently fall back to the default.
func loadConfigFile(path string, known map[string]bool) (map[string]any, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &FileError{Path: path, Err: err}
	}
	raw := map[string]any{}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, &FileError{Path: path, Err: err}
	}
	return normaliseKeys(path, raw, known)
}

func normaliseKeys(path string, raw map[string]any, known map[string]bool) (map[string]any, error) {
	values := make(map[string]any, len(raw))
	var unknown []string
	for k, v := range raw {
		name := strings.ReplaceAll(k, "_", "-")
		if !known[name] {
			unknown = append(unknown, k)
			continue
		}
		values[name] = v
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, &FileError{Path: path, Err: fmt.Errorf("unknown setting(s) %s; see docs/configuration.md for valid keys",
			strings.Join(unknown, ", "))}
	}
	return values, nil
}
