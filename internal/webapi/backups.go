package webapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/storage"
)

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) {
	s.listBackupsFor(w, r, uintParam(r, "appId"))
}

func (s *Server) listBackupsFor(w http.ResponseWriter, r *http.Request, appID *uint) {
	page, per := pageParams(r)
	q := r.URL.Query()
	from, err := parseTimeParam(q.Get("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	to, err := parseTimeParam(q.Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, total, err := s.cfg.Backups.ListPage(storage.BackupFilter{
		AppID: appID,
		Kind:  strings.TrimSpace(q.Get("kind")),
		Q:     strings.TrimSpace(q.Get("q")),
		From:  from,
		To:    to,
		Page:  page,
		Per:   per,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取备份列表失败")
		return
	}
	items := make([]map[string]any, 0, len(rows))
	for i := range rows {
		items = append(items, backupJSON(&rows[i]))
	}
	writeJSON(w, http.StatusOK, listResponse(items, total, page, per))
}

func (s *Server) getBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份 ID 无效")
		return
	}
	b, err := s.cfg.Backups.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "备份不存在")
		return
	}
	writeJSON(w, http.StatusOK, backupJSON(b))
}

func (s *Server) backupBackendMatches(b *storage.Backup) bool {
	kind := s.cfg.Blobs.Info().Kind
	return b.StorageBackend == "" || b.StorageBackend == kind
}

func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份 ID 无效")
		return
	}
	existing, err := s.cfg.Backups.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "备份不存在")
		return
	}
	if !s.backupBackendMatches(existing) {
		writeError(w, http.StatusConflict, "该备份保存在 "+existing.StorageBackend+" 存储，当前存储配置已切换")
		return
	}
	b, err := s.cfg.Backups.Delete(id)
	if err != nil {
		writeError(w, statusFor(err), "删除备份失败")
		return
	}
	if err := s.removePayload(b.StoragePath); err != nil {
		slog.Warn("backup row deleted but payload remains", "id", b.ID, "path", b.StoragePath, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "备份 ID 无效")
		return
	}
	b, err := s.cfg.Backups.Get(id)
	if err != nil {
		writeError(w, statusFor(err), "备份不存在")
		return
	}
	s.serveBackupFile(w, r, b)
}

// adminUpload accepts POST /api/backups?appId=N with a multipart body. The app
// is a query parameter so the file part can be streamed without buffering.
func (s *Server) adminUpload(w http.ResponseWriter, r *http.Request) {
	appID := uintParam(r, "appId")
	if appID == nil {
		writeError(w, http.StatusBadRequest, "缺少 appId 查询参数")
		return
	}
	app, err := s.cfg.Apps.GetByID(*appID)
	if err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	s.ingestBackup(w, r, app)
}

// adminPresign issues a direct-upload URL for the admin UI.
func (s *Server) adminPresign(w http.ResponseWriter, r *http.Request) {
	appID := uintParam(r, "appId")
	if appID == nil {
		writeError(w, http.StatusBadRequest, "缺少 appId 查询参数")
		return
	}
	app, err := s.cfg.Apps.GetByID(*appID)
	if err != nil {
		writeError(w, statusFor(err), "应用不存在")
		return
	}
	s.presignBackup(w, r, app)
}

// adminComplete records a finished direct upload for the admin UI.
func (s *Server) adminComplete(w http.ResponseWriter, r *http.Request) {
	appID := uintParam(r, "appId")
	if appID == nil {
		writeError(w, http.StatusBadRequest, "缺少 appId 查询参数")
		return
	}
	s.completeBackup(w, r, appID)
}

// maxDirectUploadBytes caps a single presigned PUT. COS simple upload tops out
// at 5 GiB; larger objects would need multipart upload, which sigxoroperations does not
// broker.
const maxDirectUploadBytes = 5 << 30

// directUploadLimit applies the runtime limit and the provider's single-PUT
// ceiling, so presign never issues an upload that cannot succeed.
func (s *Server) directUploadLimit() int64 {
	return min(s.maxUploadBytes(), int64(maxDirectUploadBytes))
}

