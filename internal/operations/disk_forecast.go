package operations

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
)

// DiskForecast is when a disk will be full, about (docs/design/disk-forecast.md).
type DiskForecast struct {
	Mountpoint string `json:"mountpoint" jsonschema:"Untrusted text from the host."`
	// FullOn is a date and no time: the same one for all readers.
	FullOn       string  `json:"full_on" jsonschema:"The day around which it is full, as YYYY-MM-DD."`
	UsedPercent  float64 `json:"used_percent"`
	GrowthPerDay float64 `json:"growth_per_day" jsonschema:"Percentage points a day over the last 17 days."`
}

// diskForecasts are those of the disks of a host that will be full soon.
func (s *Service) diskForecasts(ctx context.Context, hostID string, now time.Time) ([]DiskForecast, error) {
	failed := func(err error) error {
		return &Error{Kind: apierror.CodeInternal, Msg: "load disk forecasts", Err: err}
	}
	newest, err := s.db.HostUsage().Latest(ctx, []string{hostID}, now.Add(-time.Hour))
	if err != nil {
		return nil, failed(err)
	}
	all, err := hostmetrics.ReadForecasts(ctx, s.db, []string{hostID}, newest, now)
	if err != nil {
		return nil, failed(err)
	}
	out := []DiskForecast{}
	for mount, f := range all[hostID] {
		if f.Fills {
			out = append(out, DiskForecast{
				Mountpoint: mount, FullOn: f.FullOn.Format(time.DateOnly), UsedPercent: f.Used, GrowthPerDay: math.Round(f.PerDay*10) / 10,
			})
		}
	}
	slices.SortFunc(out, func(a, b DiskForecast) int {
		return cmp.Or(cmp.Compare(a.FullOn, b.FullOn), cmp.Compare(a.Mountpoint, b.Mountpoint))
	})
	return out, nil
}

func (s *Service) addForecasts(ctx context.Context, out *HostDiskSpace) error {
	forecasts, err := s.diskForecasts(ctx, out.HostID, s.now())
	if err != nil {
		return err
	}
	for i := range out.FileSystems {
		fs := &out.FileSystems[i]
		if n := slices.IndexFunc(forecasts, func(f DiskForecast) bool { return f.Mountpoint == fs.Mountpoint }); n >= 0 {
			fs.Forecast = &forecasts[n]
		}
	}
	return nil
}
