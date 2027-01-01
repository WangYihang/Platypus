package operations

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/alerts"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/checks"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/datadisk"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/recording"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/usage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Deps are what operations work with.
type Deps struct {
	DB *storage.DB
	// Links reaches agents (local or, with --cluster, on another
	// replica). Nil disables the operations that need an agent.
	Links *core.AgentLinkService
	// Limiter is the per-user RPC budget for RateLimited operations.
	// Nil disables rate limiting.
	Limiter Limiter
	// NameLimiter is the per-user budget for adding project members by
	// user name. Nil means no limit.
	NameLimiter Limiter
	// Cancels tears down in-flight file transfers. Nil disables
	// cancel_transfer.
	Cancels TransferCanceler
	// Uploads runs uploads in parts; cancel_transfer cancels them there.
	// Nil when the caller has none.
	Uploads *FileUploads
	// Tunnels are the open tunnels of this replica. Nil disables port
	// forwarding.
	Tunnels *Tunnels
	// Desktops are the open desktops of this replica. Nil disables them.
	Desktops *Desktops
	// SSH are the open SSH connections of this replica. Nil disables them.
	SSH *SSHHosts
	// HostJobs cancels an archived host's background jobs. Nil skips
	// that step of archive_host.
	HostJobs HostJobCanceller
	// BulkTasks runs stored bulk tasks and agent upgrades. Every Service
	// of a server that creates tasks must share one. Nil builds one for
	// this Service: its tasks run, but nothing resumes them after a
	// restart.
	BulkTasks *BulkTasks
	// Distributor has the current agent build, which list_hosts finds
	// outdated hosts by. Nil: none is known. Unused with BulkTasks, which
	// have their own.
	Distributor *core.Distributor
	// Marketplace is the plugin index cache. Nil disables the
	// marketplace operations.
	Marketplace MarketplaceIndex
	// Included is the version of a plugin that comes with the server, "" for
	// none. Nil: no plugins come with it.
	Included func(pluginID string) string
	// Resumable drives resumable plugin jobs. Nil disables starting,
	// cancelling and scheduling them.
	Resumable ResumableRunner
	// Logs is the window of log lines agents forward. Nil disables
	// host_logs.
	Logs HostLogSource
	// Channels checks the addresses of alert channels and sends tests.
	// Nil disables changing and testing them.
	Channels *alerts.Channels
	// HostActs is told of what somebody does to a host while others have a
	// terminal there (api.HostActNotifier in production). Nil tells nobody.
	HostActs func(HostAct)
	// Hooks are told about changes other parts of the server must
	// follow at once.
	Hooks Hooks
	// Recordings keeps terminal recordings' casts. Nil disables
	// reading and presigning casts (deleting a recording then removes
	// its row only).
	Recordings *recording.Manager
	// CertProject is the project whose CA signs the server's own TLS
	// certificate, which cannot be deleted. Empty when there is none.
	CertProject string
	// PresignTTL > 0 enables presigned cast downloads when the
	// recording store can sign URLs.
	PresignTTL time.Duration

	// BootstrapSecret is the secret bootstrap requires.
	BootstrapSecret string
	// Refresh re-reads a signed-in caller for streams that outlive their
	// authorization: an *authz.Denied once their session or token is no
	// longer valid, or may no longer be used from ip. Nil keeps the caller
	// as they were.
	Refresh func(ctx context.Context, p *authz.Principal, ip string) (*authz.Principal, error)
	// KeepSignedIn counts an open terminal or desktop as a use of the sign-in
	// of p. Nil does not.
	KeepSignedIn func(ctx context.Context, p *authz.Principal) error
	// AccessRecheck is how often such a stream is checked; 0 is the
	// default.
	AccessRecheck time.Duration
	// LoginThrottle limits password checks at login. Nil disables it.
	LoginThrottle LoginThrottle
	// Later does what a sign-in need not wait for. Nil does it before the answer.
	Later *Later
	// PasswordThrottle does the same for the current password that a
	// password change asks for, per session. Nil disables it.
	PasswordThrottle LoginThrottle
	// SetupLimiter limits refused attempts to set the server up, by address.
	// Nil disables it.
	SetupLimiter Limiter
	// DisplayLimiter limits the requests of each link of a display. Nil disables it.
	DisplayLimiter Limiter
	// FirstRefusal says whether an address was not refused in this way for a
	// while. Only then a refusal that anybody can cause gets an activity row.
	// Nil records all.
	FirstRefusal func(kind, ip string) bool
	// Codes keeps the codes that sign a command line in. Nil disables them.
	Codes authn.Codes
	// SecondFactorRequired says whether a user must have a second factor
	// (TokenVerifier.SecondFactorRequired). Nil requires it of nobody.
	SecondFactorRequired func(context.Context, *user.User) (bool, error)
	// Passkeys says where passkeys work. Nil: nowhere.
	Passkeys *Passkeys
	// Enrollment mints and revokes enrollment tokens and install
	// links. Nil disables those operations.
	Enrollment *enrollment.Service
	// PKI signs agent certificates and CRLs. Nil makes those
	// operations unavailable.
	PKI *pki.Service
	// OwnHost reports the names that always mean this server, whatever the port
	// and its addresses in Settings: loopback and --agent-hostname. Nil: any.
	OwnHost func(host string) bool
	// Settings is the admin settings registry. Nil makes the settings
	// operations unavailable.
	Settings *settings.Registry
	// AgentLinks configures serving agent links.
	AgentLinks AgentLinkDeps
	// Backups makes backups of the server from the web UI. Nil makes those
	// operations unavailable.
	Backups *ServerBackups
	// Disks are those the server writes to. Nil makes asking for them
	// unavailable.
	Disks *datadisk.Disks
	// Checks say whether the server is well. Nil makes asking unavailable.
	Checks *checks.List
	// Usage are the usage statistics that an administrator can share. Nil makes
	// those operations unavailable.
	Usage *usage.Service
	// KeyWithData: see Protections.
	KeyWithData bool
	// Restores takes a backup that a new server restores. Nil refuses those
	// operations.
	Restores *backup.Incoming
}

// Hooks are callbacks an operation runs after its change is stored and
// before it returns. Nil hooks are skipped.
type Hooks struct {
	// UserChanged runs after a user's role or password changes or the
	// user is deleted (TokenVerifier.InvalidateUser in production, so
	// cached tokens do not outlive the change, #439).
	UserChanged func(userID string)
	// RoleChanged runs after a role is edited
	// (TokenVerifier.InvalidateRole in production).
	RoleChanged func(slug string)
	// LogForwardLevel runs after a project's log forwarding level
	// changes, so connected agents get it (relayed to every replica in
	// production).
	LogForwardLevel func(projectID string, level logfwd.Level)
	// TokenRevoked runs after a session or personal access token is
	// revoked (TokenVerifier.Invalidate in production, so the cache
	// drops it at once on every replica).
	TokenRevoked func(tokenID string)
	// Bootstrapped runs after bootstrap created the first admin (the
	// server deletes <data-dir>/bootstrap.secret).
	Bootstrapped func()
	// AlertsChanged runs after a project's alerts or alert rules were
	// changed by hand (api.AlertsNotifier in production; the engine
	// reports its own changes).
	AlertsChanged func(projectID string)
	// InspectionsChanged runs after an inspection was changed or started by
	// hand (api.InspectionsNotifier in production; the runner reports what
	// ended).
	InspectionsChanged func(projectID string)
}

