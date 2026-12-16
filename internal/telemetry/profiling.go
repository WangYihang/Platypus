package telemetry

import (
	"fmt"
	"net/url"
	"runtime"

	"github.com/grafana/pyroscope-go"

	"github.com/WangYihang/Platypus/internal/log"
)

// Sampling rates turned on while pushing to Pyroscope: the mutex and
// block profiles are empty at the Go runtime's default of 0.
const (
	// MutexProfileFraction samples 1 in 5 mutex contention events.
	MutexProfileFraction = 5
	// BlockProfileRate samples blocking events lasting about 10µs or
	// more (rate in nanoseconds).
	BlockProfileRate = 10_000
)

// profileTypes is everything pushed: CPU, heap (alloc + in-use,
// objects + bytes), goroutines, mutex and block.
var profileTypes = []pyroscope.ProfileType{
	pyroscope.ProfileCPU,
	pyroscope.ProfileAllocObjects, pyroscope.ProfileAllocSpace,
	pyroscope.ProfileInuseObjects, pyroscope.ProfileInuseSpace,
	pyroscope.ProfileGoroutines,
	pyroscope.ProfileMutexCount, pyroscope.ProfileMutexDuration,
	pyroscope.ProfileBlockCount, pyroscope.ProfileBlockDuration,
}

// Profiling configures the optional Pyroscope push. The zero value
// (empty URL) is off.
type Profiling struct {
	// URL of the Pyroscope (or Grafana Cloud Profiles / Alloy
	// pyroscope.receive_http) endpoint, e.g. http://pyroscope:4040.
	URL string
	// User / Password: optional HTTP basic auth.
	User, Password string
	// Tenant: optional X-Scope-OrgID for a multi-tenant Pyroscope.
	Tenant string
	// Service is the application name; Version a label.
	Service, Version string
	// Setting names for errors, e.g. "--pyroscope-url".
	URLSetting, UserSetting, AuthSetting string
}

// Enabled reports whether profiles are pushed.
func (p Profiling) Enabled() bool { return p.URL != "" }

// Validate checks the settings; the zero value is valid.
func (p Profiling) Validate() error {
	if p.URL == "" {
		if p.User != "" || p.Password != "" || p.Tenant != "" {
			return fmt.Errorf("%s is empty but Pyroscope credentials or a tenant are set; set the URL or drop them", p.URLSetting)
		}
		return nil
	}
	u, err := url.Parse(p.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s %q: must be an absolute http or https URL, e.g. http://pyroscope:4040", p.URLSetting, p.URL)
	}
	if u.User != nil {
		return fmt.Errorf("%s: put credentials in %s / %s, not in the URL", p.URLSetting, p.UserSetting, p.AuthSetting)
	}
	if (p.User == "") != (p.Password == "") {
		return fmt.Errorf("%s and %s must be set together", p.UserSetting, p.AuthSetting)
	}
	return nil
}

// StartProfiling starts pushing profiles when p is enabled and
// returns a stop function (flushes the last upload). Off, it starts
// nothing and the stop function is a no-op.
func StartProfiling(p Profiling) (stop func() error, err error) {
	if !p.Enabled() {
		return func() error { return nil }, nil
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	prevMutex := runtime.SetMutexProfileFraction(MutexProfileFraction)
	runtime.SetBlockProfileRate(BlockProfileRate)
	prof, err := pyroscope.Start(pyroscope.Config{
		ApplicationName:   p.Service,
		ServerAddress:     p.URL,
		BasicAuthUser:     p.User,
		BasicAuthPassword: p.Password,
		TenantID:          p.Tenant,
		Tags:              map[string]string{"service": p.Service, "version": p.Version},
		ProfileTypes:      profileTypes,
		Logger:            pyroscopeLogger{},
	})
	if err != nil {
		runtime.SetMutexProfileFraction(prevMutex)
		runtime.SetBlockProfileRate(0)
		return nil, fmt.Errorf("pyroscope: %w", err)
	}
	log.L.Info("profiling_push_started", "url", redactURL(p.URL), "service", p.Service, "tenant", p.Tenant)
	return func() error {
		err := prof.Stop()
		runtime.SetMutexProfileFraction(prevMutex)
		runtime.SetBlockProfileRate(0)
		return err
	}, nil
}

// redactURL drops any query string from u for logging.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.RawQuery, u.User = "", nil
	return u.String()
}

// pyroscopeLogger routes the client's errors to the shared logger;
// its info / debug chatter is dropped.
type pyroscopeLogger struct{}

func (pyroscopeLogger) Infof(string, ...any)  {}
func (pyroscopeLogger) Debugf(string, ...any) {}
func (pyroscopeLogger) Errorf(format string, args ...any) {
	log.L.Warn("pyroscope_error", "error", fmt.Sprintf(format, args...))
}
