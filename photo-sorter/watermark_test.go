package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeTestStampDataURL(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 220})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestWatermarkAddAndExport(t *testing.T) {
	srcDir := t.TempDir()
	outDir := t.TempDir()

	p1 := filepath.Join(srcDir, "DSC_001.JPG")
	p2 := filepath.Join(srcDir, "DSC_002.ARW")
	if err := os.WriteFile(p1, makeTestJPEG(t, 1200, 800, true, 90), 0o644); err != nil {
		t.Fatal(err)
	}
	rawPayload := append([]byte("ARW_HDR"), makeTestJPEG(t, 1000, 1500, true, 100)...)
	if err := os.WriteFile(p2, rawPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewWatermarkStore()
	all, added := store.AddFiles([]string{p1, p2})
	if len(all) != 2 || len(added) != 2 {
		t.Fatalf("expected 2 loaded photos, got all=%d added=%d", len(all), len(added))
	}

	// Verify appending same file does not duplicate
	all2, _ := store.AddFiles([]string{p1})
	if len(all2) != 2 {
		t.Fatalf("expected duplicate path to be deduplicated, got %d", len(all2))
	}

	stampURL := makeTestStampDataURL(t, 200, 80)
	res, err := store.ExportWatermarkedWithProgress(nil, WatermarkExportRequest{
		OutputBaseDir:    outDir,
		TargetFolderName: "WATERMARK - kleiora.grads",
		Position:         "bc",
		TileMode:         false,
		SizePct:          18,
		OpacityPct:       88,
		MarginPct:        4,
		ResizeMaxPx:      800,
		StampPNGDataURL:  stampURL,
	}, nil)
	if err != nil {
		t.Fatalf("ExportWatermarkedWithProgress failed: %v", err)
	}
	if res.Exported != 2 || len(res.Failed) != 0 {
		t.Fatalf("expected 2 exported and 0 failed, got exported=%d failed=%v", res.Exported, res.Failed)
	}

	out1 := filepath.Join(res.TargetPath, "DSC_001.jpg")
	out2 := filepath.Join(res.TargetPath, "DSC_002.jpg")
	if _, err := os.Stat(out1); err != nil {
		t.Fatalf("expected output %s: %v", out1, err)
	}
	if _, err := os.Stat(out2); err != nil {
		t.Fatalf("expected output %s: %v", out2, err)
	}
}