// presignBackup starts a direct upload: sigxoroperations picks the object key and signs
// a PUT URL, so the payload goes from the client to storage without passing
// through this process.
func (s *Server) presignBackup(w http.ResponseWriter, r *http.Request, app *storage.App) {
	direct, err := s.cfg.Blobs.Direct()
	if errors.Is(err, blob.ErrNotSupported) {
		writeError(w, http.StatusNotImplemented, "当前存储后端不支持直传，请使用 multipart 上传（应用侧 POST /api/v1/backups，后台侧 POST /api/backups?appId=N）")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "存储后端未就绪: "+err.Error())
		return
	}
	var req presignRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if req.Size <= 0 {
		writeError(w, http.StatusBadRequest, "size 必须是正整数（文件字节数）")
		return
	}
	if limit := s.directUploadLimit(); req.Size > limit {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("文件超过直传上限（%d 字节）", limit))
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = storage.KindFile
	}
	if !storage.ValidBackupKind(kind) {
		writeError(w, http.StatusBadRequest, "kind 必须是 mysql_dump/postgres_dump/sqlite/archive/file")
		return
	}
	sha, err := normalizeSHA256(req.SHA256)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := normalizeMetadataRaw(req.Metadata)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	key, err := direct.NewKey(app.ID)
	if err != nil {
		slog.Error("presign: new key", "app", app.Slug, "err", err)
		writeError(w, http.StatusInternalServerError, "生成存储路径失败")
		return
	}
	up, err := direct.PresignPut(r.Context(), key, blob.UploadTTL)
	if err != nil {
		slog.Error("presign: sign upload", "app", app.Slug, "err", err)
		writeError(w, http.StatusBadGateway, "生成上传地址失败")
		return
	}
	p := &storage.PendingUpload{
		AppID:          app.ID,
		ObjectKey:      key,
		StorageBackend: s.cfg.Blobs.Info().Kind,
		Kind:           kind,
		Filename:       sanitizeFilename(req.Filename),
		Size:           req.Size,
		SHA256:         sha,
		Source:         truncateRunes(strings.TrimSpace(req.Source), 255),
		Note:           truncateRunes(strings.TrimSpace(req.Note), 1024),
		Metadata:       meta,
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.cfg.Pending.Create(p); err != nil {
		slog.Error("presign: insert pending", "app", app.Slug, "err", err)
		writeError(w, http.StatusInternalServerError, "保存上传会话失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":              key,
		"method":           up.Method,
		"url":              up.URL,
		"headers":          up.Headers,
		"expiresAt":        up.ExpiresAt,
		"uploadTtlSeconds": int(blob.UploadTTL.Seconds()),
	})
}

// completeBackup verifies that the object exists and matches the declared size,
// then turns the pending session into a backup row. A HEAD request is the only
// network traffic, so the payload still never reaches sigxoroperations.
func (s *Server) completeBackup(w http.ResponseWriter, r *http.Request, appID *uint) {
	var req completeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	key := strings.TrimSpace(req.Key)
	if key == "" {
		writeError(w, http.StatusBadRequest, "缺少 key")
		return
	}
	p, err := s.cfg.Pending.GetByKey(key)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "上传会话不存在或已过期，请重新获取上传地址")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取上传会话失败")
		return
	}
	if appID != nil && p.AppID != *appID {
		writeError(w, http.StatusNotFound, "上传会话不存在或已过期，请重新获取上传地址")
		return
	}
	direct, err := s.cfg.Blobs.Direct()
	if errors.Is(err, blob.ErrNotSupported) {
		writeError(w, http.StatusConflict, "存储配置已切换到不支持直传的后端，请重新上传")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "存储后端未就绪: "+err.Error())
		return
	}
	info, err := direct.Stat(r.Context(), p.ObjectKey)
	if errors.Is(err, blob.ErrObjectNotFound) {
		writeError(w, http.StatusBadRequest, "对象不存在，请先完成上传")
		return
	}
	if err != nil {
		slog.Error("complete: stat object", "key", p.ObjectKey, "err", err)
		writeError(w, http.StatusBadGateway, "读取对象信息失败")
		return
	}
	if limit := s.directUploadLimit(); info.Size > limit {
		s.dropPending(p)
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("对象超过上传限制（%d 字节）", limit))
		return
	}
	if info.Size != p.Size {
		s.dropPending(p)
		writeError(w, http.StatusBadRequest, fmt.Sprintf("对象大小与声明不一致（声明 %d，实际 %d）", p.Size, info.Size))
		return
	}
	b := &storage.Backup{
		AppID:          p.AppID,
		Kind:           p.Kind,
		Filename:       p.Filename,
		Size:           info.Size,
		SHA256:         p.SHA256,
		StoragePath:    p.ObjectKey,
		StorageBackend: p.StorageBackend,
		Source:         p.Source,
		Note:           p.Note,
		Metadata:       p.Metadata,
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.cfg.Backups.CreateFromPending(b, p.ID); err != nil {
		slog.Error("complete: insert backup", "app", p.AppID, "key", p.ObjectKey, "err", err)
		writeError(w, http.StatusInternalServerError, "写入备份记录失败")
		return
	}
	writeJSON(w, http.StatusCreated, backupJSON(b))
}