// Service holds every registered operation. Construct it with New;
// adapters call the exported Op fields.
type Service struct {
	db      *storage.DB
	links   *core.AgentLinkService
	authz   *authz.Authorizer
	limiter Limiter
	// logReads says which reads of a container's log have an activity row.
	logReads    partReads
	logSearches logSearches
	displays    displayCache
	nameLimiter Limiter
	cancels     TransferCanceler
	uploads     *FileUploads
	tunnels     *Tunnels
	desktops    *Desktops
	ssh         *SSHHosts
	jobs        HostJobCanceller
	upg         *AgentUpgrades
	bulk        *BulkTasks
	market      MarketplaceIndex
	included    func(pluginID string) string
	// comparing limits comparisons, reporting host reports.
	comparing places
	// reading and acting limit readings and actions, which go on when nobody
	// waits.
	reading, acting places
	// follows: bulk is the runner that the server started. Another one would
	// take the followed tasks of this service for lost.
	follows bool
	// readAgain starts a reading of a kind again.
	readAgain map[string]func(context.Context, *Caller, HostTarget) error
	reporting reportMaker
	// refreshing, firstPluginTurns, pluginTurns and collecting limit what
	// connecting agents start.
	refreshing, firstPluginTurns, pluginTurns, collecting turns
	// accepting and recording limit what the links of connecting agents ask of
	// the database, before and after they are let in.
	accepting, recording turns
	// busy has a lock for each agent whose plugins are being installed.
	busy     sync.Map
	relays   relayProjects
	sessions liveSessions
	// resumable and logs: see Deps.
	resumable ResumableRunner
	logs      HostLogSource
	hooks     Hooks
	channels  *alerts.Channels
	// recordings and presignTTL: see Deps.
	recordings *recording.Manager
	// certProject cannot be deleted; see Deps.CertProject.
	certProject string
	presignTTL  time.Duration
	// The rest of Deps (batch 5b).
	bootstrapSecret  string
	loginThrottle    LoginThrottle
	missingCodes     missingCodes
	later            *Later
	codes            authn.Codes
	passwordThrottle LoginThrottle
	setupLimiter     Limiter
	displayLimiter   Limiter
	firstRefusal     func(kind, ip string) bool
	refresh          func(context.Context, *authz.Principal, string) (*authz.Principal, error)
	keepSignedIn     func(context.Context, *authz.Principal) error

	passkeys             *Passkeys
	secondFactorRequired func(context.Context, *user.User) (bool, error)
	accessRecheck        time.Duration
	// workAfter is workShownAfter, but in tests.
	workAfter time.Duration
	// readWait is readShownAfter, but in tests.
	readWait time.Duration
	// serviceLook is serviceLookEvery, but in tests.
	serviceLook time.Duration
	enrollment  *enrollment.Service
	pki         *pki.Service
	ownHost     func(string) bool
	settings    *settings.Registry
	agentLinks  AgentLinkDeps
	backups     *ServerBackups
	disks       *datadisk.Disks
	checks      *checks.List
	keyWithData bool
	usage       *usage.Service
	restores    *backup.Incoming
	chain       []Interceptor
	specs       []Spec
	// now is the clock of certificate renewal and usage history.
	now func() time.Time
	// started is since when this server runs.
	started time.Time

	ListProjects *Op[ListProjectsRequest, ListProjectsResult]
	ListHosts    *Op[ListHostsRequest, ListHostsResult]
	HostFilters  *Op[ProjectRequest, storage.HostFacets]
	HostPlaces   *Op[ProjectRequest, HostPlacesResult]
	// ProjectDisplay is a project on a big screen.
	ProjectDisplay *Op[ProjectRequest, Display]
	ListDisplays   *Op[ProjectRequest, DisplayLinks]
	CreateDisplay  *Op[CreateDisplayRequest, NewDisplay]
	DeleteDisplay  *Op[DisplayLinkRequest, Done]
	ReadDisplay    *Op[ReadDisplayRequest, Display]
	HostsRevision  *Op[HostsRevisionRequest, HostsRevisionResult]
	GetHost        *Op[GetHostRequest, HostView]
	ListProcesses  *Op[ListProcessesRequest, ListProcessesResult]
	FsList         *Op[FsListRequest, FsListResult]
	FsRead         *Op[FsReadRequest, FsReadResult]
	Exec           *Op[ExecRequest, ExecResult]

	FsStat   *Op[FsStatRequest, FsStatResult]
	FsRemove *Op[FsRemoveRequest, Done]
	FsRename *Op[FsRenameRequest, Done]
	FsMkdir  *Op[FsMkdirRequest, Done]
	FsChmod  *Op[FsChmodRequest, Done]

	FsDownload     *Op[HostFilesRequest, HostFiles]
	FsArchive      *Op[HostFilesRequest, HostFiles]
	FsScan         *Op[HostFilesRequest, HostFiles]
	FsUpload       *Op[HostFilesRequest, HostFiles]
	FsPreviewToken *Op[HostFilesRequest, HostGrant]
	DropPlace      *Op[DropRequest, DropPlaces]

	// What uses the space of a file system.
	GetHostDiskSpace    *Op[HostDiskSpaceRequest, HostDiskSpace]
	SearchHostDiskSpace *Op[SearchDiskSpaceRequest, DiskSpaceResult]

	ListTransfers    *Op[ListTransfersRequest, ListTransfersResult]
	ListAllTransfers *Op[ListAllTransfersRequest, ListTransfersResult]
	CancelTransfer   *Op[CancelTransferRequest, Done]

	AgentSysInfo   *Op[SysInfoRequest, SysInfoResult]
	HostSysInfo    *Op[SysInfoRequest, SysInfoResult]
	BulkExec       *Op[BulkExecRequest, BulkResult]
	BulkConnect    *Op[BulkConnectRequest, BulkTaskView]
	BulkSysInfo    *Op[BulkSysInfoRequest, BulkResult]
	BulkPluginCall *Op[BulkPluginCallRequest, BulkResult]

	ListBulkTasks     *Op[ListBulkTasksRequest, BulkTasksPage]
	GetBulkTask       *Op[BulkTaskRequest, BulkTaskView]
	ListBulkTaskHosts *Op[ListBulkTaskHostsRequest, BulkTaskHostsPage]
	GetBulkTaskHost   *Op[BulkTaskHostRequest, BulkTaskHostView]
	CancelBulkTask    *Op[BulkTaskRequest, BulkTaskView]
	RetryBulkTask     *Op[RetryBulkTaskRequest, BulkTaskView]

	ListPendingHosts  *Op[ProjectRequest, HostRows]
	CountPendingHosts *Op[ProjectRequest, Count]
	HostSummary       *Op[ProjectRequest, HostSummary]
	ListHostWork      *Op[HostWorkRequest, HostWorkList]
	ListArchivedHosts *Op[ListArchivedHostsRequest, HostRows]
	ApproveHost       *Op[HostDecisionRequest, Done]
	RejectHost        *Op[HostDecisionRequest, Done]
	ArchiveHost       *Op[HostDecisionRequest, Done]
	RestoreHost       *Op[HostDecisionRequest, Done]
	StopAgent         *Op[HostDecisionRequest, StoppedAgent]
	RemoveHost        *Op[HostDecisionRequest, RemovedHost]
	ReplaceHost       *Op[ReplaceHostRequest, HostReplaced]

	GetControlProof    *Op[GetHostRequest, ControlProofResult]
	RotateControlProof *Op[GetHostRequest, ControlProofResult]

	Topology *Op[ProjectRequest, TopologyResult]
	// TopologyHistory is in ops_topology_history.go.
	TopologyHistory *Op[TopologyHistoryRequest, TopologyHistoryResult]
	LinkTraffic     *Op[ProjectRequest, LinkTrafficResult]
	HostMetrics     *Op[HostMetricsRequest, HostMetrics]

	UpgradeAgent      *Op[UpgradeAgentRequest, UpgradeOutcome]
	UpgradeSummary    *Op[ProjectRequest, UpgradeSummary]
	StartUpgradeBatch *Op[StartUpgradeBatchRequest, UpgradeBatch]
	GetUpgradeBatch   *Op[GetUpgradeBatchRequest, UpgradeBatch]

	GetHostAnnotations *Op[HostAnnotationsRequest, HostAnnotationsResult]
	SetHostNote        *Op[SetHostNoteRequest, HostNoteView]
	SetHostTag         *Op[SetHostTagRequest, HostTagView]
	DeleteHostTag      *Op[DeleteHostTagRequest, DeleteHostTagResult]
	BulkTagHosts       *Op[BulkTagHostsRequest, BulkTagHostsResult]
	ListHostsByTag     *Op[HostsByTagRequest, HostsByTagResult]

	GetHostEnvironment     *Op[HostEnvironmentRequest, HostEnvironmentResult]
	RefreshHostEnvironment *Op[RefreshRequest, HostEnvironmentResult]
	ListCommandHistory     *Op[CommandHistoryRequest, CommandHistoryResult]
	// GetHostEnvironmentSummary and ListHostEnvVariables are bounded
	// views of the snapshot for AI agents.
	GetHostEnvironmentSummary *Op[HostEnvironmentSummaryRequest, HostEnvironmentSummary]
	ListHostEnvVariables      *Op[HostEnvVariablesRequest, HostEnvVariablesResult]
	RefreshCommandHistory     *Op[RefreshRequest, RefreshHistoryResult]
	GetInventoryPolicy        *Op[InventoryPolicyRequest, InventoryPolicyView]
	SetInventoryPolicy        *Op[SetInventoryPolicyRequest, InventoryPolicyView]

	SearchEnvironment    *Op[EnvSearchRequest, EnvSearchResult]
	ExportEnvironment    *Op[EnvSearchRequest, EnvSearchResult]
	SearchCommandHistory *Op[HistorySearchRequest, HistorySearchResult]
	ExportCommandHistory *Op[HistorySearchRequest, HistorySearchResult]
	GetInventoryStatus   *Op[InventoryStatusRequest, InventoryStatusResult]

	CompareHosts         *Op[CompareHostsRequest, Comparison]
	ExportHostComparison *Op[CompareHostsRequest, Comparison]
	ReadHostLists        *Op[ReadHostListsRequest, HostListsRead]

	HostReportContents *Op[HostReportContentsRequest, HostReportContents]
	CreateHostReport   *Op[CreateHostReportRequest, BulkTaskView]
	ListHostReports    *Op[ListHostReportsRequest, HostReportsPage]
	GetHostReport      *Op[StoredHostReportRequest, HostReport]
	DeleteHostReport   *Op[StoredHostReportRequest, Done]

	GetHostSSHAudit     *Op[HostSSHAuditRequest, HostSSHAudit]
	ListHostSSHKeys     *Op[HostSSHKeysRequest, HostSSHKeys]
	SearchSSHKeys       *Op[SSHKeySearchRequest, SSHKeySearchResult]
	RefreshHostSSHAudit *Op[RefreshRequest, SSHAuditRefreshed]

	ListAuthEvents       *Op[HostAuthEventsRequest, HostAuthEvents]
	GetAuthEventsSummary *Op[AuthEventsSummaryRequest, AuthEventsSummary]
	SearchAuthEvents     *Op[AuthEventSearchRequest, AuthEventSearchResult]
	ExportAuthEvents     *Op[AuthEventSearchRequest, AuthEventSearchResult]
	RefreshAuthEvents    *Op[RefreshRequest, AuthEventsRefreshed]

	GetHostAutostart     *Op[HostAutostartRequest, HostAutostart]
	ListHostAutostart    *Op[AutostartListRequest, HostAutostartEntries]
	RefreshHostAutostart *Op[RefreshRequest, AutostartRefreshed]

	ListHostListeners *Op[HostListenersRequest, HostListeners]

	GetHostContainers       *Op[HostContainersRequest, HostContainers]
	ListHostContainers      *Op[ContainerListRequest, HostContainerList]
	ListHostContainerImages *Op[ContainerImageListRequest, HostContainerImages]
	RefreshHostContainers   *Op[ContainersRefreshRequest, ContainersRefreshed]
	StartContainer          *Op[ContainerActionRequest, ContainerActionResult]
	StopContainer           *Op[ContainerActionRequest, ContainerActionResult]
	RestartContainer        *Op[ContainerActionRequest, ContainerActionResult]
	ContainerLogs           *Op[ContainerLogsRequest, ContainerLogs]

	GetHostCredentialFiles     *Op[HostAuditRequest, HostAudit]
	ListHostCredentialFiles    *Op[AuditItemsRequest, HostCredentialFiles]
	RefreshHostCredentialFiles *Op[RefreshRequest, AuditRefreshed]
	GetHostNetworkSecurity     *Op[HostAuditRequest, HostAudit]
	ListHostNetworkSecurity    *Op[AuditItemsRequest, HostNetworkSecurity]
	RefreshHostNetworkSecurity *Op[RefreshRequest, AuditRefreshed]
	// Services and timers, and which failed or keep restarting.
	GetHostServices      *Op[HostAuditRequest, HostAudit]
	ListHostServices     *Op[AuditItemsRequest, HostServices]
	RefreshHostServices  *Op[RefreshRequest, AuditRefreshed]
	GetHostBackups       *Op[HostAuditRequest, HostBackups]
	ListHostBackups      *Op[BackupFilesRequest, BackupFiles]
	RefreshHostBackups   *Op[RefreshRequest, HostBackups]
	ListBackupChecks     *Op[BackupChecksRequest, BackupChecks]
	ListBackupCheckHosts *Op[BackupCheckHostsRequest, BackupCheckHosts]
	PreviewBackupCheck   *Op[PreviewBackupCheckRequest, BackupCheckPreview]
	CreateBackupCheck    *Op[SaveBackupCheckRequest, storage.BackupCheck]
	UpdateBackupCheck    *Op[SaveBackupCheckRequest, storage.BackupCheck]
	DeleteBackupCheck    *Op[BackupCheckRequest, Done]
	// Hardware, kernel modules and boot health.
	GetHostHardware       *Op[HostAuditRequest, HostAudit]
	ListHostHardwareItems *Op[AuditItemsRequest, HostHardwareItems]
	RefreshHostHardware   *Op[RefreshRequest, AuditRefreshed]

	GetHostPackageAudit     *Op[HostAuditRequest, HostAudit]
	ListHostPackageAudit    *Op[AuditItemsRequest, HostPackageAudit]
	RefreshHostPackageAudit *Op[RefreshRequest, AuditRefreshed]
	CheckHostPackageFiles   *Op[RefreshRequest, PackageFileCheck]

	// Developer tools and Git repositories.
	GetHostDeveloperTools      *Op[HostAuditRequest, HostAudit]
	ListHostDeveloperTools     *Op[AuditItemsRequest, HostDeveloperTools]
	RefreshHostDeveloperTools  *Op[RefreshRequest, AuditRefreshed]
	ListHostChanges            *Op[HostChangesRequest, HostInventoryChanges]
	ListInventoryChanges       *Op[ProjectChangesRequest, InventoryChanges]
	ListHostTimeline           *Op[HostTimelineRequest, HostTimeline]
	GetHostGitRepositories     *Op[HostAuditRequest, HostAudit]
	ListHostGitRepositories    *Op[AuditItemsRequest, HostGitRepositories]
	RefreshHostGitRepositories *Op[RefreshRequest, AuditRefreshed]

	// Watched files.
	GetHostFileIntegrity     *Op[HostAuditRequest, HostFileIntegrity]
	ListWatchedFiles         *Op[WatchedFilesRequest, WatchedFiles]
	ListFileChanges          *Op[FileChangesRequest, FileChanges]
	DiffFileChange           *Op[FileDiffRequest, FileDiff]
	RefreshHostFileIntegrity *Op[RefreshRequest, HostFileIntegrity]
	AcceptFileChanges        *Op[AcceptFileChangesRequest, FileChangesAccepted]
	ListFileGroups           *Op[FileGroupsRequest, FileGroups]
	ListStoppedInventory     *Op[StoppedInventoryRequest, StoppedInventory]
	AcceptFileGroup          *Op[AcceptFileGroupRequest, FileChangesAccepted]
	GetFileWatch             *Op[FileWatchRequest, FileWatchView]
	PutFileWatch             *Op[PutFileWatchRequest, FileWatchView]

	// Machines on the networks of the hosts.
	GetHostNeighbours          *Op[HostAuditRequest, HostAudit]
	ListHostNeighbours         *Op[AuditItemsRequest, HostNeighbours]
	RefreshHostNeighbours      *Op[RefreshRequest, AuditRefreshed]
	ListNetworkMachines        *Op[NetworkMachinesRequest, NetworkMachines]
	MarkNetworkMachine         *Op[MarkNetworkMachineRequest, Done]
	ListProblems               *Op[ProblemsRequest, Problems]
	ListVulnerabilities        *Op[VulnerabilitiesRequest, Vulnerabilities]
	ListVulnerabilityHosts     *Op[VulnerabilityHostsRequest, VulnerableHosts]
	RefreshHostVulnerabilities *Op[RefreshRequest, HostVulnerabilityCheck]
	ExpectProblem              *Op[ExpectProblemRequest, Done]
	UnexpectProblem            *Op[UnexpectProblemRequest, Done]

	SearchLogs *Op[LogSearchRequest, LogSearchEnd]

	ListPlugins     *Op[PluginsRequest, PluginList]
	PluginLogs      *Op[PluginLogsRequest, PluginLogs]
	PluginCompat    *Op[PluginsRequest, PluginCompat]
	PluginReports   *Op[PluginsRequest, PluginReports]
	UninstallPlugin *Op[UninstallPluginRequest, Done]
	EnablePlugin    *Op[EnablePluginRequest, Done]

	GetPluginSettings  *Op[PluginSettingsRequest, PluginSettings]
	SavePluginSettings *Op[SavePluginSettingsRequest, PluginSettings]
	InstallPlugin      *Op[InstallPluginRequest, PluginInstallOutcome]

	BulkInstallPlugin *Op[BulkInstallPluginRequest, BulkInstallResult]

	PluginUpgradePreview *Op[PluginUpgradePreviewRequest, PluginUpgradePreview]
	UpgradePlugin        *Op[UpgradePluginRequest, PluginUpgradeOutcome]
	BulkUpgradePlugin    *Op[BulkUpgradePluginRequest, BulkInstallResult]
	PluginUpdates        *Op[PluginUpdatesRequest, PluginUpdates]

	ListPluginPublishers   *Op[PluginPublishersRequest, PluginPublishers]
	TrustPluginPublisher   *Op[TrustPluginPublisherRequest, PluginPublisherView]
	UntrustPluginPublisher *Op[UntrustPluginPublisherRequest, Done]

	SearchMarketplace   *Op[SearchMarketplaceRequest, MarketplaceRows]
	MarketplaceVersions *Op[MarketplaceVersionsRequest, MarketplaceRows]
	MarketplaceStatus   *Op[MarketplaceStatusRequest, MarketplaceStatus]
	RefreshMarketplace  *Op[RefreshMarketplaceRequest, MarketplaceRefreshed]

	SecurityScan       *Op[SecurityScanRequest, ResumableJob]
	GetSecurityScan    *Op[GetSecurityScanRequest, SecurityScanResult]
	ListSecurityScans  *Op[HostHistoryRequest, SecurityScans]
	ListSecurityChecks *Op[GetHostRequest, SecurityChecks]
	ListFindings       *Op[ListFindingsRequest, FindingsPage]
	FindingsSummary    *Op[ProjectRequest, storage.FindingsSummary]

	ConfigAudit        *Op[ConfigAuditRequest, ResumableJob]
	GetConfigAudit     *Op[GetConfigAuditRequest, ConfigAuditResult]
	ListConfigAudits   *Op[HostHistoryRequest, ConfigAudits]
	ListConfigAuditors *Op[GetHostRequest, ConfigAuditors]

	ListResumableJobs       *Op[ListResumableJobsRequest, ResumableJobs]
	GetResumableJob         *Op[ResumableJobRequest, ResumableJob]
	StartResumableJob       *Op[StartResumableJobRequest, ResumableJob]
	CancelResumableJob      *Op[ResumableJobRequest, ResumableJob]
	ListResumableSchedules  *Op[ListResumableSchedulesRequest, ResumableSchedules]
	CreateResumableSchedule *Op[CreateResumableScheduleRequest, ResumableSchedule]
	DeleteResumableSchedule *Op[ResumableScheduleRequest, Done]

	ListActivities      *Op[ListActivitiesRequest, ActivityPage]
	ListAllActivities   *Op[ListAllActivitiesRequest, ActivityPage]
	ExportActivities    *Op[ExportActivitiesRequest, ActivityExport]
	ExportAllActivities *Op[ExportAllActivitiesRequest, ActivityExport]

	HostLogs *Op[HostLogsRequest, HostLogs]

	HostPreparation  *Op[HostPreparationRequest, HostPreparationView]
	ListPreparations *Op[ListPreparationsRequest, PreparedHosts]
	RetryPreparation *Op[RetryPreparationRequest, PreparationRetried]

	CreateProject      *Op[CreateProjectRequest, ProjectRow]
	GetProject         *Op[ProjectRequest, ProjectRow]
	DeleteProject      *Op[DeleteProjectRequest, Done]
	SetAISummaries     *Op[SetAISummariesRequest, ProjectRow]
	SetLogForwardLevel *Op[SetLogForwardLevelRequest, ProjectRow]
	ListMembers        *Op[ProjectRequest, ProjectMembers]
	AddMember          *Op[AddMemberRequest, Done]
	ListProjectRoles   *Op[ProjectRequest, AssignableRoles]
	ListGlobalRoles    *Op[ListUsersRequest, AssignableRoles]
	RemoveMember       *Op[RemoveMemberRequest, Done]

	ListSecrets  *Op[ProjectRequest, ProjectSecrets]
	CreateSecret *Op[CreateSecretRequest, ProjectSecret]
	RevokeSecret *Op[RevokeSecretRequest, Done]

	ListUsers  *Op[ListUsersRequest, Users]
	GetUser    *Op[UserRequest, UserRow]
	CreateUser *Op[CreateUserRequest, UserRow]
	UpdateUser *Op[UpdateUserRequest, UserRow]
	DeleteUser *Op[DeleteUserRequest, Done]

	RemoveSecondFactor   *Op[RemoveSecondFactorRequest, Done]
	SecondFactorCoverage *Op[SettingsRequest, SecondFactorCoverage]
	RemovePasskeys       *Op[RemovePasskeysRequest, Done]

	GetProtections     *Op[SettingsRequest, Protections]
	CountOldRecordings *Op[OldRecordingsRequest, OldRecordings]

	ListPermissions  *Op[ListPermissionsRequest, Permissions]
	ListRoles        *Op[ListRolesRequest, Roles]
	GetRole          *Op[RoleRequest, RoleRow]
	CreateRole       *Op[CreateRoleRequest, RoleRow]
	UpdateRole       *Op[UpdateRoleRequest, RoleRow]
	DeleteRole       *Op[DeleteRoleRequest, Done]
	ListSessions     *Op[ListSessionsRequest, Sessions]
	SessionStats     *Op[SessionStatsRequest, SessionStats]
	ListHostSessions *Op[ListHostSessionsRequest, Sessions]
	Dispatch         *Op[DispatchRequest, DispatchResult]
	OpenTerminal     *Op[TerminalRequest, Terminal]
	AttachTerminal   *Op[KeptRequest, Seat]
	CloseTerminal    *Op[KeptRequest, Done]
	ListTerminals    *Op[KeptListRequest, KeptTerminals]
	LookOn           *Op[SharedRequest, Viewer]
	ShareTerminal    *Op[SharedOwnerRequest, Done]
	EndTerminal      *Op[SharedRequest, Done]

	OpenDesktop      *Op[DesktopRequest, Desktop]
	GetDesktopPolicy *Op[ProjectRequest, DesktopPolicyView]
	SetDesktopPolicy *Op[SetDesktopPolicyRequest, DesktopPolicyView]

	OpenSSH         *Op[SSHRequest, SSH]
	GetSSHPolicy    *Op[ProjectRequest, SSHPolicyView]
	SetSSHPolicy    *Op[SetSSHPolicyRequest, SSHPolicyView]
	OpenTunnel      *Op[OpenTunnelRequest, NewTunnel]
	ConnectTunnel   *Op[ConnectTunnelRequest, Tunnel]
	ListTunnels     *Op[ProjectRequest, TunnelList]
	EndTunnel       *Op[TunnelRequest, Done]
	GetTunnelPolicy *Op[ProjectRequest, TunnelPolicyView]
	SetTunnelPolicy *Op[SetTunnelPolicyRequest, TunnelPolicyView]

	GetRelayPolicy *Op[ProjectRequest, RelayPolicy]
	SetRelayPolicy *Op[SetRelayPolicyRequest, RelayPolicy]
	SetHostRelay   *Op[SetHostRelayRequest, Done]

	GetDirectPolicy *Op[ProjectRequest, DirectPolicy]
	SetDirectPolicy *Op[SetDirectPolicyRequest, DirectPolicy]

	GetJoinPolicy *Op[ProjectRequest, JoinPolicy]
	SetJoinPolicy *Op[SetJoinPolicyRequest, JoinPolicy]
	CreateJoinKey *Op[CreateJoinKeyRequest, CreatedJoinKey]
	ListJoinKeys  *Op[ListJoinKeysRequest, JoinKeys]
	RevokeJoinKey *Op[JoinKeyRequest, Done]

	ListRecordings              *Op[ListRecordingsRequest, RecordingPage]
	GetRecording                *Op[RecordingRequest, RecordingView]
	OpenRecordingCast           *Op[RecordingRequest, RecordingCast]
	OpenRecordingCastWithInput  *Op[RecordingRequest, RecordingFile]
	OpenDesktopRecording        *Op[RecordingRequest, RecordingFile]
	OpenDesktopRecordingPointer *Op[RecordingRequest, DesktopRecordingInput]
	OpenDesktopRecordingInput   *Op[RecordingRequest, DesktopRecordingInput]
	RecordingDownloadURL        *Op[RecordingURLRequest, RecordingURL]
	UpdateRecording             *Op[UpdateRecordingRequest, RecordingView]
	DeleteRecording             *Op[RecordingRequest, Done]

	AuthInfo          *Op[AuthInfoRequest, AuthInfo]
	Bootstrap         *Op[BootstrapRequest, NewSession]
	Login             *Op[LoginRequest, NewSession]
	SignInOptions     *Op[PasskeyAddress, PasskeyRequestOptions]
	SignInWithPasskey *Op[PasskeySignInRequest, NewSession]
	Logout            *Op[AuthRequest, Done]
	ChangePassword    *Op[ChangePasswordRequest, Done]
	ListAuthSessions  *Op[AuthRequest, AuthSessions]
	RevokeAuthSession *Op[AuthSessionRequest, Done]

	GetSecondFactor     *Op[AuthRequest, SecondFactorStatus]
	NewSecondFactor     *Op[NewSecondFactorRequest, NewSecondFactor]
	SetSecondFactor     *Op[SetSecondFactorRequest, RecoveryCodes]
	NewRecoveryCodes    *Op[ChangeSecondFactorRequest, RecoveryCodes]
	TurnOffSecondFactor *Op[ChangeSecondFactorRequest, Done]

	ListPasskeys   *Op[ListPasskeysRequest, OwnPasskeys]
	NewPasskey     *Op[NewPasskeyRequest, PasskeyCreationOptions]
	AddPasskey     *Op[AddPasskeyRequest, PasskeyView]
	RenamePasskey  *Op[RenamePasskeyRequest, Done]
	RemovePasskey  *Op[RemovePasskeyRequest, Done]
	ConfirmOptions *Op[PasskeyAddress, PasskeyRequestOptions]
	Confirm        *Op[ConfirmRequest, Confirmed]

	ListAccountLinks   *Op[ListUsersRequest, AccountLinks]
	CreateInvitation   *Op[CreateInvitationRequest, NewAccountLink]
	CreatePasswordLink *Op[CreatePasswordLinkRequest, NewAccountLink]
	DeleteAccountLink  *Op[AccountLinkRequest, Done]
	LookAtLink         *Op[LookAtLinkRequest, AccountLinkView]
	UseInvitation      *Op[UseInvitationRequest, UserRow]
	UsePasswordLink    *Op[UsePasswordLinkRequest, UserRow]

	IssuePAT        *Op[IssuePATRequest, NewPAT]
	IssueCLICode    *Op[IssuePATRequest, NewCLICode]
	ExchangeCLICode *Op[ExchangeCLICodeRequest, CLISignIn]

	IssueTerminalCode    *Op[TerminalCodeRequest, NewCLICode]
	ExchangeTerminalCode *Op[ExchangeCLICodeRequest, NewSession]
	ListPATs             *Op[ListPATsRequest, PATs]
	GetPAT               *Op[PATRequest, PATDetail]
	RevokePAT            *Op[PATRequest, Done]
	UpdatePAT            *Op[UpdatePATRequest, PATRow]
	NewPATSecret         *Op[NewPATSecretRequest, NewPAT]
	EndOldPATSecret      *Op[PATRequest, Done]
	CheckAccess          *Op[CheckAccessRequest, AccessCheck]
	ListMyPermissions    *Op[AuthRequest, HeldPermissions]
	GetAccess            *Op[AccessRequest, Access]

	IssueEnrollmentToken  *Op[IssueEnrollmentTokenRequest, enrollment.IssueEnrollmentTokenResult]
	ListEnrollmentTokens  *Op[ListIssuedRequest, EnrollmentTokens]
	GetEnrollmentToken    *Op[EnrollmentTokenRequest, EnrollmentTokenDetail]
	RevokeEnrollmentToken *Op[EnrollmentTokenRequest, Done]
	IssueInstallArtifact  *Op[IssueInstallArtifactRequest, enrollment.InstallArtifact]
	ListInstallArtifacts  *Op[ListIssuedRequest, InstallArtifacts]
	GetInstallArtifact    *Op[InstallArtifactRequest, InstallArtifactDetail]
	RevokeInstallArtifact *Op[InstallArtifactRequest, Done]
	CreatePreset          *Op[CreatePresetRequest, storage.EnrollmentPreset]
	ListPresets           *Op[ProjectRequest, Presets]
	GetPreset             *Op[PresetRequest, storage.EnrollmentPreset]
	UpdatePreset          *Op[UpdatePresetRequest, storage.EnrollmentPreset]
	DeletePreset          *Op[PresetRequest, Done]
	SeedPresets           *Op[SeedPresetsRequest, Presets]

	GetCA      *Op[ProjectRequest, storage.ProjectCA]
	InitCA     *Op[ProjectRequest, storage.ProjectCA]
	ListCerts  *Op[ListCertsRequest, IssuedCerts]
	RevokeCert *Op[RevokeCertRequest, Done]
	BuildCRL   *Op[ProjectRequest, CRL]

	ListAlerts         *Op[ListAlertsRequest, AlertsPage]
	GetAlert           *Op[AlertRequest, AlertView]
	AlertsSummary      *Op[ProjectRequest, AlertsSummary]
	AcknowledgeAlerts  *Op[AcknowledgeAlertsRequest, AcknowledgedAlerts]
	TakeAlerts         *Op[TakeAlertsRequest, TakenAlerts]
	ReleaseAlerts      *Op[ReleaseAlertsRequest, ReleasedAlerts]
	CommentAlert       *Op[CommentAlertRequest, AlertCommentView]
	DeleteAlertComment *Op[DeleteAlertCommentRequest, Done]
	ListAlertRules     *Op[ListAlertRulesRequest, AlertRulesPage]
	UpdateAlertRule    *Op[UpdateAlertRuleRequest, AlertRuleView]
	CreateAlertRule    *Op[CreateAlertRuleRequest, AlertRuleView]
	DeleteAlertRule    *Op[AlertRuleRequest, DeletedAlertRule]
	ListAlertMutes     *Op[ListAlertMutesRequest, AlertMutesPage]
	CreateAlertMute    *Op[CreateAlertMuteRequest, AlertMuteView]
	MoveAlertMuteEnd   *Op[MoveAlertMuteEndRequest, AlertMuteView]
	EndAlertMute       *Op[AlertMuteRequest, Done]
	PreviewAlertRule   *Op[PreviewAlertRuleRequest, alerts.Preview]

	ListAlertChannels          *Op[ListAlertChannelsRequest, AlertChannelsPage]
	CreateAlertChannel         *Op[CreateAlertChannelRequest, AlertChannelView]
	ListAlertChannelDeliveries *Op[ListAlertChannelDeliveriesRequest, AlertChannelDeliveriesPage]
	UpdateAlertChannel         *Op[UpdateAlertChannelRequest, AlertChannelView]
	DeleteAlertChannel         *Op[AlertChannelRequest, DeletedAlertChannel]
	TestAlertChannel           *Op[AlertChannelRequest, AlertChannelTest]
	RetryAlertDelivery         *Op[RetryAlertDeliveryRequest, RetriedAlertDelivery]

	ListServerChannels          *Op[ServerWide[ListAlertChannelsRequest], AlertChannelsPage]
	CreateServerChannel         *Op[ServerWide[CreateAlertChannelRequest], AlertChannelView]
	ListServerChannelDeliveries *Op[ServerWide[ListAlertChannelDeliveriesRequest], AlertChannelDeliveriesPage]
	UpdateServerChannel         *Op[ServerWide[UpdateAlertChannelRequest], AlertChannelView]
	DeleteServerChannel         *Op[ServerWide[AlertChannelRequest], DeletedAlertChannel]
	TestServerChannel           *Op[ServerWide[AlertChannelRequest], AlertChannelTest]
	PreviewHostMessage          *Op[PreviewHostMessageRequest, alerts.HostPreview]
	PreviewServerHostMessage    *Op[ServerWide[PreviewHostMessageRequest], alerts.HostPreview]
	RetryServerDelivery         *Op[ServerWide[RetryAlertDeliveryRequest], RetriedAlertDelivery]
	AnswerAccountEvents         *Op[AnswerAccountEventsRequest, AnsweredAccountEvents]

	ListScripts  *Op[ListScriptsRequest, ScriptsPage]
	ReadyScripts *Op[ReadyScriptsRequest, ReadyScripts]
	NewHostRuns  *Op[NewHostRunsRequest, NewHostRuns]
	GetScript    *Op[ScriptRequest, ScriptView]
	ScriptHosts  *Op[ScriptHostsRequest, ScriptHosts]
	CreateScript *Op[CreateScriptRequest, ScriptView]
	UpdateScript *Op[UpdateScriptRequest, ScriptView]
	DeleteScript *Op[ScriptRequest, DeletedScript]
	RunScript    *Op[RunScriptRequest, BulkTaskView]

	CheckPackages   *Op[CheckPackagesRequest, BulkTaskView]
	InstallPackages *Op[InstallPackagesRequest, BulkTaskView]

	AddSSHKeys    *Op[AddSSHKeysRequest, BulkTaskView]
	RemoveSSHKeys *Op[RemoveSSHKeysRequest, BulkTaskView]

	HoldFile        *Op[HoldFileRequest, HeldFile]
	SendFile        *Op[SendFileRequest, BulkTaskView]
	DeletePaths     *Op[RemovePathsRequest, BulkTaskView]
	TrashPaths      *Op[RemovePathsRequest, BulkTaskView]
	RestoreBulkTask *Op[RestoreBulkTaskRequest, BulkTaskView]

	ListInspections         *Op[ListInspectionsRequest, InspectionsPage]
	CreateInspection        *Op[CreateInspectionRequest, InspectionView]
	UpdateInspection        *Op[UpdateInspectionRequest, InspectionView]
	DeleteInspection        *Op[InspectionRequest, DeletedInspection]
	RunInspection           *Op[InspectionRequest, InspectionRunView]
	ListInspectionRuns      *Op[ListInspectionRunsRequest, InspectionRunsPage]
	GetInspectionRun        *Op[InspectionRunRequest, InspectionRunDetail]
	ListInspectionResults   *Op[InspectionResultsRequest, InspectionResultsPage]
	ExportInspectionResults *Op[InspectionResultsRequest, InspectionExport]

	ListSettings *Op[SettingsRequest, Settings]

	// ops_server_backup.go.
	GetServerBackup *Op[SettingsRequest, ServerBackup]

	GetBackupJob       *Op[BackupJobRequest, BackupJob]
	StartBackup        *Op[StartBackupRequest, BackupJob]
	DeleteBackup       *Op[BackupJobRequest, Done]
	LinkBackup         *Op[LinkBackupRequest, BackupLink]
	OpenBackupDownload *Op[BackupDownloadRequest, BackupDownload]
	// ops_restore.go.
	StartRestore      *Op[StartRestoreRequest, RestoreKey]
	GetRestore        *Op[RestoreRequest, backup.IncomingStatus]
	UploadRestorePart *Op[RestorePartRequest, backup.IncomingStatus]
	UnlockRestore     *Op[UnlockRestoreRequest, backup.IncomingStatus]
	ConfirmRestore    *Op[RestoreRequest, backup.IncomingStatus]
	CancelRestore     *Op[RestoreRequest, Done]
	// ops_server_storage.go.
	GetServerStorage *Op[SettingsRequest, ServerStorage]
	GetServerChecks  *Op[SettingsRequest, ServerChecks]
	// ops_new_version.go.
	GetNewVersion  *Op[SettingsRequest, NewVersion]
	HideNewVersion *Op[HideNewVersionRequest, Done]

	GetUsageStatistics *Op[SettingsRequest, usage.Statistics]
	SetUsageStatistics *Op[SetUsageStatisticsRequest, usage.Statistics]

	SetSetting   *Op[SetSettingRequest, Done]
	ResetSetting *Op[SetSettingRequest, Done]

	EnrollAgent     *Op[EnrollAgentRequest, Enrolled]
	AcceptAgentLink *Op[AcceptAgentLinkRequest, AgentLink]
	RenewAgentCert  *Op[RenewAgentCertRequest, RenewedCert]
	hostActs        func(HostAct)
}

