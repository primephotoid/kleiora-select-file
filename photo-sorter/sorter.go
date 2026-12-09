package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var rawExtensions = map[string]bool{
	".ARW": true,
	".CR2": true,
	".CR3": true,
	".NEF": true,
	".RAF": true,
	".DNG": true,
	".ORF": true,
	".RW2": true,
	".PEF": true,
	".SRW": true,
	".IIQ": true,
	".3FR": true,
}

var (
	reClientLine  = regexp.MustCompile(`(?i)^klien\s*:\s*(.+)$`)
	reHeaderLine  = regexp.MustCompile(`(?i)^(🖼️|pilihan foto|galeri\s*:|total dipilih\s*:|catatan klien\s*:|daftar file\s*:)`)
	reBullet      = regexp.MustCompile(`^([-•*]|\d+\.)\s*`)
	reFileWithExt = regexp.MustCompile(`(?i)^[\w\-. ()]+\.(jpg|jpeg|png|arw|cr2|cr3|nef|raf|dng|orf|rw2|pef|srw|heic|tif|tiff|webp)$`)
	rePlainCode   = regexp.MustCompile(`(?i)^[A-Z0-9][A-Z0-9_-]{3,}$`)
	reInvalidChar = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
)

type ParseResult struct {
	ClientName string   `json:"client_name"`
	Files      []string `json:"files"`
}

type MatchedFile struct {
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	Full    string `json:"-"`
	Size    int64  `json:"size"`
	IsRaw   bool   `json:"is_raw"`
}

type PreviewRequest struct {
	SourceDir         string   `json:"source_dir"`
	OutputBaseDir     string   `json:"output_base_dir"`
	TargetFolderName  string   `json:"target_folder_name"`
	MatchMode         string   `json:"match_mode"` // "base_all", "base_raw", "exact"
	IncludeSubfolders bool     `json:"include_subfolders"`
	RequestedFiles    []string `json:"requested_files"`
}

type PreviewResponse struct {
	TotalInSource int           `json:"total_in_source"`
	Matched       []MatchedFile `json:"matched"`
	Missing       []string      `json:"missing"`
	TotalBytes    int64         `json:"total_bytes"`
	TargetPath    string        `json:"target_path"`
}

type SortRequest struct {
	SourceDir         string   `json:"source_dir"`
	OutputBaseDir     string   `json:"output_base_dir"`
	TargetFolderName  string   `json:"target_folder_name"`
	MatchMode         string   `json:"match_mode"` // "base_all", "base_raw", "exact"
	ActionMode        string   `json:"action_mode"` // "copy" (default) or "move"
	IncludeSubfolders bool     `json:"include_subfolders"`
	RequestedFiles    []string `json:"requested_files"`
}

type SortResponse struct {
	TargetPath string        `json:"target_path"`
	Processed  []MatchedFile `json:"processed"`
	Skipped    []string      `json:"skipped"`
	Missing    []string      `json:"missing"`
	Failed     []string      `json:"failed"`
	ActionMode string        `json:"action_mode"`
}

// ParseSelectionText extracts client name (if present) and requested filenames from
// either a full Telegram bot message or a plain list of filenames.
func ParseSelectionText(raw string) ParseResult {
	lines := strings.Split(raw, "\n")
	res := ParseResult{Files: []string{}}
	seen := make(map[string]bool)

	for _, r := range lines {
		line := strings.TrimSpace(strings.TrimSuffix(r, "\r"))
		if line == "" {
			continue
		}
		if m := reClientLine.FindStringSubmatch(line); len(m) == 2 {
			if res.ClientName == "" {
				res.ClientName = strings.TrimSpace(m[1])
			}
			continue
		}
		if reHeaderLine.MatchString(line) {
			continue
		}

		// Allow comma-separated or single-line items
		cleaned := strings.TrimSpace(reBullet.ReplaceAllString(line, ""))
		if cleaned == "" {
			continue
		}

		parts := strings.Split(cleaned, ",")
		for _, p := range parts {
			token := strings.TrimSpace(reBullet.ReplaceAllString(strings.TrimSpace(p), ""))
			if token == "" {
				continue
			}
			// Strip any accidental path prefix if user pasted full paths
			token = filepath.Base(token)
			if reFileWithExt.MatchString(token) || rePlainCode.MatchString(token) {
				key := strings.ToUpper(token)
				if !seen[key] {
					seen[key] = true
					res.Files = append(res.Files, token)
				}
			}
		}
	}
	return res
}

// SanitizeFolderName ensures the output folder name is safe on Windows and cannot traverse paths.
func SanitizeFolderName(name string) string {
	s := strings.TrimSpace(name)
	s = reInvalidChar.ReplaceAllString(s, "_")
	s = strings.Trim(s, ". ")
	if s == "" || s == "." || s == ".." {
		return "EDIT - Selected"
	}
	return s
}

func baseNameUpper(filename string) string {
	ext := filepath.Ext(filename)
	return strings.ToUpper(strings.TrimSuffix(filename, ext))
}