// dropPending deletes a rejected object and its session. If the object cannot
// be removed the session stays, so the sweeper retries later.
func (s *Server) dropPending(p *storage.PendingUpload) {
	if err := s.removePayload(p.ObjectKey); err != nil {
		slog.Warn("complete: remove rejected object", "key", p.ObjectKey, "err", err)
		return
	}
	if err := s.cfg.Pending.Delete(p.ID); err != nil {
		slog.Warn("complete: delete pending row", "id", p.ID, "err", err)
	}
}

// ingestBackup streams one multipart upload to the blob store. Fields may
// appear in any order; the file part is never buffered in memory.
func (s *Server) ingestBackup(w http.ResponseWriter, r *http.Request, app *storage.App) {
	if s.cfg.Blobs.Info().DirectUpload {
		writeError(w, http.StatusConflict,
			"对象存储后端只接受直传：请调用 POST /api/v1/backups/presign 获取上传地址，上传完成后调用 POST /api/v1/backups/complete；multipart 上传会占用平台带宽")
		return
	}
	maxBytes := s.maxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "需要 multipart/form-data 请求体")
		return
	}

	fields := map[string]string{}
	var (
		info     blob.Info
		fileName string
		hasFile  bool
	)
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeError(w, http.StatusRequestEntityTooLarge, "上传超过大小限制")
				return
			}
			writeError(w, http.StatusBadRequest, "读取上传内容失败")
			return
		}
		if part.FormName() == "file" {
			if hasFile {
				part.Close()
				writeError(w, http.StatusBadRequest, "只能上传一个文件")
				return
			}
			fileName = sanitizeFilename(part.FileName())
			info, err = s.cfg.Blobs.Save(r.Context(), part, app.ID, maxBytes)
			part.Close()
			if err != nil {
				var maxErr *http.MaxBytesError
				if errors.Is(err, blob.ErrTooLarge) || errors.As(err, &maxErr) {
					writeError(w, http.StatusRequestEntityTooLarge, "上传超过大小限制")
					return
				}
				slog.Error("ingest: save payload", "app", app.Slug, "err", err)
				writeError(w, http.StatusInternalServerError, "保存备份文件失败")
				return
			}
			hasFile = true
			continue
		}
		buf, err := io.ReadAll(io.LimitReader(part, 16<<10+1))
		part.Close()
		if err != nil {
			writeError(w, http.StatusBadRequest, "读取表单字段失败")
			return
		}
		if len(buf) > 16<<10 {
			writeError(w, http.StatusBadRequest, "表单字段过大")
			return
		}
		fields[part.FormName()] = string(buf)
	}

	if !hasFile {
		writeError(w, http.StatusBadRequest, "缺少 file 文件字段")
		return
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = s.removePayload(info.RelPath)
		}
	}()

	kind := strings.TrimSpace(fields["kind"])
	if kind == "" {
		kind = storage.KindFile
	}
	if !storage.ValidBackupKind(kind) {
		writeError(w, http.StatusBadRequest, "kind 必须是 mysql_dump/postgres_dump/sqlite/archive/file")
		return
	}
	if fileName == "" {
		fileName = sanitizeFilename(fields["filename"])
	}
	meta, err := normalizeMetadata(fields["metadata"])
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	b := &storage.Backup{
		AppID:          app.ID,
		Kind:           kind,
		Filename:       fileName,
		Size:           info.Size,
		SHA256:         info.SHA256,
		StoragePath:    info.RelPath,
		StorageBackend: s.cfg.Blobs.Info().Kind,
		Source:         truncateRunes(strings.TrimSpace(fields["source"]), 255),
		Note:           truncateRunes(strings.TrimSpace(fields["note"]), 1024),
		Metadata:       meta,
		CreatedAt:      time.Now().UTC(),
	}
	if err := s.cfg.Backups.Create(b); err != nil {
		slog.Error("ingest: insert row", "app", app.Slug, "err", err)
		writeError(w, http.StatusInternalServerError, "写入备份记录失败")
		return
	}
	cleanup = false
	writeJSON(w, http.StatusCreated, backupJSON(b))
}

