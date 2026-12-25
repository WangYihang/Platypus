package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WangYihang/Platypus/internal/schedule"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/utils/config"
)

// Registry has the settings that an admin changes while the server runs.
// Consumers ask it each time; it caches the values. It may be used from
// several goroutines and must be made with New.
type Registry struct {
	db  *storage.DB
	cfg *config.Options

	// cache holds parsed, typed values keyed by setting key. A nil
	// entry means "we resolved this key to the YAML/default fallback;
	// no DB row exists yet". Distinguishing nil from absent matters
	// so we don't retry the DB lookup on every read when nothing is
	// overridden.
	cache sync.Map // string → *cacheEntry

	// addresses is what Addresses last read.
	addresses atomic.Pointer[[]string]
	// notStored: --external-addr is new, but could not be stored.
	notStored atomic.Bool
	// told is what AddressesForAgents answers.
	told struct {
		sync.Mutex
		at   time.Time
		list []string
	}

	// onChange hears every Set / Reset after the write, so the cluster
	// bus can drop the key from the other replicas' caches.
	onChange []func(key string)
}

// OnChange adds fn to the listeners of every Set / Reset. Register at
// startup.
func (r *Registry) OnChange(fn func(key string)) { r.onChange = append(r.onChange, fn) }

// InvalidateLocal drops key from this process's cache (a change made
// on another replica); "" drops every key.
func (r *Registry) InvalidateLocal(key string) {
	if key == "" {
		r.cache.Clear()
		return
	}
	r.cache.Delete(key)
}

func (r *Registry) changed(key string) {
	r.cache.Delete(key)
	for _, fn := range r.onChange {
		fn(key)
	}
}

type cacheEntry struct {
	// value is the typed resolved value (time.Duration, bool, string,
	// int). Using `any` keeps the cache generic; accessors type-assert.
	value any
}

// New constructs a Registry backed by db (for DB-level overrides) and
// cfg (for YAML fallbacks). cfg may be nil, in which case the YAML
// layer is skipped and only DB and hardcoded defaults apply.
func New(db *storage.DB, cfg *config.Options) *Registry {
	return &Registry{db: db, cfg: cfg}
}

// ------------------- typed accessors -------------------
//
// Each accessor does: cache → DB → YAML → hardcoded default. On a
// cache miss, a cacheEntry is stored so subsequent reads stay hot.

// AccessTokenTTL is retained for backward compat with the admin
// settings UI. Phase-2 auth uses opaque session tokens whose
// lifetimes are server-side constants (SessionIdleWindow /
// SessionHardTTL) — this getter now just surfaces whatever value
// is in the DB / YAML for display, with no production effect.
func (r *Registry) AccessTokenTTL() time.Duration {
	return r.getDuration(KeyAuthAccessTokenTTL, func() time.Duration {
		return DefaultAccessTokenTTL
	})
}

// RefreshTokenTTL is retained for backward compat with the admin
// settings UI. The session model has no refresh — see AccessTokenTTL.
func (r *Registry) RefreshTokenTTL() time.Duration {
	return r.getDuration(KeyAuthRefreshTokenTTL, func() time.Duration {
		return DefaultRefreshTokenTTL
	})
}

// PATDefaultTTL is the TTL embedded in a newly minted PAT when the
// admin didn't supply one explicitly at install-artifact mint time.
// Enrollment consults this via the SettingsProvider interface.
func (r *Registry) PATDefaultTTL() time.Duration {
	return r.getDuration(KeyAuthPATDefaultTTL, func() time.Duration {
		return DefaultPATDefaultTTL
	})
}

// DistributorChannel is the default release channel shipped in the
// install script. Bootstrap-config side was removed; defaults live in
// code, admin overrides flow through the DB.
func (r *Registry) DistributorChannel() string {
	return r.getString(KeyDistributorChannel, func() string {
		return DefaultDistributorChannel
	})
}

