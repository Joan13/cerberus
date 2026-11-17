package snapshot_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"cerberus/internal/record/buffer"
	"cerberus/internal/record/snapshot"
	"cerberus/internal/stream"
)

// helper to create a valid JPEG byte slice
func createSampleJPEG(width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	// Color fill
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 100, G: 150, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
	return buf.Bytes()
}

func TestSnapshotGenerator_FromJPEGPacket(t *testing.T) {
	gen := snapshot.NewGenerator()

	sampleBytes := createSampleJPEG(100, 80)
	now := time.Now().UTC()

	pkt := stream.Packet{
		Codec:      "jpeg",
		Data:       sampleBytes,
		Timestamp:  now,
		IsKeyframe: true,
		MediaType:  stream.MediaTypeVideo,
	}

	// Test JPEG snapshot output
	snapJPEG, err := gen.GenerateFromPacket("cam-front", pkt, snapshot.FormatJPEG)
	if err != nil {
		t.Fatalf("failed to generate JPEG snapshot: %v", err)
	}

	if snapJPEG.Format != snapshot.FormatJPEG {
		t.Fatalf("expected JPEG format, got %s", snapJPEG.Format)
	}
	if snapJPEG.Metadata.CameraID != "cam-front" {
		t.Fatalf("expected camera ID cam-front, got %s", snapJPEG.Metadata.CameraID)
	}
	if snapJPEG.Metadata.Width != 100 || snapJPEG.Metadata.Height != 80 {
		t.Fatalf("expected dimensions 100x80, got %dx%d", snapJPEG.Metadata.Width, snapJPEG.Metadata.Height)
	}

	// Verify JPEG Magic bytes (0xFF, 0xD8)
	if len(snapJPEG.ImageBytes) < 2 || snapJPEG.ImageBytes[0] != 0xFF || snapJPEG.ImageBytes[1] != 0xD8 {
		t.Fatalf("invalid JPEG header magic bytes")
	}

	// Verify EXIF string present in output bytes
	if !bytes.Contains(snapJPEG.ImageBytes, []byte("Exif")) {
		t.Fatalf("expected EXIF metadata header in JPEG bytes")
	}
	if !bytes.Contains(snapJPEG.ImageBytes, []byte("cam-front")) {
		t.Fatalf("expected CameraID string in JPEG metadata")
	}

	// Test PNG snapshot output
	snapPNG, err := gen.GenerateFromPacket("cam-front", pkt, snapshot.FormatPNG)
	if err != nil {
		t.Fatalf("failed to generate PNG snapshot: %v", err)
	}

	if snapPNG.Format != snapshot.FormatPNG {
		t.Fatalf("expected PNG format, got %s", snapPNG.Format)
	}
	// Verify PNG magic bytes
	pngHeader := []byte("\x89PNG\r\n\x1a\n")
	if !bytes.HasPrefix(snapPNG.ImageBytes, pngHeader) {
		t.Fatalf("invalid PNG header magic bytes")
	}
	if !bytes.Contains(snapPNG.ImageBytes, []byte("tEXt")) {
		t.Fatalf("expected tEXt metadata chunk in PNG bytes")
	}
	if !bytes.Contains(snapPNG.ImageBytes, []byte("cam-front")) {
		t.Fatalf("expected CameraID in PNG metadata chunk")
	}
}

func TestSnapshotGenerator_Fallback(t *testing.T) {
	gen := snapshot.NewGenerator(snapshot.GeneratorConfig{
		DefaultWidth:  320,
		DefaultHeight: 240,
		Quality:       75,
	})

	// Generate fallback when buffer is nil
	snap, err := gen.GenerateFromBuffer("cam-back", nil, snapshot.FormatJPEG)
	if err != nil {
		t.Fatalf("failed to generate fallback snapshot from nil buffer: %v", err)
	}

	if snap.Metadata.CameraID != "cam-back" {
		t.Fatalf("expected camera ID cam-back, got %s", snap.Metadata.CameraID)
	}
	if snap.Metadata.Width != 320 || snap.Metadata.Height != 240 {
		t.Fatalf("expected dimensions 320x240, got %dx%d", snap.Metadata.Width, snap.Metadata.Height)
	}
	if snap.Metadata.Codec != "fallback" {
		t.Fatalf("expected codec fallback, got %s", snap.Metadata.Codec)
	}

	// Generate fallback when buffer contains no keyframes
	buf := buffer.NewRingBuffer(5 * time.Second)
	buf.Push(stream.Packet{
		Codec:      "h264",
		Data:       []byte("pframe"),
		IsKeyframe: false,
	})

	snapBuf, err := gen.GenerateFromBuffer("cam-back", buf, snapshot.FormatJPEG)
	if err != nil {
		t.Fatalf("failed to generate fallback snapshot from empty keyframe buffer: %v", err)
	}
	if snapBuf.Metadata.Codec != "fallback" {
		t.Fatalf("expected fallback codec when buffer has no keyframes, got %s", snapBuf.Metadata.Codec)
	}
}