func extUpper(filename string) string {
	return strings.ToUpper(filepath.Ext(filename))
}

// ScanAndMatch scans ONLY inside sourceDir (skipping targetDir if inside sourceDir)
// and matches requested filenames according to matchMode.
func ScanAndMatch(req PreviewRequest) (PreviewResponse, error) {
	src := strings.TrimSpace(req.SourceDir)
	if src == "" {
		return PreviewResponse{}, fmt.Errorf("source folder is not selected")
	}
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return PreviewResponse{}, fmt.Errorf("source folder not found")
	}

	safeName := SanitizeFolderName(req.TargetFolderName)
	outputBase := strings.TrimSpace(req.OutputBaseDir)
	targetPath := ""
	targetClean := ""
	if outputBase != "" {
		outInfo, outErr := os.Stat(outputBase)
		if outErr != nil || !outInfo.IsDir() {
			return PreviewResponse{}, fmt.Errorf("destination folder not found")
		}
		targetPath = filepath.Join(outputBase, safeName)
		targetClean = strings.ToLower(filepath.Clean(targetPath))
	}

	var allFiles []MatchedFile

	if req.IncludeSubfolders {
		err = filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil // skip unreadable entries safely
			}
			if d.IsDir() {
				if targetClean != "" && strings.ToLower(filepath.Clean(path)) == targetClean {
					return filepath.SkipDir
				}
				return nil
			}
			fi, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			rel, _ := filepath.Rel(src, path)
			allFiles = append(allFiles, MatchedFile{
				Name:    d.Name(),
				RelPath: rel,
				Full:    path,
				Size:    fi.Size(),
				IsRaw:   rawExtensions[extUpper(d.Name())],
			})
			return nil
		})
	} else {
		entries, readErr := os.ReadDir(src)
		if readErr != nil {
			return PreviewResponse{}, fmt.Errorf("gagal membaca folder sumber: %w", readErr)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			fi, statErr := entry.Info()
			if statErr != nil {
				continue
			}
			allFiles = append(allFiles, MatchedFile{
				Name:    entry.Name(),
				RelPath: entry.Name(),
				Full:    filepath.Join(src, entry.Name()),
				Size:    fi.Size(),
				IsRaw:   rawExtensions[extUpper(entry.Name())],
			})
		}
	}
	if err != nil {
		return PreviewResponse{}, err
	}

	// Build lookup maps for fast matching
	byExact := make(map[string][]MatchedFile, len(allFiles))
	byBase := make(map[string][]MatchedFile, len(allFiles))
	for _, f := range allFiles {
		uName := strings.ToUpper(f.Name)
		byExact[uName] = append(byExact[uName], f)
		uBase := baseNameUpper(f.Name)
		byBase[uBase] = append(byBase[uBase], f)
	}

	mode := req.MatchMode
	if mode == "" {
		mode = "base_all"
	}

	matched := make([]MatchedFile, 0)
	missing := make([]string, 0)
	seenFull := make(map[string]bool)
	var totalBytes int64

	for _, reqName := range req.RequestedFiles {
		reqTrim := strings.TrimSpace(reqName)
		if reqTrim == "" {
			continue
		}
		var hits []MatchedFile
		switch mode {
		case "exact":
			hits = byExact[strings.ToUpper(reqTrim)]
		case "base_raw":
			for _, f := range byBase[baseNameUpper(reqTrim)] {
				if f.IsRaw {
					hits = append(hits, f)
				}
			}
		default: // "base_all"
			hits = byBase[baseNameUpper(reqTrim)]
		}

		if len(hits) == 0 {
			missing = append(missing, reqTrim)
			continue
		}
		for _, h := range hits {
			key := strings.ToLower(h.Full)
			if !seenFull[key] {
				seenFull[key] = true
				matched = append(matched, h)
				totalBytes += h.Size
			}
		}
	}

	sort.Slice(matched, func(i, j int) bool {
		return strings.ToLower(matched[i].Name) < strings.ToLower(matched[j].Name)
	})

	return PreviewResponse{
		TotalInSource: len(allFiles),
		Matched:       matched,
		Missing:       missing,
		TotalBytes:    totalBytes,
		TargetPath:    targetPath,
	}, nil
}

