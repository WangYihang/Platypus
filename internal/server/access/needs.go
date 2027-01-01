package access

import (
	"fmt"
	"strings"
)

// Need is what a caller of a route needs.
type Need struct {
	Nobody        bool     // no token: it is public, or carries its own credential
	Session       bool     // signed in, an access token will not do
	Administrator bool     // the role admin on the server
	Permissions   []string // all of them
}

// Routes returns the need of each route, by "GET /api/v1/projects/:pid".
func Routes() (map[string]Need, error) {
	needs, err := parse(routeRules)
	if err != nil {
		return nil, err
	}
	out := map[string]Need{}
	for route, need := range needs {
		switch need {
		case needNothing, needAgentCert:
			out[route] = Need{Nobody: true}
		case needSignedIn:
			out[route] = Need{}
		case needPerson:
			out[route] = Need{Session: true}
		case needFullAdmin:
			out[route] = Need{Session: true, Administrator: true}
		default:
			list, everywhere := strings.CutPrefix(need, "everywhere ")
			list, person := strings.CutPrefix(list, needPerson+" ")
			out[route] = Need{Session: person, Administrator: everywhere, Permissions: strings.Fields(list)}
		}
	}
	return out, nil
}

// parse returns the need of each route or tool.
func parse(rules string) (map[string]string, error) {
	out := map[string]string{}
	need := ""
	for line := range strings.SplitSeq(rules, "\n") {
		name, indented := strings.CutPrefix(line, "\t")
		switch {
		case line == "":
		case !indented:
			need = line
		case out[name] != "":
			return nil, fmt.Errorf("%s has two rules", name)
		default:
			out[name] = need
		}
	}
	return out, nil
}
