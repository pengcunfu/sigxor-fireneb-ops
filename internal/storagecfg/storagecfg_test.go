package storagecfg

import (
	"path/filepath"
	"testing"

	"SigxorOperations/internal/storage"
)

func testSettings(t *testing.T) *storage.SettingStore {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	return storage.NewSettingStore(db)
}

func TestDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := testSettings(t)
	if err := st.SetMany(Defaults(dir)); err != nil {
		t.Fatal(err)
	}
	got := Read(st, dir)
	if got.Backend != "local" || got.LocalDir != filepath.Join(dir, "blobs") {
		t.Fatalf("read = %+v", got)
	}
	if got.COS.Region != "ap-guangzhou" || got.COS.Prefix != "SigxorOperations/" || got.COS.PresignTTLSeconds != 300 {
		t.Fatalf("cos defaults = %+v", got.COS)
	}

	in := Settings{
		Backend: "cos",
		COS: COS{
			SecretID:          "AKIDtest",
			SecretKey:         "secret",
			Bucket:            "sigxoroperations-1250000000",
			Region:            "ap-guangzhou",
			Prefix:            "backup/",
			SSE:               "AES256",
			StorageClass:      "STANDARD_IA",
			PresignTTLSeconds: 600,
		},
	}
	if err := Save(st, in, dir); err != nil {
		t.Fatalf("Save: %v", err)
	}
	read := Read(st, dir)
	if read.Backend != "cos" || read.COS.SecretKey != "" || !read.COS.SecretKeySet {
		t.Fatalf("masked read = %+v", read)
	}
	cfg := FromSettings(st, dir)
	if cfg.Backend != "cos" || cfg.COS.SecretKey != "secret" || cfg.COS.SSE != "AES256" {
		t.Fatalf("runtime config = %+v", cfg)
	}
	if cfg.COS.PresignTTL.Seconds() != 600 {
		t.Fatalf("ttl = %v", cfg.COS.PresignTTL)
	}
}

func TestMergeSecretKeepsStoredValue(t *testing.T) {
	in := Settings{Backend: "cos", COS: COS{SecretID: "ak", Bucket: "b", Region: "r", PresignTTLSeconds: 300}}
	merged := MergeSecret("stored-secret", in)
	if merged.COS.SecretKey != "stored-secret" {
		t.Fatalf("merged = %+v", merged.COS)
	}
	in.COS.SecretKey = "new-secret"
	if MergeSecret("stored-secret", in).COS.SecretKey != "new-secret" {
		t.Fatal("explicit secret must win")
	}
}

func TestValidate(t *testing.T) {
	ok := Settings{Backend: "local"}
	if err := Validate(ok); err != nil {
		t.Fatalf("local validate: %v", err)
	}
	cos := Settings{Backend: "cos", COS: COS{SecretID: "ak", SecretKey: "sk", Bucket: "b-125", Region: "ap-guangzhou", PresignTTLSeconds: 300}}
	if err := Validate(cos); err != nil {
		t.Fatalf("cos validate: %v", err)
	}
	cases := []Settings{
		{Backend: "s3"},
		{Backend: "cos", COS: COS{SecretID: "ak", SecretKey: "sk", Region: "ap-guangzhou", PresignTTLSeconds: 300}},
		{Backend: "cos", COS: COS{SecretID: "ak", SecretKey: "sk", Bucket: "b", Region: "ap-guangzhou", PresignTTLSeconds: 10}},
		{Backend: "cos", COS: COS{SecretID: "ak", SecretKey: "sk", Bucket: "b", Region: "ap-guangzhou", SSE: "KMS", PresignTTLSeconds: 300}},
	}
	for i, in := range cases {
		if err := Validate(in); err == nil {
			t.Fatalf("case %d should be invalid", i)
		}
	}
}

func TestMaterialChange(t *testing.T) {
	dir := t.TempDir()
	local := Build(Settings{Backend: "local", LocalDir: filepath.Join(dir, "blobs")}, dir)
	same := Build(Settings{Backend: "local", LocalDir: filepath.Join(dir, "blobs")}, dir)
	if MaterialChange(local, same) {
		t.Fatal("same config must not be material")
	}
	other := Build(Settings{Backend: "local", LocalDir: filepath.Join(dir, "other")}, dir)
	if !MaterialChange(local, other) {
		t.Fatal("local dir change must be material")
	}

	cos := Build(Settings{Backend: "cos", COS: COS{Bucket: "b", Region: "r", Prefix: "p/", SecretID: "a", SecretKey: "s", PresignTTLSeconds: 300}}, dir)
	secretOnly := cos
	secretOnly.COS.SecretKey = "rotated"
	if MaterialChange(cos, secretOnly) {
		t.Fatal("secret rotation must not be material")
	}
	bucketOnly := cos
	bucketOnly.COS.Bucket = "other"
	if !MaterialChange(cos, bucketOnly) {
		t.Fatal("bucket change must be material")
	}
	if !MaterialChange(local, cos) {
		t.Fatal("backend change must be material")
	}
}
