package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func buildTestPNGFrame(w, h int, hole image.Rectangle) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x >= hole.Min.X && x < hole.Max.X && y >= hole.Min.Y && y < hole.Max.Y {
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 20, G: 30, B: 60, A: 255})
			}
		}
	}
	return img
}

func buildSolidPhotoJPEG(t *testing.T, path string, w, h int, col color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write jpeg: %v", err)
	}
}

func writeTestPNGFile(t *testing.T, path string, img image.Image) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
}

func TestDetectTransparentHole(t *testing.T) {
	frame := buildTestPNGFrame(200, 300, image.Rect(20, 30, 180, 240))
	hole := detectTransparentHole(frame)
	if hole.X != 20 || hole.Y != 30 || hole.W != 160 || hole.H != 210 {
		t.Fatalf("unexpected hole: %+v", hole)
	}

	// Solid frame with no transparent cutout falls back to full frame bounds
	solid := buildTestPNGFrame(100, 120, image.Rectangle{})
	fallback := detectTransparentHole(solid)
	if fallback.X != 0 || fallback.Y != 0 || fallback.W != 100 || fallback.H != 120 {
		t.Fatalf("unexpected fallback hole: %+v", fallback)
	}
}

func TestComputeFrameTargetDimensions(t *testing.T) {
	pw, ph := computeFrameTargetDimensions("10R", 0, 0, 300, 720, 1020, true)
	if pw != 3000 || ph != 3600 {
		t.Fatalf("expected portrait 10R 3000x3600, got %dx%d", pw, ph)
	}

	lw, lh := computeFrameTargetDimensions("10R", 0, 0, 300, 1020, 720, false)
	if lw != 3600 || lh != 3000 {
		t.Fatalf("expected landscape 10R 3600x3000, got %dx%d", lw, lh)
	}

	fw, fh := computeFrameTargetDimensions("frame", 10, 12, 300, 1500, 2100, true)
	if fw != 1500 || fh != 2100 {
		t.Fatalf("expected frame size 1500x2100, got %dx%d", fw, fh)
	}
}

func TestComposeFramedPhoto(t *testing.T) {
	frame := buildTestPNGFrame(200, 200, image.Rect(40, 40, 160, 160))
	hole := detectTransparentHole(frame)

	photo := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			photo.SetRGBA(x, y, color.RGBA{R: 220, G: 60, B: 60, A: 255})
		}
	}

	defFrame := FrameLayerAdjust{Zoom: 100, PanX: 0, PanY: 0}
	out := composeFramedPhoto(photo, frame, hole, 200, 200, "fit", FrameCropAdjust{Zoom: 100, PanX: 0, PanY: 0}, defFrame)

	// Center inside hole should show red photo
	center := out.RGBAAt(100, 100)
	if center.R < 200 || center.G > 80 {
		t.Fatalf("expected photo pixel inside hole, got %+v", center)
	}
	// Border outside hole should show opaque blue-ish frame
	border := out.RGBAAt(10, 10)
	if border.B < 50 || border.R > 40 {
		t.Fatalf("expected frame border pixel outside hole, got %+v", border)
	}

	// Zoomed out (<100%) should reveal white background inside cutout edges without leaking into border
	outZoomedOut := composeFramedPhoto(photo, frame, hole, 200, 200, "fit", FrameCropAdjust{Zoom: 50, PanX: 0, PanY: 0}, defFrame)
	holeEdge := outZoomedOut.RGBAAt(45, 45)
	if holeEdge.R < 245 || holeEdge.G < 245 || holeEdge.B < 245 {
		t.Fatalf("expected white margin inside cutout when zoomed out to 50%%, got %+v", holeEdge)
	}
	// Frame zoomed out to 70% should show white paper at outer edges (10,10)
	outFrameShrink := composeFramedPhoto(photo, frame, hole, 200, 200, "fit", FrameCropAdjust{Zoom: 100}, FrameLayerAdjust{Zoom: 70})
	outerEdge := outFrameShrink.RGBAAt(10, 10)
	if outerEdge.R < 245 || outerEdge.G < 245 || outerEdge.B < 245 {
		t.Fatalf("expected white paper outside shrunken frame at 70%%, got %+v", outerEdge)
	}
	// Positive exposure should brighten dark pixels cleanly without affecting border
	darkPhoto := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			darkPhoto.SetRGBA(x, y, color.RGBA{R: 50, G: 50, B: 50, A: 255})
		}
	}
	outBright := composeFramedPhoto(darkPhoto, frame, hole, 200, 200, "fit", FrameCropAdjust{Zoom: 100, Exposure: 80, Contrast: 20, Shadows: 60}, defFrame)
	brightCenter := outBright.RGBAAt(100, 100)
	if brightCenter.R <= 90 {
		t.Fatalf("expected lighting adjustments to brighten dark center pixel (>90), got %+v", brightCenter)
	}
	if borderStill := outBright.RGBAAt(10, 10); borderStill.B < 50 || borderStill.R > 40 {
		t.Fatalf("expected frame border untouched by photo lighting, got %+v", borderStill)
	}

	// Rotation 90 deg CW: left half blue, right half green -> top half blue, bottom half green
	splitPhoto := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			if x < 60 {
				splitPhoto.SetRGBA(x, y, color.RGBA{R: 30, G: 60, B: 230, A: 255})
			} else {
				splitPhoto.SetRGBA(x, y, color.RGBA{R: 30, G: 220, B: 70, A: 255})
			}
		}
	}
	outRot90 := composeFramedPhoto(splitPhoto, frame, hole, 200, 200, "fit", FrameCropAdjust{Zoom: 100, Rotate90: 90}, defFrame)
	topPix := outRot90.RGBAAt(100, 60)
	botPix := outRot90.RGBAAt(100, 140)
	if topPix.B < 180 || topPix.G > 100 {
		t.Fatalf("expected blue top half after 90 deg CW rotation, got %+v", topPix)
	}
	if botPix.G < 180 || botPix.B > 100 {
		t.Fatalf("expected green bottom half after 90 deg CW rotation, got %+v", botPix)
	}

	// Project snapshot & restore roundtrip keeps config & per-photo adjustments intact
	tmpDir := t.TempDir()
	fp := filepath.Join(tmpDir, "frame_p.png")
	writeTestPNGFile(t, fp, frame)
	pp := filepath.Join(tmpDir, "photo.jpg")
	buildSolidPhotoJPEG(t, pp, 200, 300, color.RGBA{R: 150, G: 100, B: 80, A: 255})

	st := NewFrameStore()
	if _, err := st.LoadFrameFromPath("portrait", fp); err != nil {
		t.Fatal(err)
	}
	items, _ := st.AddFiles([]string{pp})
	if len(items) != 1 {
		t.Fatalf("expected 1 photo")
	}
	inAdj := map[string]FrameCropAdjust{
		items[0].ID: {Zoom: 135, PanX: -5, Rotate90: 90, Straighten: -4.5, Exposure: 15},
	}
	proj := st.ExportProject(FrameConfig{PrintPreset: "8R", PrintDPI: 300, FrameFitMode: "fit"}, inAdj)
	st2 := NewFrameStore()
	cfg2, items2, adj2 := st2.ImportProject(proj)
	if cfg2.PrintPreset != "8R" || len(items2) != 1 {
		t.Fatalf("unexpected imported project cfg=%+v items=%d", cfg2, len(items2))
	}
	restored := adj2[items2[0].ID]
	if restored.Zoom != 135 || restored.Rotate90 != 90 || restored.Straighten != -4.5 || restored.Exposure != 15 {
		t.Fatalf("expected restored adjust to match, got %+v", restored)
	}
}

