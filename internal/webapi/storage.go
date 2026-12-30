package webapi

import (
	"bytes"
	"net/http"
	"time"

	"SigxorOperations/internal/blob"
	"SigxorOperations/internal/storagecfg"
)

func (s *Server) storageInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg.Blobs.Info())
}

// getStorageConfig returns the editable form values. SecretKey is blanked and
// SecretKeySet is provided instead, so the UI never receives the stored secret.
func (s *Server) getStorageConfig(w http.ResponseWriter, r *http.Request) {
	view := storagecfg.Read(s.cfg.Settings, s.cfg.DataDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"backend":  view.Backend,
		"localDir": view.LocalDir,
		"cos":      view.COS,
		"info":     s.cfg.Blobs.Info(),
		"error":    s.cfg.Blobs.Error(),
	})
}

// updateStorageConfig validates, persists and hot-reloads the backend. Changing
// the storage location is refused while backups exist because objects are not
// migrated automatically.
func (s *Server) updateStorageConfig(w http.ResponseWriter, r *http.Request) {
	var in storagecfg.Settings
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	in = storagecfg.MergeSecret(s.cfg.Settings.GetDefault(storagecfg.KeyCOSSecretKey, ""), in)
	in = storagecfg.Normalize(in, s.cfg.DataDir)
	if err := storagecfg.Validate(in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	next := storagecfg.Build(in, s.cfg.DataDir)
	// Build once up-front so an invalid local directory or COS setting is
	// rejected before anything is saved.
	if _, err := blob.New(next); err != nil {
		writeError(w, http.StatusBadRequest, "存储配置无效: "+err.Error())
		return
	}

	current := storagecfg.FromSettings(s.cfg.Settings, s.cfg.DataDir)
	if storagecfg.MaterialChange(current, next) {
		n, err := s.cfg.Backups.Count()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取备份数量失败")
			return
		}
		pending, err := s.cfg.Pending.Count()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取上传会话数量失败")
			return
		}
		if n > 0 || pending > 0 {
			writeError(w, http.StatusConflict, "已有备份或进行中的直传，暂不支持直接切换存储位置；请先迁移或清空备份，仅更换密钥/加密/存储类型不受影响")
			return
		}
	}

	if err := storagecfg.Save(s.cfg.Settings, in, s.cfg.DataDir); err != nil {
		writeError(w, http.StatusInternalServerError, "保存存储配置失败")
		return
	}
	if err := s.cfg.Blobs.Reload(next); err != nil {
		writeError(w, http.StatusInternalServerError, "应用存储配置失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"info": s.cfg.Blobs.Info(),
	})
}

// testStorage writes and removes a tiny object, verifying credentials, bucket
// policy and network reachability without leaving junk behind.
func (s *Server) testStorage(w http.ResponseWriter, r *http.Request) {
	payload := []byte("sigxoroperations storage test " + time.Now().UTC().Format(time.RFC3339))
	info, err := s.cfg.Blobs.Save(r.Context(), bytes.NewReader(payload), 0, 4096)
	if err != nil {
		writeError(w, http.StatusBadGateway, "写入存储失败: "+err.Error())
		return
	}
	if err := s.removePayload(info.RelPath); err != nil {
		writeError(w, http.StatusBadGateway, "写入成功但删除测试对象失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"backend": s.cfg.Blobs.Info().Kind,
		"key":     info.RelPath,
		"size":    info.Size,
		"sha256":  info.SHA256,
	})
}