// DistributorPresignedTTL is how long S3 presigned download URLs
// remain valid. Bootstrap-config side was removed; defaults live in
// code, admin overrides flow through the DB.
func (r *Registry) DistributorPresignedTTL() time.Duration {
	return r.getDuration(KeyDistributorPresignedTTL, func() time.Duration {
		return DefaultPresignedTTL
	})
}

// AuditRetentionDays is the number of days the audit log keeps
// entries. Zero = retain forever. Stored as a plain JSON integer
// (not seconds) because the UI edits a "days" number directly.
func (r *Registry) AuditRetentionDays() int {
	return r.getInt(KeyAuditRetentionDays, func() int {
		return DefaultAuditRetentionDays
	})
}

// ResumableJobRetentionDays is the number of days finished resumable
// jobs are kept before the retention reaper deletes them. 0 = keep
// forever. Stored as a plain JSON integer.
func (r *Registry) ResumableJobRetentionDays() int {
	return r.getInt(KeyResumableJobRetentionDays, func() int {
		return DefaultResumableJobRetentionDays
	})
}

// ClosedSessionRetentionDays is the number of days closed sessions are
// kept before the retention reaper deletes them. 0 = keep forever.
func (r *Registry) ClosedSessionRetentionDays() int {
	return r.getInt(KeyClosedSessionRetentionDays, func() int {
		return DefaultClosedSessionRetentionDays
	})
}

// BulkTaskRetentionDays is the number of days finished bulk tasks are
// kept before the retention reaper deletes them. 0 = keep
// forever.
func (r *Registry) BulkTaskRetentionDays() int {
	return r.intSetting(KeyBulkTaskRetentionDays)
}

// BackupWarnDays is the age of the last backup from which on the web UI warns.
// 0 = never.
func (r *Registry) BackupWarnDays() int { return r.intSetting(KeyBackupWarnDays) }

// AlertRetentionDays is the number of days finished alerts are kept
// before the retention reaper deletes them. 0 = keep forever.
func (r *Registry) AlertRetentionDays() int {
	return r.intSetting(KeyAlertRetentionDays)
}

// AlertTimeZone is the time zone of the messages of a new channel, "" when
// nobody chose one.
func (r *Registry) AlertTimeZone() string {
	return r.getString(KeyAlertTimeZone, func() string { return "" })
}

// InspectionRetentionDays is the number of days the runs of inspections are
// kept before the reaper deletes them; 0 keeps them forever.
func (r *Registry) InspectionRetentionDays() int {
	return r.intSetting(KeyInspectionRetentionDays)
}

// ReportRetentionDays is the number of days host reports are kept before
// the retention reaper deletes them. 0 = keep forever.
func (r *Registry) ReportRetentionDays() int {
	return r.intSetting(KeyReportRetentionDays)
}

// UploadKeep is how long an upload in parts is kept without progress
// within what agents accept.
func (r *Registry) UploadKeep() time.Duration {
	return time.Duration(min(max(r.intSetting(KeyUploadKeepDays), 1), 90)) * 24 * time.Hour
}

// UploadMaxBytes is the largest file that may be uploaded in parts.
// 0 = no limit.
func (r *Registry) UploadMaxBytes() int64 {
	return int64(max(r.intSetting(KeyUploadMaxSizeMB), 0)) * 1_000_000
}

// MetricsInterval is how often a host's resource usage is recorded
// an hour at most: the hours are made of it. 0 = never.
func (r *Registry) MetricsInterval() time.Duration {
	return min(max(time.Duration(r.intSetting(KeyMetricsIntervalMinutes)), 0), 60) * time.Minute
}

// MetricsMinutesRetentionDays is how long a host's usage per minute is
// kept once it is condensed into hours. 0 = keep forever.
func (r *Registry) MetricsMinutesRetentionDays() int {
	return r.intSetting(KeyMetricsMinutesRetentionDays)
}

// MetricsHoursRetentionDays is how long a host's usage per hour is kept.
// 0 = keep forever.
func (r *Registry) MetricsHoursRetentionDays() int {
	return r.intSetting(KeyMetricsHoursRetentionDays)
}

