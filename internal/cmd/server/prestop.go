package server

import "time"

// preStopCmd is `platypus-server pre-stop`: it only sleeps. Kubernetes
// runs it as the preStop hook so that, before the kubelet sends SIGTERM,
// the endpoints controller and the load balancers have time to drop
// this pod. The distroless image has no `sleep` binary, hence a
// subcommand of the server itself.
type preStopCmd struct {
	Delay time.Duration `name:"delay" default:"5s" help:"How long to wait before returning."`
}

// sleep is swapped out by tests.
var sleep = time.Sleep

// runPreStop waits for the configured delay and returns exit code 0.
func runPreStop(cmd preStopCmd) int {
	if cmd.Delay > 0 {
		sleep(cmd.Delay)
	}
	return 0
}
