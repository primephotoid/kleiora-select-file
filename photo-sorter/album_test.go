package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func makeTestJPEG(t *testing.T, w, h int, sharp bool, bright uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := bright
			if sharp && ((x/4+y/4)%2 == 0) {
				if v > 60 {
					v -= 50
				} else {
					v += 50
				}
			}
			img.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAlbumScanAndExport(t *testing.T) {
	srcDir := t.TempDir()
	outDir := t.TempDir()

	// Sharp normal exposure JPG
	if err := os.WriteFile(filepath.Join(srcDir, "IMG_001.JPG"), makeTestJPEG(t, 400, 300, true, 140), 0o644); err != nil {
		t.Fatal(err)
	}
	// Very dark flat (blurry + underexposed) JPG
	if err := os.WriteFile(filepath.Join(srcDir, "IMG_002.JPG"), makeTestJPEG(t, 400, 300, false, 10), 0o644); err != nil {
		t.Fatal(err)
	}
	// Simulated RAW (.ARW) containing an embedded JPEG preview
	rawPayload := append([]byte("FAKE_ARW_HEADER_BYTES_1234567890"), makeTestJPEG(t, 400, 300, true, 140)...)
	rawPayload = append(rawPayload, []byte("TRAILING_RAW_SENSOR_DATA")...)
	if err := os.WriteFile(filepath.Join(srcDir, "DSC_003.ARW"), rawPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewAlbumStore()
	var photos []*AlbumPhotoMetrics
	err := store.ScanAlbumWithProgress(nil, AlbumScanRequest{SourceDir: srcDir}, func(ev AlbumScanEvent) {
		if ev.Type == "photo" && ev.Photo != nil {
			photos = append(photos, ev.Photo)
		}
	})
	if err != nil {
		t.Fatalf("ScanAlbumWithProgress failed: %v", err)
	}
	if len(photos) != 3 {
		t.Fatalf("expected 3 analyzed photos (including ARW), got %d", len(photos))
	}

	// Verify dark photo flagged as underexposed and sharp photo has higher sharpness
	var sharpScore, darkScore float64
	var darkExp string
	for _, p := range photos {
		if p.Name == "IMG_001.JPG" {
			sharpScore = p.SharpnessScore
		}
		if p.Name == "IMG_002.JPG" {
			darkScore = p.SharpnessScore
			darkExp = p.ExposureStatus
		}
	}
	if darkExp != "under" {
		t.Fatalf("expected IMG_002.JPG to be underexposed, got %q", darkExp)
	}
	if sharpScore <= darkScore {
		t.Fatalf("expected sharp photo (%v) > flat photo (%v)", sharpScore, darkScore)
	}

	// Export approved & rejected
	resp, err := store.ExecuteAlbumExportWithProgress(nil, AlbumExportRequest{
		OutputBaseDir:    outDir,
		TargetFolderName: "ALBUM - Test",
		ExportMode:       "approved_and_rejected",
		ActionMode:       "copy",
		ApprovedIDs:      []string{photos[0].ID, photos[1].ID},
		RejectedIDs:      []string{photos[2].ID},
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteAlbumExportWithProgress failed: %v", err)
	}
	if resp.ApprovedCount != 2 || resp.RejectedCount != 1 {
		t.Fatalf("unexpected export counts: approved=%d rejected=%d", resp.ApprovedCount, resp.RejectedCount)
	}
}