// InventoryHistoryRetentionDays bounds how long a command history
// entry is kept after it was last seen on its host. 0 = keep
// forever.
func (r *Registry) InventoryHistoryRetentionDays() int {
	return r.intSetting(KeyInventoryHistoryRetentionDays)
}

// InventoryHistoryMaxEntriesPerHost caps stored command history
// entries per host. 0 = no cap.
func (r *Registry) InventoryHistoryMaxEntriesPerHost() int {
	return r.intSetting(KeyInventoryHistoryMaxEntriesPerHost)
}

// InventoryAuthEventsRetentionDays bounds how long login events are kept.
// 0 = keep forever.
func (r *Registry) InventoryAuthEventsRetentionDays() int {
	return r.intSetting(KeyInventoryAuthEventsRetentionDays)
}

// InventoryAuthEventsMaxPerHost caps stored login events per host.
// 0 = no cap.
func (r *Registry) InventoryAuthEventsMaxPerHost() int {
	return r.intSetting(KeyInventoryAuthEventsMaxPerHost)
}

// InventoryChangesRetentionDays bounds how long changes between collections
// are kept. 0 = keep forever.
func (r *Registry) InventoryChangesRetentionDays() int {
	return r.intSetting(KeyInventoryChangesRetentionDays)
}

// InventoryNeighboursRetentionDays bounds how long machines on the networks of
// the hosts are kept after they were last seen. 0 = keep forever.
func (r *Registry) InventoryNeighboursRetentionDays() int {
	return r.intSetting(KeyInventoryNeighboursRetentionDays)
}

// InventoryBackupHistoryRetentionDays bounds how long the backups that a check
// found are kept. 0 = keep forever.
func (r *Registry) InventoryBackupHistoryRetentionDays() int {
	return r.intSetting(KeyInventoryBackupHistoryRetention)
}

// InventoryChangesMaxPerHost caps them per host. 0 = no cap.
func (r *Registry) InventoryChangesMaxPerHost() int {
	return r.intSetting(KeyInventoryChangesMaxPerHost)
}

// InventoryFileVersionsRetentionDays bounds how long versions of watched
// files are kept. 0 = keep forever.
func (r *Registry) InventoryFileVersionsRetentionDays() int {
	return r.intSetting(KeyInventoryFileVersionsRetention)
}

// InventoryScheduleInterval is how often connected hosts' inventory
// is re-collected. 0 disables scheduled collection.
func (r *Registry) InventoryScheduleInterval() time.Duration {
	return time.Duration(max(r.intSetting(KeyInventoryScheduleIntervalHours), 0)) * time.Hour
}

// InventoryAccessInterval is InventoryScheduleInterval for the SSH audit
// and the login events.
func (r *Registry) InventoryAccessInterval() time.Duration {
	return time.Duration(max(r.intSetting(KeyInventoryAccessIntervalHours), 0)) * time.Hour
}

// InventoryServicesInterval is InventoryScheduleInterval for the services.
func (r *Registry) InventoryServicesInterval() time.Duration {
	return time.Duration(max(r.intSetting(KeyInventoryServicesIntervalMinutes), 0)) * time.Minute
}

// EnrollmentRequireApproval says whether a new host waits for an admin. True
// by default, so that a leaked token alone does not let a host in. A token
// with auto_approve overrides it.
func (r *Registry) EnrollmentRequireApproval() bool {
	return r.getBool(KeyEnrollmentRequireApproval, func() bool {
		return DefaultEnrollmentRequireApproval
	})
}

// PluginsAllowUnknownPublishers reports whether a plugin signed by a
// publisher key the server does not trust may still be installed
// (#475).
func (r *Registry) PluginsAllowUnknownPublishers() bool {
	return r.getBool(KeyPluginsAllowUnknownPublishers, func() bool {
		return DefaultPluginsAllowUnknownPublishers
	})
}

// NewVersionNotice reports whether administrators hear of new versions.
func (r *Registry) NewVersionNotice() bool {
	return r.getBool(KeyNewVersionNotice, func() bool { return DefaultNewVersionNotice })
}

