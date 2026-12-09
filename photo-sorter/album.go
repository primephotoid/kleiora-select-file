package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io/fs"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

var albumSupportedExts = map[string]bool{
	".JPG":  true,
	".JPEG": true,
	".PNG":  true,
	".ARW":  true,
	".CR2":  true,
	".CR3":  true,
	".NEF":  true,
	".RAF":  true,
	".DNG":  true,
	".ORF":  true,
	".RW2":  true,
	".PEF":  true,
	".SRW":  true,
	".3FR":  true,
	".IIQ":  true,
}

type AlbumPhotoMetrics struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	RelPath        string  `json:"rel_path"`
	Size           int64   `json:"size"`
	IsRaw          bool    `json:"is_raw"`
	Ext            string  `json:"ext"`
	Width          int     `json:"width"`
	Height         int     `json:"height"`
	ISO            int     `json:"iso"`
	SharpnessScore float64 `json:"sharpness_score"` // 0-100
	MeanLuma       float64 `json:"mean_luma"`       // 0-255
	DarkClipPct    float64 `json:"dark_clip_pct"`   // 0-100
	BrightClipPct  float64 `json:"bright_clip_pct"` // 0-100
	ExposureStatus string  `json:"exposure_status"` // "ok", "under", "over"
	ColorCastScore float64 `json:"color_cast_score"`
	NoiseScore     float64 `json:"noise_score"` // 0-100
	DHash          uint64  `json:"-"`
	BurstGroup     int     `json:"burst_group"` // 0 = unique, >0 = group ID
}

type albumPhotoRecord struct {
	Metrics   AlbumPhotoMetrics
	FullPath  string
	ThumbJPEG []byte
}

type AlbumScanRequest struct {
	SourceDir         string `json:"source_dir"`
	IncludeSubfolders bool   `json:"include_subfolders"`
}

type AlbumScanEvent struct {
	Type    string             `json:"type"` // "start", "photo", "done", "error"
	Index   int                `json:"index"`
	Total   int                `json:"total"`
	Percent int                `json:"percent"`
	Photo   *AlbumPhotoMetrics `json:"photo,omitempty"`
	Error   string             `json:"error,omitempty"`
}

type AlbumExportRequest struct {
	OutputBaseDir    string   `json:"output_base_dir"`
	TargetFolderName string   `json:"target_folder_name"`
	ExportMode       string   `json:"export_mode"` // "approved_only" or "approved_and_rejected"
	ActionMode       string   `json:"action_mode"` // "copy" or "move"
	ApprovedIDs      []string `json:"approved_ids"`
	RejectedIDs      []string `json:"rejected_ids"`
}

type AlbumExportResponse struct {
	TargetPath    string   `json:"target_path"`
	ApprovedCount int      `json:"approved_count"`
	RejectedCount int      `json:"rejected_count"`
	Skipped       []string `json:"skipped"`
	Failed        []string `json:"failed"`
	ActionMode    string   `json:"action_mode"`
}

type AlbumStore struct {
	mu      sync.RWMutex
	records map[string]*albumPhotoRecord
}

func NewAlbumStore() *AlbumStore {
	return &AlbumStore{records: make(map[string]*albumPhotoRecord)}
}

func (s *AlbumStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = make(map[string]*albumPhotoRecord)
}

func (s *AlbumStore) Put(rec *albumPhotoRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[rec.Metrics.ID] = rec
}

func (s *AlbumStore) Get(id string) (*albumPhotoRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[id]
	return r, ok
}

func listAlbumPhotos(sourceDir string, includeSubfolders bool) ([]string, error) {
	src := strings.TrimSpace(sourceDir)
	if src == "" {
		return nil, fmt.Errorf("source folder is not selected")
	}
	fi, err := os.Stat(src)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("source folder not found")
	}

	var files []string
	if includeSubfolders {
		err = filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			if albumSupportedExts[extUpper(d.Name())] {
				files = append(files, path)
			}
			return nil
		})
	} else {
		entries, readErr := os.ReadDir(src)
		if readErr != nil {
			return nil, fmt.Errorf("failed to read source folder: %w", readErr)
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if albumSupportedExts[extUpper(e.Name())] {
				files = append(files, filepath.Join(src, e.Name()))
			}
		}
	}
	if err != nil {
		return nil, err
	}

	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i]) < strings.ToLower(files[j])
	})
	return files, nil
}