// New registers every operation.
func New(d Deps) *Service {
	s := &Service{
		db: d.DB, links: d.Links, authz: authz.New(d.DB), hostActs: d.HostActs, limiter: d.Limiter, nameLimiter: d.NameLimiter,
		cancels: d.Cancels, uploads: d.Uploads, tunnels: d.Tunnels, desktops: d.Desktops, ssh: d.SSH, jobs: d.HostJobs, bulk: d.BulkTasks, market: d.Marketplace, included: d.Included,
		resumable: d.Resumable, logs: d.Logs, hooks: d.Hooks, channels: d.Channels,
		recordings: d.Recordings, certProject: d.CertProject, presignTTL: d.PresignTTL,
		bootstrapSecret: d.BootstrapSecret, loginThrottle: d.LoginThrottle, later: d.Later, passwordThrottle: d.PasswordThrottle, codes: d.Codes, setupLimiter: d.SetupLimiter, displayLimiter: d.DisplayLimiter, firstRefusal: d.FirstRefusal,
		secondFactorRequired: d.SecondFactorRequired, passkeys: d.Passkeys,
		refresh: d.Refresh, keepSignedIn: d.KeepSignedIn, accessRecheck: d.AccessRecheck, workAfter: workShownAfter, readWait: readShownAfter, serviceLook: serviceLookEvery,
		enrollment: d.Enrollment, pki: d.PKI, ownHost: d.OwnHost,
		settings: d.Settings, agentLinks: d.AgentLinks, backups: d.Backups, disks: d.Disks, checks: d.Checks, keyWithData: d.KeyWithData, usage: d.Usage, restores: d.Restores, now: time.Now, started: time.Now(),
		comparing: newPlaces(maxComparisons, "comparisons"), follows: d.BulkTasks != nil,
	}
	// Half of a line of hosts waits: one or two always do on a busy server.
	crowded := func() bool { return s.db.PoolStats().Waiting() >= maxConnectWork/2 }
	s.refreshing, s.collecting = newTurns(maxConnectWork, turnMost, crowded), newTurns(maxConnectWork, collectMost, crowded)
	s.accepting, s.recording = newTurns(maxConnectWork, turnMost, crowded), newTurns(maxConnectWork, turnMost, crowded)
	s.firstPluginTurns = newTurns(maxInstalling, turnMost, crowded)
	s.pluginTurns = newTurns(maxInstalling, turnMost, crowded)
	if s.bulk == nil {
		s.bulk = NewBulkTasks(d.DB, d.Links, d.Distributor)
	}
	s.upg, s.reporting.places, s.reading, s.acting = s.bulk.Upgrades, s.bulk.hosts.reporting.places, s.bulk.hosts.reading, s.bulk.hosts.acting
	s.chain = s.defaultChain()
	s.registerProjects()
	s.registerHosts()
	s.registerFiles()
	s.registerFileRPCs()
	s.registerFileStreams()
	s.registerDropPlace()
	s.registerDiskSpace()
	s.registerLogSearch()
	s.registerTransfers()
	s.registerExec()
	s.registerAgentRPCs()
	s.registerListeners()
	s.registerBulkTasks()
	s.registerHostLifecycle()
	s.registerHostEnd()
	s.registerHostSummary()
	s.registerHostWork()
	s.registerHostConflicts()
	s.registerControlProof()
	s.registerTopology()
	s.registerHostMetrics()
	s.registerDisplay()
	s.registerDisplays()
	s.registerUpgrades()

	s.registerHostAnnotations()
	s.registerInventory()

	s.registerPlugins()
	s.registerBulkPluginInstall()
	s.registerPluginUpgrades()
	s.registerPluginPublishers()
	s.registerMarketplace()
	s.registerSecurity()
	s.registerConfigAudit()
	s.registerAlerts()
	s.registerAlertMutes()
	s.registerAlertPeople()
	s.registerAlertChannels()
	s.registerServerChannels()
	s.registerInspections()
	s.registerScripts()
	s.registerNewHostRuns()
	s.registerPackageUpdates()
	s.registerSSHKeys()
	s.registerHeldFiles()
	s.registerSendFile()
	s.registerRemovePaths()
	s.registerBulkRestore()

	s.registerResumable()
	s.registerActivities()
	s.registerHostLogs()
	s.registerHostPreparation()

	s.registerProjectAdmin()
	s.registerProjectSecrets()
	s.registerUsers()
	s.registerRoles()
	s.registerSessions()
	s.registerServerBackups()
	s.registerRestore()
	s.registerTerminal()
	s.registerShared()
	s.registerKeptTerminals()
	s.registerDesktops()
	s.registerTunnels()
	s.registerSSH()
	s.registerRelay()
	s.registerDirect()
	s.registerJoinKeys()
	s.registerRecordings()

	s.registerAuth()
	s.registerSecondFactor()
	s.registerPasskeys()
	s.registerAccountTokens()
	s.registerCLICodes()
	s.registerAccountLinks()
	s.registerAccessDocuments()
	s.registerEnrollment()
	s.registerPKI()
	s.registerSettings()
	s.registerProtections()
	s.registerAgents()
	s.registerCertRenew()
	s.registerReadAgain()
	return s
}

