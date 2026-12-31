package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type LayoutSlot struct {
	X         float64 `json:"x"` // percentage 0-100
	Y         float64 `json:"y"` // percentage 0-100
	W         float64 `json:"w"` // percentage 0-100
	H         float64 `json:"h"` // percentage 0-100
	PhotoID   string  `json:"photo_id,omitempty"`
	PhotoZoom float64 `json:"photo_zoom,omitempty"`
	PhotoPanX float64 `json:"photo_pan_x,omitempty"`
	PhotoPanY float64 `json:"photo_pan_y,omitempty"`
	Exposure  int     `json:"exposure,omitempty"`
	Contrast  int     `json:"contrast,omitempty"`
	Shadows   int     `json:"shadows,omitempty"`
	Z         int     `json:"z,omitempty"`
}

type LayoutText struct {
	ID          string  `json:"id,omitempty"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	W           float64 `json:"w"`
	H           float64 `json:"h"`
	Text        string  `json:"text"`
	FontFamily  string  `json:"font_family,omitempty"`
	FontSize    float64 `json:"font_size,omitempty"`
	Color       string  `json:"color,omitempty"`
	BgColor     string  `json:"bg_color,omitempty"`
	StylePreset string  `json:"style_preset,omitempty"`
	Align       string  `json:"align,omitempty"`
	Bold        bool    `json:"bold,omitempty"`
	Italic      bool    `json:"italic,omitempty"`
	Uppercase   bool    `json:"uppercase,omitempty"`
	LetterSpace float64 `json:"letter_space,omitempty"`
	LineHeight  float64 `json:"line_height,omitempty"`
	Opacity     float64 `json:"opacity,omitempty"`
	Z           int     `json:"z,omitempty"`
	StampPNG    string  `json:"stamp_png,omitempty"`
}

type LayoutPage struct {
	Slots []LayoutSlot `json:"slots"`
	Texts []LayoutText `json:"texts,omitempty"`
}

type LayoutTemplate struct {
	Name      string       `json:"name"`
	Category  string       `json:"category,omitempty"`
	BgColor   string       `json:"bg_color,omitempty"`
	CreatedAt string       `json:"created_at,omitempty"`
	Slots     []LayoutSlot `json:"slots"`
	Texts     []LayoutText `json:"texts,omitempty"`
}

type LayoutProjectPhoto struct {
	ID       string `json:"id"`
	FullPath string `json:"full_path"`
}

type LayoutProject struct {
	Version    int                  `json:"version"`
	WIn        float64              `json:"w_in"`
	HIn        float64              `json:"h_in"`
	DPI        int                  `json:"dpi"`
	Unit       string               `json:"unit"`
	BgColor    string               `json:"bg_color"`
	ShowFold   bool                 `json:"show_fold"`
	ShowSafe   bool                 `json:"show_safe"`
	ActivePage int                  `json:"active_page"`
	Pages      []LayoutPage         `json:"pages"`
	Photos     []LayoutProjectPhoto `json:"photos"`
}

type LayoutPhotoItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	IsRaw   bool   `json:"is_raw"`
	Ext     string `json:"ext"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type layoutPhotoRecord struct {
	mu          sync.Mutex
	Item        LayoutPhotoItem
	FullPath    string
	ThumbJPEG   []byte
	PreviewJPEG []byte
}

type LayoutExportRequest struct {
	OutputDir  string       `json:"output_dir"`
	FolderName string       `json:"folder_name"`
	WidthPx    int          `json:"width_px"`
	HeightPx   int          `json:"height_px"`
	DPI        int          `json:"dpi"`
	BgColor    string       `json:"bg_color"`
	Pages      []LayoutPage `json:"pages"`
}

type LayoutExportEvent struct {
	Type       string `json:"type"` // "start", "page", "done", "error"
	Index      int    `json:"index"`
	Total      int    `json:"total"`
	Percent    int    `json:"percent"`
	FileName   string `json:"file_name,omitempty"`
	TargetPath string `json:"target_path,omitempty"`
	Error      string `json:"error,omitempty"`
}

type LayoutStore struct {
	mu      sync.RWMutex
	records map[string]*layoutPhotoRecord
	order   []string
	nextSeq int
}

func NewLayoutStore() *LayoutStore {
	return &LayoutStore{records: make(map[string]*layoutPhotoRecord)}
}

func (s *LayoutStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = make(map[string]*layoutPhotoRecord)
	s.order = nil
	s.nextSeq = 0
}

// ClearUnused removes photos not in keepIDs while preserving any photos still placed on the canvas.
func (s *LayoutStore) ClearUnused(keepIDs []string) {
	keep := make(map[string]bool, len(keepIDs))
	for _, id := range keepIDs {
		if id != "" {
			keep[id] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	nextOrder := make([]string, 0, len(s.order))
	for _, id := range s.order {
		if keep[id] {
			nextOrder = append(nextOrder, id)
		} else {
			delete(s.records, id)
		}
	}
	s.order = nextOrder
}

func (s *LayoutStore) ListAll() []LayoutPhotoItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]LayoutPhotoItem, 0, len(s.order))
	for _, id := range s.order {
		if rec, ok := s.records[id]; ok {
			items = append(items, rec.Item)
		}
	}
	return items
}

