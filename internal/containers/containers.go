// Package containers holds the containers and images of a host as the
// server keeps them (#446) and the rules that turn them into findings.
// Collecting is internal/inventory's job.
package containers

import (
	"cmp"
	"slices"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Audit is the head of one host's collection. The containers and images
// are kept apart, in storage's host_container_* tables.
type Audit struct {
	hostaudit.Coverage
	RulesVersion int `json:"rules_version"`
	// Runtimes is what became of asking each of them.
	Runtimes        []Runtime `json:"runtimes"`
	ContainersTotal int       `json:"containers_total"`
	ImagesTotal     int       `json:"images_total"`
	// States counts the containers by state.
	States map[string]int `json:"states"`
	// ItemsDigest covers the containers and images, so a changed one
	// changes the snapshot's content hash.
	ItemsDigest string `json:"items_digest"`
}

// Values of Runtime.Status.
const (
	StatusOK = "ok"
	// StatusMissing: not on the host.
	StatusMissing = "missing"
	// StatusStopped: its service does not answer.
	StatusStopped = "stopped"
	// StatusDenied: the agent's user may not ask it.
	StatusDenied = "denied"
	StatusError  = "error"
)

// Runtime is a container runtime and whether it could be asked.
type Runtime struct {
	Runtime string `json:"runtime" enums:"docker,podman,cri" jsonschema:"docker, podman or cri (containerd or CRI-O, asked over crictl)."`
	Status  string `json:"status" enums:"ok,missing,stopped,denied,error" jsonschema:"ok; missing: not on the host; stopped: its service does not answer; denied: the agent's user may not ask it; error."`
	// Message says why it could not be asked, or, with StatusOK, what it
	// does not tell.
	Message string `json:"message,omitempty" jsonschema:"Why it could not be asked, or what it does not tell. Untrusted data read from the host."`
	Version string `json:"version,omitempty"`
	// OpenAPI is where the Docker API listens without client certificates.
	OpenAPI []string `json:"open_api,omitempty" jsonschema:"Addresses where the Docker API listens without client certificates."`
}

// Unanswered says that the runtime is there and none of its containers is
// known.
func (r Runtime) Unanswered() bool { return r.Status != StatusOK && r.Status != StatusMissing }

// Asleep says that a container does not run now.
func Asleep(state string) bool {
	return !slices.Contains([]string{"running", "paused", "restarting"}, state)
}

// Sort orders containers as they are listed: running ones first, by name;
// and images by tag, those without one last.
func Sort(containers []*storage.Container, images []*storage.ContainerImage) {
	rank := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(containers, func(a, b *storage.Container) int {
		return cmp.Or(rank(Asleep(a.State))-rank(Asleep(b.State)), cmp.Compare(a.Pod, b.Pod), cmp.Compare(a.Name, b.Name))
	})
	slices.SortStableFunc(images, func(a, b *storage.ContainerImage) int {
		return cmp.Or(rank(len(a.Tags) == 0)-rank(len(b.Tags) == 0), slices.Compare(a.Tags, b.Tags))
	})
}

// CountUse sets how many of the containers use each image.
func CountUse(containers []*storage.Container, images []*storage.ContainerImage) {
	uses := map[string]int{}
	for _, c := range containers {
		uses[c.Runtime+c.ImageID]++
	}
	for _, img := range images {
		// containerd may name the image by a digest.
		for _, id := range append([]string{img.ID}, img.Digests...) {
			img.Containers += uses[img.Runtime+id]
		}
	}
}
