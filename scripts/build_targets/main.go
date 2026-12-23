// Command build_targets compiles everything a release would, for every pair of
// system and processor in .goreleaser.yaml, and keeps nothing. It is
// `task build:targets`.
//
//	go run ./scripts/build_targets [os/arch ...]    default: all of them
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type config struct {
	Env    []string `yaml:"env"`
	Builds []build  `yaml:"builds"`
}

type build struct {
	Main   string     `yaml:"main"`
	Goos   []string   `yaml:"goos"`
	Goarch []string   `yaml:"goarch"`
	Gomips []string   `yaml:"gomips"`
	Ignore []platform `yaml:"ignore"`
}

type platform struct {
	Goos   string `yaml:"goos"`
	Goarch string `yaml:"goarch"`
}

func (p platform) String() string { return p.Goos + "/" + p.Goarch }

func (b build) platforms() []platform {
	var list []platform
	for _, goos := range b.Goos {
		for _, goarch := range b.Goarch {
			if p := (platform{goos, goarch}); !slices.Contains(b.Ignore, p) {
				list = append(list, p)
			}
		}
	}
	return list
}

// target is one `go build`: the programs a release has for a platform.
type target struct {
	platform platform
	env      []string
	mains    []string
}

// targets groups the builds by platform, so that their packages are compiled
// once.
func targets(raw []byte) ([]*target, error) {
	var cfg config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, err
	}
	var list []*target
	for _, b := range cfg.Builds {
		for _, p := range b.platforms() {
			n := slices.IndexFunc(list, func(t *target) bool { return t.platform == p })
			if n < 0 {
				n = len(list)
				list = append(list, &target{platform: p, env: append(slices.Clone(cfg.Env), "GOOS="+p.Goos, "GOARCH="+p.Goarch)})
			}
			list[n].mains = append(list[n].mains, b.Main)
			if len(b.Gomips) > 0 {
				list[n].env = append(list[n].env, "GOMIPS="+b.Gomips[0], "GOMIPS64="+b.Gomips[0])
			}
		}
	}
	return list, nil
}

// pick keeps the named targets, or all without a name.
func pick(list []*target, names []string) ([]*target, error) {
	if len(names) == 0 {
		return list, nil
	}
	var out []*target
	for _, name := range names {
		n := slices.IndexFunc(list, func(t *target) bool { return t.platform.String() == name })
		if n < 0 {
			return nil, fmt.Errorf("%s is not in .goreleaser.yaml", name)
		}
		out = append(out, list[n])
	}
	return out, nil
}

func (t *target) build() ([]byte, error) {
	args := append([]string{"build", "-trimpath", "-ldflags=-s -w", "-o", os.DevNull}, t.mains...)
	cmd := exec.Command("go", args...) //nolint:gosec // G204: the arguments come from .goreleaser.yaml
	cmd.Env = append(os.Environ(), t.env...)
	return cmd.CombinedOutput()
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "build_targets:", err)
		os.Exit(1)
	}
}

func run(only []string) error {
	raw, err := os.ReadFile(".goreleaser.yaml")
	if err != nil {
		return err
	}
	list, err := targets(raw)
	if err != nil {
		return err
	}
	if list, err = pick(list, only); err != nil {
		return err
	}

	// Go uses every processor to compile; the linker mostly uses one.
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed []string
		slots  = make(chan struct{}, max(1, runtime.NumCPU()/2))
	)
	for _, t := range list {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			start := time.Now()
			out, err := t.build()
			mu.Lock()
			defer mu.Unlock()
			word := "ok  "
			if err != nil {
				word, failed = "FAIL", append(failed, t.platform.String())
			}
			fmt.Printf("%s %-16s %d programs, %.0f s\n%s", word, t.platform, len(t.mains), time.Since(start).Seconds(), out)
		})
	}
	wg.Wait()
	if len(failed) > 0 {
		slices.Sort(failed)
		return fmt.Errorf("%d of %d targets do not compile: %s", len(failed), len(list), strings.Join(failed, ", "))
	}
	return nil
}