// Specs lists every registered operation's declaration.
func (s *Service) Specs() []Spec { return append([]Spec(nil), s.specs...) }

// callAgent runs one RPC on agentID for c and classifies failures:
// offline → apierror.CodeOffline, transport error → apierror.CodeUpstream (Err set),
// agent-reported error → apierror.CodeUpstream, or apierror.CodeUnsupported when
// classifyUnsupported and the text says so.
func (s *Service) callAgent(ctx context.Context, c *Call, agentID string, req *v2pb.RpcRequest, classifyUnsupported bool) (*v2pb.RpcResponse, error) {
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	resp, err := core.CallAgentRPC(ctx, s.links, c.hostAs(), agentID, req)
	if err != nil {
		if refused := refusal(err); refused != nil {
			return nil, refused
		}
		if _, ok := errors.AsType[*core.ErrAgentNotConnected](err); ok {
			return nil, &Error{Kind: apierror.CodeOffline, Msg: fmt.Sprintf("agent %s not connected", agentID), Err: err}
		}
		return nil, &Error{Kind: apierror.CodeUpstream, Msg: "agent call: " + err.Error(), Err: err}
	}
	if resp.Error != "" {
		if classifyUnsupported && (strings.Contains(resp.Error, "not supported") || strings.Contains(resp.Error, "unsupported")) {
			return nil, Errorf(apierror.CodeUnsupported, "%s", resp.Error)
		}
		return nil, AgentError(resp.Error)
	}
	return resp, nil
}

