package hostmetrics

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestHub_StoresServicesAndKills(t *testing.T) {
	f := newHubFixture(t)
	a := f.connect(t, f.hosts[0])
	a.expectInterval(60)
	s := cpu(95, time.Minute)
	s.Services = []*v2pb.ServiceUsage{
		{Name: "db.service", CpuPercent: 90, MemoryPercent: 5}, {Name: "\x1b", CpuPercent: 1}, {Name: "odd", CpuPercent: float32(math.NaN())},
	}
	kill := &v2pb.OomKill{Id: "boot:3", AgeMs: 1000, Process: "pe\nrl" + strings.Repeat("x", 200), Pid: 8, MemoryBytes: 4096, Service: "db.service", ServiceLimit: true}
	s.OomKills = []*v2pb.OomKill{kill, kill, {Process: "no id"}, {Id: "old", AgeMs: math.MaxUint64}, {Id: "huge", MemoryBytes: math.MaxUint64}, {Id: "boot:n9", Count: 4}}
	a.send(s)
	a.hangUp()
	if got := f.stored(t, f.hosts[0]); len(got) != 1 {
		t.Fatalf("minutes = %v", got)
	}
	rows, err := f.db.HostUsage().List(t.Context(), storage.UsageMinutes, f.hosts[0].ID, start.Add(-time.Hour), start.Add(time.Hour))
	if err != nil || !reflect.DeepEqual(rows[0].Services, []storage.ServiceUsage{{Name: "db.service", CPU: 90, Memory: 5}}) {
		t.Fatalf("services = %+v, %v", rows, err)
	}
	got, err := f.db.OomKills().List(t.Context(), f.hosts[0].ID, start.Add(-time.Hour), start.Add(time.Hour), 10)
	want := []storage.OomKill{
		{HostID: f.hosts[0].ID, ID: "boot:n9", At: start.Add(-time.Minute), Received: start, Kills: 4},
		{
			HostID: f.hosts[0].ID, ID: "boot:3", At: start.Add(-time.Minute - time.Second), Received: start,
			Process: "perl" + strings.Repeat("x", maxName-4), PID: 8, MemoryBytes: 4096, Service: "db.service", ServiceLimit: true,
		},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("kills = %+v, %v", got, err)
	}
}
