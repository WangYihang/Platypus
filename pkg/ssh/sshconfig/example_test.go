//go:build !windows

package sshconfig_test

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/WangYihang/Platypus/pkg/ssh/sshconfig"
)

func Example() {
	dir, err := os.MkdirTemp("", "example")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	file := sshconfig.File{
		Name: "example_config",
		Head: "# Written by \"example setup\". To take it out: example setup --remove\n",
		Dir:  dir, // leave it out for ~/.ssh
	}
	err = file.Set(sshconfig.Section{
		Title:   "the shop",
		Hosts:   []string{"web-01", "web-02"},
		Program: "/usr/local/bin/example",
		Args:    []string{"connect", "--project=my shop"},
		Tokens:  []string{"%n"},
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, name := range []string{"config", "example_config"} {
		text, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("== %s\n%s", name, text)
	}
	// Output:
	// == config
	// Include example_config
	// == example_config
	// # Written by "example setup". To take it out: example setup --remove
	//
	// # Hosts of the shop
	// Host web-01 web-02
	//   ProxyCommand /usr/local/bin/example connect '--project=my shop' %n
	//   StrictHostKeyChecking no
	//   UserKnownHostsFile /dev/null
	//   LogLevel ERROR
	//   ServerAliveInterval 30
}