func TestSnapshotGenerator_FromBufferWithKeyframe(t *testing.T) {
	gen := snapshot.NewGenerator()
	buf := buffer.NewRingBuffer(10 * time.Second)

	sampleJPEG := createSampleJPEG(200, 150)
	buf.Push(stream.Packet{
		Codec:      "jpeg",
		Data:       sampleJPEG,
		Timestamp:  time.Now().UTC(),
		IsKeyframe: true,
	})

	snap, err := gen.GenerateFromBuffer("cam-yard", buf, snapshot.FormatJPEG)
	if err != nil {
		t.Fatalf("failed to generate snapshot from buffer keyframe: %v", err)
	}

	if snap.Metadata.CameraID != "cam-yard" {
		t.Fatalf("expected camera ID cam-yard, got %s", snap.Metadata.CameraID)
	}
	if snap.Metadata.Width != 200 || snap.Metadata.Height != 150 {
		t.Fatalf("expected dimensions 200x150, got %dx%d", snap.Metadata.Width, snap.Metadata.Height)
	}
}

func TestSnapshotGenerator_NonJPEGPacket(t *testing.T) {
	gen := snapshot.NewGenerator()

	pkt := stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65},
		Timestamp:  time.Now().UTC(),
		IsKeyframe: true,
	}

	snap, err := gen.GenerateFromPacket("cam-h264", pkt, snapshot.FormatPNG)
	if err != nil {
		t.Fatalf("failed to generate snapshot for H264 packet: %v", err)
	}

	if snap.Metadata.Codec != "h264" {
		t.Fatalf("expected codec h264, got %s", snap.Metadata.Codec)
	}
	if snap.Format != snapshot.FormatPNG {
		t.Fatalf("expected PNG format, got %s", snap.Format)
	}
}

func TestSnapshotGenerator_FallbackUnknownCharacters(t *testing.T) {
	gen := snapshot.NewGenerator()

	snap, err := gen.GenerateFromBuffer("cam-#1_@?&€", nil, snapshot.FormatJPEG)
	if err != nil {
		t.Fatalf("failed to generate fallback snapshot with unknown characters: %v", err)
	}

	if len(snap.ImageBytes) == 0 {
		t.Fatalf("expected non-empty image bytes for fallback snapshot with unknown characters")
	}
	if snap.Metadata.CameraID != "cam-#1_@?&€" {
		t.Fatalf("expected camera ID to match, got %s", snap.Metadata.CameraID)
	}
}

func TestSnapshotGenerator_LocationMetadata(t *testing.T) {
	gen := snapshot.NewGenerator()

	lat := 37.7749
	long := -122.4194
	mgrs := "10SFE43128864"

	locMeta := snapshot.Metadata{
		Latitude:  &lat,
		Longitude: &long,
		MGRS:      mgrs,
	}

	sampleBytes := createSampleJPEG(100, 80)
	pkt := stream.Packet{
		Codec:      "jpeg",
		Data:       sampleBytes,
		Timestamp:  time.Now().UTC(),
		IsKeyframe: true,
	}

	// Test JPEG with location metadata
	snapJPEG, err := gen.GenerateFromPacket("cam-loc", pkt, snapshot.FormatJPEG, locMeta)
	if err != nil {
		t.Fatalf("failed to generate JPEG with location metadata: %v", err)
	}

	if snapJPEG.Metadata.Latitude == nil || *snapJPEG.Metadata.Latitude != lat {
		t.Fatalf("expected Latitude %.4f, got %v", lat, snapJPEG.Metadata.Latitude)
	}
	if snapJPEG.Metadata.Longitude == nil || *snapJPEG.Metadata.Longitude != long {
		t.Fatalf("expected Longitude %.4f, got %v", long, snapJPEG.Metadata.Longitude)
	}
	if snapJPEG.Metadata.MGRS != mgrs {
		t.Fatalf("expected MGRS %s, got %s", mgrs, snapJPEG.Metadata.MGRS)
	}

	// Verify JPEG COM section contains Lat, Long, MGRS
	if !bytes.Contains(snapJPEG.ImageBytes, []byte("Lat=37.774900")) {
		t.Fatalf("expected Lat in JPEG comment segment")
	}
	if !bytes.Contains(snapJPEG.ImageBytes, []byte("MGRS=10SFE43128864")) {
		t.Fatalf("expected MGRS in JPEG comment segment")
	}

	// Test PNG with location metadata
	snapPNG, err := gen.GenerateFromPacket("cam-loc", pkt, snapshot.FormatPNG, locMeta)
	if err != nil {
		t.Fatalf("failed to generate PNG with location metadata: %v", err)
	}

	if snapPNG.Metadata.MGRS != mgrs {
		t.Fatalf("expected MGRS in PNG metadata, got %s", snapPNG.Metadata.MGRS)
	}

	// Verify PNG tEXt chunks contain Latitude and MGRS
	if !bytes.Contains(snapPNG.ImageBytes, []byte("Latitude")) || !bytes.Contains(snapPNG.ImageBytes, []byte("37.774900")) {
		t.Fatalf("expected Latitude tEXt chunk in PNG bytes")
	}
	if !bytes.Contains(snapPNG.ImageBytes, []byte("MGRS")) || !bytes.Contains(snapPNG.ImageBytes, []byte("10SFE43128864")) {
		t.Fatalf("expected MGRS tEXt chunk in PNG bytes")
	}
}