// PluginsOfficialIndex reports whether the server uses the official plugin
// directory.
func (r *Registry) PluginsOfficialIndex() bool {
	return r.getBool(KeyPluginsOfficialIndex, func() bool { return boolDefaults[KeyPluginsOfficialIndex] })
}

// VulnerabilitiesEnabled reports whether the packages of the hosts are compared
// with known vulnerabilities.
func (r *Registry) VulnerabilitiesEnabled() bool {
	return r.getBool(KeyVulnerabilitiesEnabled, func() bool { return boolDefaults[KeyVulnerabilitiesEnabled] })
}

// VulnerabilitiesDownload reports whether the server downloads what the
// distributions publish about them.
func (r *Registry) VulnerabilitiesDownload() bool {
	return r.getBool(KeyVulnerabilitiesDownload, func() bool { return boolDefaults[KeyVulnerabilitiesDownload] })
}

// RecordingEnabled reports whether new terminal sessions are recorded.
// Existing recordings stay readable either way.
func (r *Registry) RecordingEnabled() bool {
	return r.getBool(KeyRecordingsEnabled, func() bool { return boolDefaults[KeyRecordingsEnabled] })
}

// RecordingRetentionDays is the number of days finished terminal
// recordings are kept before the retention sweep deletes them.
// 0 = keep forever.
func (r *Registry) RecordingRetentionDays() int {
	return r.intSetting(KeyRecordingsRetentionDays)
}

// ------------------- resolution helpers -------------------

func (r *Registry) getDuration(key string, fallback func() time.Duration) time.Duration {
	if v, ok := r.cacheLoad(key); ok {
		if d, ok := v.(time.Duration); ok {
			return d
		}
	}
	if raw, ok := r.dbRaw(key); ok {
		// duration is stored as JSON number of seconds
		var secs int64
		if err := json.Unmarshal([]byte(raw), &secs); err == nil && secs > 0 {
			d := time.Duration(secs) * time.Second
			r.cache.Store(key, &cacheEntry{value: d})
			return d
		}
	}
	d := fallback()
	r.cache.Store(key, &cacheEntry{value: d})
	return d
}

func (r *Registry) getBool(key string, fallback func() bool) bool {
	if v, ok := r.cacheLoad(key); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	if raw, ok := r.dbRaw(key); ok {
		var b bool
		if err := json.Unmarshal([]byte(raw), &b); err == nil {
			r.cache.Store(key, &cacheEntry{value: b})
			return b
		}
	}
	b := fallback()
	r.cache.Store(key, &cacheEntry{value: b})
	return b
}

// getInt handles plain-integer settings (audit.retention_days is the
// first). The typeInt descriptor tag flows into the same JSON-number
// wire encoding; we just skip the seconds→duration conversion.
func (r *Registry) getInt(key string, fallback func() int) int {
	if v, ok := r.cacheLoad(key); ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	if raw, ok := r.dbRaw(key); ok {
		var n int64
		if err := json.Unmarshal([]byte(raw), &n); err == nil {
			r.cache.Store(key, &cacheEntry{value: int(n)})
			return int(n)
		}
	}
	n := fallback()
	r.cache.Store(key, &cacheEntry{value: n})
	return n
}