// AddFiles appends selected photo files (SCRL-style) into the Photo Tray without overwriting existing ones.
func (s *LayoutStore) AddFiles(paths []string) (all []LayoutPhotoItem, added []LayoutPhotoItem) {
	return s.AddFilesWithProgress(context.Background(), paths, nil)
}

// AddFilesWithProgress appends selected photo files while emitting progress events per file.
func (s *LayoutStore) AddFilesWithProgress(ctx context.Context, paths []string, onEvent func(LayoutExportEvent)) (all []LayoutPhotoItem, added []LayoutPhotoItem) {
	emit := func(ev LayoutExportEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	s.mu.RLock()
	existingPaths := make(map[string]string, len(s.records))
	for id, rec := range s.records {
		existingPaths[strings.ToLower(filepath.Clean(rec.FullPath))] = id
	}
	s.mu.RUnlock()

	total := len(paths)
	added = make([]LayoutPhotoItem, 0, total)
	emit(LayoutExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	for i, p := range paths {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		clean := filepath.Clean(strings.TrimSpace(p))
		name := filepath.Base(clean)
		pct := 100
		if total > 0 {
			pct = ((i + 1) * 100) / total
		}
		if clean == "" {
			emit(LayoutExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})
			continue
		}
		if existingID, exists := existingPaths[strings.ToLower(clean)]; exists {
			if rec, ok := s.Get(existingID); ok {
				added = append(added, rec.Item)
			}
			emit(LayoutExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})
			continue
		}
		if !albumSupportedExts[extUpper(name)] {
			emit(LayoutExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})
			continue
		}
		s.mu.Lock()
		s.nextSeq++
		seq := s.nextSeq
		s.mu.Unlock()

		rec, err := loadLayoutPhotoRecord(filepath.Dir(clean), clean, seq)
		if err == nil {
			s.mu.Lock()
			s.records[rec.Item.ID] = rec
			s.order = append(s.order, rec.Item.ID)
			s.mu.Unlock()
			existingPaths[strings.ToLower(clean)] = rec.Item.ID
			added = append(added, rec.Item)
		}
		emit(LayoutExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})
	}
	return s.ListAll(), added
}

func (s *LayoutStore) Get(id string) (*layoutPhotoRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	return r, ok
}