type SortProgressEvent struct {
	Type       string        `json:"type"` // "start", "file", "done", "error"
	Index      int           `json:"index"`
	Total      int           `json:"total"`
	Percent    int           `json:"percent"`
	FileName   string        `json:"file_name,omitempty"`
	FileStatus string        `json:"file_status,omitempty"` // "working", "done", "skipped", "failed"
	BytesDone  int64         `json:"bytes_done"`
	BytesTotal int64         `json:"bytes_total"`
	Result     *SortResponse `json:"result,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// ExecuteSort creates the target folder and copies (or moves) matched files safely.
// Existing files in target folder are NEVER overwritten (they are skipped safely).
func ExecuteSort(req SortRequest) (SortResponse, error) {
	return ExecuteSortWithProgress(context.Background(), req, nil)
}

// ExecuteSortWithProgress runs the sort while emitting per-file progress events.
func ExecuteSortWithProgress(ctx context.Context, req SortRequest, onProgress func(SortProgressEvent)) (SortResponse, error) {
	emit := func(ev SortProgressEvent) {
		if onProgress != nil {
			onProgress(ev)
		}
	}

	if strings.TrimSpace(req.OutputBaseDir) == "" {
		return SortResponse{}, fmt.Errorf("destination folder is required")
	}

	preview, err := ScanAndMatch(PreviewRequest{
		SourceDir:         req.SourceDir,
		OutputBaseDir:     req.OutputBaseDir,
		TargetFolderName:  req.TargetFolderName,
		MatchMode:         req.MatchMode,
		IncludeSubfolders: req.IncludeSubfolders,
		RequestedFiles:    req.RequestedFiles,
	})
	if err != nil {
		return SortResponse{}, err
	}

	action := strings.ToLower(strings.TrimSpace(req.ActionMode))
	if action != "move" {
		action = "copy"
	}

	if err := os.MkdirAll(preview.TargetPath, 0o755); err != nil {
		return SortResponse{}, fmt.Errorf("failed to create destination folder: %w", err)
	}

	resp := SortResponse{
		TargetPath: preview.TargetPath,
		Processed:  []MatchedFile{},
		Skipped:    []string{},
		Missing:    preview.Missing,
		Failed:     []string{},
		ActionMode: action,
	}

	totalFiles := len(preview.Matched)
	var bytesDone int64
	bytesTotal := preview.TotalBytes

	emit(SortProgressEvent{
		Type:       "start",
		Index:      0,
		Total:      totalFiles,
		Percent:    0,
		BytesDone:  0,
		BytesTotal: bytesTotal,
	})

	calcPct := func(doneFiles int, doneBytes int64) int {
		if bytesTotal > 0 {
			p := int((doneBytes * 100) / bytesTotal)
			if p > 100 {
				return 100
			}
			return p
		}
		if totalFiles > 0 {
			return (doneFiles * 100) / totalFiles
		}
		return 100
	}

	for i, f := range preview.Matched {
		if ctx != nil && ctx.Err() != nil {
			return resp, ctx.Err()
		}
		emit(SortProgressEvent{
			Type:       "file",
			Index:      i + 1,
			Total:      totalFiles,
			Percent:    calcPct(i, bytesDone),
			FileName:   f.Name,
			FileStatus: "working",
			BytesDone:  bytesDone,
			BytesTotal: bytesTotal,
		})

		dst := filepath.Join(preview.TargetPath, f.Name)
		// Never overwrite an existing file in the target folder
		if _, statErr := os.Stat(dst); statErr == nil {
			resp.Skipped = append(resp.Skipped, f.Name)
			bytesDone += f.Size
			emit(SortProgressEvent{
				Type:       "file",
				Index:      i + 1,
				Total:      totalFiles,
				Percent:    calcPct(i+1, bytesDone),
				FileName:   f.Name,
				FileStatus: "skipped",
				BytesDone:  bytesDone,
				BytesTotal: bytesTotal,
			})
			continue
		}

		var opErr error
		if action == "move" {
			if err := os.Rename(f.Full, dst); err != nil {
				if copyErr := copyFileSafe(f.Full, dst); copyErr != nil {
					opErr = copyErr
				} else {
					_ = os.Remove(f.Full)
				}
			}
		} else {
			opErr = copyFileSafe(f.Full, dst)
		}

		bytesDone += f.Size
		if opErr != nil {
			resp.Failed = append(resp.Failed, fmt.Sprintf("%s (%v)", f.Name, opErr))
			emit(SortProgressEvent{
				Type:       "file",
				Index:      i + 1,
				Total:      totalFiles,
				Percent:    calcPct(i+1, bytesDone),
				FileName:   f.Name,
				FileStatus: "failed",
				BytesDone:  bytesDone,
				BytesTotal: bytesTotal,
			})
			continue
		}

		resp.Processed = append(resp.Processed, f)
		emit(SortProgressEvent{
			Type:       "file",
			Index:      i + 1,
			Total:      totalFiles,
			Percent:    calcPct(i+1, bytesDone),
			FileName:   f.Name,
			FileStatus: "done",
			BytesDone:  bytesDone,
			BytesTotal: bytesTotal,
		})
	}

	emit(SortProgressEvent{
		Type:       "done",
		Index:      totalFiles,
		Total:      totalFiles,
		Percent:    100,
		BytesDone:  bytesTotal,
		BytesTotal: bytesTotal,
		Result:     &resp,
	})

	return resp, nil
}

func copyFileSafe(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	// Write to temp file first, then rename so we never leave half-written files
	tmpPath := dstPath + ".tmp"
	dst, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}

	// Preserve modified timestamp if possible
	if fi, statErr := os.Stat(srcPath); statErr == nil {
		_ = os.Chtimes(tmpPath, fi.ModTime(), fi.ModTime())
	}

	return os.Rename(tmpPath, dstPath)
}