func (r *Registry) getString(key string, fallback func() string) string {
	if v, ok := r.cacheLoad(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	if raw, ok := r.dbRaw(key); ok {
		var s string
		if err := json.Unmarshal([]byte(raw), &s); err == nil {
			r.cache.Store(key, &cacheEntry{value: s})
			return s
		}
	}
	s := fallback()
	r.cache.Store(key, &cacheEntry{value: s})
	return s
}

func (r *Registry) cacheLoad(key string) (any, bool) {
	v, ok := r.cache.Load(key)
	if !ok {
		return nil, false
	}
	return v.(*cacheEntry).value, true
}

// dbRaw fetches the JSON-encoded value for key from the DB, if any.
// Swallows DB errors (returns !ok) because the registry must not
// panic a hot path on transient DB faults — the fallback chain
// always produces a sensible answer.
func (r *Registry) dbRaw(key string) (string, bool) {
	if r.db == nil {
		return "", false
	}
	row, err := r.db.AdminSettings().Get(context.Background(), key)
	if err != nil {
		return "", false
	}
	return row.Value, true
}

// ------------------- write path -------------------

// ErrUnknownKey is returned by Set/Reset when the caller passes a key
// that isn't one of the registered Phase-1 settings.
var ErrUnknownKey = errors.New("settings: unknown key")

// ErrBadValue is returned when the JSON payload fails type validation
// (e.g. negative TTL, non-boolean for a bool key).
var ErrBadValue = errors.New("settings: invalid value for key")

// Set validates the raw JSON payload against the key's expected type,
// writes it to the DB and invalidates the cache entry. byUserID is the
// user making the change (the setting's updated_by column); the
// settings operations audit the change.
func (r *Registry) Set(ctx context.Context, key, rawJSON, byUserID string) error {
	if err := validate(key, rawJSON); err != nil {
		return err
	}
	if r.db == nil {
		return errors.New("settings: no db")
	}
	now := time.Now().UTC()
	if err := r.db.AdminSettings().Upsert(ctx, key, rawJSON, byUserID, now); err != nil {
		return err
	}
	r.changed(key)
	return nil
}

// Reset deletes the DB override for key, so subsequent reads fall
// back to YAML / hardcoded default. Cache is invalidated. No-op if the key had no override.
func (r *Registry) Reset(ctx context.Context, key, byUserID string) error {
	if _, ok := descriptor(key); !ok {
		return ErrUnknownKey
	}
	if r.db == nil {
		return errors.New("settings: no db")
	}
	if err := r.db.AdminSettings().Delete(ctx, key); err != nil {
		return err
	}
	r.changed(key)
	return nil
}

// validate decodes the raw JSON and checks it's the right shape for
// key's registered type. Returns ErrUnknownKey for unregistered keys,
// ErrBadValue for type mismatches or out-of-range values.
func validate(key, rawJSON string) error {
	d, ok := descriptor(key)
	if !ok {
		return ErrUnknownKey
	}
	switch d.Type {
	case typeDurationSeconds, typeInt:
		var n int64
		if err := json.Unmarshal([]byte(rawJSON), &n); err != nil {
			return fmt.Errorf("%w: expected number: %v", ErrBadValue, err)
		}
		if d.Type == typeDurationSeconds && n <= 0 {
			return fmt.Errorf("%w: duration must be > 0 seconds", ErrBadValue)
		}
	case typeBool:
		var b bool
		if err := json.Unmarshal([]byte(rawJSON), &b); err != nil {
			return fmt.Errorf("%w: expected bool: %v", ErrBadValue, err)
		}
	case typeString:
		return validateString(key, rawJSON)
	case typeChoice:
		return validateChoice(d.Options, rawJSON)
	case typeStringList:
		var l []string
		if err := json.Unmarshal([]byte(rawJSON), &l); err != nil {
			return fmt.Errorf("%w: expected string array: %v", ErrBadValue, err)
		}
		for i, s := range l {
			if s == "" {
				return fmt.Errorf("%w: list entry %d is empty", ErrBadValue, i)
			}
		}
		if key == KeyServerAddresses {
			return validateAddresses(l)
		}
	default:
		return fmt.Errorf("%w: unknown descriptor type %q", ErrBadValue, d.Type)
	}
	return nil
}

func validateString(key, rawJSON string) error {
	var s string
	if err := json.Unmarshal([]byte(rawJSON), &s); err != nil {
		return fmt.Errorf("%w: expected string: %v", ErrBadValue, err)
	}
	if key == KeyAlertTimeZone && s != "" {
		if err := schedule.CheckZone(s); err != nil {
			return fmt.Errorf("%w: %w", ErrBadValue, err)
		}
	}
	return nil
}

func validateChoice(options []string, rawJSON string) error {
	var s string
	if err := json.Unmarshal([]byte(rawJSON), &s); err != nil || !slices.Contains(options, s) {
		return fmt.Errorf("%w: expected one of %s", ErrBadValue, strings.Join(options, ", "))
	}
	return nil
}
