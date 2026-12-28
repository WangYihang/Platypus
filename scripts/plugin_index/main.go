// plugin_index makes and signs the index of the plugin directory (scripts/task
// plugins:index, docs/plugins/SIGNING.md). It checks every package itself and
// runs no plugin and no npm package. With -check it only verifies the index.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/jedisct1/go-minisign"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/pluginindex"
	"github.com/WangYihang/Platypus/scripts/systemkey"
)

const indexPath = "website/data/plugin-index.json"

func main() {
	check := flag.Bool("check", false, "only verify the index that is there")
	flag.Parse()
	d := directory{
		registry: "website/registry", packages: "website/.registry", index: indexPath,
		key: pluginindex.SystemKey(), load: func() (pluginbundle.SecretKey, error) { return systemkey.Load(false) },
		in: os.Stdin, out: os.Stdout, now: time.Now,
	}
	run := d.sign
	if *check {
		run = d.check
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "plugin_index:", err)
		os.Exit(1)
	}
}

// directory is where everything is; the tests have one of their own.
type directory struct {
	registry, packages, index string
	key                       minisign.PublicKey
	load                      func() (pluginbundle.SecretKey, error)
	in                        io.Reader
	out                       io.Writer
	now                       func() time.Time
}

func (d *directory) check() error {
	idx, err := d.present()
	if err != nil {
		return err
	}
	if idx == nil {
		fmt.Fprintln(d.out, "there is no index yet")
		return nil
	}
	fmt.Fprintf(d.out, "%s: signed on %s, %d plugin versions, %d withdrawn\n", d.index, made(idx), len(idx.Plugins), len(idx.Withdrawn))
	return nil
}

func made(idx *pluginindex.Index) string {
	return time.Unix(idx.GeneratedAt, 0).UTC().Format(time.DateOnly)
}

// present is the index that is there, nil if there is none.
func (d *directory) present() (*pluginindex.Index, error) {
	data, err := os.ReadFile(d.index)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sig, err := os.ReadFile(d.index + pluginindex.SignatureSuffix)
	if err != nil {
		return nil, err
	}
	idx, err := pluginindex.Verify(d.key, data, sig)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", d.index, err)
	}
	return idx, nil
}

func (d *directory) sign() error {
	old, err := d.present()
	if err != nil {
		return err
	}
	if old == nil {
		old = &pluginindex.Index{}
		fmt.Fprintln(d.out, "This is the first index.")
	}
	idx, manifests, err := d.build()
	if err != nil {
		return err
	}
	if err := errors.Join(keepsWithdrawn(old, idx), keepsFiles(old, idx)); err != nil {
		return err
	}
	// The date is the serial number, so it goes up even if a clock is wrong.
	idx.GeneratedAt = max(d.now().Unix(), old.GeneratedAt+1)
	if err := idx.Check(); err != nil {
		return err
	}
	if reflect.DeepEqual(old.Plugins, idx.Plugins) && reflect.DeepEqual(old.Withdrawn, idx.Withdrawn) {
		fmt.Fprintln(d.out, "Nothing is new since the last index, so there is nothing to sign.")
		return nil
	}
	printChanges(d.out, old, idx, manifests)
	fmt.Fprint(d.out, "\nSign this? Servers will offer it. [y/N] ")
	if answer, _ := bufio.NewReader(d.in).ReadString('\n'); !strings.EqualFold(strings.TrimSpace(answer), "y") {
		return errors.New("not signed")
	}
	sk, err := d.load()
	if err != nil {
		return err
	}
	data, sig, err := pluginindex.Sign(sk, idx)
	if err != nil {
		return err
	}
	if _, err := pluginindex.Verify(d.key, data, sig); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.index), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(d.index, data, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(d.index+pluginindex.SignatureSuffix, sig, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(d.out, "\nSigned. Commit and push both files:\n  %s\n  %s\n", d.index, d.index+pluginindex.SignatureSuffix)
	return nil
}

// keepsFiles: a version that was signed keeps its files. Hosts that have it
// would not get others, and nobody would see that they differ.
func keepsFiles(old, idx *pluginindex.Index) error {
	before := byVersion(old)
	for _, e := range idx.Plugins {
		was := before[e.PluginID+" "+e.Version]
		if was != nil && (was.WasmSHA256Hex != e.WasmSHA256Hex || was.ManifestSHA256Hex != e.ManifestSHA256Hex || was.SignatureSHA256Hex != e.SignatureSHA256Hex) {
			return fmt.Errorf("%s %s was signed with other files before: a change needs a new version", e.PluginID, e.Version)
		}
	}
	return nil
}

// keepsWithdrawn: what was withdrawn stays withdrawn, or hosts that have it
// would look fine again.
func keepsWithdrawn(old, idx *pluginindex.Index) error {
	still := map[string]bool{}
	for _, w := range idx.Withdrawn {
		still[w.PluginID+" "+w.Version] = true
	}
	for _, w := range old.Withdrawn {
		if !still[w.PluginID+" "+w.Version] {
			return fmt.Errorf("%s %s was withdrawn (%q) and has to stay in `withdrawn` in the registry", w.PluginID, w.Version, w.Reason)
		}
	}
	return nil
}
