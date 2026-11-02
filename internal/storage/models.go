package storage

import "time"

// Backup kinds accepted by the platform. The payload itself is always opaque.
const (
	KindMySQLDump    = "mysql_dump"
	KindPostgresDump = "postgres_dump"
	KindSQLite       = "sqlite"
	KindArchive      = "archive"
	KindFile         = "file"
)

// ValidBackupKind reports whether kind is one of the supported labels.
func ValidBackupKind(kind string) bool {
	switch kind {
	case KindMySQLDump, KindPostgresDump, KindSQLite, KindArchive, KindFile:
		return true
	}
	return false
}

// Probe kinds and states.
const (
	ProbeHTTP = "http"
	ProbeTCP  = "tcp"

	StatusUnknown = "unknown"
	StatusUp      = "up"
	StatusDown    = "down"

	// Heartbeat states. "stale" is set by the sweeper, never reported by clients.
	HeartbeatOK    = "ok"
	HeartbeatError = "error"
	HeartbeatStale = "stale"
)

// Event kinds.
const (
	EventProbeDown        = "probe_down"
	EventProbeUp          = "probe_up"
	EventHeartbeatStale   = "heartbeat_stale"
	EventHeartbeatRecover = "heartbeat_recovered"
	EventInstanceError    = "instance_error"
	EventBackupOverdue    = "backup_overdue"
	EventHostOffline      = "host_offline"
	EventHostOnline       = "host_online"
	EventMetricFiring     = "metric_firing"
	EventMetricResolved   = "metric_resolved"
)

// Host statuses, driven by agent reports and the offline sweeper.
const (
	HostOnline  = "online"
	HostOffline = "offline"
	HostUnknown = "unknown"
)

// Severities, ordered.
const (
	SeverityInfo     = "info"
	SeverityWarning  = "warning"
	SeverityCritical = "critical"
)

// SeverityRank maps a severity to a comparable number (info=1 ... critical=3).
func SeverityRank(s string) int {
	switch s {
	case SeverityInfo:
		return 1
	case SeverityWarning:
		return 2
	case SeverityCritical:
		return 3
	}
	return 0
}

