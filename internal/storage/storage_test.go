package storage

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return db
}

func TestResetAdminReplacesAccounts(t *testing.T) {
	db := testDB(t)
	users := NewAdminStore(db)
	if _, err := users.Create("old", "old-password", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := users.ResetAll("admin@fireneb.com", "password", "管理员"); err != nil {
		t.Fatalf("ResetAll: %v", err)
	}
	n, err := users.Count()
	if err != nil || n != 1 {
		t.Fatalf("count = %d, err = %v", n, err)
	}
	if _, err := users.Authenticate("admin@fireneb.com", "password"); err != nil {
		t.Fatalf("new account cannot login: %v", err)
	}
	if _, err := users.Authenticate("old", "old-password"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old account still exists: %v", err)
	}
	if _, err := users.ResetAll("x", "short", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short password err = %v", err)
	}
}

func TestAppsAndAPIKeys(t *testing.T) {
	db := testDB(t)
	apps := NewAppStore(db)
	keys := NewAPIKeyStore(db)

	app, err := apps.Create(&App{Slug: "demo", Name: "演示"})
	if err != nil {
		t.Fatalf("Create app: %v", err)
	}
	if _, err := apps.Create(&App{Slug: "demo", Name: "重复"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate slug err = %v", err)
	}
	if _, err := apps.Create(&App{Slug: "Bad Slug", Name: "x"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid slug err = %v", err)
	}

	plain, _, err := keys.Create(app.ID, "first")
	if err != nil {
		t.Fatalf("Create key: %v", err)
	}
	gotApp, _, err := keys.Authenticate(plain)
	if err != nil || gotApp.ID != app.ID {
		t.Fatalf("Authenticate = %+v, %v", gotApp, err)
	}
	if _, _, err := keys.Authenticate("sxo_deadbeef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad key err = %v", err)
	}

	listed, err := keys.List(app.ID)
	if err != nil || len(listed) != 1 || listed[0].KeyHash == plain {
		t.Fatalf("List = %+v, %v", listed, err)
	}
	if err := keys.Revoke(app.ID, listed[0].ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, _, err := keys.Authenticate(plain); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked key err = %v", err)
	}

	plain2, _, err := keys.Create(app.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apps.Update(app.ID, map[string]any{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := keys.Authenticate(plain2); !errors.Is(err, ErrInvalid) {
		t.Fatalf("disabled app key err = %v", err)
	}
}

func TestBackupsFilteringAndRetention(t *testing.T) {
	db := testDB(t)
	apps := NewAppStore(db)
	backups := NewBackupStore(db)
	app, _ := apps.Create(&App{Slug: "backup-app", Name: "备份"})
	other, _ := apps.Create(&App{Slug: "other", Name: "其他"})

	now := time.Now().UTC()
	for i := range 5 {
		b := &Backup{
			AppID:       app.ID,
			Kind:        KindMySQLDump,
			Filename:    "dump-" + itoa(i) + ".sql",
			Size:        int64(100 + i),
			SHA256:      "sum",
			StoragePath: filepath.ToSlash(filepath.Join("x", itoa(i))),
			CreatedAt:   now.AddDate(0, 0, -i),
		}
		if err := backups.Create(b); err != nil {
			t.Fatalf("Create backup: %v", err)
		}
	}
	otherB := &Backup{AppID: other.ID, Kind: KindArchive, Filename: "other.tar.gz", Size: 9, StoragePath: "y", CreatedAt: now}
	if err := backups.Create(otherB); err != nil {
		t.Fatal(err)
	}

	items, total, err := backups.ListPage(BackupFilter{AppID: &app.ID, Kind: KindMySQLDump, Page: 1, Per: 2})
	if err != nil || total != 5 || len(items) != 2 {
		t.Fatalf("ListPage total=%d len=%d err=%v", total, len(items), err)
	}
	if items[0].Filename != "dump-0.sql" {
		t.Fatalf("order = %s", items[0].Filename)
	}
	q, total, _ := backups.ListPage(BackupFilter{Q: "dump-3", Page: 1, Per: 10})
	if total != 1 || q[0].Filename != "dump-3.sql" {
		t.Fatalf("q filter total=%d", total)
	}

	cand, _ := backups.RetentionCandidates(app.ID, 2, 0, now)
	if len(cand) != 3 {
		t.Fatalf("count retention = %d, want 3", len(cand))
	}
	cand, _ = backups.RetentionCandidates(app.ID, 0, 2, now)
	if len(cand) != 2 {
		t.Fatalf("age retention = %d, want 2", len(cand))
	}
	rows, err := backups.DeleteByIDs([]uint{cand[0].ID})
	if err != nil || len(rows) != 1 {
		t.Fatalf("DeleteByIDs rows=%d err=%v", len(rows), err)
	}
	if n, _ := backups.CountForApp(app.ID); n != 4 {
		t.Fatalf("count after delete = %d", n)
	}
}

func TestProbeTransitionsEmitEventsOnce(t *testing.T) {
	db := testDB(t)
	apps := NewAppStore(db)
	probes := NewProbeStore(db)
	events := NewEventStore(db)
	app, _ := apps.Create(&App{Slug: "probe-app", Name: "探针"})
	p := &Probe{AppID: &app.ID, Name: "health", Kind: ProbeHTTP, Target: "http://example.com", FailureThreshold: 2, IntervalSec: 60}
	if err := probes.Create(p); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()

	out, transition, err := probes.RecordResult(p.ID, false, 0, 10, "boom", now)
	if err != nil || transition != "" || out.Status != StatusUnknown {
		t.Fatalf("failure 1: out=%+v transition=%q err=%v", out, transition, err)
	}
	out, transition, err = probes.RecordResult(p.ID, false, 0, 10, "boom", now.Add(time.Second))
	if err != nil || transition != EventProbeDown || out.Status != StatusDown {
		t.Fatalf("failure 2: out=%+v transition=%q err=%v", out, transition, err)
	}
	_, transition, _ = probes.RecordResult(p.ID, false, 0, 10, "boom", now.Add(2*time.Second))
	if transition != "" {
		t.Fatalf("repeat failure emitted %q", transition)
	}
	out, transition, err = probes.RecordResult(p.ID, true, 200, 5, "", now.Add(3*time.Second))
	if err != nil || transition != EventProbeUp || out.Status != StatusUp {
		t.Fatalf("recovery: out=%+v transition=%q err=%v", out, transition, err)
	}

	items, total, _ := events.ListPage(EventFilter{AppID: &app.ID, Page: 1, Per: 10})
	if total != 2 {
		t.Fatalf("events total = %d, want 2 (%+v)", total, items)
	}
	if results, total, _ := probes.Results(p.ID, nil, 1, 10); total != 4 || len(results) != 4 {
		t.Fatalf("results total = %d", total)
	}
}

func TestHeartbeatStaleAndRecovery(t *testing.T) {
	db := testDB(t)
	apps := NewAppStore(db)
	hbs := NewHeartbeatStore(db)
	events := NewEventStore(db)
	app, _ := apps.Create(&App{Slug: "hb-app", Name: "心跳", HeartbeatTimeoutSec: 60})
	now := time.Now().UTC()

	hb, transition, err := hbs.Report(app.ID, HeartbeatReport{Instance: "web-1", Status: HeartbeatOK}, now)
	if err != nil || transition != "" || hb.Status != HeartbeatOK {
		t.Fatalf("first heartbeat: %+v %q %v", hb, transition, err)
	}
	if stale, _ := hbs.ListStale(app.ID, now.Add(30*time.Second), time.Minute); len(stale) != 0 {
		t.Fatalf("premature stale: %+v", stale)
	}
	stale, _ := hbs.ListStale(app.ID, now.Add(90*time.Second), time.Minute)
	if len(stale) != 1 {
		t.Fatalf("stale = %d", len(stale))
	}
	changed, err := hbs.MarkStale(hb.ID, app.ID, hb.Instance, now.Add(90*time.Second))
	if err != nil || !changed {
		t.Fatalf("MarkStale = %v, %v", changed, err)
	}
	if changed, _ := hbs.MarkStale(hb.ID, app.ID, hb.Instance, now.Add(91*time.Second)); changed {
		t.Fatal("MarkStale should be idempotent")
	}
	_, transition, _ = hbs.Report(app.ID, HeartbeatReport{Instance: "web-1", Status: HeartbeatOK}, now.Add(2*time.Minute))
	if transition != EventHeartbeatRecover {
		t.Fatalf("recovery transition = %q", transition)
	}
	_, transition, _ = hbs.Report(app.ID, HeartbeatReport{Instance: "web-1", Status: HeartbeatError, Message: "x"}, now.Add(3*time.Minute))
	if transition != EventInstanceError {
		t.Fatalf("error transition = %q", transition)
	}
	if total, _ := events.CountUnacked(); total != 3 {
		t.Fatalf("events = %d, want 3", total)
	}
}

func TestSettingsDefaultsDoNotOverwrite(t *testing.T) {
	db := testDB(t)
	st := NewSettingStore(db)
	if err := st.EnsureDefaults(map[string]string{"site_name": "first", "webhook_url": ""}); err != nil {
		t.Fatal(err)
	}
	if err := st.Set("site_name", "edited"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureDefaults(map[string]string{"site_name": "first", "another": "x"}); err != nil {
		t.Fatal(err)
	}
	if got := st.GetDefault("site_name", ""); got != "edited" {
		t.Fatalf("site_name = %q", got)
	}
	if got := st.GetDefault("another", ""); got != "x" {
		t.Fatalf("another = %q", got)
	}
}

func TestPendingUploadLifecycle(t *testing.T) {
	db := testDB(t)
	pending := NewPendingUploadStore(db)
	now := time.Now().UTC()

	stale := &PendingUpload{AppID: 1, ObjectKey: "1/2026/10/old.bin", Kind: KindFile, Filename: "old.gz", Size: 3, CreatedAt: now.Add(-3 * time.Hour)}
	fresh := &PendingUpload{AppID: 1, ObjectKey: "1/2026/10/new.bin", Kind: KindMySQLDump, Filename: "new.sql.gz", Size: 4, SHA256: "abc", CreatedAt: now}
	for _, p := range []*PendingUpload{stale, fresh} {
		if err := pending.Create(p); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}
	if n, err := pending.Count(); err != nil || n != 2 {
		t.Fatalf("Count = %d, %v", n, err)
	}
	got, err := pending.GetByKey(fresh.ObjectKey)
	if err != nil || got.Kind != KindMySQLDump || got.SHA256 != "abc" {
		t.Fatalf("GetByKey = %+v, %v", got, err)
	}

	rows, err := pending.DeleteExpired(now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("DeleteExpired: %v", err)
	}
	if len(rows) != 1 || rows[0].ObjectKey != stale.ObjectKey {
		t.Fatalf("expired = %+v", rows)
	}
	if _, err := pending.GetByKey(stale.ObjectKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale still present: %v", err)
	}
	if n, _ := pending.Count(); n != 1 {
		t.Fatalf("Count after sweep = %d", n)
	}
	if err := pending.Delete(fresh.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if n, _ := pending.Count(); n != 0 {
		t.Fatalf("Count after delete = %d", n)
	}
}

func TestCreateFromPendingClearsSession(t *testing.T) {
	db := testDB(t)
	apps := NewAppStore(db)
	backups := NewBackupStore(db)
	pending := NewPendingUploadStore(db)
	app, err := apps.Create(&App{Slug: "direct", Name: "直传"})
	if err != nil {
		t.Fatal(err)
	}
	p := &PendingUpload{AppID: app.ID, ObjectKey: "1/2026/10/x.bin", Kind: KindArchive, Filename: "x.tar.gz", Size: 9}
	if err := pending.Create(p); err != nil {
		t.Fatal(err)
	}
	b := &Backup{AppID: app.ID, Kind: KindArchive, Filename: "x.tar.gz", Size: 9, StoragePath: p.ObjectKey}
	if err := backups.CreateFromPending(b, p.ID); err != nil {
		t.Fatalf("CreateFromPending: %v", err)
	}
	if _, err := pending.GetByKey(p.ObjectKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pending still present: %v", err)
	}
	got, err := backups.Get(b.ID)
	if err != nil || got.StoragePath != p.ObjectKey {
		t.Fatalf("backup = %+v, %v", got, err)
	}
}
