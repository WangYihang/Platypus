package drop

import (
	"os/user"
	"sync"
)

// agentUser is the name of whom the agent runs as.
var agentUser = sync.OnceValue(func() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
})
