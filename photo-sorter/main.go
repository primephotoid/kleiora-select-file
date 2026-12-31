package main

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed ui.html
var uiHTML []byte

//go:embed icon.ico
var iconICO []byte

//go:embed icon.png
var iconPNG []byte

//go:embed kleiora-mark.png
var kleioraMarkPNG []byte

//go:embed vendor
var vendorFS embed.FS

func main() {
	showNativeSplash()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("gagal membuka port lokal: %v", err)
	}

	appURL := "http://" + ln.Addr().String()

	var (
		shutdownMu    sync.Mutex
		shutdownTimer *time.Timer
		srv           *http.Server
	)

	cancelShutdown := func() {
		shutdownMu.Lock()
		defer shutdownMu.Unlock()
		if shutdownTimer != nil {
			shutdownTimer.Stop()
			shutdownTimer = nil
		}
	}

	scheduleShutdown := func(delay time.Duration) {
		shutdownMu.Lock()
		defer shutdownMu.Unlock()
		if shutdownTimer != nil {
			shutdownTimer.Stop()
		}
		shutdownTimer = time.AfterFunc(delay, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		})
	}

	mux := http.NewServeMux()
	albumStore := NewAlbumStore()
	layoutStore := NewLayoutStore()
	watermarkStore := NewWatermarkStore()
	frameStore := NewFrameStore()
	initFrameCfg := loadFrameConfig()
	if initFrameCfg.PortraitPath != "" {
		_, _ = frameStore.LoadFrameFromPath("portrait", initFrameCfg.PortraitPath)
	}
	if initFrameCfg.LandscapePath != "" {
		_, _ = frameStore.LoadFrameFromPath("landscape", initFrameCfg.LandscapePath)
	}

	// Serve embedded offline MediaPipe assets at /vendor/
	if sub, err := fs.Sub(vendorFS, "vendor"); err == nil {
		fileServer := http.FileServer(http.FS(sub))
		mux.Handle("/vendor/", http.StripPrefix("/vendor/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".mjs") || strings.HasSuffix(r.URL.Path, ".js") {
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			} else if strings.HasSuffix(r.URL.Path, ".wasm") {
				w.Header().Set("Content-Type", "application/wasm")
			}
			fileServer.ServeHTTP(w, r)
		})))
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		cancelShutdown()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(uiHTML)
	})

	mux.HandleFunc("/api/app-ready", func(w http.ResponseWriter, r *http.Request) {
		closeNativeSplash()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/x-icon")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(iconICO)
	})

	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(iconPNG)
	})

	mux.HandleFunc("/kleiora-mark.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(kleioraMarkPNG)
	})

	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		cancelShutdown()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/close", func(w http.ResponseWriter, r *http.Request) {
		// Grace period so F5 refresh doesn't kill the app
		scheduleShutdown(1800 * time.Millisecond)
		writeJSON(w, http.StatusOK, map[string]bool{"closing": true})
	})

	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, loadAppSettings())
			return
		}
		if r.Method == http.MethodPost {
			var s AppSettings
			if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
				writeError(w, http.StatusBadRequest, "invalid settings")
				return
			}
			saveAppSettings(s)
			writeJSON(w, http.StatusOK, s)
			return
		}
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	mux.HandleFunc("/api/parse", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "format input tidak valid")
			return
		}
		writeJSON(w, http.StatusOK, ParseSelectionText(body.Text))
	})

	mux.HandleFunc("/api/browse-folder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			InitialDir  string `json:"initial_dir"`
			Description string `json:"description"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)

		selected, err := pickFolderWindows(body.InitialDir, body.Description)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"path": selected})
	})

	mux.HandleFunc("/api/preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req PreviewRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "request tidak valid")
			return
		}
		resp, err := ScanAndMatch(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})

	mux.HandleFunc("/api/sort", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req SortRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "request tidak valid")
			return
		}
		if len(req.RequestedFiles) == 0 {
			writeError(w, http.StatusBadRequest, "daftar file yang dipilih masih kosong")
			return
		}
		resp, err := ExecuteSort(req)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resp)
	})

	mux.HandleFunc("/api/sort-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req SortRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		if len(req.RequestedFiles) == 0 {
			writeError(w, http.StatusBadRequest, "file list is empty")
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEvent := func(ev SortProgressEvent) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		_, err := ExecuteSortWithProgress(r.Context(), req, sendEvent)
		if err != nil {
			sendEvent(SortProgressEvent{Type: "error", Error: err.Error()})
		}
	})

	mux.HandleFunc("/api/open-folder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Path) == "" {
			writeError(w, http.StatusBadRequest, "path folder tidak valid")
			return
		}
		clean := filepath.Clean(body.Path)
		fi, err := os.Stat(clean)
		if err != nil || !fi.IsDir() {
			writeError(w, http.StatusBadRequest, "folder tidak ditemukan")
			return
		}
		cmd := exec.Command("explorer.exe", clean)
		_ = cmd.Start()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	// ==================== ALBUM SELECT API ====================
	mux.HandleFunc("/api/album/reset", func(w http.ResponseWriter, r *http.Request) {
		albumStore.Reset()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/album/scan-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req AlbumScanRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev AlbumScanEvent) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		if err := albumStore.ScanAlbumWithProgress(r.Context(), req, sendEv); err != nil {
			if r.Context().Err() == nil {
				sendEv(AlbumScanEvent{Type: "error", Error: err.Error()})
			}
		}
	})

	mux.HandleFunc("/api/album/thumb", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		rec, ok := albumStore.Get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(rec.ThumbJPEG)
	})

	mux.HandleFunc("/api/album/preview", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		data, err := albumStore.GetFullPreviewJPEG(id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})

	mux.HandleFunc("/api/album/export-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req AlbumExportRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev interface{}) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		resp, err := albumStore.ExecuteAlbumExportWithProgress(r.Context(), req, func(ev SortProgressEvent) {
			sendEv(ev)
		})
		if err != nil {
			if r.Context().Err() == nil {
				sendEv(map[string]interface{}{"type": "error", "error": err.Error()})
			}
			return
		}
		sendEv(map[string]interface{}{"type": "done", "percent": 100, "album_result": resp})
	})

	// ==================== ALBUM LAYOUT API ====================
	mux.HandleFunc("/api/layout/pick-paths", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Multi bool   `json:"multi"`
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		paths, err := pickPhotoFilesWindows(body.Title, body.Multi)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"paths": paths})
	})

	mux.HandleFunc("/api/layout/add-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Paths []string `json:"paths"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid paths payload")
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendObj := func(obj interface{}) {
			b, err := json.Marshal(obj)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		all, added := layoutStore.AddFilesWithProgress(r.Context(), body.Paths, func(ev LayoutExportEvent) {
			sendObj(ev)
		})
		if r.Context().Err() == nil {
			sendObj(map[string]interface{}{
				"type":   "done",
				"photos": all,
				"added":  added,
			})
		}
	})

	mux.HandleFunc("/api/layout/pick-files", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Multi bool   `json:"multi"`
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		paths, err := pickPhotoFilesWindows(body.Title, body.Multi)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(paths) == 0 {
			writeJSON(w, http.StatusOK, map[string]interface{}{"photos": layoutStore.ListAll(), "added": []LayoutPhotoItem{}})
			return
		}
		all, added := layoutStore.AddFiles(paths)
		writeJSON(w, http.StatusOK, map[string]interface{}{"photos": all, "added": added})
	})

	mux.HandleFunc("/api/layout/clear-photos", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			KeepIDs []string `json:"keep_ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.KeepIDs) > 0 {
			layoutStore.ClearUnused(body.KeepIDs)
		} else {
			layoutStore.Reset()
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/layout/load-folder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			SourceDir         string `json:"source_dir"`
			IncludeSubfolders bool   `json:"include_subfolders"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		items, err := layoutStore.LoadFromFolder(body.SourceDir, body.IncludeSubfolders)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"photos": items})
	})

	mux.HandleFunc("/api/layout/import-album", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		items := layoutStore.ImportFromAlbumStore(albumStore, body.IDs)
		writeJSON(w, http.StatusOK, map[string]interface{}{"photos": items})
	})

	mux.HandleFunc("/api/layout/thumb", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		rec, ok := layoutStore.Get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(rec.ThumbJPEG)
	})

	mux.HandleFunc("/api/layout/preview", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		data, ok := layoutStore.GetPreviewJPEG(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})

	mux.HandleFunc("/api/layout/templates", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, map[string]interface{}{"templates": loadLayoutTemplates()})
			return
		}
		if r.Method == http.MethodPost {
			var body struct {
				Templates []LayoutTemplate `json:"templates"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeError(w, http.StatusBadRequest, "invalid templates")
				return
			}
			if err := saveLayoutTemplates(body.Templates); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	mux.HandleFunc("/api/layout/export-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req LayoutExportRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev LayoutExportEvent) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		if _, err := layoutStore.ExportPagesWithProgress(r.Context(), req, sendEv); err != nil {
			if r.Context().Err() == nil {
				sendEv(LayoutExportEvent{Type: "error", Error: err.Error()})
			}
		}
	})

	mux.HandleFunc("/api/layout/save-project", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Project LayoutProject `json:"project"`
			Title   string        `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid layout project payload")
			return
		}
		savePath, err := pickSaveProjectWindows(body.Title, "Kleiora-AlbumLayout.klayout")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if savePath == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"cancelled": true})
			return
		}
		proj := layoutStore.ExportProject(body.Project)
		b, err := json.MarshalIndent(proj, "", "  ")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encode layout project")
			return
		}
		if err := os.WriteFile(savePath, b, 0o644); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"path": savePath, "name": filepath.Base(savePath)})
	})

	mux.HandleFunc("/api/layout/pick-project", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		openPath, err := pickOpenLayoutProjectWindows(body.Title)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if openPath == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"cancelled": true})
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"path": openPath, "name": filepath.Base(openPath)})
	})

	mux.HandleFunc("/api/layout/load-project-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Path) == "" {
			writeError(w, http.StatusBadRequest, "invalid project path")
			return
		}
		raw, err := os.ReadFile(body.Path)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read layout project file")
			return
		}
		var proj LayoutProject
		if err := json.Unmarshal(raw, &proj); err != nil {
			writeError(w, http.StatusBadRequest, "invalid layout project file format")
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendObj := func(obj interface{}) {
			b, err := json.Marshal(obj)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		photos := layoutStore.ImportProjectWithProgress(r.Context(), proj, func(ev LayoutExportEvent) {
			sendObj(ev)
		})
		if r.Context().Err() == nil {
			sendObj(map[string]interface{}{
				"type":    "done",
				"path":    body.Path,
				"name":    filepath.Base(body.Path),
				"project": proj,
				"photos":  photos,
			})
		}
	})

	mux.HandleFunc("/api/layout/load-project", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		openPath, err := pickOpenLayoutProjectWindows(body.Title)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if openPath == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"cancelled": true})
			return
		}
		raw, err := os.ReadFile(openPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read layout project file")
			return
		}
		var proj LayoutProject
		if err := json.Unmarshal(raw, &proj); err != nil {
			writeError(w, http.StatusBadRequest, "invalid layout project file format")
			return
		}
		photos := layoutStore.ImportProject(proj)
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"path":    openPath,
			"name":    filepath.Base(openPath),
			"project": proj,
			"photos":  photos,
		})
	})

	// ==================== WATERMARK API ====================
	mux.HandleFunc("/api/watermark/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, loadWatermarkConfig())
			return
		}
		if r.Method == http.MethodPost {
			var cfg WatermarkConfig
			if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
				writeError(w, http.StatusBadRequest, "invalid watermark config")
				return
			}
			_ = saveWatermarkConfig(cfg)
			writeJSON(w, http.StatusOK, cfg)
			return
		}
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	mux.HandleFunc("/api/watermark/pick-paths", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		paths, err := pickPhotoFilesWindows(body.Title, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if paths == nil {
			paths = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"paths": paths})
	})

	mux.HandleFunc("/api/watermark/load-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Paths []string `json:"paths"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}

		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev interface{}) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		all, added := watermarkStore.AddFilesWithProgress(r.Context(), body.Paths, func(ev WatermarkExportEvent) {
			if ev.Type != "done" {
				sendEv(ev)
			}
		})
		if r.Context().Err() == nil {
			sendEv(map[string]interface{}{
				"type":    "done",
				"percent": 100,
				"photos":  all,
				"added":   added,
			})
		}
	})

	mux.HandleFunc("/api/watermark/pick-files", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		paths, err := pickPhotoFilesWindows(body.Title, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(paths) == 0 {
			writeJSON(w, http.StatusOK, map[string]interface{}{"photos": watermarkStore.ListAll(), "added": []WatermarkPhotoItem{}})
			return
		}
		all, added := watermarkStore.AddFiles(paths)
		writeJSON(w, http.StatusOK, map[string]interface{}{"photos": all, "added": added})
	})

	mux.HandleFunc("/api/watermark/pick-logo", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		p, err := pickLogoFileWindows("Select Watermark Logo (PNG)")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if p == "" {
			writeJSON(w, http.StatusOK, map[string]string{"data_url": ""})
			return
		}
		b, err := os.ReadFile(p)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read logo PNG")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"data_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b),
			"name":     filepath.Base(p),
		})
	})

	mux.HandleFunc("/api/watermark/import-album", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		items := watermarkStore.ImportFromAlbumStore(albumStore, body.IDs)
		writeJSON(w, http.StatusOK, map[string]interface{}{"photos": items})
	})

	mux.HandleFunc("/api/watermark/clear-photos", func(w http.ResponseWriter, r *http.Request) {
		watermarkStore.Reset()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/watermark/preview", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		rec, ok := watermarkStore.Get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(rec.PreviewJPEG)
	})

	mux.HandleFunc("/api/watermark/export-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req WatermarkExportRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev WatermarkExportEvent) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		if _, err := watermarkStore.ExportWatermarkedWithProgress(r.Context(), req, sendEv); err != nil {
			if r.Context().Err() == nil {
				sendEv(WatermarkExportEvent{Type: "error", Error: err.Error()})
			}
		}
	})

	// ==================== PHOTO FRAME API ====================
	mux.HandleFunc("/api/frame/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			cfg := loadFrameConfig()
			portInfo, landInfo := frameStore.GetTemplateInfos()
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"config":          cfg,
				"portrait_frame":  portInfo,
				"landscape_frame": landInfo,
			})
			return
		}
		if r.Method == http.MethodPost {
			var cfg FrameConfig
			if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
				writeError(w, http.StatusBadRequest, "invalid frame config")
				return
			}
			// Preserve frame paths stored on disk when only print/fit settings change
			cur := loadFrameConfig()
			if cfg.PortraitPath == "" {
				if pInfo, _ := frameStore.GetTemplateInfos(); pInfo != nil {
					cfg.PortraitPath = pInfo.Path
				} else {
					cfg.PortraitPath = cur.PortraitPath
				}
			}
			if cfg.LandscapePath == "" {
				if _, lInfo := frameStore.GetTemplateInfos(); lInfo != nil {
					cfg.LandscapePath = lInfo.Path
				} else {
					cfg.LandscapePath = cur.LandscapePath
				}
			}
			_ = saveFrameConfig(cfg)
			writeJSON(w, http.StatusOK, normalizeFrameConfig(cfg))
			return
		}
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	mux.HandleFunc("/api/frame/pick-frame", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Orient string `json:"orient"`
			Title  string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		title := strings.TrimSpace(body.Title)
		if title == "" {
			if strings.EqualFold(body.Orient, "landscape") {
				title = "Select Frame Landscape (PNG)"
			} else {
				title = "Select Frame Portrait (PNG)"
			}
		}
		p, err := pickFramePNGWindows(title)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if p == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"cancelled": true})
			return
		}
		info, err := frameStore.LoadFrameFromPath(body.Orient, p)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		cfg := loadFrameConfig()
		if info.Orient == "landscape" {
			cfg.LandscapePath = info.Path
		} else {
			cfg.PortraitPath = info.Path
		}
		_ = saveFrameConfig(cfg)
		writeJSON(w, http.StatusOK, map[string]interface{}{"frame": info})
	})

	mux.HandleFunc("/api/frame/clear-frame", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Orient string `json:"orient"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		frameStore.ClearFrame(body.Orient)
		cfg := loadFrameConfig()
		if strings.EqualFold(body.Orient, "landscape") {
			cfg.LandscapePath = ""
		} else {
			cfg.PortraitPath = ""
		}
		_ = saveFrameConfig(cfg)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/frame/frame-image", func(w http.ResponseWriter, r *http.Request) {
		orient := r.URL.Query().Get("orient")
		rec, ok := frameStore.GetFrame(orient)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(rec.PNGBytes)
	})

	mux.HandleFunc("/api/frame/pick-paths", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		paths, err := pickPhotoFilesWindows(body.Title, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if paths == nil {
			paths = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"paths": paths})
	})

	mux.HandleFunc("/api/frame/load-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Paths []string `json:"paths"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev interface{}) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		all, added := frameStore.AddFilesWithProgress(r.Context(), body.Paths, func(ev FrameExportEvent) {
			if ev.Type != "done" {
				sendEv(ev)
			}
		})
		if r.Context().Err() == nil {
			sendEv(map[string]interface{}{
				"type":    "done",
				"percent": 100,
				"photos":  all,
				"added":   added,
			})
		}
	})

	mux.HandleFunc("/api/frame/import-album", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		items := frameStore.ImportFromAlbumStore(albumStore, body.IDs)
		writeJSON(w, http.StatusOK, map[string]interface{}{"photos": items})
	})

	mux.HandleFunc("/api/frame/clear-photos", func(w http.ResponseWriter, r *http.Request) {
		frameStore.Reset()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/frame/preview", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		rec, ok := frameStore.Get(id)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(rec.PreviewJPEG)
	})

	mux.HandleFunc("/api/frame/export-stream", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var req FrameExportRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		flusher, canFlush := w.(http.Flusher)

		sendEv := func(ev FrameExportEvent) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			_, _ = w.Write(b)
			_, _ = w.Write([]byte("\n"))
			if canFlush {
				flusher.Flush()
			}
		}

		if _, err := frameStore.ExportFramedWithProgress(r.Context(), req, sendEv); err != nil {
			if r.Context().Err() == nil {
				sendEv(FrameExportEvent{Type: "error", Error: err.Error()})
			}
		}
	})

	mux.HandleFunc("/api/frame/save-project", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Config      FrameConfig                `json:"config"`
			Adjustments map[string]FrameCropAdjust `json:"adjustments"`
			Title       string                     `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid project payload")
			return
		}
		savePath, err := pickSaveProjectWindows(body.Title, "Kleiora-PhotoFrame.kframe")
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if savePath == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"cancelled": true})
			return
		}
		proj := frameStore.ExportProject(body.Config, body.Adjustments)
		b, err := json.MarshalIndent(proj, "", "  ")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encode project")
			return
		}
		if err := os.WriteFile(savePath, b, 0o644); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"path": savePath, "name": filepath.Base(savePath)})
	})

	mux.HandleFunc("/api/frame/load-project", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		openPath, err := pickOpenProjectWindows(body.Title)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if openPath == "" {
			writeJSON(w, http.StatusOK, map[string]interface{}{"cancelled": true})
			return
		}
		raw, err := os.ReadFile(openPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read project file")
			return
		}
		var proj FrameProject
		if err := json.Unmarshal(raw, &proj); err != nil {
			writeError(w, http.StatusBadRequest, "invalid project file format")
			return
		}
		cfg, photos, adjs := frameStore.ImportProject(proj)
		pInfo, lInfo := frameStore.GetTemplateInfos()
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"path":            openPath,
			"config":          cfg,
			"portrait_frame":  pInfo,
			"landscape_frame": lInfo,
			"photos":          photos,
			"adjustments":     adjs,
		})
	})

	mux.HandleFunc("/api/exit", func(w http.ResponseWriter, r *http.Request) {
		scheduleShutdown(120 * time.Millisecond)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	srv = &http.Server{Handler: mux}

	go func() {
		openAppWindow(appURL)
		enforceCrispTaskbarIcon()
	}()

	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type AppSettings struct {
	Lang       string `json:"lang"`
	Theme      string `json:"theme"`
	SplitWidth int    `json:"split_width"`
}

func settingsFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "KleioraFlow", "settings.json")
}

func loadAppSettings() AppSettings {
	def := AppSettings{Lang: "en", Theme: "light", SplitWidth: 380}
	p := settingsFilePath()
	if p == "" {
		return def
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return def
	}
	var s AppSettings
	if err := json.Unmarshal(b, &s); err != nil {
		return def
	}
	if s.Lang != "id" {
		s.Lang = "en"
	}
	if s.Theme != "dark" {
		s.Theme = "light"
	}
	if s.SplitWidth < 310 || s.SplitWidth > 600 {
		s.SplitWidth = 380
	}
	return s
}

func saveAppSettings(s AppSettings) {
	p := settingsFilePath()
	if p == "" {
		return
	}
	if s.Lang != "id" {
		s.Lang = "en"
	}
	if s.Theme != "dark" {
		s.Theme = "light"
	}
	if s.SplitWidth < 310 || s.SplitWidth > 600 {
		s.SplitWidth = 380
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		_ = os.WriteFile(p, b, 0o644)
	}
}

func openAppWindow(url string) {
	// Prefer dedicated desktop app window via Edge or Chrome (offline, no address bar)
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}

	for _, exe := range candidates {
		if exe == "" {
			continue
		}
		if _, err := os.Stat(exe); err == nil {
			cmd := exec.Command(exe, "--app="+url, "--window-size=1100,780")
			if err := cmd.Start(); err == nil {
				return
			}
		}
	}

	// Fallback: default browser
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
