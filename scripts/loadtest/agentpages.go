package main

import (
	"context"
	"net/http"
	"time"
)

// unloaded is how long the agent must be left alone to have unloaded its
// plugins: a minute more than idleUnloadAfter in internal/agent/plugin.
const unloaded = 6 * time.Minute

// agentPages are the pages the agent answers for, each from its own plugin.
var agentPages = []struct{ name, method, path string }{
	{"system info", http.MethodGet, "hosts/{h}/sysinfo"},
	{"processes", http.MethodGet, "hosts/{h}/processes"},
	{"files", http.MethodGet, "agents/{a}/fs/list?path=/etc"},
	{"security scan", http.MethodPost, "hosts/{h}/security-scan"},
	{"config audit", http.MethodPost, "hosts/{h}/config-audit"},
}

// openPages opens every page twice: the first time the agent has to load
// its plugin, the second time it has it.
func (a *realAgent) openPages(ctx context.Context) error {
	for _, p := range agentPages {
		for _, when := range []string{"plugin not loaded", "again"} {
			begin := time.Now()
			if err := a.person.do(ctx, p.method, a.path(p.path), nil, nil); err != nil {
				return err
			}
			a.res.add("page, "+p.name+", "+when, "ms", ms(time.Since(begin)), 0)
		}
	}
	return nil
}
