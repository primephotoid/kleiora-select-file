package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type WatermarkPhotoItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	IsRaw   bool   `json:"is_raw"`
	Ext     string `json:"ext"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

type watermarkPhotoRecord struct {
	Item        WatermarkPhotoItem
	FullPath    string
	PreviewJPEG []byte
}

type WatermarkConfig struct {
	Text        string `json:"text"`
	Arrangement string `json:"arrangement"` // "col" or "row"
	ColorMode   string `json:"color_mode"`  // "white", "gold", "black"
	Position    string `json:"position"`    // "tl","tc","tr","ml","mc","mr","bl","bc","br"
	TileMode    bool   `json:"tile_mode"`
	SizePct     int    `json:"size_pct"`
	OpacityPct  int    `json:"opacity_pct"`
	MarginPct   int    `json:"margin_pct"`
	ResizeMaxPx int    `json:"resize_max_px"` // 0 = original, else 2048/1600/1200
}

type WatermarkExportRequest struct {
	OutputBaseDir    string `json:"output_base_dir"`
	TargetFolderName string `json:"target_folder_name"`
	Position         string `json:"position"`
	TileMode         bool   `json:"tile_mode"`
	SizePct          int    `json:"size_pct"`
	OpacityPct       int    `json:"opacity_pct"`
	MarginPct        int    `json:"margin_pct"`
	ResizeMaxPx      int    `json:"resize_max_px"`
	StampPNGDataURL  string `json:"stamp_png_data_url"`
}

type WatermarkExportEvent struct {
	Type       string   `json:"type"` // "start", "file", "done", "error"
	Index      int      `json:"index"`
	Total      int      `json:"total"`
	Percent    int      `json:"percent"`
	FileName   string   `json:"file_name,omitempty"`
	TargetPath string   `json:"target_path,omitempty"`
	Exported   int      `json:"exported,omitempty"`
	Skipped    []string `json:"skipped,omitempty"`
	Failed     []string `json:"failed,omitempty"`
	Error      string   `json:"error,omitempty"`
}

type WatermarkStore struct {
	mu      sync.RWMutex
	records map[string]*watermarkPhotoRecord
	order   []string
	nextSeq int
}

func NewWatermarkStore() *WatermarkStore {
	return &WatermarkStore{records: make(map[string]*watermarkPhotoRecord)}
}

func (s *WatermarkStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = make(map[string]*watermarkPhotoRecord)
	s.order = nil
	s.nextSeq = 0
}

func (s *WatermarkStore) Get(id string) (*watermarkPhotoRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	return r, ok
}

func (s *WatermarkStore) ListAll() []WatermarkPhotoItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]WatermarkPhotoItem, 0, len(s.order))
	for _, id := range s.order {
		if rec, ok := s.records[id]; ok {
			items = append(items, rec.Item)
		}
	}
	return items
}

func (s *WatermarkStore) AddFiles(paths []string) (all []WatermarkPhotoItem, added []WatermarkPhotoItem) {
	return s.AddFilesWithProgress(context.Background(), paths, nil)
}

func (s *WatermarkStore) AddFilesWithProgress(ctx context.Context, paths []string, onEvent func(WatermarkExportEvent)) (all []WatermarkPhotoItem, added []WatermarkPhotoItem) {
	emit := func(ev WatermarkExportEvent) {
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
	emit(WatermarkExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	added = make([]WatermarkPhotoItem, 0, total)
	for i, p := range paths {
		if ctx != nil && ctx.Err() != nil {
			break
		}
		clean := filepath.Clean(strings.TrimSpace(p))
		if clean == "" {
			continue
		}
		name := filepath.Base(clean)
		pct := 100
		if total > 0 {
			pct = (i * 100) / total
		}
		emit(WatermarkExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})

		if existingID, exists := existingPaths[strings.ToLower(clean)]; exists {
			if rec, ok := s.Get(existingID); ok {
				added = append(added, rec.Item)
			}
			continue
		}
		if !albumSupportedExts[extUpper(name)] {
			continue
		}
		s.mu.Lock()
		s.nextSeq++
		seq := s.nextSeq
		s.mu.Unlock()

		ext := extUpper(name)
		isRaw := rawExtensions[ext]

		img, err := decodePhotoUpright(clean, isRaw)
		if err != nil {
			continue
		}
		b := img.Bounds()
		prevImg := resizeImage(img, 1200)
		var buf bytes.Buffer
		_ = jpeg.Encode(&buf, prevImg, &jpeg.Options{Quality: 85})

		id := fmt.Sprintf("wm%d", seq)
		rec := &watermarkPhotoRecord{
			Item: WatermarkPhotoItem{
				ID:      id,
				Name:    name,
				RelPath: name,
				IsRaw:   isRaw,
				Ext:     strings.TrimPrefix(ext, "."),
				Width:   b.Dx(),
				Height:  b.Dy(),
			},
			FullPath:    clean,
			PreviewJPEG: buf.Bytes(),
		}

		s.mu.Lock()
		s.records[id] = rec
		s.order = append(s.order, id)
		s.mu.Unlock()
		existingPaths[strings.ToLower(clean)] = id
		added = append(added, rec.Item)

		pctDone := 100
		if total > 0 {
			pctDone = ((i + 1) * 100) / total
		}
		emit(WatermarkExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pctDone, FileName: name})
	}

	all = s.ListAll()
	emit(WatermarkExportEvent{Type: "done", Index: total, Total: total, Percent: 100, Exported: len(added)})
	return all, added
}

func (s *WatermarkStore) ImportFromAlbumStore(album *AlbumStore, ids []string) []WatermarkPhotoItem {
	s.Reset()
	paths := make([]string, 0, len(ids))
	for _, id := range ids {
		if arec, ok := album.Get(id); ok {
			paths = append(paths, arec.FullPath)
		}
	}
	all, _ := s.AddFiles(paths)
	return all
}

// ==================== PERSISTENT WATERMARK CONFIG ====================

func watermarkConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "KleioraFlow", "watermark.json")
}

func defaultWatermarkConfig() WatermarkConfig {
	return WatermarkConfig{
		Text:        "kleiora.grads",
		Arrangement: "col",
		ColorMode:   "white",
		Position:    "bc",
		TileMode:    false,
		SizePct:     18,
		OpacityPct:  88,
		MarginPct:   4,
		ResizeMaxPx: 2048,
	}
}

func loadWatermarkConfig() WatermarkConfig {
	def := defaultWatermarkConfig()
	p := watermarkConfigPath()
	if p == "" {
		return def
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return def
	}
	var cfg WatermarkConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return def
	}
	if cfg.Arrangement != "row" {
		cfg.Arrangement = "col"
	}
	if cfg.ColorMode != "gold" && cfg.ColorMode != "black" {
		cfg.ColorMode = "white"
	}
	if cfg.Position == "" {
		cfg.Position = "bc"
	}
	if cfg.SizePct < 5 || cfg.SizePct > 60 {
		cfg.SizePct = 18
	}
	if cfg.OpacityPct < 10 || cfg.OpacityPct > 100 {
		cfg.OpacityPct = 88
	}
	if cfg.MarginPct < 0 || cfg.MarginPct > 25 {
		cfg.MarginPct = 4
	}
	if cfg.ResizeMaxPx < 0 || cfg.ResizeMaxPx > 12000 {
		cfg.ResizeMaxPx = 2048
	}
	return cfg
}

func saveWatermarkConfig(cfg WatermarkConfig) error {
	p := watermarkConfigPath()
	if p == "" {
		return fmt.Errorf("config directory unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// ==================== HIGH-QUALITY WATERMARK COMPOSITOR ====================

func decodePNGDataURL(dataURL string) (*image.NRGBA, error) {
	raw := strings.TrimSpace(dataURL)
	if idx := strings.Index(raw, ","); idx >= 0 {
		raw = raw[idx+1:]
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid watermark stamp encoding: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(decoded))
	if err != nil {
		return nil, fmt.Errorf("invalid watermark PNG: %w", err)
	}
	if nrgba, ok := img.(*image.NRGBA); ok {
		return nrgba, nil
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)))
		}
	}
	return out, nil
}

func imageToRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min.X == 0 && rgba.Bounds().Min.Y == 0 {
		// Copy so we never mutate cached buffers
		cp := image.NewRGBA(rgba.Rect)
		copy(cp.Pix, rgba.Pix)
		return cp
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.Set(x, y, color.RGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)))
		}
	}
	return dst
}

func resizeImageBilinear(src image.Image, maxDim int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if maxDim <= 0 || (sw <= maxDim && sh <= maxDim) {
		return imageToRGBA(src)
	}
	dw, dh := sw, sh
	if sw >= sh {
		dw = maxDim
		dh = int(math.Round(float64(sh) * float64(maxDim) / float64(sw)))
	} else {
		dh = maxDim
		dw = int(math.Round(float64(sw) * float64(maxDim) / float64(sh)))
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	drawCoverScaled(dst, dst.Bounds(), src)
	return dst
}

// compositeStampNRGBA blends a non-premultiplied transparent PNG stamp onto dst at targetRect
// with bilinear interpolation and multiplicative opacity (0.0-1.0).
func compositeStampNRGBA(dst *image.RGBA, stamp *image.NRGBA, dstX, dstY, dstW, dstH int, opacity float64) {
	if dstW <= 0 || dstH <= 0 || opacity <= 0 {
		return
	}
	sb := stamp.Bounds()
	sw := sb.Dx()
	sh := sb.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}

	db := dst.Bounds()
	maxSX := sw - 1
	maxSY := sh - 1

	for y := 0; y < dstH; y++ {
		dy := dstY + y
		if dy < db.Min.Y || dy >= db.Max.Y {
			continue
		}
		fy := (float64(y)+0.5)*float64(sh)/float64(dstH) - 0.5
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

		row0 := y0 * stamp.Stride
		row1 := y1 * stamp.Stride
		dstRow := (dy - db.Min.Y) * dst.Stride

		for x := 0; x < dstW; x++ {
			dx := dstX + x
			if dx < db.Min.X || dx >= db.Max.X {
				continue
			}
			fx := (float64(x)+0.5)*float64(sw)/float64(dstW) - 0.5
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

			a00 := float64(stamp.Pix[p00+3]) * w00
			a10 := float64(stamp.Pix[p10+3]) * w10
			a01 := float64(stamp.Pix[p01+3]) * w01
			a11 := float64(stamp.Pix[p11+3]) * w11
			aSum := a00 + a10 + a01 + a11
			if aSum <= 0.5 {
				continue
			}

			// Alpha-weighted RGB interpolation prevents dark fringes along transparent edges
			sr := (float64(stamp.Pix[p00])*a00 + float64(stamp.Pix[p10])*a10 + float64(stamp.Pix[p01])*a01 + float64(stamp.Pix[p11])*a11) / aSum
			sg := (float64(stamp.Pix[p00+1])*a00 + float64(stamp.Pix[p10+1])*a10 + float64(stamp.Pix[p01+1])*a01 + float64(stamp.Pix[p11+1])*a11) / aSum
			sbVal := (float64(stamp.Pix[p00+2])*a00 + float64(stamp.Pix[p10+2])*a10 + float64(stamp.Pix[p01+2])*a01 + float64(stamp.Pix[p11+2])*a11) / aSum

			alpha := (aSum / 255.0) * opacity
			if alpha > 1 {
				alpha = 1
			}
			inv := 1.0 - alpha

			dp := dstRow + (dx-db.Min.X)*4
			dst.Pix[dp] = uint8(math.Round(float64(dst.Pix[dp])*inv + sr*alpha))
			dst.Pix[dp+1] = uint8(math.Round(float64(dst.Pix[dp+1])*inv + sg*alpha))
			dst.Pix[dp+2] = uint8(math.Round(float64(dst.Pix[dp+2])*inv + sbVal*alpha))
			dst.Pix[dp+3] = 255
		}
	}
}

func applyWatermarkToImage(img image.Image, stamp *image.NRGBA, req WatermarkExportRequest) *image.RGBA {
	canvas := resizeImageBilinear(img, req.ResizeMaxPx)
	cw := canvas.Bounds().Dx()
	ch := canvas.Bounds().Dy()

	sizePct := req.SizePct
	if sizePct < 5 {
		sizePct = 18
	}
	opacity := float64(req.OpacityPct) / 100.0
	if opacity <= 0 || opacity > 1 {
		opacity = 0.88
	}
	marginPct := req.MarginPct
	if marginPct < 0 {
		marginPct = 4
	}

	sw := stamp.Bounds().Dx()
	sh := stamp.Bounds().Dy()
	if sw <= 0 || sh <= 0 {
		return canvas
	}

	targetW := int(math.Round(float64(cw) * (float64(sizePct) / 100.0)))
	if targetW < 24 {
		targetW = 24
	}
	targetH := int(math.Round(float64(targetW) * float64(sh) / float64(sw)))
	if targetH < 12 {
		targetH = 12
	}

	if req.TileMode {
		// 3x3 tiled grid across the image
		tileW := int(math.Round(float64(targetW) * 0.82))
		tileH := int(math.Round(float64(tileW) * float64(sh) / float64(sw)))
		for row := 0; row < 3; row++ {
			cy := ((row*2 + 1) * ch) / 6
			for col := 0; col < 3; col++ {
				cx := ((col*2 + 1) * cw) / 6
				compositeStampNRGBA(canvas, stamp, cx-tileW/2, cy-tileH/2, tileW, tileH, opacity)
			}
		}
		return canvas
	}

	marginX := int(math.Round(float64(cw) * (float64(marginPct) / 100.0)))
	marginY := int(math.Round(float64(ch) * (float64(marginPct) / 100.0)))

	pos := req.Position
	if len(pos) != 2 {
		pos = "bc"
	}

	var x, y int
	switch pos[1] {
	case 'l':
		x = marginX
	case 'r':
		x = cw - marginX - targetW
	default: // 'c'
		x = (cw - targetW) / 2
	}

	switch pos[0] {
	case 't':
		y = marginY
	case 'm':
		y = (ch - targetH) / 2
	default: // 'b'
		y = ch - marginY - targetH
	}

	compositeStampNRGBA(canvas, stamp, x, y, targetW, targetH, opacity)
	return canvas
}

func (s *WatermarkStore) ExportWatermarkedWithProgress(ctx context.Context, req WatermarkExportRequest, onEvent func(WatermarkExportEvent)) (WatermarkExportEvent, error) {
	emit := func(ev WatermarkExportEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	outBase := strings.TrimSpace(req.OutputBaseDir)
	if outBase == "" {
		return WatermarkExportEvent{}, fmt.Errorf("destination folder is required")
	}
	if fi, err := os.Stat(outBase); err != nil || !fi.IsDir() {
		return WatermarkExportEvent{}, fmt.Errorf("destination folder not found")
	}

	stamp, err := decodePNGDataURL(req.StampPNGDataURL)
	if err != nil {
		return WatermarkExportEvent{}, err
	}

	items := s.ListAll()
	if len(items) == 0 {
		return WatermarkExportEvent{}, fmt.Errorf("no photos added to watermark")
	}

	safeFolder := SanitizeFolderName(req.TargetFolderName)
	if strings.TrimSpace(req.TargetFolderName) == "" {
		safeFolder = "WATERMARK - kleiora.grads"
	}
	targetDir := filepath.Join(outBase, safeFolder)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return WatermarkExportEvent{}, fmt.Errorf("failed to create output folder: %w", err)
	}

	total := len(items)
	emit(WatermarkExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	var exported int
	skipped := []string{}
	failed := []string{}

	for i, item := range items {
		if ctx != nil && ctx.Err() != nil {
			return WatermarkExportEvent{Type: "done", TargetPath: targetDir, Exported: exported, Skipped: skipped, Failed: failed}, ctx.Err()
		}

		base := strings.TrimSuffix(item.Name, filepath.Ext(item.Name))
		outName := base + ".jpg"
		emit(WatermarkExportEvent{
			Type:     "file",
			Index:    i + 1,
			Total:    total,
			Percent:  (i * 100) / total,
			FileName: item.Name,
		})

		dstPath := filepath.Join(targetDir, outName)
		if _, statErr := os.Stat(dstPath); statErr == nil {
			skipped = append(skipped, outName)
			emit(WatermarkExportEvent{
				Type:     "file",
				Index:    i + 1,
				Total:    total,
				Percent:  ((i + 1) * 100) / total,
				FileName: item.Name,
			})
			continue
		}

		rec, ok := s.Get(item.ID)
		if !ok {
			failed = append(failed, item.Name)
			continue
		}
		img, err := decodePhotoUpright(rec.FullPath, rec.Item.IsRaw)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", item.Name, err))
			continue
		}

		outImg := applyWatermarkToImage(img, stamp, req)
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: 92}); err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", item.Name, err))
			continue
		}
		if err := os.WriteFile(dstPath, buf.Bytes(), 0o644); err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", item.Name, err))
			continue
		}

		exported++
		emit(WatermarkExportEvent{
			Type:     "file",
			Index:    i + 1,
			Total:    total,
			Percent:  ((i + 1) * 100) / total,
			FileName: item.Name,
		})
	}

	doneEv := WatermarkExportEvent{
		Type:       "done",
		Index:      total,
		Total:      total,
		Percent:    100,
		TargetPath: targetDir,
		Exported:   exported,
		Skipped:    skipped,
		Failed:     failed,
	}
	emit(doneEv)
	return doneEv, nil
}
