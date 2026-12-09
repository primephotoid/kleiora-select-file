package main

import (
	"context"
	_ "embed"
	"encoding/json"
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

func main() {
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

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		cancelShutdown()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(uiHTML)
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

	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		cancelShutdown()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/close", func(w http.ResponseWriter, r *http.Request) {
		// Grace period so F5 refresh doesn't kill the app
		scheduleShutdown(1800 * time.Millisecond)
		writeJSON(w, http.StatusOK, map[string]bool{"closing": true})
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

		_, err := ExecuteSortWithProgress(req, sendEvent)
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