// refusal is the error of an agent that could not become the user of the host
// that the caller's role names, or lacks the plugin, or nil. Nothing ran there.
func refusal(err error) *Error {
	if missing, ok := errors.AsType[*core.PluginMissingError](err); ok {
		if !missing.Coming {
			return AgentError(missing.Message)
		}
		return &Error{Kind: apierror.CodeHostPreparing, Msg: missing.Error(), Err: err}
	}
	if errors.Is(err, link.ErrLinkMoving) {
		return &Error{Kind: apierror.CodeUnavailable, Msg: "the server is restarting; try again in a moment", Err: err}
	}
	refused, ok := errors.AsType[*core.HostUserError](err)
	switch {
	case !ok:
		return nil
	case refused.Code == hostuser.CodeUnsupported:
		return &Error{Kind: apierror.CodeNeedsAgentUpgrade, Msg: refused.Error(), Err: err}
	}
	return &Error{Kind: apierror.CodeHostUser, Msg: refused.Error(), Err: err}
}

// needAgent returns the resolved host's agent id.
func needAgent(c *Call) (string, error) {
	if c.Host == nil || c.Host.AgentID == "" {
		return "", Errorf(apierror.CodeNotFound, "host has no registered agent")
	}
	return c.Host.AgentID, nil
}

