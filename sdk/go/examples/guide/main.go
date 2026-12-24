// The code of docs/sdk.md: go run . web-1
//
// The token needs projects:read, hosts:read, hosts:exec, files:read and files:write.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	platypus "github.com/WangYihang/Platypus/sdk/go/v2"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: guide HOST")
	}
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	client, err := platypus.New()
	if err != nil {
		return err
	}

	host, err := client.Host(ctx, os.Args[1]) // its name, such as web-1
	if err != nil {
		return err
	}
	result, err := host.Exec(ctx, "uname", "-r")
	if err != nil {
		return err
	}
	fmt.Println(result.ExitCode, result.Stdout)

	task, err := client.Exec(ctx, platypus.Filter{Tags: []string{"role=web"}}, "uptime")
	if err != nil {
		return err
	}
	for result, err := range task.Results(ctx) {
		if err != nil {
			return err
		}
		fmt.Println(result.Host, result.State, result.Stdout)
	}

	if err := host.Download(ctx, "/etc/hosts", "hosts.txt", platypus.Replace()); err != nil {
		return err
	}
	if err := host.Upload(ctx, "hosts.txt", "/tmp/hosts-copy.txt", platypus.Replace()); err != nil {
		return err
	}

	disks, err := host.Exec(ctx, "df", "-h")
	if api.IsCode(err, api.CodeOffline) {
		fmt.Println(host.Name, "is offline")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println(disks.Stdout)
	return nil
}