// ScanAlbumWithProgress scans all supported RAW/JPG photos in sourceDir, computes
// pixel/EXIF/burst metrics, caches compact thumbnails, and emits live progress events.
func (s *AlbumStore) ScanAlbumWithProgress(ctx context.Context, req AlbumScanRequest, onEvent func(AlbumScanEvent)) error {
	emit := func(ev AlbumScanEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	paths, err := listAlbumPhotos(req.SourceDir, req.IncludeSubfolders)
	if err != nil {
		return err
	}

	s.Reset()
	total := len(paths)
	emit(AlbumScanEvent{Type: "start", Index: 0, Total: total, Percent: 0})

	var scanned []*albumPhotoRecord
	for i, fullPath := range paths {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		rec, recErr := analyzePhotoFile(req.SourceDir, fullPath, i+1)
		if recErr != nil {
			// Skip unreadable/corrupt file gracefully
			pct := 100
			if total > 0 {
				pct = ((i + 1) * 100) / total
			}
			emit(AlbumScanEvent{Type: "progress", Index: i + 1, Total: total, Percent: pct})
			continue
		}
		// Assign burst group against recent scanned photos (within last 15 photos)
		rec.Metrics.BurstGroup = assignBurstGroup(rec, scanned)
		scanned = append(scanned, rec)
		s.Put(rec)

		pct := 100
		if total > 0 {
			pct = ((i + 1) * 100) / total
		}
		mCopy := rec.Metrics
		emit(AlbumScanEvent{
			Type:    "photo",
			Index:   i + 1,
			Total:   total,
			Percent: pct,
			Photo:   &mCopy,
		})
	}

	emit(AlbumScanEvent{Type: "done", Index: total, Total: total, Percent: 100})
	return nil
}

func assignBurstGroup(cur *albumPhotoRecord, prev []*albumPhotoRecord) int {
	const maxHamming = 9
	start := len(prev) - 8
	if start < 0 {
		start = 0
	}
	maxGroup := 0
	for _, p := range prev {
		if p.Metrics.BurstGroup > maxGroup {
			maxGroup = p.Metrics.BurstGroup
		}
	}
	for i := len(prev) - 1; i >= start; i-- {
		dist := bits.OnesCount64(cur.Metrics.DHash ^ prev[i].Metrics.DHash)
		if dist <= maxHamming {
			if prev[i].Metrics.BurstGroup == 0 {
				nextGroup := maxGroup + 1
				prev[i].Metrics.BurstGroup = nextGroup
				return nextGroup
			}
			return prev[i].Metrics.BurstGroup
		}
	}
	return 0
}

func analyzePhotoFile(sourceDir, fullPath string, seq int) (*albumPhotoRecord, error) {
	fi, err := os.Stat(fullPath)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(fullPath)
	ext := extUpper(name)
	isRaw := rawExtensions[ext]
	rel, _ := filepath.Rel(sourceDir, fullPath)

	rawBytes, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}

	iso, orient := parseExifMeta(rawBytes)

	var img image.Image
	if isRaw {
		jpegBytes := extractLargestEmbeddedJPEG(rawBytes)
		if len(jpegBytes) == 0 {
			return nil, fmt.Errorf("no embedded preview in RAW: %s", name)
		}
		jISO, jOrient := parseExifMeta(jpegBytes)
		if iso == 0 {
			iso = jISO
		}
		if orient <= 1 && jOrient > 1 {
			orient = jOrient
		}
		img, _, err = image.Decode(bytes.NewReader(jpegBytes))
		if err != nil {
			return nil, err
		}
	} else {
		img, _, err = image.Decode(bytes.NewReader(rawBytes))
		if err != nil {
			return nil, err
		}
	}

	img = applyExifOrientation(img, orient)

	origBounds := img.Bounds()
	origW := origBounds.Dx()
	origH := origBounds.Dy()

	// Resize to max 960px for sharper face/focus analysis & crisp UI thumbnail
	thumbImg := resizeImage(img, 960)

	var thumbBuf bytes.Buffer
	_ = jpeg.Encode(&thumbBuf, thumbImg, &jpeg.Options{Quality: 85})

	sharpness, meanLuma, darkPct, brightPct, expStatus, castScore, noiseScore, dhash := computePixelMetrics(thumbImg, iso)

	id := fmt.Sprintf("p%d", seq)
	rec := &albumPhotoRecord{
		Metrics: AlbumPhotoMetrics{
			ID:             id,
			Name:           name,
			RelPath:        rel,
			Size:           fi.Size(),
			IsRaw:          isRaw,
			Ext:            strings.TrimPrefix(ext, "."),
			Width:          origW,
			Height:         origH,
			ISO:            iso,
			SharpnessScore: math.Round(sharpness*10) / 10,
			MeanLuma:       math.Round(meanLuma*10) / 10,
			DarkClipPct:    math.Round(darkPct*10) / 10,
			BrightClipPct:  math.Round(brightPct*10) / 10,
			ExposureStatus: expStatus,
			ColorCastScore: math.Round(castScore*10) / 10,
			NoiseScore:     math.Round(noiseScore*10) / 10,
			DHash:          dhash,
		},
		FullPath:  fullPath,
		ThumbJPEG: thumbBuf.Bytes(),
	}
	return rec, nil
}