// GetPreviewJPEG returns a crisp 1600px bilinear JPEG preview for canvas slot display, lazily cached per photo.
func (s *LayoutStore) GetPreviewJPEG(id string) ([]byte, bool) {
	rec, ok := s.Get(id)
	if !ok {
		return nil, false
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.PreviewJPEG) > 0 {
		return rec.PreviewJPEG, true
	}
	img, err := decodePhotoUpright(rec.FullPath, rec.Item.IsRaw)
	if err != nil {
		return rec.ThumbJPEG, len(rec.ThumbJPEG) > 0
	}
	prev := resizeImageBilinear(img, 1600)
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, prev, &jpeg.Options{Quality: 90})
	rec.PreviewJPEG = buf.Bytes()
	return rec.PreviewJPEG, true
}

func (s *LayoutStore) LoadFromFolder(sourceDir string, includeSubfolders bool) ([]LayoutPhotoItem, error) {
	paths, err := listAlbumPhotos(sourceDir, includeSubfolders)
	if err != nil {
		return nil, err
	}

	s.Reset()
	items := make([]LayoutPhotoItem, 0, len(paths))
	for i, fullPath := range paths {
		rec, err := loadLayoutPhotoRecord(sourceDir, fullPath, i+1)
		if err != nil {
			continue
		}
		s.mu.Lock()
		s.records[rec.Item.ID] = rec
		s.order = append(s.order, rec.Item.ID)
		s.mu.Unlock()
		items = append(items, rec.Item)
	}
	return items, nil
}

func (s *LayoutStore) ImportFromAlbumStore(album *AlbumStore, ids []string) []LayoutPhotoItem {
	s.Reset()
	items := make([]LayoutPhotoItem, 0, len(ids))
	for i, id := range ids {
		arec, ok := album.Get(id)
		if !ok {
			continue
		}
		newID := fmt.Sprintf("lp%d", i+1)
		rec := &layoutPhotoRecord{
			Item: LayoutPhotoItem{
				ID:      newID,
				Name:    arec.Metrics.Name,
				RelPath: arec.Metrics.RelPath,
				IsRaw:   arec.Metrics.IsRaw,
				Ext:     arec.Metrics.Ext,
				Width:   arec.Metrics.Width,
				Height:  arec.Metrics.Height,
			},
			FullPath:  arec.FullPath,
			ThumbJPEG: arec.ThumbJPEG,
		}
		s.mu.Lock()
		s.records[newID] = rec
		s.order = append(s.order, newID)
		s.mu.Unlock()
		items = append(items, rec.Item)
	}
	return items
}

func (s *LayoutStore) ExportProject(proj LayoutProject) LayoutProject {
	s.mu.RLock()
	photos := make([]LayoutProjectPhoto, 0, len(s.order))
	for _, id := range s.order {
		if rec, ok := s.records[id]; ok {
			photos = append(photos, LayoutProjectPhoto{
				ID:       rec.Item.ID,
				FullPath: rec.FullPath,
			})
		}
	}
	s.mu.RUnlock()
	proj.Version = 1
	proj.Photos = photos
	return proj
}

func (s *LayoutStore) ImportProject(proj LayoutProject) []LayoutPhotoItem {
	return s.ImportProjectWithProgress(context.Background(), proj, nil)
}

func (s *LayoutStore) ImportProjectWithProgress(ctx context.Context, proj LayoutProject, onEvent func(LayoutExportEvent)) []LayoutPhotoItem {
	emit := func(ev LayoutExportEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	s.Reset()
	maxSeq := 0
	total := len(proj.Photos)
	emit(LayoutExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	for i, p := range proj.Photos {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		clean := filepath.Clean(strings.TrimSpace(p.FullPath))
		name := filepath.Base(clean)
		pct := 100
		if total > 0 {
			pct = ((i + 1) * 100) / total
		}
		if clean == "" {
			emit(LayoutExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})
			continue
		}
		seq := i + 1
		if strings.HasPrefix(p.ID, "lp") {
			if n, err := strconv.Atoi(strings.TrimPrefix(p.ID, "lp")); err == nil && n > maxSeq {
				maxSeq = n
			}
		}
		rec, err := loadLayoutPhotoRecord(filepath.Dir(clean), clean, seq)
		if err == nil {
			if p.ID != "" {
				rec.Item.ID = p.ID
			}
			s.mu.Lock()
			s.records[rec.Item.ID] = rec
			s.order = append(s.order, rec.Item.ID)
			s.mu.Unlock()
		}
		emit(LayoutExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})
	}
	s.mu.Lock()
	if maxSeq > s.nextSeq {
		s.nextSeq = maxSeq
	} else if len(proj.Photos) > s.nextSeq {
		s.nextSeq = len(proj.Photos)
	}
	s.mu.Unlock()
	return s.ListAll()
}

