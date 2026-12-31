package main

import (
	"bytes"
	"context"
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

// FrameHole defines the transparent cutout region detected inside a frame PNG.
type FrameHole struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// FrameTemplateInfo describes an uploaded transparent PNG frame overlay.
type FrameTemplateInfo struct {
	Orient string    `json:"orient"` // "portrait" or "landscape"
	Path   string    `json:"path"`
	Name   string    `json:"name"`
	Width  int       `json:"width"`
	Height int       `json:"height"`
	Hole   FrameHole `json:"hole"`
}

type frameTemplateRecord struct {
	Info     FrameTemplateInfo
	Image    *image.NRGBA
	PNGBytes []byte
}

// FramePhotoItem represents one loaded photo in the Photo Frame workspace.
type FramePhotoItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	IsRaw   bool   `json:"is_raw"`
	Ext     string `json:"ext"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Orient  string `json:"orient"` // "portrait" or "landscape"
}

type framePhotoRecord struct {
	Item        FramePhotoItem
	FullPath    string
	PreviewJPEG []byte
}

// FrameLayerAdjust stores zoom (%) and pan offsets (% of paper dimensions) for a frame PNG overlay.
type FrameLayerAdjust struct {
	Zoom int     `json:"zoom"`  // 50..200 (100 = default)
	PanX float64 `json:"pan_x"` // -50..50
	PanY float64 `json:"pan_y"` // -50..50
}

// FrameConfig persists the user's selected PNG frame paths, print preferences, and frame layer adjustments.
type FrameConfig struct {
	ConfigVersion int              `json:"config_version"` // 2 = defaults FrameFitMode to "fit" (Utuh)
	PortraitPath  string           `json:"portrait_path"`
	LandscapePath string           `json:"landscape_path"`
	PrintPreset   string           `json:"print_preset"`   // "frame", "4R", "5R", "8R", "8RS", "10R", "10RS", "12R", "A4", "custom"
	PrintShortIn  float64          `json:"print_short_in"` // canonical short edge in inches
	PrintLongIn   float64          `json:"print_long_in"`  // canonical long edge in inches
	PrintDPI      int              `json:"print_dpi"`
	FrameFitMode  string           `json:"frame_fit_mode"` // "fit" (Utuh, default) or "cover" (Penuh)
	FrameAdjustP  FrameLayerAdjust `json:"frame_adj_p"`
	FrameAdjustL  FrameLayerAdjust `json:"frame_adj_l"`
}

// FrameCropAdjust stores per-photo crop zoom (%), pan offsets (% of hole dimensions),
// rotation (0/90/180/270 + fine straighten -45..+45 deg), and lighting adjustments (-100..100).
type FrameCropAdjust struct {
	Zoom       int     `json:"zoom"`       // 50..300 (100 = cover default)
	PanX       float64 `json:"pan_x"`      // -80..80
	PanY       float64 `json:"pan_y"`      // -80..80
	Rotate90   int     `json:"rotate_90"`  // 0, 90, 180, 270 CW
	Straighten float64 `json:"straighten"` // -45..+45 CW
	Exposure   int     `json:"exposure"`   // -100..100
	Contrast   int     `json:"contrast"`   // -100..100
	Shadows    int     `json:"shadows"`    // -100..100
}

// FrameProjectPhoto stores one photo path and its Photo Frame edit parameters.
type FrameProjectPhoto struct {
	Path   string          `json:"path"`
	Adjust FrameCropAdjust `json:"adjust"`
}

// FrameProject serializes a full Photo Frame workspace to disk (.kframe / .json).
type FrameProject struct {
	Version int                 `json:"version"`
	Config  FrameConfig         `json:"config"`
	Photos  []FrameProjectPhoto `json:"photos"`
}

// FrameExportRequest carries all parameters needed to batch-export framed JPGs.
type FrameExportRequest struct {
	OutputDir    string                     `json:"output_dir"`
	FolderName   string                     `json:"folder_name"`
	PrintPreset  string                     `json:"print_preset"`
	PrintShortIn float64                    `json:"print_short_in"`
	PrintLongIn  float64                    `json:"print_long_in"`
	PrintDPI     int                        `json:"print_dpi"`
	FrameFitMode string                     `json:"frame_fit_mode"`
	FrameAdjustP FrameLayerAdjust           `json:"frame_adj_p"`
	FrameAdjustL FrameLayerAdjust           `json:"frame_adj_l"`
	Adjustments  map[string]FrameCropAdjust `json:"adjustments"`
}

// FrameExportEvent streams load/export progress and results over NDJSON.
type FrameExportEvent struct {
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

// FrameStore manages loaded photos and Portrait/Landscape PNG frame overlays in memory.
type FrameStore struct {
	mu             sync.RWMutex
	records        map[string]*framePhotoRecord
	order          []string
	nextSeq        int
	portraitFrame  *frameTemplateRecord
	landscapeFrame *frameTemplateRecord
}

var printPresetsIn = map[string][2]float64{
	"4R":   {4, 6},
	"5R":   {5, 7},
	"8R":   {8, 10},
	"8RS":  {8, 12},
	"10R":  {10, 12},
	"10RS": {10, 15},
	"12R":  {12, 16},
	"A4":   {8.27, 11.69},
}

// NewFrameStore creates an empty Photo Frame store.
func NewFrameStore() *FrameStore {
	return &FrameStore{records: make(map[string]*framePhotoRecord)}
}

// Reset clears loaded photos from the workspace while keeping selected frame templates intact.
func (s *FrameStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = make(map[string]*framePhotoRecord)
	s.order = nil
	s.nextSeq = 0
}

// Get returns a loaded photo record by ID.
func (s *FrameStore) Get(id string) (*framePhotoRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	return r, ok
}

// ListAll returns all loaded photo items in insertion order.
func (s *FrameStore) ListAll() []FramePhotoItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]FramePhotoItem, 0, len(s.order))
	for _, id := range s.order {
		if rec, ok := s.records[id]; ok {
			items = append(items, rec.Item)
		}
	}
	return items
}

// AddFiles decodes and registers photo files without streaming progress.
func (s *FrameStore) AddFiles(paths []string) (all []FramePhotoItem, added []FramePhotoItem) {
	return s.AddFilesWithProgress(context.Background(), paths, nil)
}

// AddFilesWithProgress decodes RAW/JPG/PNG files into upright previews and emits progress events.
func (s *FrameStore) AddFilesWithProgress(ctx context.Context, paths []string, onEvent func(FrameExportEvent)) (all []FramePhotoItem, added []FramePhotoItem) {
	emit := func(ev FrameExportEvent) {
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
	emit(FrameExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	added = make([]FramePhotoItem, 0, total)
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
		emit(FrameExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pct, FileName: name})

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
		w, h := b.Dx(), b.Dy()
		orient := "landscape"
		if h > w {
			orient = "portrait"
		}

		prevImg := resizeImage(img, 1200)
		var buf bytes.Buffer
		_ = jpeg.Encode(&buf, prevImg, &jpeg.Options{Quality: 85})

		id := fmt.Sprintf("fr%d", seq)
		rec := &framePhotoRecord{
			Item: FramePhotoItem{
				ID:      id,
				Name:    name,
				RelPath: name,
				IsRaw:   isRaw,
				Ext:     strings.TrimPrefix(ext, "."),
				Width:   w,
				Height:  h,
				Orient:  orient,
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
		emit(FrameExportEvent{Type: "file", Index: i + 1, Total: total, Percent: pctDone, FileName: name})
	}

	all = s.ListAll()
	emit(FrameExportEvent{Type: "done", Index: total, Total: total, Percent: 100, Exported: len(added)})
	return all, added
}

// ImportFromAlbumStore replaces Photo Frame photos with selected IDs from Album Select.
func (s *FrameStore) ImportFromAlbumStore(album *AlbumStore, ids []string) []FramePhotoItem {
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

// LoadFrameFromPath reads a transparent PNG file from disk, detects its cutout hole,
// and stores it for Portrait or Landscape pairing.
func (s *FrameStore) LoadFrameFromPath(orient, filePath string) (*FrameTemplateInfo, error) {
	clean := filepath.Clean(strings.TrimSpace(filePath))
	if clean == "" {
		return nil, fmt.Errorf("frame path is empty")
	}
	raw, err := os.ReadFile(clean)
	if err != nil {
		return nil, fmt.Errorf("failed to read frame PNG: %w", err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid PNG frame file: %w", err)
	}
	nrgba := imageToNRGBA(decoded)
	b := nrgba.Bounds()
	hole := detectTransparentHole(nrgba)

	normOrient := "portrait"
	if strings.EqualFold(orient, "landscape") || strings.EqualFold(orient, "l") {
		normOrient = "landscape"
	}

	rec := &frameTemplateRecord{
		Info: FrameTemplateInfo{
			Orient: normOrient,
			Path:   clean,
			Name:   filepath.Base(clean),
			Width:  b.Dx(),
			Height: b.Dy(),
			Hole:   hole,
		},
		Image:    nrgba,
		PNGBytes: raw,
	}

	s.mu.Lock()
	if normOrient == "landscape" {
		s.landscapeFrame = rec
	} else {
		s.portraitFrame = rec
	}
	s.mu.Unlock()

	infoCopy := rec.Info
	return &infoCopy, nil
}

// ClearFrame removes the stored Portrait or Landscape PNG frame template.
func (s *FrameStore) ClearFrame(orient string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.EqualFold(orient, "landscape") || strings.EqualFold(orient, "l") {
		s.landscapeFrame = nil
	} else {
		s.portraitFrame = nil
	}
}

// GetFrame returns a copy of the loaded frame template record for the given orientation.
func (s *FrameStore) GetFrame(orient string) (*frameTemplateRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var rec *frameTemplateRecord
	if strings.EqualFold(orient, "landscape") || strings.EqualFold(orient, "l") {
		rec = s.landscapeFrame
	} else {
		rec = s.portraitFrame
	}
	if rec == nil {
		return nil, false
	}
	return rec, true
}

// ExportProject builds a serializable project snapshot from current store photos + adjustments + config.
func (s *FrameStore) ExportProject(cfg FrameConfig, adjustments map[string]FrameCropAdjust) FrameProject {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if p := s.portraitFrame; p != nil {
		cfg.PortraitPath = p.Info.Path
	}
	if l := s.landscapeFrame; l != nil {
		cfg.LandscapePath = l.Info.Path
	}
	cfg = normalizeFrameConfig(cfg)

	photos := make([]FrameProjectPhoto, 0, len(s.order))
	for _, id := range s.order {
		rec, ok := s.records[id]
		if !ok {
			continue
		}
		adj := FrameCropAdjust{Zoom: 100}
		if adjustments != nil {
			if a, exists := adjustments[id]; exists {
				adj = a
			}
		}
		photos = append(photos, FrameProjectPhoto{
			Path:   rec.FullPath,
			Adjust: adj,
		})
	}
	return FrameProject{
		Version: 1,
		Config:  cfg,
		Photos:  photos,
	}
}

// ImportProject restores frame templates, print config, photos, and per-photo adjustments from a saved project.
func (s *FrameStore) ImportProject(proj FrameProject) (FrameConfig, []FramePhotoItem, map[string]FrameCropAdjust) {
	s.Reset()
	s.ClearFrame("portrait")
	s.ClearFrame("landscape")

	cfg := normalizeFrameConfig(proj.Config)
	if cfg.PortraitPath != "" {
		if _, err := s.LoadFrameFromPath("portrait", cfg.PortraitPath); err != nil {
			cfg.PortraitPath = ""
		}
	}
	if cfg.LandscapePath != "" {
		if _, err := s.LoadFrameFromPath("landscape", cfg.LandscapePath); err != nil {
			cfg.LandscapePath = ""
		}
	}

	paths := make([]string, 0, len(proj.Photos))
	adjByPath := make(map[string]FrameCropAdjust, len(proj.Photos))
	for _, p := range proj.Photos {
		clean := filepath.Clean(strings.TrimSpace(p.Path))
		if clean == "" {
			continue
		}
		paths = append(paths, clean)
		adjByPath[strings.ToLower(clean)] = p.Adjust
	}
	all, _ := s.AddFiles(paths)

	outAdj := make(map[string]FrameCropAdjust, len(all))
	s.mu.RLock()
	for _, item := range all {
		if rec, ok := s.records[item.ID]; ok {
			if a, exists := adjByPath[strings.ToLower(filepath.Clean(rec.FullPath))]; exists {
				outAdj[item.ID] = a
			}
		}
	}
	s.mu.RUnlock()

	_ = saveFrameConfig(cfg)
	return cfg, all, outAdj
}

// GetTemplateInfos returns metadata for both Portrait and Landscape loaded frames.
func (s *FrameStore) GetTemplateInfos() (portrait *FrameTemplateInfo, landscape *FrameTemplateInfo) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.portraitFrame != nil {
		cp := s.portraitFrame.Info
		portrait = &cp
	}
	if s.landscapeFrame != nil {
		cp := s.landscapeFrame.Info
		landscape = &cp
	}
	return portrait, landscape
}

// ==================== PERSISTENT FRAME CONFIG ====================

func frameConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "KleioraFlow", "frame_config.json")
}

func normalizeFrameLayerAdjust(adj FrameLayerAdjust) FrameLayerAdjust {
	if adj.Zoom < 50 || adj.Zoom > 200 {
		adj.Zoom = 100
	}
	adj.PanX = math.Max(-50, math.Min(50, adj.PanX))
	adj.PanY = math.Max(-50, math.Min(50, adj.PanY))
	return adj
}

func defaultFrameConfig() FrameConfig {
	return FrameConfig{
		ConfigVersion: 2,
		PrintPreset:   "10R",
		PrintShortIn:  10,
		PrintLongIn:   12,
		PrintDPI:      300,
		FrameFitMode:  "fit",
		FrameAdjustP:  FrameLayerAdjust{Zoom: 100},
		FrameAdjustL:  FrameLayerAdjust{Zoom: 100},
	}
}

func normalizeFrameConfig(cfg FrameConfig) FrameConfig {
	if cfg.ConfigVersion < 2 {
		cfg.FrameFitMode = "fit"
		cfg.ConfigVersion = 2
	}
	if cfg.PrintPreset == "" {
		cfg.PrintPreset = "10R"
	}
	if vals, ok := printPresetsIn[cfg.PrintPreset]; ok {
		cfg.PrintShortIn = vals[0]
		cfg.PrintLongIn = vals[1]
	} else if cfg.PrintPreset != "frame" {
		if cfg.PrintShortIn <= 0 {
			cfg.PrintShortIn = 10
		}
		if cfg.PrintLongIn <= 0 {
			cfg.PrintLongIn = 12
		}
	}
	if cfg.PrintDPI < 72 || cfg.PrintDPI > 1200 {
		cfg.PrintDPI = 300
	}
	if cfg.FrameFitMode != "cover" {
		cfg.FrameFitMode = "fit"
	}
	cfg.FrameAdjustP = normalizeFrameLayerAdjust(cfg.FrameAdjustP)
	cfg.FrameAdjustL = normalizeFrameLayerAdjust(cfg.FrameAdjustL)
	return cfg
}

func loadFrameConfig() FrameConfig {
	def := defaultFrameConfig()
	p := frameConfigPath()
	if p == "" {
		return def
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return def
	}
	var cfg FrameConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return def
	}
	return normalizeFrameConfig(cfg)
}

func saveFrameConfig(cfg FrameConfig) error {
	p := frameConfigPath()
	if p == "" {
		return nil
	}
	cfg = normalizeFrameConfig(cfg)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// ==================== IMAGE COMPOSITION & EXPORT ====================

func clampUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func imageToNRGBA(src image.Image) *image.NRGBA {
	if nrgba, ok := src.(*image.NRGBA); ok {
		return nrgba
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.Set(x, y, color.NRGBAModel.Convert(src.At(b.Min.X+x, b.Min.Y+y)))
		}
	}
	return dst
}

// detectTransparentHole scans the PNG alpha channel to find the bounding box of the
// transparent cutout window. Falls back to the full frame bounds when no clear cutout exists.
func detectTransparentHole(img image.Image) FrameHole {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return FrameHole{}
	}
	nrgba := imageToNRGBA(img)

	step := 1
	if w > 1200 || h > 1200 {
		step = 2
	}

	minX, minY := w, h
	maxX, maxY := -1, -1
	found := false

	for y := 0; y < h; y += step {
		rowOff := y * nrgba.Stride
		for x := 0; x < w; x += step {
			a := nrgba.Pix[rowOff+x*4+3]
			if a < 20 {
				found = true
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}

	if !found || (maxX-minX+1) < int(float64(w)*0.15) || (maxY-minY+1) < int(float64(h)*0.15) {
		return FrameHole{X: 0, Y: 0, W: w, H: h}
	}

	return FrameHole{
		X: minX,
		Y: minY,
		W: maxX - minX + 1,
		H: maxY - minY + 1,
	}
}

// computeFrameTargetDimensions calculates output pixel size in inches * DPI,
// automatically orienting short vs long edge to match Portrait vs Landscape photos.
func computeFrameTargetDimensions(preset string, shortIn, longIn float64, dpi int, frameW, frameH int, isPortrait bool) (int, int) {
	if dpi < 72 || dpi > 1200 {
		dpi = 300
	}
	if preset == "frame" {
		if frameW <= 0 || frameH <= 0 {
			return 3000, 3600
		}
		return frameW, frameH
	}
	if vals, ok := printPresetsIn[preset]; ok {
		shortIn, longIn = vals[0], vals[1]
	}
	if shortIn <= 0 {
		shortIn = 10
	}
	if longIn <= 0 {
		longIn = 12
	}
	pxA := int(math.Round(shortIn * float64(dpi)))
	pxB := int(math.Round(longIn * float64(dpi)))
	if pxA < 200 {
		pxA = 200
	}
	if pxB < 200 {
		pxB = 200
	}
	shortPx := pxA
	longPx := pxB
	if longPx < shortPx {
		shortPx, longPx = longPx, shortPx
	}
	if isPortrait {
		return shortPx, longPx
	}
	return longPx, shortPx
}

type frameToneLUT struct {
	active       bool
	expLUT       [256]float64
	shadowWeight [256]float64
	shadows      float64
	cFactor      float64
}

func buildFrameToneLUT(adj FrameCropAdjust) frameToneLUT {
	exp := math.Max(-100, math.Min(100, float64(adj.Exposure)))
	con := math.Max(-100, math.Min(100, float64(adj.Contrast)))
	shd := math.Max(-100, math.Min(100, float64(adj.Shadows)))

	var lut frameToneLUT
	if exp == 0 && con == 0 && shd == 0 {
		return lut
	}
	lut.active = true
	lut.shadows = shd
	lut.cFactor = 1.0 + (con/100.0)*0.65

	for i := 0; i < 256; i++ {
		v := float64(i) / 255.0
		if exp > 0 {
			p := 1.0 + (exp/100.0)*1.65
			v = 1.0 - math.Pow(1.0-v, p)
		} else if exp < 0 {
			p := 1.0 + (-exp/100.0)*1.65
			v = math.Pow(v, p)
		}
		lut.expLUT[i] = v

		luma := float64(i) / 255.0
		t := 1.0 - luma/0.75
		if t < 0 {
			t = 0
		}
		lut.shadowWeight[i] = math.Pow(t, 1.6)
	}
	return lut
}

func (lut *frameToneLUT) apply(r, g, b float64) (float64, float64, float64) {
	if !lut.active {
		return r, g, b
	}
	ri := clampUint8(r)
	gi := clampUint8(g)
	bi := clampUint8(b)

	fr := lut.expLUT[ri]
	fg := lut.expLUT[gi]
	fb := lut.expLUT[bi]

	if lut.shadows != 0 {
		luma := 0.299*fr + 0.587*fg + 0.114*fb
		li := int(math.Round(luma * 255.0))
		if li < 0 {
			li = 0
		} else if li > 255 {
			li = 255
		}
		w := lut.shadowWeight[li]
		if lut.shadows > 0 {
			if luma > 0.001 {
				boost := (lut.shadows / 100.0) * 0.55 * w * (1.0 - luma) * (0.25 + 0.75*math.Sqrt(luma))
				gain := 1.0 + boost/luma
				fr = math.Min(1.0, fr*gain)
				fg = math.Min(1.0, fg*gain)
				fb = math.Min(1.0, fb*gain)
			}
		} else {
			mul := 1.0 - ((-lut.shadows/100.0)*0.55*w)
			fr *= mul
			fg *= mul
			fb *= mul
		}
	}

	if lut.cFactor != 1.0 {
		fr = 0.5 + (fr-0.5)*lut.cFactor
		fg = 0.5 + (fg-0.5)*lut.cFactor
		fb = 0.5 + (fb-0.5)*lut.cFactor
	}

	return fr * 255.0, fg * 255.0, fb * 255.0
}

// drawPhotoInHole renders src into dst clipped strictly to holeRect using Cover scaling,
// optional zoom (50..300%), pan offsets (% of hole width/height), rotation/straighten, and light adjustments.
func drawPhotoInHole(dst *image.RGBA, hx, hy, hw, hh float64, src image.Image, adj FrameCropAdjust) {
	if hw <= 0 || hh <= 0 {
		return
	}
	zoom := adj.Zoom
	if zoom < 50 || zoom > 300 {
		zoom = 100
	}
	panX := math.Max(-80, math.Min(80, adj.PanX))
	panY := math.Max(-80, math.Min(80, adj.PanY))
	r90 := ((adj.Rotate90 % 360) + 360) % 360
	r90 = ((r90 + 45) / 90 * 90) % 360
	straighten := math.Max(-45, math.Min(45, adj.Straighten))
	totalDeg := float64(r90) + straighten

	sb := src.Bounds()
	sw, sh := float64(sb.Dx()), float64(sb.Dy())
	if sw <= 0 || sh <= 0 {
		return
	}

	holeAspect := hw / hh
	effAspect := sw / sh
	if r90 == 90 || r90 == 270 {
		effAspect = sh / sw
	}

	var baseW, baseH float64
	if effAspect > holeAspect {
		baseH = hh
		baseW = baseH * effAspect
	} else {
		baseW = hw
		baseH = baseW / effAspect
	}

	zoomScale := float64(zoom) / 100.0
	var unrotW, unrotH float64
	if r90 == 90 || r90 == 270 {
		unrotW = baseH * zoomScale
		unrotH = baseW * zoomScale
	} else {
		unrotW = baseW * zoomScale
		unrotH = baseH * zoomScale
	}

	cx := hx + hw/2.0 + (panX/100.0)*hw
	cy := hy + hh/2.0 + (panY/100.0)*hh

	clipRect := image.Rect(
		int(math.Floor(hx)),
		int(math.Floor(hy)),
		int(math.Ceil(hx+hw)),
		int(math.Ceil(hy+hh)),
	).Intersect(dst.Bounds())
	if clipRect.Empty() {
		return
	}

	srcRGBA := imageToRGBA(src)
	maxSX := srcRGBA.Bounds().Dx() - 1
	maxSY := srcRGBA.Bounds().Dy() - 1
	tone := buildFrameToneLUT(adj)

	theta := totalDeg * math.Pi / 180.0
	cosT := math.Cos(theta)
	sinT := math.Sin(theta)
	halfW := unrotW / 2.0
	halfH := unrotH / 2.0
	scaleX := sw / unrotW
	scaleY := sh / unrotH

	for y := clipRect.Min.Y; y < clipRect.Max.Y; y++ {
		dy := (float64(y) + 0.5) - cy
		dstRow := y * dst.Stride

		for x := clipRect.Min.X; x < clipRect.Max.X; x++ {
			dx := (float64(x) + 0.5) - cx
			ux := dx*cosT + dy*sinT
			uy := -dx*sinT + dy*cosT

			if ux < -halfW || ux >= halfW || uy < -halfH || uy >= halfH {
				continue
			}

			fx := (ux+halfW)*scaleX - 0.5
			fy := (uy+halfH)*scaleY - 0.5
			if fx < 0 {
				fx = 0
			} else if fx > float64(maxSX) {
				fx = float64(maxSX)
			}
			if fy < 0 {
				fy = 0
			} else if fy > float64(maxSY) {
				fy = float64(maxSY)
			}

			x0 := int(fx)
			x1 := x0 + 1
			if x1 > maxSX {
				x1 = maxSX
			}
			wx := fx - float64(x0)

			y0 := int(fy)
			y1 := y0 + 1
			if y1 > maxSY {
				y1 = maxSY
			}
			wy := fy - float64(y0)

			p00 := y0*srcRGBA.Stride + x0*4
			p10 := y0*srcRGBA.Stride + x1*4
			p01 := y1*srcRGBA.Stride + x0*4
			p11 := y1*srcRGBA.Stride + x1*4

			w00 := (1 - wx) * (1 - wy)
			w10 := wx * (1 - wy)
			w01 := (1 - wx) * wy
			w11 := wx * wy

			r := float64(srcRGBA.Pix[p00])*w00 + float64(srcRGBA.Pix[p10])*w10 + float64(srcRGBA.Pix[p01])*w01 + float64(srcRGBA.Pix[p11])*w11
			g := float64(srcRGBA.Pix[p00+1])*w00 + float64(srcRGBA.Pix[p10+1])*w10 + float64(srcRGBA.Pix[p01+1])*w01 + float64(srcRGBA.Pix[p11+1])*w11
			b := float64(srcRGBA.Pix[p00+2])*w00 + float64(srcRGBA.Pix[p10+2])*w10 + float64(srcRGBA.Pix[p01+2])*w01 + float64(srcRGBA.Pix[p11+2])*w11
			if tone.active {
				r, g, b = tone.apply(r, g, b)
			}

			dp := dstRow + x*4
			dst.Pix[dp] = clampUint8(r)
			dst.Pix[dp+1] = clampUint8(g)
			dst.Pix[dp+2] = clampUint8(b)
			dst.Pix[dp+3] = 255
		}
	}
}

// compositeFramePNG bilinearly scales and alpha-blends a straight-alpha NRGBA frame over dst.
func compositeFramePNG(dst *image.RGBA, frame *image.NRGBA, fx, fy, fw, fh float64) {
	if frame == nil || fw <= 0 || fh <= 0 {
		return
	}
	fb := frame.Bounds()
	srcW, srcH := float64(fb.Dx()), float64(fb.Dy())
	if srcW <= 0 || srcH <= 0 {
		return
	}

	drawRect := image.Rect(
		int(math.Floor(fx)),
		int(math.Floor(fy)),
		int(math.Ceil(fx+fw)),
		int(math.Ceil(fy+fh)),
	).Intersect(dst.Bounds())
	if drawRect.Empty() {
		return
	}

	maxFX := fb.Dx() - 1
	maxFY := fb.Dy() - 1

	for y := drawRect.Min.Y; y < drawRect.Max.Y; y++ {
		sy := ((float64(y)+0.5)-fy)*(srcH/fh) - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(maxFY) {
			sy = float64(maxFY)
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 > maxFY {
			y1 = maxFY
		}
		wy := sy - float64(y0)
		row0 := y0 * frame.Stride
		row1 := y1 * frame.Stride
		dstRow := y * dst.Stride

		for x := drawRect.Min.X; x < drawRect.Max.X; x++ {
			sx := ((float64(x)+0.5)-fx)*(srcW/fw) - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(maxFX) {
				sx = float64(maxFX)
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 > maxFX {
				x1 = maxFX
			}
			wx := sx - float64(x0)

			p00 := row0 + x0*4
			p10 := row0 + x1*4
			p01 := row1 + x0*4
			p11 := row1 + x1*4

			w00 := (1 - wx) * (1 - wy)
			w10 := wx * (1 - wy)
			w01 := (1 - wx) * wy
			w11 := wx * wy

			a00 := float64(frame.Pix[p00+3]) / 255.0
			a10 := float64(frame.Pix[p10+3]) / 255.0
			a01 := float64(frame.Pix[p01+3]) / 255.0
			a11 := float64(frame.Pix[p11+3]) / 255.0

			alpha := a00*w00 + a10*w10 + a01*w01 + a11*w11
			if alpha <= 0.002 {
				continue
			}

			// Premultiplied interpolation avoids dark halos when transitioning to alpha=0 edges
			pr := (float64(frame.Pix[p00])*a00)*w00 + (float64(frame.Pix[p10])*a10)*w10 + (float64(frame.Pix[p01])*a01)*w01 + (float64(frame.Pix[p11])*a11)*w11
			pg := (float64(frame.Pix[p00+1])*a00)*w00 + (float64(frame.Pix[p10+1])*a10)*w10 + (float64(frame.Pix[p01+1])*a01)*w01 + (float64(frame.Pix[p11+1])*a11)*w11
			pb := (float64(frame.Pix[p00+2])*a00)*w00 + (float64(frame.Pix[p10+2])*a10)*w10 + (float64(frame.Pix[p01+2])*a01)*w01 + (float64(frame.Pix[p11+2])*a11)*w11

			invA := 1.0 - alpha
			dp := dstRow + x*4
			outR := pr + float64(dst.Pix[dp])*invA
			outG := pg + float64(dst.Pix[dp+1])*invA
			outB := pb + float64(dst.Pix[dp+2])*invA

			dst.Pix[dp] = clampUint8(outR)
			dst.Pix[dp+1] = clampUint8(outG)
			dst.Pix[dp+2] = clampUint8(outB)
			dst.Pix[dp+3] = 255
		}
	}
}

// composeFramedPhoto renders a print-ready framed image combining paper background,
// Cover-placed photo inside the mapped cutout hole, and the transparent PNG frame on top
// with optional frame zoom/pan adjustment.
func composeFramedPhoto(photo image.Image, frame *image.NRGBA, hole FrameHole, targetW, targetH int, frameFitMode string, adj FrameCropAdjust, frameAdj FrameLayerAdjust) *image.RGBA {
	if targetW < 10 {
		targetW = 10
	}
	if targetH < 10 {
		targetH = 10
	}

	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = 255
		dst.Pix[i+1] = 255
		dst.Pix[i+2] = 255
		dst.Pix[i+3] = 255
	}

	fb := frame.Bounds()
	srcFw, srcFh := float64(fb.Dx()), float64(fb.Dy())
	if srcFw <= 0 || srcFh <= 0 {
		return dst
	}

	paperW, paperH := float64(targetW), float64(targetH)
	paperAspect := paperW / paperH
	frameAspect := srcFw / srcFh

	var fDrawW, fDrawH float64
	if frameFitMode == "cover" {
		if frameAspect > paperAspect {
			fDrawH = paperH
			fDrawW = fDrawH * frameAspect
		} else {
			fDrawW = paperW
			fDrawH = fDrawW / frameAspect
		}
	} else {
		// "fit" (Utuh) default — keeps 100% of frame border & text intact
		if frameAspect > paperAspect {
			fDrawW = paperW
			fDrawH = fDrawW / frameAspect
		} else {
			fDrawH = paperH
			fDrawW = fDrawH * frameAspect
		}
	}

	fa := normalizeFrameLayerAdjust(frameAdj)
	fZoom := float64(fa.Zoom) / 100.0
	fDrawW *= fZoom
	fDrawH *= fZoom

	fCenterX := paperW/2.0 + (fa.PanX/100.0)*paperW
	fCenterY := paperH/2.0 + (fa.PanY/100.0)*paperH
	fDrawX := fCenterX - fDrawW/2.0
	fDrawY := fCenterY - fDrawH/2.0
	fScaleX := fDrawW / srcFw
	fScaleY := fDrawH / srcFh

	hx := fDrawX + float64(hole.X)*fScaleX
	hy := fDrawY + float64(hole.Y)*fScaleY
	hw := float64(hole.W) * fScaleX
	hh := float64(hole.H) * fScaleY

	drawPhotoInHole(dst, hx, hy, hw, hh, photo, adj)
	compositeFramePNG(dst, frame, fDrawX, fDrawY, fDrawW, fDrawH)
	return dst
}

// ExportFramedWithProgress batch-renders all loaded photos paired with Portrait/Landscape
// PNG frames into high-res print-ready JPGs (original base filename) inside a destination subfolder.
func (s *FrameStore) ExportFramedWithProgress(ctx context.Context, req FrameExportRequest, onEvent func(FrameExportEvent)) (FrameExportEvent, error) {
	emit := func(ev FrameExportEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	outBase := filepath.Clean(strings.TrimSpace(req.OutputDir))
	if outBase == "" {
		return FrameExportEvent{}, fmt.Errorf("destination folder is required")
	}
	if st, err := os.Stat(outBase); err != nil || !st.IsDir() {
		return FrameExportEvent{}, fmt.Errorf("destination folder not found")
	}

	s.mu.RLock()
	recs := make([]*framePhotoRecord, 0, len(s.order))
	for _, id := range s.order {
		if r, ok := s.records[id]; ok {
			recs = append(recs, r)
		}
	}
	portFrame := s.portraitFrame
	landFrame := s.landscapeFrame
	s.mu.RUnlock()

	if len(recs) == 0 {
		return FrameExportEvent{}, fmt.Errorf("no photos added to Photo Frame")
	}

	// Ensure every orientation present in the batch has a loaded PNG frame
	var needPort, needLand bool
	for _, r := range recs {
		if r.Item.Orient == "portrait" {
			needPort = true
		} else {
			needLand = true
		}
	}
	if needPort && portFrame == nil {
		return FrameExportEvent{}, fmt.Errorf("Portrait PNG frame is not selected")
	}
	if needLand && landFrame == nil {
		return FrameExportEvent{}, fmt.Errorf("Landscape PNG frame is not selected")
	}

	dpi := req.PrintDPI
	if dpi < 72 || dpi > 1200 {
		dpi = 300
	}
	frameFitMode := req.FrameFitMode
	if frameFitMode != "cover" {
		frameFitMode = "fit"
	}
	frameAdjP := normalizeFrameLayerAdjust(req.FrameAdjustP)
	frameAdjL := normalizeFrameLayerAdjust(req.FrameAdjustL)

	safeFolder := SanitizeFolderName(req.FolderName)
	if strings.TrimSpace(req.FolderName) == "" {
		if req.PrintPreset != "" && req.PrintPreset != "frame" {
			safeFolder = "PHOTO FRAME - " + req.PrintPreset
		} else {
			safeFolder = "PHOTO FRAME"
		}
	}
	targetDir := filepath.Join(outBase, safeFolder)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return FrameExportEvent{}, fmt.Errorf("failed to create output folder: %w", err)
	}

	total := len(recs)
	emit(FrameExportEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	var exported int
	var skipped []string
	var failed []string

	for i, r := range recs {
		if ctx != nil && ctx.Err() != nil {
			return FrameExportEvent{
				Type:       "done",
				TargetPath: targetDir,
				Exported:   exported,
				Skipped:    skipped,
				Failed:     failed,
			}, ctx.Err()
		}

		pct := ((i) * 100) / total
		emit(FrameExportEvent{
			Type:     "file",
			Index:    i + 1,
			Total:    total,
			Percent:  pct,
			FileName: r.Item.Name,
		})

		baseNoExt := strings.TrimSuffix(r.Item.Name, filepath.Ext(r.Item.Name))
		outPath := filepath.Join(targetDir, baseNoExt+".jpg")
		if _, err := os.Stat(outPath); err == nil {
			skipped = append(skipped, r.Item.Name)
			emit(FrameExportEvent{
				Type:     "file",
				Index:    i + 1,
				Total:    total,
				Percent:  ((i + 1) * 100) / total,
				FileName: r.Item.Name,
			})
			continue
		}

		srcImg, err := decodePhotoUpright(r.FullPath, r.Item.IsRaw)
		if err != nil {
			failed = append(failed, r.Item.Name)
			continue
		}

		var tpl *frameTemplateRecord
		isPort := r.Item.Orient == "portrait"
		if isPort {
			tpl = portFrame
		} else {
			tpl = landFrame
		}

		targetW, targetH := computeFrameTargetDimensions(
			req.PrintPreset,
			req.PrintShortIn,
			req.PrintLongIn,
			dpi,
			tpl.Info.Width,
			tpl.Info.Height,
			isPort,
		)

		adj := FrameCropAdjust{Zoom: 100, PanX: 0, PanY: 0}
		if req.Adjustments != nil {
			if a, ok := req.Adjustments[r.Item.ID]; ok {
				adj = a
			}
		}

		var frameAdj FrameLayerAdjust
		if isPort {
			frameAdj = frameAdjP
		} else {
			frameAdj = frameAdjL
		}

		composed := composeFramedPhoto(srcImg, tpl.Image, tpl.Info.Hole, targetW, targetH, frameFitMode, adj, frameAdj)

		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, composed, &jpeg.Options{Quality: 95}); err != nil {
			failed = append(failed, r.Item.Name)
			continue
		}
		jpgBytes := setJPEGDPI(buf.Bytes(), dpi)
		if err := os.WriteFile(outPath, jpgBytes, 0o644); err != nil {
			failed = append(failed, r.Item.Name)
			continue
		}

		exported++
		emit(FrameExportEvent{
			Type:     "file",
			Index:    i + 1,
			Total:    total,
			Percent:  ((i + 1) * 100) / total,
			FileName: r.Item.Name,
		})
	}

	doneEv := FrameExportEvent{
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