// extractLargestEmbeddedJPEG finds the largest valid JPEG preview embedded inside any camera RAW file
// (Sony ARW, Canon CR2/CR3, Nikon NEF, Fuji RAF, DNG, ORF, RW2, PEF, SRW, 3FR).
func extractLargestEmbeddedJPEG(data []byte) []byte {
	var best []byte
	n := len(data)
	for i := 0; i < n-4; i++ {
		if data[i] == 0xFF && data[i+1] == 0xD8 && data[i+2] == 0xFF {
			// Skip markers that aren't valid JPEG segment headers
			m := data[i+3]
			if m != 0xE0 && m != 0xE1 && m != 0xE2 && m != 0xDB && m != 0xC0 && m != 0xC4 {
				continue
			}
			// Walk JPEG segments to locate the matching EOI (FF D9) accurately
			end := findJPEGEnd(data, i)
			if end > i+2048 {
				cand := data[i:end]
				if len(cand) > len(best) {
					// Quick decode config check to ensure it's a valid JPEG
					if cfg, err := jpeg.DecodeConfig(bytes.NewReader(cand)); err == nil && cfg.Width >= 240 && cfg.Height >= 180 {
						best = cand
					}
				}
				i = end - 1
			}
		}
	}
	return best
}

func findJPEGEnd(data []byte, start int) int {
	n := len(data)
	pos := start + 2
	inScan := false
	for pos < n-1 {
		if !inScan {
			if data[pos] != 0xFF {
				return -1
			}
			for pos < n && data[pos] == 0xFF {
				pos++
			}
			if pos >= n {
				return -1
			}
			marker := data[pos]
			pos++
			if marker == 0xD9 { // EOI
				return pos
			}
			if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD8) {
				continue
			}
			if pos+2 > n {
				return -1
			}
			segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
			if segLen < 2 || pos+segLen > n {
				return -1
			}
			pos += segLen
			if marker == 0xDA { // Start of Scan (entropy-coded data follows until next marker)
				inScan = true
			}
		} else {
			if data[pos] == 0xFF {
				next := data[pos+1]
				if next == 0xD9 {
					return pos + 2
				}
				if next == 0x00 || (next >= 0xD0 && next <= 0xD7) || next == 0xFF {
					pos += 2
					continue
				}
				// Another marker encountered inside scan
				inScan = false
				continue
			}
			pos++
		}
	}
	return -1
}

// parseExifMeta extracts EXIF ISO (0x8827) and Orientation (0x0112) from JPEG or TIFF-based RAW files.
func parseExifMeta(data []byte) (iso int, orient int) {
	orient = 1
	limit := len(data)
	if limit > 131072 {
		limit = 131072
	}
	for i := 0; i < limit-12; i++ {
		var bo binary.ByteOrder
		if data[i] == 'I' && data[i+1] == 'I' && data[i+2] == 0x2A && data[i+3] == 0x00 {
			bo = binary.LittleEndian
		} else if data[i] == 'M' && data[i+1] == 'M' && data[i+2] == 0x00 && data[i+3] == 0x2A {
			bo = binary.BigEndian
		} else {
			continue
		}
		tISO, tOrient := readMetaFromTIFF(data[i:], bo)
		if iso == 0 && tISO > 0 {
			iso = tISO
		}
		if orient == 1 && tOrient > 1 && tOrient <= 8 {
			orient = tOrient
		}
		if iso > 0 && orient > 1 {
			break
		}
	}
	return iso, orient
}

