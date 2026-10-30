package storage

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// gormWriter routes GORM's log lines through the application's slog logger.
type gormWriter struct{ level slog.Level }

func (w gormWriter) Printf(format string, args ...any) {
	slog.Log(context.Background(), w.level, fmt.Sprintf(format, args...))
}

// Open opens (creating if needed) the SQLite database and runs AutoMigrate.
// WAL + busy_timeout keep the single-process writer from failing under
// concurrent HTTP requests and background workers.
func Open(path string) (*gorm.DB, error) {
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		// GORM otherwise stamps CreatedAt/UpdatedAt with local time. UTC keeps
		// stored strings lexicographically comparable across machines/timezones.
		NowFunc: func() time.Time { return time.Now().UTC() },
		Logger: logger.New(gormWriter{level: slog.LevelWarn}, logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
		}),
	})
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(
		&AdminUser{}, &App{}, &APIKey{}, &Backup{}, &PendingUpload{},
		&Probe{}, &ProbeResult{}, &Heartbeat{}, &Event{}, &Setting{},
		&Host{}, &AgentKey{}, &HostSnapshot{}, &HostProcess{}, &HostService{}, &MetricRule{},
		&License{}, &LicenseAudit{},
	); err != nil {
		return nil, err
	}
	return db, nil
}