// AdminUser is the single-role operator account.
type AdminUser struct {
	ID           uint   `gorm:"primaryKey"`
	Username     string `gorm:"uniqueIndex;size:64;not null"`
	PasswordHash string `gorm:"size:255;not null"`
	DisplayName  string `gorm:"size:128"`
	IsActive     bool   `gorm:"default:true"`
	LastLoginAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// App is one managed project. API keys, backups, probes and heartbeats belong
// to an app. Apps are archived (enabled=false), never hard-deleted.
type App struct {
	ID                  uint   `gorm:"primaryKey"`
	Slug                string `gorm:"uniqueIndex;size:64;not null"`
	Name                string `gorm:"size:128;not null"`
	Description         string `gorm:"type:text"`
	Server              string `gorm:"size:255"`
	Tags                string `gorm:"size:512"` // JSON []string
	Enabled             bool   `gorm:"default:true"`
	HeartbeatTimeoutSec int    `gorm:"default:180"`
	RetentionMaxCount   int    `gorm:"default:20"`
	RetentionMaxAgeDays int    `gorm:"default:30"`
	ExpectedBackupHours int    `gorm:"default:0"` // 0 disables overdue checks
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// APIKey authenticates one app. Only the SHA-256 hash is stored; the plaintext
// is returned once at creation.
type APIKey struct {
	ID         uint   `gorm:"primaryKey"`
	AppID      uint   `gorm:"index;not null"`
	Name       string `gorm:"size:128"`
	KeyHash    string `gorm:"uniqueIndex;size:64;not null"`
	Prefix     string `gorm:"size:16"`
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

// Backup is the metadata row for one uploaded payload. StoragePath is relative
// to the blob root and is generated server-side.
type Backup struct {
	ID             uint      `gorm:"primaryKey"`
	AppID          uint      `gorm:"index:idx_backups_app_created,priority:1;not null"`
	Kind           string    `gorm:"size:32;not null"`
	Filename       string    `gorm:"size:512;not null"`
	Size           int64     `gorm:"not null"`
	SHA256         string    `gorm:"size:64;index"`
	StoragePath    string    `gorm:"uniqueIndex;size:512;not null"`
	StorageBackend string    `gorm:"size:16"` // local | cos, set at upload time
	Source         string    `gorm:"size:255"`
	Note           string    `gorm:"size:1024"`
	Metadata       string    `gorm:"type:text"` // JSON object
	CreatedAt      time.Time `gorm:"index:idx_backups_app_created,priority:2"`
}

// PendingUpload records a direct-upload session. The client writes the object
// itself; this row keeps the metadata until the client reports completion. A
// sweeper removes rows and objects that are never completed.
type PendingUpload struct {
	ID             uint      `gorm:"primaryKey"`
	AppID          uint      `gorm:"index;not null"`
	ObjectKey      string    `gorm:"uniqueIndex;size:512;not null"`
	StorageBackend string    `gorm:"size:16"`
	Kind           string    `gorm:"size:32;not null"`
	Filename       string    `gorm:"size:512;not null"`
	Size           int64     `gorm:"not null"`
	SHA256         string    `gorm:"size:64"`
	Source         string    `gorm:"size:255"`
	Note           string    `gorm:"size:1024"`
	Metadata       string    `gorm:"type:text"`
	CreatedAt      time.Time `gorm:"index"`
}

// Probe is an active health check owned by an app.
type Probe struct {
	ID                  uint   `gorm:"primaryKey"`
	AppID               *uint  `gorm:"index"`
	Name                string `gorm:"size:128;not null"`
	Kind                string `gorm:"size:8;not null"` // http | tcp
	Target              string `gorm:"type:text;not null"`
	Method              string `gorm:"size:8;default:GET"`
	ExpectedStatus      int    `gorm:"default:0"` // 0 accepts 200..399
	TimeoutMs           int    `gorm:"default:5000"`
	IntervalSec         int    `gorm:"default:60"`
	FailureThreshold    int    `gorm:"default:3"`
	Enabled             bool   `gorm:"index:idx_probes_due,priority:1;default:true"`
	Status              string `gorm:"size:16;default:unknown"`
	ConsecutiveFailures int    `gorm:"default:0"`
	LastCheckedAt       *time.Time
	LastOKAt            *time.Time
	LastError           string `gorm:"size:512"`
	LastLatencyMs       int
	NextCheckAt         time.Time `gorm:"index:idx_probes_due,priority:2;not null"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ProbeResult is one observation. Rows are pruned periodically.
type ProbeResult struct {
	ID         uint `gorm:"primaryKey"`
	ProbeID    uint `gorm:"index:idx_results_probe_time,priority:1;not null"`
	OK         bool `gorm:"not null"`
	StatusCode int
	LatencyMs  int
	Error      string    `gorm:"size:512"`
	CheckedAt  time.Time `gorm:"index:idx_results_probe_time,priority:2;index:idx_results_checked"`
}

// Heartbeat is one running instance of an app reporting in.
type Heartbeat struct {
	ID            uint      `gorm:"primaryKey"`
	AppID         uint      `gorm:"uniqueIndex:uk_heartbeat_app_instance;not null"`
	Instance      string    `gorm:"uniqueIndex:uk_heartbeat_app_instance;size:128;not null"`
	Name          string    `gorm:"size:128"`
	Hostname      string    `gorm:"size:255"`
	Version       string    `gorm:"size:64"`
	Status        string    `gorm:"size:16;default:ok"`
	Message       string    `gorm:"size:1024"`
	Metadata      string    `gorm:"type:text"`
	StaleAfterSec int       `gorm:"default:0"` // per-instance override; 0 uses the app timeout
	LastSeen      time.Time `gorm:"index;not null"`
	FirstSeenAt   time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Event is an incident or state-change record shown in the UI and fed to the
// optional webhook.
type Event struct {
	ID             uint  `gorm:"primaryKey"`
	AppID          *uint `gorm:"index"`
	HostID         *uint `gorm:"index"`
	ProbeID        *uint
	BackupID       *uint
	Kind           string `gorm:"size:48;index;not null"`
	Severity       string `gorm:"size:16;index;not null"`
	Title          string `gorm:"size:255;not null"`
	Message        string `gorm:"type:text"`
	Acknowledged   bool   `gorm:"default:false"`
	NotifiedAt     *time.Time
	NotifyAttempts int       `gorm:"default:0"`
	CreatedAt      time.Time `gorm:"index"`
}

// Setting is the runtime key/value store edited from the admin UI.
type Setting struct {
	Key       string `gorm:"primaryKey;size:64"`
	Value     string `gorm:"size:4096"`
	UpdatedAt time.Time
}

// MetricRule is a threshold alert over agent-reported metrics. The rule fires
// after DurationTicks consecutive breaches and resolves when the metric comes
// back; the state machine lives in internal/metricalert.
type MetricRule struct {
	ID              uint   `gorm:"primaryKey"`
	Name            string `gorm:"size:128;not null"`
	HostID          *uint  `gorm:"index"` // nil = all hosts
	Metric          string `gorm:"size:32;not null"`
	Target          string `gorm:"size:255"`        // e.g. mount point for disk_used_percent
	Operator        string `gorm:"size:2;not null"` // gt | ge | lt | le
	Threshold       float64
	DurationTicks   int    `gorm:"default:1"`
	Severity        string `gorm:"size:16;default:warning"`
	CooldownSec     int    `gorm:"default:900"`
	NotifyOnResolve bool   `gorm:"default:true"`
	Enabled         bool   `gorm:"default:true"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// License is one software license keyed by the client's machine code. The
// license key is derived from the machine code at issuance (bcrypt prefix).
type License struct {
	ID             uint   `gorm:"primaryKey"`
	MachineCode    string `gorm:"uniqueIndex;size:128;not null"`
	LicenseKey     string `gorm:"size:64;not null"`
	Name           string `gorm:"size:128"` // operator memo
	ValidUntil     time.Time
	IsActive       bool  `gorm:"default:true"`
	AppID          *uint `gorm:"index"` // optional app binding for verify
	LastVerifiedAt *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// LicenseAudit records operator actions on licenses.
type LicenseAudit struct {
	ID          uint      `gorm:"primaryKey"`
	Username    string    `gorm:"size:64;index"`
	Action      string    `gorm:"size:32"`
	MachineCode string    `gorm:"size:128"`
	Detail      string    `gorm:"size:512"`
	CreatedAt   time.Time `gorm:"index"`
}

// Host is one monitored server. Agents report against it; snapshots, process
// samples and service states hang off the host. Hosts are archived
// (enabled=false), never hard-deleted.
type Host struct {
	ID              uint   `gorm:"primaryKey"`
	MachineID       string `gorm:"uniqueIndex;size:64;not null"`
	Hostname        string `gorm:"size:255;not null"`
	Name            string `gorm:"size:128"`
	OS              string `gorm:"size:32"`
	OSVersion       string `gorm:"size:128"`
	Arch            string `gorm:"size:32"`
	AgentVersion    string `gorm:"size:64"`
	PublicIP        string `gorm:"size:64"`
	CPUCores        int
	MemTotal        int64
	Tags            string `gorm:"size:512"` // JSON []string
	Enabled         bool   `gorm:"default:true"`
	Status          string `gorm:"size:16;default:unknown;index"`
	OfflineAfterSec int    `gorm:"default:120"`
	LastReportAt    *time.Time
	FirstSeenAt     time.Time
	Note            string `gorm:"size:1024"`
	// SSH connection info recorded when the host is created. Password and
	// private key are stored AES-GCM sealed (see webapi secrets); the API
	// never returns them in plaintext.
	SSHHost       string `gorm:"size:255"`
	SSHPort       int    `gorm:"default:22"`
	SSHUser       string `gorm:"size:128"`
	SSHPassword   string `gorm:"size:1024"`
	SSHPrivateKey string `gorm:"size:8192"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// AgentKey authenticates one host's agent. Only the SHA-256 hash is stored;
// the plaintext is returned once at creation. Distinct from APIKey so an agent
// key can never be used against the backup API.
type AgentKey struct {
	ID         uint   `gorm:"primaryKey"`
	HostID     uint   `gorm:"index;not null"`
	KeyHash    string `gorm:"uniqueIndex;size:64;not null"`
	Prefix     string `gorm:"size:16"`
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

// HostSnapshot is one metric sample for a host. Multi-instance details
// (per-mount disk usage, per-nic rates) are kept as JSON text columns so a
// single partition or nic can still be charted afterwards.
type HostSnapshot struct {
	ID          uint      `gorm:"primaryKey"`
	HostID      uint      `gorm:"index:idx_snap_host_time,priority:1;not null"`
	Ts          time.Time `gorm:"index:idx_snap_host_time,priority:2;not null"`
	CPUUsage    float64
	CPUCores    int
	Load1       float64
	Load5       float64
	Load15      float64
	MemTotal    int64
	MemUsed     int64
	MemAvail    int64
	MemUsagePct float64
	SwapTotal   int64
	SwapUsed    int64
	Disks       string `gorm:"type:text"` // JSON []agentproto.DiskUsage
	DiskIO      string `gorm:"type:text"` // JSON []agentproto.DiskIORate
	Nics        string `gorm:"type:text"` // JSON []agentproto.NetRate
	NetRxBps    int64
	NetTxBps    int64
	UptimeSec   int64
}

// HostProcess is one row of a host's top-N process sample. Rows are pruned
// periodically with a shorter retention than snapshots.
type HostProcess struct {
	ID         uint      `gorm:"primaryKey"`
	HostID     uint      `gorm:"index:idx_hproc_host_time,priority:1;not null"`
	Ts         time.Time `gorm:"index:idx_hproc_host_time,priority:2;not null"`
	PID        int32
	Name       string `gorm:"size:255;index"`
	User       string `gorm:"size:128"`
	CPUPercent float64
	MemPercent float64
	MemRSS     int64
	State      string `gorm:"size:32"`
	Cmdline    string `gorm:"size:256"`
}

// HostService is one row of a host's OS-service sample. Same retention as
// HostProcess.
type HostService struct {
	ID          uint      `gorm:"primaryKey"`
	HostID      uint      `gorm:"index:idx_hsvc_host_time,priority:1;not null"`
	Ts          time.Time `gorm:"index:idx_hsvc_host_time,priority:2;not null"`
	Name        string    `gorm:"size:255;index"`
	Description string    `gorm:"size:512"`
	ActiveState string    `gorm:"size:32"`
	IsActive    bool
	Enabled     bool
	MainPID     int32
	ExitCode    int32
}