func readMetaFromTIFF(tiff []byte, bo binary.ByteOrder) (iso int, orient int) {
	orient = 1
	if len(tiff) < 8 {
		return 0, 1
	}
	ifd0Off := int(bo.Uint32(tiff[4:8]))
	if ifd0Off <= 0 || ifd0Off+2 >= len(tiff) {
		return 0, 1
	}

	var exifSubOff int
	readIFD := func(off int) {
		if off <= 0 || off+2 > len(tiff) {
			return
		}
		count := int(bo.Uint16(tiff[off : off+2]))
		if count <= 0 || count > 200 || off+2+count*12 > len(tiff) {
			return
		}
		for i := 0; i < count; i++ {
			e := off + 2 + i*12
			tag := bo.Uint16(tiff[e : e+2])
			typ := bo.Uint16(tiff[e+2 : e+4])
			valBytes := tiff[e+8 : e+12]
			if tag == 0x0112 && typ == 3 && orient == 1 { // Orientation
				v := int(bo.Uint16(valBytes[0:2]))
				if v >= 1 && v <= 8 {
					orient = v
				}
			}
			if tag == 0x8769 { // ExifIFDPointer
				exifSubOff = int(bo.Uint32(valBytes))
			}
			if tag == 0x8827 && iso == 0 { // ISOSpeedRatings
				if typ == 3 {
					iso = int(bo.Uint16(valBytes[0:2]))
				} else if typ == 4 {
					iso = int(bo.Uint32(valBytes))
				}
			}
		}
	}

	readIFD(ifd0Off)
	if exifSubOff > 0 {
		readIFD(exifSubOff)
	}
	return iso, orient
}

func applyExifOrientation(src image.Image, orient int) image.Image {
	if orient <= 1 || orient > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch orient {
	case 3: // Rotate 180
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 6: // Rotate 90 CW
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 8: // Rotate 270 CW (90 CCW)
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}

func resizeImage(src image.Image, maxDim int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	dw, dh := sw, sh
	if sw > maxDim || sh > maxDim {
		if sw >= sh {
			dw = maxDim
			dh = int(math.Round(float64(sh) * float64(maxDim) / float64(sw)))
		} else {
			dh = maxDim
			dw = int(math.Round(float64(sw) * float64(maxDim) / float64(sh)))
		}
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	scaleX := float64(sw) / float64(dw)
	scaleY := float64(sh) / float64(dh)
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + int(float64(y)*scaleY)
		if sy >= b.Max.Y {
			sy = b.Max.Y - 1
		}
		for x := 0; x < dw; x++ {
			sx := b.Min.X + int(float64(x)*scaleX)
			if sx >= b.Max.X {
				sx = b.Max.X - 1
			}
			dst.Set(x, y, color.RGBAModel.Convert(src.At(sx, sy)))
		}
	}
	return dst
}

func computePixelMetrics(img *image.RGBA, iso int) (sharpness, meanLuma, darkPct, brightPct float64, expStatus string, castScore, noiseScore float64, dhash uint64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	total := w * h
	if total == 0 {
		return 0, 128, 0, 0, "ok", 0, 0, 0
	}

	gray := make([]float64, total)
	var sumLuma, sumR, sumG, sumB float64
	var darkCount, brightCount int

	for y := 0; y < h; y++ {
		rowOff := y * img.Stride
		for x := 0; x < w; x++ {
			p := rowOff + x*4
			r := float64(img.Pix[p])
			g := float64(img.Pix[p+1])
			bl := float64(img.Pix[p+2])
			l := 0.299*r + 0.587*g + 0.114*bl
			gray[y*w+x] = l
			sumLuma += l
			sumR += r
			sumG += g
			sumB += bl
			if l < 20 {
				darkCount++
			} else if l > 240 {
				brightCount++
			}
		}
	}

	meanLuma = sumLuma / float64(total)
	darkPct = (float64(darkCount) * 100.0) / float64(total)
	brightPct = (float64(brightCount) * 100.0) / float64(total)

	expStatus = "ok"
	if meanLuma < 44 || darkPct > 65 {
		expStatus = "under"
	} else if meanLuma > 208 || brightPct > 22 {
		expStatus = "over"
	}

	// Color Cast score: deviation of R/G/B channel means from average
	mr := sumR / float64(total)
	mg := sumG / float64(total)
	mb := sumB / float64(total)
	avgRGB := (mr + mg + mb) / 3.0
	if avgRGB < 1 {
		avgRGB = 1
	}
	maxDev := math.Max(math.Abs(mr-avgRGB), math.Max(math.Abs(mg-avgRGB), math.Abs(mb-avgRGB)))
	castScore = math.Min(100, (maxDev/avgRGB)*180.0)

	// Overall Sharpness via Laplacian variance + smooth-region noise estimation
	var lapSum, lapSqSum float64
	var lapCount int
	var smoothNoiseSum float64
	var smoothCount int

	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			c := gray[idx]
			lap := gray[idx-w] + gray[idx+w] + gray[idx-1] + gray[idx+1] - 4*c
			lapSum += lap
			lapSqSum += lap * lap
			lapCount++

			// Local 3x3 gradient check for smooth/shadow noise estimation
			gx := math.Abs(gray[idx+1] - gray[idx-1])
			gy := math.Abs(gray[idx+w] - gray[idx-w])
			if gx+gy < 18 && c < 130 {
				smoothNoiseSum += math.Abs(lap)
				smoothCount++
			}
		}
	}

	if lapCount > 0 {
		meanLap := lapSum / float64(lapCount)
		variance := (lapSqSum / float64(lapCount)) - meanLap*meanLap
		if variance < 0 {
			variance = 0
		}
		// Logarithmic normalization into 0-100 scale
		sharpness = math.Min(100, (math.Log1p(variance)/math.Log1p(1200))*100.0)
	}

	if smoothCount > 0 {
		avgNoise := smoothNoiseSum / float64(smoothCount)
		noiseScore = math.Min(100, avgNoise*5.0)
	}
	if iso >= 6400 {
		noiseScore = math.Max(noiseScore, 75)
	} else if iso >= 3200 {
		noiseScore = math.Max(noiseScore, 55)
	}

	dhash = computeDHash(gray, w, h)
	return
}

