package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ContainerPort is a port of a container. HostPort is 0 when it is not
// published.
type ContainerPort struct {
	HostIP        string `json:"host_ip"`
	HostPort      int    `json:"host_port"`
	ContainerPort int    `json:"container_port"`
	Protocol      string `json:"protocol"`
}

// ContainerMount is a mount of a container. Source is the name of a
// volume, else a path on the host.
type ContainerMount struct {
	Kind        string `json:"kind"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Writable    bool   `json:"writable"`
}

// ContainerLabel has its value only for the few labels that say what a
// container belongs to: others may hold secrets.
type ContainerLabel struct {
	Name  string  `json:"name"`
	Value *string `json:"value,omitempty"`
}

// AuditFlag is a rule that applies to an item, such as a container.
type AuditFlag struct {
	Flag     string `json:"flag"`
	Severity string `json:"severity" enums:"critical,high,medium,low,info"`
}

// ContainerDetails is what a container has that no query needs. Times are
// RFC 3339, empty when it has not happened.
type ContainerDetails struct {
	ImageID string `json:"image_id"`
	// RFC 3339, empty when it has not happened.
	Created  string `json:"created"`
	Started  string `json:"started"`
	Finished string `json:"finished"`
	// User is empty for the image's default.
	User    string `json:"user"`
	Restart string `json:"restart"`
	// The host port is 0 when it is not published.
	Ports []ContainerPort `json:"ports" extensions:"x-nullable"`
	// The source is the name of a volume, else a path on the host.
	Mounts   []ContainerMount `json:"mounts" extensions:"x-nullable"`
	Networks []string         `json:"networks" extensions:"x-nullable"`
	// Few come with their value: the others may hold secrets.
	Labels         []ContainerLabel `json:"labels" extensions:"x-nullable"`
	Privileged     bool             `json:"privileged"`
	HostNamespaces []string         `json:"host_namespaces" extensions:"x-nullable"`
	CapAdd         []string         `json:"cap_add" extensions:"x-nullable"`
	CapDrop        []string         `json:"cap_drop" extensions:"x-nullable"`
	ReadOnlyRootfs bool             `json:"read_only_rootfs"`
	Security       []string         `json:"security" extensions:"x-nullable"`
	Devices        []string         `json:"devices" extensions:"x-nullable"`
	Flags          []AuditFlag      `json:"flags"`
	// Truncated: the collector cut a text or a list.
	Truncated bool `json:"truncated,omitempty"`
}

// Container is a container on a host.
type Container struct {
	// Seq orders a host's containers: running ones first, by name.
	Seq     int64  `json:"seq"`
	Runtime string `json:"runtime" enums:"docker,podman,cri"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	// Pod is namespace/name of its Kubernetes pod.
	Pod     string `json:"pod,omitempty"`
	Image   string `json:"image"`
	State   string `json:"state"`
	Command string `json:"command"`
	ContainerDetails
}

// ContainerImage is an image on a host.
type ContainerImage struct {
	Seq     int64  `json:"seq"`
	Runtime string `json:"runtime" enums:"docker,podman,cri"`
	ID      string `json:"id"`
	// Tags is empty for a dangling image.
	Tags    []string `json:"tags" extensions:"x-nullable"`
	Digests []string `json:"digests" extensions:"x-nullable"`
	Size    int64    `json:"size"`
	Created string   `json:"created"`
	// Containers is how many of the host's containers use it.
	Containers int  `json:"containers"`
	Truncated  bool `json:"truncated,omitempty"`
}

// ContainersRepo stores the containers and images of each host: the head
// of the last collection, its items and its findings.
type ContainersRepo struct {
	db *sql.DB
}

func (db *DB) Containers() *ContainersRepo { return &ContainersRepo{db: db.DB} }

const containersTable = "host_containers"

// Get returns the host's snapshot, or ErrNotFound before the first
// collection.
func (r *ContainersRepo) Get(ctx context.Context, hostID string) (*HostSnapshot, error) {
	return snapshotStore{db: r.db, table: containersTable}.get(ctx, hostID)
}

// Save replaces the host's snapshot, containers, images and findings. The
// snapshot's content hash must cover the containers and images.
func (r *ContainersRepo) Save(
	ctx context.Context, snap *HostSnapshot, containers []*Container, images []*ContainerImage, findings []*AuditFinding,
) error {
	return saveAudit(ctx, r.db, snapshotStore{table: containersTable}, InventoryKindContainers, snap, findings, func(tx *sql.Tx) error {
		rows, err := containerRows(snap.HostID, containers)
		if err != nil {
			return err
		}
		if err := replaceRows(ctx, tx, containerTable, containerCols, snap.HostID, rows); err != nil {
			return err
		}
		if rows, err = imageRows(snap.HostID, images); err != nil {
			return err
		}
		return replaceRows(ctx, tx, imageTable, imageCols, snap.HostID, rows)
	})
}

// Findings returns the host's findings, most severe first.
func (r *ContainersRepo) Findings(ctx context.Context, hostID string) ([]*AuditFinding, error) {
	return kindFindings(ctx, r.db, hostID, InventoryKindContainers)
}

const (
	containerTable = "host_container_items"
	containerCols  = "host_id, seq, runtime, container_id, name, pod, image, state, command, flags, details"
	// containerItemCols are what scanContainer reads.
	containerItemCols = "seq, runtime, container_id, name, pod, image, state, command, details"
	imageTable        = "host_container_images"
	imageCols         = "host_id, seq, runtime, image_id, tags, containers, details"
)

