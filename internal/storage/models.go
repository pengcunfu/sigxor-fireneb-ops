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