func computeDHash(gray []float64, w, h int) uint64 {
	const gw, gh = 9, 8
	small := make([]float64, gw*gh)
	for y := 0; y < gh; y++ {
		sy := (y * h) / gh
		for x := 0; x < gw; x++ {
			sx := (x * w) / gw
			small[y*gw+x] = gray[sy*w+sx]
		}
	}
	var hash uint64
	var bit uint
	for y := 0; y < gh; y++ {
		for x := 0; x < gw-1; x++ {
			if small[y*gw+x] > small[y*gw+x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return hash
}

// GetFullPreviewJPEG returns a larger preview JPEG (max 1400px) for lightbox zoom.
func (s *AlbumStore) GetFullPreviewJPEG(id string) ([]byte, error) {
	rec, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("photo not found")
	}
	rawBytes, err := os.ReadFile(rec.FullPath)
	if err != nil {
		return nil, err
	}
	_, orient := parseExifMeta(rawBytes)
	var img image.Image
	if rec.Metrics.IsRaw {
		jb := extractLargestEmbeddedJPEG(rawBytes)
		if len(jb) == 0 {
			return rec.ThumbJPEG, nil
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
		return rec.ThumbJPEG, nil
	}
	img = applyExifOrientation(img, orient)
	big := resizeImage(img, 1400)
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, big, &jpeg.Options{Quality: 88})
	return buf.Bytes(), nil
}

// ExecuteAlbumExportWithProgress copies/moves Approved (and optionally Rejected) photos
// into Destination/<TargetFolder>/APPROVED (and /REJECTED) with live progress events.
func (s *AlbumStore) ExecuteAlbumExportWithProgress(ctx context.Context, req AlbumExportRequest, onProgress func(SortProgressEvent)) (AlbumExportResponse, error) {
	emit := func(ev SortProgressEvent) {
		if onProgress != nil {
			onProgress(ev)
		}
	}

	outBase := strings.TrimSpace(req.OutputBaseDir)
	if outBase == "" {
		return AlbumExportResponse{}, fmt.Errorf("destination folder is required")
	}
	if fi, err := os.Stat(outBase); err != nil || !fi.IsDir() {
		return AlbumExportResponse{}, fmt.Errorf("destination folder not found")
	}

	safeName := SanitizeFolderName(req.TargetFolderName)
	rootTarget := filepath.Join(outBase, safeName)

	action := strings.ToLower(strings.TrimSpace(req.ActionMode))
	if action != "move" {
		action = "copy"
	}

	includeRejected := req.ExportMode == "approved_and_rejected"

	type exportTask struct {
		rec      *albumPhotoRecord
		destDir  string
		approved bool
	}

	var tasks []exportTask
	var bytesTotal int64

	approvedDir := rootTarget
	if includeRejected {
		approvedDir = filepath.Join(rootTarget, "APPROVED")
	}
	rejectedDir := filepath.Join(rootTarget, "REJECTED")

	for _, id := range req.ApprovedIDs {
		if rec, ok := s.Get(id); ok {
			tasks = append(tasks, exportTask{rec: rec, destDir: approvedDir, approved: true})
			bytesTotal += rec.Metrics.Size
		}
	}
	if includeRejected {
		for _, id := range req.RejectedIDs {
			if rec, ok := s.Get(id); ok {
				tasks = append(tasks, exportTask{rec: rec, destDir: rejectedDir, approved: false})
				bytesTotal += rec.Metrics.Size
			}
		}
	}

	if len(tasks) == 0 {
		return AlbumExportResponse{}, fmt.Errorf("no photos selected to export")
	}

	if err := os.MkdirAll(approvedDir, 0o755); err != nil {
		return AlbumExportResponse{}, fmt.Errorf("failed to create output folder: %w", err)
	}
	if includeRejected && len(req.RejectedIDs) > 0 {
		if err := os.MkdirAll(rejectedDir, 0o755); err != nil {
			return AlbumExportResponse{}, fmt.Errorf("failed to create REJECTED folder: %w", err)
		}
	}

	resp := AlbumExportResponse{
		TargetPath: rootTarget,
		Skipped:    []string{},
		Failed:     []string{},
		ActionMode: action,
	}

	total := len(tasks)
	var bytesDone int64

	emit(SortProgressEvent{Type: "start", Index: 0, Total: total, Percent: 0, BytesDone: 0, BytesTotal: bytesTotal})

	calcPct := func(done int, bDone int64) int {
		if bytesTotal > 0 {
			p := int((bDone * 100) / bytesTotal)
			if p > 100 {
				return 100
			}
			return p
		}
		return (done * 100) / total
	}

	for i, t := range tasks {
		if ctx != nil && ctx.Err() != nil {
			return resp, ctx.Err()
		}
		name := t.rec.Metrics.Name
		emit(SortProgressEvent{
			Type: "file", Index: i + 1, Total: total, Percent: calcPct(i, bytesDone),
			FileName: name, FileStatus: "working", BytesDone: bytesDone, BytesTotal: bytesTotal,
		})

		dst := filepath.Join(t.destDir, name)
		if _, err := os.Stat(dst); err == nil {
			resp.Skipped = append(resp.Skipped, name)
			bytesDone += t.rec.Metrics.Size
			emit(SortProgressEvent{
				Type: "file", Index: i + 1, Total: total, Percent: calcPct(i+1, bytesDone),
				FileName: name, FileStatus: "skipped", BytesDone: bytesDone, BytesTotal: bytesTotal,
			})
			continue
		}

		var opErr error
		if action == "move" {
			if err := os.Rename(t.rec.FullPath, dst); err != nil {
				if copyErr := copyFileSafe(t.rec.FullPath, dst); copyErr != nil {
					opErr = copyErr
				} else {
					_ = os.Remove(t.rec.FullPath)
				}
			}
		} else {
			opErr = copyFileSafe(t.rec.FullPath, dst)
		}

		bytesDone += t.rec.Metrics.Size
		if opErr != nil {
			resp.Failed = append(resp.Failed, fmt.Sprintf("%s (%v)", name, opErr))
			emit(SortProgressEvent{
				Type: "file", Index: i + 1, Total: total, Percent: calcPct(i+1, bytesDone),
				FileName: name, FileStatus: "failed", BytesDone: bytesDone, BytesTotal: bytesTotal,
			})
			continue
		}

		if t.approved {
			resp.ApprovedCount++
		} else {
			resp.RejectedCount++
		}
		emit(SortProgressEvent{
			Type: "file", Index: i + 1, Total: total, Percent: calcPct(i+1, bytesDone),
			FileName: name, FileStatus: "done", BytesDone: bytesDone, BytesTotal: bytesTotal,
		})
	}

	return resp, nil
}
