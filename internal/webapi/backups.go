package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"databak/internal/blob"
	"databak/internal/storage"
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

// ingestBackup streams one multipart upload to the blob store. Fields may
// appear in any order; the file part is never buffered in memory.
func (s *Server) ingestBackup(w http.ResponseWriter, r *http.Request, app *storage.App) {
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