// serveBackupFile redirects to a short-lived COS URL when the backend supports
// presigning, otherwise streams the local file with Range support.
func (s *Server) serveBackupFile(w http.ResponseWriter, r *http.Request, b *storage.Backup) {
	if b.StorageBackend != "" && b.StorageBackend != s.cfg.Blobs.Info().Kind {
		writeError(w, http.StatusConflict, "该备份保存在 "+b.StorageBackend+" 存储，当前存储配置已切换")
		return
	}
	ttl := time.Duration(s.cfg.Blobs.Info().PresignTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if url, err := s.cfg.Blobs.PresignGet(r.Context(), b.StoragePath, b.Filename, ttl); err == nil {
		http.Redirect(w, r, url, http.StatusFound)
		return
	} else if !errors.Is(err, blob.ErrNotSupported) {
		slog.Error("backup: presign download", "id", b.ID, "err", err)
		writeError(w, http.StatusBadGateway, "生成下载地址失败")
		return
	}

	f, modTime, err := s.cfg.Blobs.Open(r.Context(), b.StoragePath)
	if err != nil {
		slog.Error("backup: open payload", "id", b.ID, "path", b.StoragePath, "err", err)
		writeError(w, http.StatusNotFound, "备份文件不存在")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", blobAttachment(b.Filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Backup-SHA256", b.SHA256)
	http.ServeContent(w, r, b.Filename, modTime, f)
}

// removePayload uses a background context so cleanup still runs if the client
// disconnected mid-request.
func (s *Server) removePayload(key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return s.cfg.Blobs.Remove(ctx, key)
}

func blobAttachment(filename string) string {
	if filename == "" {
		filename = "backup.bin"
	}
	v := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if v == "" {
		return `attachment; filename="backup.bin"`
	}
	return v
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name)
	name = strings.Trim(name, ". ")
	if name == "" || name == "/" {
		name = "backup.bin"
	}
	return truncateRunes(name, 180)
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// presignRequest carries everything known before the payload is uploaded.
type presignRequest struct {
	Filename string          `json:"filename"`
	Kind     string          `json:"kind"`
	Size     int64           `json:"size"`
	SHA256   string          `json:"sha256"`
	Source   string          `json:"source"`
	Note     string          `json:"note"`
	Metadata json.RawMessage `json:"metadata"`
}

type completeRequest struct {
	Key string `json:"key"`
}

// normalizeSHA256 accepts an optional lowercase or uppercase hex digest. Direct
// uploads cannot be hashed server-side without pulling the payload back, so this
// value is recorded as reported by the client.
func normalizeSHA256(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "", nil
	}
	if len(v) != 64 {
		return "", clientError("sha256 必须是 64 位十六进制")
	}
	if _, err := hex.DecodeString(v); err != nil {
		return "", clientError("sha256 必须是 64 位十六进制")
	}
	return v, nil
}

// normalizeMetadataRaw accepts either a JSON object or a JSON string containing
// an object, matching the multipart API's string form.
func normalizeMetadataRaw(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "{}", nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return "", clientError("metadata 必须是 JSON 对象")
		}
		return normalizeMetadata(s)
	}
	return normalizeMetadata(trimmed)
}

func normalizeMetadata(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}", nil
	}
	if len(raw) > 16<<10 {
		return "", clientError("metadata 不能超过 16KB")
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return "", clientError("metadata 必须是 JSON 对象")
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return "", clientError("metadata 序列化失败")
	}
	return string(b), nil
}