func containerRows(hostID string, containers []*Container) ([][]any, error) {
	rows := make([][]any, len(containers))
	for i, c := range containers {
		details, err := json.Marshal(c.ContainerDetails)
		if err != nil {
			return nil, fmt.Errorf("marshal container %s: %w", c.ID, err)
		}
		flags := make([]string, len(c.Flags))
		for j, f := range c.Flags {
			flags[j] = f.Flag
		}
		rows[i] = []any{hostID, i, c.Runtime, c.ID, c.Name, c.Pod, c.Image, c.State, c.Command, flagColumn(flags), string(details)}
	}
	return rows, nil
}

// imageRows keeps the whole image in details; tags is for searching.
func imageRows(hostID string, images []*ContainerImage) ([][]any, error) {
	rows := make([][]any, len(images))
	for i, img := range images {
		details, err := json.Marshal(img)
		if err != nil {
			return nil, fmt.Errorf("marshal image %s: %w", img.ID, err)
		}
		rows[i] = []any{hostID, i, img.Runtime, img.ID, strings.Join(img.Tags, "\n"), img.Containers, string(details)}
	}
	return rows, nil
}

// ContainerFilter selects containers of a host. Empty fields match
// everything.
type ContainerFilter struct {
	HostID  string
	Runtime string
	State   string
	// Flag is a rule that applies, Flagged that any does.
	Flag    string
	Flagged bool
	// Query is a case-insensitive substring of the name, the pod, the
	// image or the ID, and with QueryCommands of the command.
	Query         string
	QueryCommands bool
}

// List returns one page of the host's containers matching f and how many
// match in all.
func (r *ContainersRepo) List(ctx context.Context, f ContainerFilter, page PageOpts) ([]*Container, string, int, error) {
	where, args := equal("", nil, "runtime", f.Runtime)
	where, args = equal(where, args, "state", f.State)
	where, args = flagged(where, args, f.Flagged, f.Flag)
	cols := []string{"name", "pod", "image", "container_id"}
	if f.QueryCommands {
		cols = append(cols, "command")
	}
	where, args = anyLike(where, args, f.Query, cols)
	return hostRows[Container]{
		table: containerTable, cols: containerItemCols,
		scan: scanContainer, seq: func(c *Container) int64 { return c.Seq },
	}.page(ctx, r.db, f.HostID, where, args, page)
}

// Running counts the host's containers that ran when they were read since
// then, 0 when they were not.
func (r *ContainersRepo) Running(ctx context.Context, hostID string, since time.Time) (n int, at time.Time, err error) {
	var unix int64
	err = r.db.QueryRowContext(ctx, `SELECT s.collected_at_unix, (SELECT COUNT(*) FROM `+containerTable+` i WHERE i.host_id = s.host_id AND i.state = 'running')
		FROM `+containersTable+` s WHERE s.host_id = ? AND s.collected_at_unix >= ?`, hostID, since.Unix()).Scan(&unix, &n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, nil
	}
	return n, time.Unix(unix, 0), err
}

// Find returns the host's container with this ID, or ErrNotFound.
func (r *ContainersRepo) Find(ctx context.Context, hostID, id string) (*Container, error) {
	c, err := scanContainer(r.db.QueryRowContext(ctx,
		"SELECT "+containerItemCols+" FROM "+containerTable+" WHERE host_id = ? AND container_id = ?", hostID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// IDsByName returns the IDs of the host's containers with this name.
func (r *ContainersRepo) IDsByName(ctx context.Context, hostID, name string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT container_id FROM "+containerTable+" WHERE host_id = ? AND name = ? ORDER BY seq", hostID, name)
	if err != nil {
		return nil, err
	}
	return scanStrings(rows)
}

func scanContainer(row rowScanner) (*Container, error) {
	var c Container
	var details string
	if err := row.Scan(&c.Seq, &c.Runtime, &c.ID, &c.Name, &c.Pod, &c.Image, &c.State, &c.Command, &details); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(details), &c.ContainerDetails); err != nil {
		return nil, fmt.Errorf("details of container %s: %w", c.ID, err)
	}
	return &c, nil
}

// Values of ContainerImageFilter.Use.
const (
	ImageUsed     = "used"
	ImageUnused   = "unused"
	ImageDangling = "dangling"
)

// ContainerImageFilter selects images of a host. Empty fields match
// everything.
type ContainerImageFilter struct {
	HostID  string
	Runtime string
	// Use is ImageUsed or ImageUnused by a container, or ImageDangling:
	// unused and without a tag.
	Use string
	// Query is a case-insensitive substring of a tag or the ID.
	Query string
}

// Images returns one page of the host's images matching f and how many
// match in all.
func (r *ContainersRepo) Images(ctx context.Context, f ContainerImageFilter, page PageOpts) ([]*ContainerImage, string, int, error) {
	where, args := equal("", nil, "runtime", f.Runtime)
	switch f.Use {
	case ImageUsed:
		where += " AND containers > 0"
	case ImageUnused:
		where += " AND containers = 0"
	case ImageDangling:
		where += " AND containers = 0 AND tags = ''"
	}
	where, args = anyLike(where, args, f.Query, []string{"tags", "image_id"})
	return hostRows[ContainerImage]{
		table: imageTable, cols: "seq, details",
		scan: scanContainerImage, seq: func(i *ContainerImage) int64 { return i.Seq },
	}.page(ctx, r.db, f.HostID, where, args, page)
}

func scanContainerImage(row rowScanner) (*ContainerImage, error) {
	var img ContainerImage
	var seq int64
	var details string
	if err := row.Scan(&seq, &details); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(details), &img); err != nil {
		return nil, fmt.Errorf("details of image %d: %w", seq, err)
	}
	img.Seq = seq
	return &img, nil
}
