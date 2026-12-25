package agent

import "testing"

func TestServiceExists(t *testing.T) {
	if !serviceExists("EventLog") {
		t.Error("a service of Windows is not found")
	}
	if serviceExists("platypus-no-such-service") {
		t.Error("found a service that is not there")
	}
}