// pageBounds are the default and maximum page sizes of a list for a
// bounded origin.
type pageBounds struct{ def, max int }

// page slices items by an offset cursor. Unbounded origins asking for
// no limit get everything.
func page[T any](items []T, cursor string, limit int, b pageBounds, bounded bool) ([]T, string, error) {
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return nil, "", Errorf(apierror.CodeInvalidArgument, "invalid cursor %q", cursor)
		}
		start = n
	}
	if limit <= 0 {
		if !bounded {
			limit = len(items)
		} else {
			limit = b.def
		}
	}
	if bounded && limit > b.max {
		limit = b.max
	}
	if start >= len(items) {
		return items[:0], "", nil
	}
	end := start + limit
	if end >= len(items) {
		return items[start:], "", nil
	}
	return items[start:end], strconv.Itoa(end), nil
}

// clipUTF8 cuts b to at most n bytes without splitting a rune.
func clipUTF8(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return trimPartialRune(b[:n])
}

// trimPartialRune drops an incomplete UTF-8 sequence at the end of b,
// as left by cutting text at a byte boundary. b is returned unchanged
// when it is valid or invalid elsewhere.
func trimPartialRune(b []byte) []byte {
	if utf8.Valid(b) {
		return b
	}
	for cut := 1; cut < utf8.UTFMax && cut <= len(b); cut++ {
		if utf8.Valid(b[:len(b)-cut]) && !utf8.FullRune(b[len(b)-cut:]) {
			return b[:len(b)-cut]
		}
	}
	return b
}

func strconvQuote(s string) string { return strconv.Quote(s) }
