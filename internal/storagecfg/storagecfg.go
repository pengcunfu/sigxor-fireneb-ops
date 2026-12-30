// Package storagecfg maps the storage backend configuration between SQLite
// settings and the blob package. The admin UI is the source of truth; startup
// config only supplies the data directory used for local/ temp paths.
package storagecfg

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/storage"
)

// Setting keys. They are stored in the same settings table as other runtime
// configuration, but never exposed through the generic settings API because
// cos_secret_key is sensitive.
const (
	KeyBackend         = "storage_backend"
	KeyLocalDir        = "storage_local_dir"
	KeyCOSSecretID     = "cos_secret_id"
	KeyCOSSecretKey    = "cos_secret_key"
	KeyCOSBucket       = "cos_bucket"
	KeyCOSRegion       = "cos_region"
	KeyCOSEndpoint     = "cos_endpoint"
	KeyCOSPrefix       = "cos_prefix"
	KeyCOSSSE          = "cos_sse"
	KeyCOSStorageClass = "cos_storage_class"
	KeyCOSPresignTTL   = "cos_presign_ttl_seconds"
)

// Settings is the editable storage configuration. SecretKey is never returned
// by Read; SecretKeySet tells the UI whether a key is already stored.
type Settings struct {
	Backend  string `json:"backend"`
	LocalDir string `json:"localDir"`
	COS      COS    `json:"cos"`
}

type COS struct {
	SecretID          string `json:"secretId"`
	SecretKey         string `json:"secretKey"`
	SecretKeySet      bool   `json:"secretKeySet"`
	Bucket            string `json:"bucket"`
	Region            string `json:"region"`
	Endpoint          string `json:"endpoint"`
	Prefix            string `json:"prefix"`
	SSE               string `json:"sse"`
	StorageClass      string `json:"storageClass"`
	PresignTTLSeconds int    `json:"presignTtlSeconds"`
}

// Defaults seeds missing keys on startup.
func Defaults(dataDir string) map[string]string {
	return map[string]string{
		KeyBackend:         "local",
		KeyLocalDir:        filepath.Join(dataDir, "blobs"),
		KeyCOSSecretID:     "",
		KeyCOSSecretKey:    "",
		KeyCOSBucket:       "",
		KeyCOSRegion:       "ap-guangzhou",
		KeyCOSEndpoint:     "",
		KeyCOSPrefix:       "SigxorOperations/",
		KeyCOSSSE:          "",
		KeyCOSStorageClass: "",
		KeyCOSPresignTTL:   "300",
	}
}

// FromSettings builds the runtime blob configuration, including the stored
// secret. This is used at startup and when reloading after a settings save.
func FromSettings(s *storage.SettingStore, dataDir string) blob.Config {
	return Build(rawSettings(s, dataDir), dataDir)
}

// Read returns a UI-safe view: the secret key is blanked and SecretKeySet is
// populated instead.
func Read(s *storage.SettingStore, dataDir string) Settings {
	in := rawSettings(s, dataDir)
	hasSecret := in.COS.SecretKey != ""
	in.COS.SecretKey = ""
	in.COS.SecretKeySet = hasSecret
	return in
}

func rawSettings(s *storage.SettingStore, dataDir string) Settings {
	ttl, _ := strconv.Atoi(s.GetDefault(KeyCOSPresignTTL, "300"))
	return Settings{
		Backend:  strings.ToLower(strings.TrimSpace(s.GetDefault(KeyBackend, "local"))),
		LocalDir: strings.TrimSpace(s.GetDefault(KeyLocalDir, filepath.Join(dataDir, "blobs"))),
		COS: COS{
			SecretID:          strings.TrimSpace(s.GetDefault(KeyCOSSecretID, "")),
			SecretKey:         s.GetDefault(KeyCOSSecretKey, ""),
			Bucket:            strings.TrimSpace(s.GetDefault(KeyCOSBucket, "")),
			Region:            strings.TrimSpace(s.GetDefault(KeyCOSRegion, "ap-guangzhou")),
			Endpoint:          strings.TrimSpace(s.GetDefault(KeyCOSEndpoint, "")),
			Prefix:            strings.TrimSpace(s.GetDefault(KeyCOSPrefix, "SigxorOperations/")),
			SSE:               strings.ToUpper(strings.TrimSpace(s.GetDefault(KeyCOSSSE, ""))),
			StorageClass:      strings.ToUpper(strings.TrimSpace(s.GetDefault(KeyCOSStorageClass, ""))),
			PresignTTLSeconds: ttl,
		},
	}
}

