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
	"strconv"
	"strings"
	"sync"
)

type LayoutSlot struct {
	X       float64 `json:"x"` // percentage 0-100
	Y       float64 `json:"y"` // percentage 0-100
	W       float64 `json:"w"` // percentage 0-100
	H       float64 `json:"h"` // percentage 0-100
	PhotoID string  `json:"photo_id,omitempty"`
}

type LayoutPage struct {
	Slots []LayoutSlot `json:"slots"`
}

type LayoutTemplate struct {
	Name  string       `json:"name"`
	Slots []LayoutSlot `json:"slots"`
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
	Item      LayoutPhotoItem
	FullPath  string
	ThumbJPEG []byte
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
	s.mu.RLock()
	existingPaths := make(map[string]string, len(s.records))
	for id, rec := range s.records {
		existingPaths[strings.ToLower(filepath.Clean(rec.FullPath))] = id
	}
	s.mu.RUnlock()

	added = make([]LayoutPhotoItem, 0, len(paths))
	for _, p := range paths {
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" {
			continue
		}
		if existingID, exists := existingPaths[strings.ToLower(clean)]; exists {
			if rec, ok := s.Get(existingID); ok {
				added = append(added, rec.Item)
			}
			continue
		}
		if !albumSupportedExts[extUpper(filepath.Base(clean))] {
			continue
		}
		s.mu.Lock()
		s.nextSeq++
		seq := s.nextSeq
		s.mu.Unlock()

		rec, err := loadLayoutPhotoRecord(filepath.Dir(clean), clean, seq)
		if err != nil {
			continue
		}
		s.mu.Lock()
		s.records[rec.Item.ID] = rec
		s.order = append(s.order, rec.Item.ID)
		s.mu.Unlock()
		existingPaths[strings.ToLower(clean)] = rec.Item.ID
		added = append(added, rec.Item)
	}
	return s.ListAll(), added
}

func (s *LayoutStore) Get(id string) (*layoutPhotoRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	return r, ok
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
	thumb := resizeImage(img, 420)
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, thumb, &jpeg.Options{Quality: 82})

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

	// Compute center-cropped source region matching dstRect aspect ratio
	dstAspect := float64(dw) / float64(dh)
	srcAspect := sw / sh

	var cropX, cropY, cropW, cropH float64
	if srcAspect > dstAspect {
		cropH = sh
		cropW = sh * dstAspect
		cropX = (sw - cropW) / 2.0
		cropY = 0
	} else {
		cropW = sw
		cropH = sw / dstAspect
		cropX = 0
		cropY = (sh - cropH) / 2.0
	}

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

			dp := dstOff + x*4
			dst.Pix[dp] = uint8(math.Round(r))
			dst.Pix[dp+1] = uint8(math.Round(g))
			dst.Pix[dp+2] = uint8(math.Round(b))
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

	safeFolder := SanitizeFolderName(req.FolderName)
	targetDir := filepath.Join(outBase, safeFolder)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create output folder: %w", err)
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

		for _, slot := range page.Slots {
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
			drawCoverScaled(canvas, image.Rect(x0, y0, x1, y1), photoImg)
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