func TestFrameExportMixedAndSkipExisting(t *testing.T) {
	tmp := t.TempDir()
	framePPath := filepath.Join(tmp, "frame_p.png")
	frameLPath := filepath.Join(tmp, "frame_l.png")
	writeTestPNGFile(t, framePPath, buildTestPNGFrame(200, 300, image.Rect(20, 20, 180, 260)))
	writeTestPNGFile(t, frameLPath, buildTestPNGFrame(300, 200, image.Rect(20, 20, 280, 160)))

	p1 := filepath.Join(tmp, "DSC00101.jpg")
	p2 := filepath.Join(tmp, "DSC00102.jpg")
	buildSolidPhotoJPEG(t, p1, 400, 600, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	buildSolidPhotoJPEG(t, p2, 600, 400, color.RGBA{R: 50, G: 200, B: 50, A: 255})

	store := NewFrameStore()
	if _, err := store.LoadFrameFromPath("portrait", framePPath); err != nil {
		t.Fatalf("load portrait frame: %v", err)
	}
	if _, err := store.LoadFrameFromPath("landscape", frameLPath); err != nil {
		t.Fatalf("load landscape frame: %v", err)
	}
	all, added := store.AddFiles([]string{p1, p2})
	if len(all) != 2 || len(added) != 2 {
		t.Fatalf("expected 2 loaded photos, got all=%d added=%d", len(all), len(added))
	}

	outDir := filepath.Join(tmp, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	req := FrameExportRequest{
		OutputDir:    outDir,
		FolderName:   "FRAME - 4R",
		PrintPreset:  "4R",
		PrintDPI:     300,
		FrameFitMode: "cover",
	}

	res, err := store.ExportFramedWithProgress(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}
	if res.Exported != 2 {
		t.Fatalf("expected 2 exported, got %d (failed=%v)", res.Exported, res.Failed)
	}

	exp1 := filepath.Join(outDir, "FRAME - 4R", "DSC00101.jpg")
	exp2 := filepath.Join(outDir, "FRAME - 4R", "DSC00102.jpg")
	for _, ep := range []string{exp1, exp2} {
		b, err := os.ReadFile(ep)
		if err != nil {
			t.Fatalf("missing exported file %s: %v", ep, err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("decode config %s: %v", ep, err)
		}
		if ep == exp1 && (cfg.Width != 1200 || cfg.Height != 1800) {
			t.Fatalf("expected 4R portrait 1200x1800, got %dx%d", cfg.Width, cfg.Height)
		}
		if ep == exp2 && (cfg.Width != 1800 || cfg.Height != 1200) {
			t.Fatalf("expected 4R landscape 1800x1200, got %dx%d", cfg.Width, cfg.Height)
		}
	}

	// Second export to same folder must skip existing files cleanly
	res2, err := store.ExportFramedWithProgress(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("second export failed: %v", err)
	}
	if res2.Exported != 0 || len(res2.Skipped) != 2 {
		t.Fatalf("expected 2 skipped on re-export, got exported=%d skipped=%v", res2.Exported, res2.Skipped)
	}
}