// Build converts normalized settings into a blob.Config.
func Build(in Settings, dataDir string) blob.Config {
	in = Normalize(in, dataDir)
	return blob.Config{
		Backend:  in.Backend,
		LocalDir: in.LocalDir,
		TempDir:  filepath.Join(dataDir, "tmp"),
		COS: blob.COSConfig{
			SecretID:     in.COS.SecretID,
			SecretKey:    in.COS.SecretKey,
			Bucket:       in.COS.Bucket,
			Region:       in.COS.Region,
			Endpoint:     in.COS.Endpoint,
			Prefix:       in.COS.Prefix,
			SSE:          in.COS.SSE,
			StorageClass: in.COS.StorageClass,
			PresignTTL:   time.Duration(in.COS.PresignTTLSeconds) * time.Second,
		},
	}
}

// Normalize trims values and fills safe defaults.
func Normalize(in Settings, dataDir string) Settings {
	in.Backend = strings.ToLower(strings.TrimSpace(in.Backend))
	if in.Backend == "" {
		in.Backend = "local"
	}
	in.LocalDir = strings.TrimSpace(in.LocalDir)
	if in.LocalDir == "" {
		in.LocalDir = filepath.Join(dataDir, "blobs")
	}
	in.COS.SecretID = strings.TrimSpace(in.COS.SecretID)
	in.COS.SecretKey = strings.TrimSpace(in.COS.SecretKey)
	in.COS.Bucket = strings.TrimSpace(in.COS.Bucket)
	in.COS.Region = strings.TrimSpace(in.COS.Region)
	in.COS.Endpoint = strings.TrimSpace(in.COS.Endpoint)
	in.COS.Prefix = strings.TrimSpace(in.COS.Prefix)
	in.COS.SSE = strings.ToUpper(strings.TrimSpace(in.COS.SSE))
	in.COS.StorageClass = strings.ToUpper(strings.TrimSpace(in.COS.StorageClass))
	if in.COS.PresignTTLSeconds == 0 {
		in.COS.PresignTTLSeconds = 300
	}
	return in
}

// Validate checks values before they are persisted or applied.
func Validate(in Settings) error {
	in = Normalize(in, ".")
	switch in.Backend {
	case "local":
		return nil
	case "cos":
		if in.COS.Bucket == "" {
			return fmt.Errorf("COS 存储桶不能为空")
		}
		if in.COS.Region == "" {
			return fmt.Errorf("COS 地域不能为空")
		}
		if in.COS.SecretID == "" || in.COS.SecretKey == "" {
			return fmt.Errorf("COS SecretID / SecretKey 不能为空")
		}
		if in.COS.PresignTTLSeconds < 30 || in.COS.PresignTTLSeconds > 3600 {
			return fmt.Errorf("预签名有效期必须在 30..3600 秒之间")
		}
		if in.COS.SSE != "" && in.COS.SSE != "AES256" {
			return fmt.Errorf("服务端加密目前只支持 AES256 或留空")
		}
	default:
		return fmt.Errorf("存储后端只能是 local 或 cos")
	}
	return nil
}

// Save persists the settings. An empty SecretKey means "keep the stored one",
// so the UI can submit the form without re-typing a secret.
func Save(s *storage.SettingStore, in Settings, dataDir string) error {
	in = Normalize(in, dataDir)
	values := map[string]string{
		KeyBackend:         in.Backend,
		KeyLocalDir:        in.LocalDir,
		KeyCOSSecretID:     in.COS.SecretID,
		KeyCOSBucket:       in.COS.Bucket,
		KeyCOSRegion:       in.COS.Region,
		KeyCOSEndpoint:     in.COS.Endpoint,
		KeyCOSPrefix:       in.COS.Prefix,
		KeyCOSSSE:          in.COS.SSE,
		KeyCOSStorageClass: in.COS.StorageClass,
		KeyCOSPresignTTL:   strconv.Itoa(in.COS.PresignTTLSeconds),
	}
	if in.COS.SecretKey != "" {
		values[KeyCOSSecretKey] = in.COS.SecretKey
	}
	return s.SetMany(values)
}

// MergeSecret fills an omitted secret from the stored one. Call before
// Validate when handling a UI submission.
func MergeSecret(existing string, in Settings) Settings {
	if strings.TrimSpace(in.COS.SecretKey) == "" {
		in.COS.SecretKey = existing
	}
	return in
}

// MaterialChange reports whether the new configuration points at a different
// storage location. Such changes are blocked while backups exist, because the
// platform does not migrate objects automatically.
func MaterialChange(cur, next blob.Config) bool {
	if cur.Backend != next.Backend {
		return true
	}
	if next.Backend == "local" {
		return filepath.Clean(cur.LocalDir) != filepath.Clean(next.LocalDir)
	}
	prefix := func(p string) string {
		return strings.Trim(strings.TrimSpace(p), "/")
	}
	return cur.COS.Bucket != next.COS.Bucket ||
		cur.COS.Region != next.COS.Region ||
		cur.COS.Endpoint != next.COS.Endpoint ||
		prefix(cur.COS.Prefix) != prefix(next.COS.Prefix)
}