func loadLayoutPhotoRecord(sourceDir, fullPath string, seq int) (*layoutPhotoRecord, error) {
	name := filepath.Base(fullPath)
	ext := extUpper(name)
	isRaw := rawExtensions[ext]
	rel, _ := filepath.Rel(sourceDir, fullPath)

	img, err := decodePhotoUpright(fullPath, isRaw)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	thumb := resizeImageBilinear(img, 420)
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 86})

	id := fmt.Sprintf("lp%d", seq)
	return &layoutPhotoRecord{
		Item: LayoutPhotoItem{
			ID:      id,
			Name:    name,
			RelPath: rel,
			IsRaw:   isRaw,
			Ext:     strings.TrimPrefix(ext, "."),
			Width:   b.Dx(),
			Height:  b.Dy(),
		},
		FullPath:  fullPath,
		ThumbJPEG: buf.Bytes(),
	}, nil
}

func decodePhotoUpright(fullPath string, isRaw bool) (image.Image, error) {
	rawBytes, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}
	_, orient := parseExifMeta(rawBytes)
	var img image.Image
	if isRaw {
		jb := extractLargestEmbeddedJPEG(rawBytes)
		if len(jb) == 0 {
			return nil, fmt.Errorf("no embedded preview in RAW")
		}
		_, jOrient := parseExifMeta(jb)
		if orient <= 1 && jOrient > 1 {
			orient = jOrient
		}
		img, _, err = image.Decode(bytes.NewReader(jb))
	} else {
		img, _, err = image.Decode(bytes.NewReader(rawBytes))
	}
	if err != nil {
		return nil, err
	}
	return applyExifOrientation(img, orient), nil
}

// ==================== PERSISTENT CUSTOM LAYOUT TEMPLATES ====================

func layoutTemplatesPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "KleioraFlow", "layout-templates.json")
}

func loadLayoutTemplates() []LayoutTemplate {
	p := layoutTemplatesPath()
	if p == "" {
		return []LayoutTemplate{}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return []LayoutTemplate{}
	}
	var list []LayoutTemplate
	if err := json.Unmarshal(b, &list); err != nil {
		return []LayoutTemplate{}
	}
	if list == nil {
		return []LayoutTemplate{}
	}
	return list
}

func saveLayoutTemplates(list []LayoutTemplate) error {
	p := layoutTemplatesPath()
	if p == "" {
		return fmt.Errorf("config directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// ==================== HIGH-RES 300 DPI PRINT RENDERER ====================

func parseHexColor(hexStr string) color.RGBA {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	r, err1 := strconv.ParseUint(s[0:2], 16, 8)
	g, err2 := strconv.ParseUint(s[2:4], 16, 8)
	b, err3 := strconv.ParseUint(s[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}

// drawCoverScaled draws src into dstRect on dst using aspect-fill center cropping
// with bilinear interpolation for crisp print output.
func drawCoverScaled(dst *image.RGBA, dstRect image.Rectangle, src image.Image) {
	drawCoverScaledWithAdjust(dst, dstRect, src, 100, 0, 0, 0, 0, 0)
}

// drawCoverScaledWithAdjust draws src into dstRect on dst with zoom (%), panX/panY (-100..100%), and Exposure/Contrast/Shadows (-100..100).
func drawCoverScaledWithAdjust(dst *image.RGBA, dstRect image.Rectangle, src image.Image, zoomPct, panXPct, panYPct float64, exposure, contrast, shadows int) {
	dstRect = dstRect.Intersect(dst.Bounds())
	dw := dstRect.Dx()
	dh := dstRect.Dy()
	if dw <= 0 || dh <= 0 {
		return
	}

	sb := src.Bounds()
	sw := float64(sb.Dx())
	sh := float64(sb.Dy())
	if sw <= 0 || sh <= 0 {
		return
	}

	zoom := zoomPct / 100.0
	if zoom < 1.0 {
		zoom = 1.0
	}
	if zoom > 5.0 {
		zoom = 5.0
	}

	// Compute center-cropped source region matching dstRect aspect ratio, then apply zoom & pan
	dstAspect := float64(dw) / float64(dh)
	srcAspect := sw / sh

	var baseW, baseH float64
	if srcAspect > dstAspect {
		baseH = sh
		baseW = sh * dstAspect
	} else {
		baseW = sw
		baseH = sw / dstAspect
	}

	cropW := baseW / zoom
	cropH := baseH / zoom
	slackX := sw - cropW
	slackY := sh - cropH
	if slackX < 0 {
		slackX = 0
	}
	if slackY < 0 {
		slackY = 0
	}

	px := math.Max(-100, math.Min(100, panXPct)) / 100.0
	py := math.Max(-100, math.Min(100, panYPct)) / 100.0
	cropX := (slackX / 2.0) * (1.0 - px)
	cropY := (slackY / 2.0) * (1.0 - py)

	// Convert source once to RGBA for fast direct pixel sampling
	var srcRGBA *image.RGBA
	if rgba, ok := src.(*image.RGBA); ok {
		srcRGBA = rgba
	} else {
		srcRGBA = image.NewRGBA(image.Rect(0, 0, sb.Dx(), sb.Dy()))
		for y := 0; y < sb.Dy(); y++ {
			for x := 0; x < sb.Dx(); x++ {
				srcRGBA.Set(x, y, color.RGBAModel.Convert(src.At(sb.Min.X+x, sb.Min.Y+y)))
			}
		}
	}

	maxSX := srcRGBA.Bounds().Dx() - 1
	maxSY := srcRGBA.Bounds().Dy() - 1
	toneLUT := buildFrameToneLUT(FrameCropAdjust{Exposure: exposure, Contrast: contrast, Shadows: shadows})

	for y := 0; y < dh; y++ {
		fy := cropY + (float64(y)+0.5)*cropH/float64(dh) - 0.5
		if fy < 0 {
			fy = 0
		}
		if fy > float64(maxSY) {
			fy = float64(maxSY)
		}
		y0 := int(fy)
		y1 := y0 + 1
		if y1 > maxSY {
			y1 = maxSY
		}
		wy := fy - float64(y0)

		dstOff := (dstRect.Min.Y+y)*dst.Stride + dstRect.Min.X*4
		row0 := y0 * srcRGBA.Stride
		row1 := y1 * srcRGBA.Stride

		for x := 0; x < dw; x++ {
			fx := cropX + (float64(x)+0.5)*cropW/float64(dw) - 0.5
			if fx < 0 {
				fx = 0
			}
			if fx > float64(maxSX) {
				fx = float64(maxSX)
			}
			x0 := int(fx)
			x1 := x0 + 1
			if x1 > maxSX {
				x1 = maxSX
			}
			wx := fx - float64(x0)

			p00 := row0 + x0*4
			p10 := row0 + x1*4
			p01 := row1 + x0*4
			p11 := row1 + x1*4

			w00 := (1 - wx) * (1 - wy)
			w10 := wx * (1 - wy)
			w01 := (1 - wx) * wy
			w11 := wx * wy

			r := float64(srcRGBA.Pix[p00])*w00 + float64(srcRGBA.Pix[p10])*w10 + float64(srcRGBA.Pix[p01])*w01 + float64(srcRGBA.Pix[p11])*w11
			g := float64(srcRGBA.Pix[p00+1])*w00 + float64(srcRGBA.Pix[p10+1])*w10 + float64(srcRGBA.Pix[p01+1])*w01 + float64(srcRGBA.Pix[p11+1])*w11
			b := float64(srcRGBA.Pix[p00+2])*w00 + float64(srcRGBA.Pix[p10+2])*w10 + float64(srcRGBA.Pix[p01+2])*w01 + float64(srcRGBA.Pix[p11+2])*w11
			if toneLUT.active {
				r, g, b = toneLUT.apply(r, g, b)
			}

			dp := dstOff + x*4
			dst.Pix[dp] = clampUint8(r)
			dst.Pix[dp+1] = clampUint8(g)
			dst.Pix[dp+2] = clampUint8(b)
			dst.Pix[dp+3] = 255
		}
	}
}

// setJPEGDPI injects or patches the JFIF APP0 density header so print labs & Photoshop
// read the exact print DPI (e.g., 300 DPI).
func setJPEGDPI(jpegBytes []byte, dpi int) []byte {
	if dpi <= 0 {
		dpi = 300
	}
	if len(jpegBytes) < 4 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return jpegBytes
	}
	// Check if APP0 JFIF already exists right after SOI
	if len(jpegBytes) >= 20 && jpegBytes[2] == 0xFF && jpegBytes[3] == 0xE0 && string(jpegBytes[6:11]) == "JFIF\x00" {
		out := make([]byte, len(jpegBytes))
		copy(out, jpegBytes)
		out[13] = 1 // units = dots per inch
		binary.BigEndian.PutUint16(out[14:16], uint16(dpi))
		binary.BigEndian.PutUint16(out[16:18], uint16(dpi))
		return out
	}
	// Insert a fresh 18-byte JFIF APP0 segment right after SOI (FF D8)
	app0 := []byte{
		0xFF, 0xE0, 0x00, 0x10,
		'J', 'F', 'I', 'F', 0x00,
		0x01, 0x01, // version 1.1
		0x01,       // units = DPI
		0x00, 0x00, // X density
		0x00, 0x00, // Y density
		0x00, 0x00, // no thumbnail
	}
	binary.BigEndian.PutUint16(app0[12:14], uint16(dpi))
	binary.BigEndian.PutUint16(app0[14:16], uint16(dpi))

	out := make([]byte, 0, len(jpegBytes)+len(app0))
	out = append(out, jpegBytes[:2]...)
	out = append(out, app0...)
	out = append(out, jpegBytes[2:]...)
	return out
}

func (s *LayoutStore) ExportPagesWithProgress(ctx context.Context, req LayoutExportRequest, onEvent func(LayoutExportEvent)) (string, error) {
	emit := func(ev LayoutExportEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	outBase := strings.TrimSpace(req.OutputDir)
	if outBase == "" {
		return "", fmt.Errorf("destination folder is required")
	}
	if fi, err := os.Stat(outBase); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("destination folder not found")
	}
	if len(req.Pages) == 0 {
		return "", fmt.Errorf("no pages to export")
	}

	wPx := req.WidthPx
	hPx := req.HeightPx
	if wPx < 100 || hPx < 100 || wPx > 14000 || hPx > 14000 {
		return "", fmt.Errorf("invalid page pixel dimensions (%dx%d)", wPx, hPx)
	}
	dpi := req.DPI
	if dpi < 72 {
		dpi = 300
	}

	targetDir := outBase
	if strings.TrimSpace(req.FolderName) != "" {
		safeFolder := SanitizeFolderName(req.FolderName)
		targetDir = filepath.Join(outBase, safeFolder)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return "", fmt.Errorf("failed to create output folder: %w", err)
		}
	}

	bg := parseHexColor(req.BgColor)
	total := len(req.Pages)
	emit(LayoutExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	for i, page := range req.Pages {
		if ctx != nil && ctx.Err() != nil {
			return targetDir, ctx.Err()
		}

		fileName := fmt.Sprintf("Page_%02d.jpg", i+1)
		emit(LayoutExportEvent{
			Type:     "page",
			Index:    i + 1,
			Total:    total,
			Percent:  (i * 100) / total,
			FileName: fileName,
		})

		canvas := image.NewRGBA(image.Rect(0, 0, wPx, hPx))
		// Fill background color
		for y := 0; y < hPx; y++ {
			row := y * canvas.Stride
			for x := 0; x < wPx; x++ {
				p := row + x*4
				canvas.Pix[p] = bg.R
				canvas.Pix[p+1] = bg.G
				canvas.Pix[p+2] = bg.B
				canvas.Pix[p+3] = 255
			}
		}

		type layoutRenderItem struct {
			isText bool
			z      int
			order  int
			slot   LayoutSlot
			text   LayoutText
		}
		items := make([]layoutRenderItem, 0, len(page.Slots)+len(page.Texts))
		for idx, slot := range page.Slots {
			items = append(items, layoutRenderItem{isText: false, z: slot.Z, order: idx, slot: slot})
		}
		for idx, txt := range page.Texts {
			items = append(items, layoutRenderItem{isText: true, z: txt.Z, order: len(page.Slots) + idx, text: txt})
		}
		sort.SliceStable(items, func(a, b int) bool {
			if items[a].z != items[b].z {
				return items[a].z < items[b].z
			}
			return items[a].order < items[b].order
		})

		for _, it := range items {
			if !it.isText {
				slot := it.slot
				if slot.PhotoID == "" {
					continue
				}
				rec, ok := s.Get(slot.PhotoID)
				if !ok {
					continue
				}
				photoImg, err := decodePhotoUpright(rec.FullPath, rec.Item.IsRaw)
				if err != nil {
					continue
				}
				x0 := int(math.Round((slot.X / 100.0) * float64(wPx)))
				y0 := int(math.Round((slot.Y / 100.0) * float64(hPx)))
				x1 := int(math.Round(((slot.X + slot.W) / 100.0) * float64(wPx)))
				y1 := int(math.Round(((slot.Y + slot.H) / 100.0) * float64(hPx)))
				drawCoverScaledWithAdjust(canvas, image.Rect(x0, y0, x1, y1), photoImg, slot.PhotoZoom, slot.PhotoPanX, slot.PhotoPanY, slot.Exposure, slot.Contrast, slot.Shadows)
			} else {
				txt := it.text
				if txt.StampPNG == "" {
					continue
				}
				stamp, err := decodePNGDataURL(txt.StampPNG)
				if err != nil {
					continue
				}
				x0 := int(math.Round((txt.X / 100.0) * float64(wPx)))
				y0 := int(math.Round((txt.Y / 100.0) * float64(hPx)))
				x1 := int(math.Round(((txt.X + txt.W) / 100.0) * float64(wPx)))
				y1 := int(math.Round(((txt.Y + txt.H) / 100.0) * float64(hPx)))
				compositeStampNRGBA(canvas, stamp, x0, y0, x1-x0, y1-y0, 1.0)
			}
		}

		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 96}); err != nil {
			return targetDir, err
		}
		finalBytes := setJPEGDPI(buf.Bytes(), dpi)

		dstPath := filepath.Join(targetDir, fileName)
		if err := os.WriteFile(dstPath, finalBytes, 0o644); err != nil {
			return targetDir, err
		}

		emit(LayoutExportEvent{
			Type:     "page",
			Index:    i + 1,
			Total:    total,
			Percent:  ((i + 1) * 100) / total,
			FileName: fileName,
		})
	}

	emit(LayoutExportEvent{
		Type:       "done",
		Index:      total,
		Total:      total,
		Percent:    100,
		TargetPath: targetDir,
	})
	return targetDir, nil
}
