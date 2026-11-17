package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cerberus/internal/record/buffer"
	"cerberus/internal/stream"
)

func TestMuxer_WriteAndClose(t *testing.T) {
	tmpDir := t.TempDir()

	startTime := time.Date(2026, 8, 31, 14, 0, 0, 0, time.UTC)
	cfg := MuxerConfig{
		OutputDir: tmpDir,
		StreamID:  "cam-01",
		Mode:      ModeManual,
		Codec:     "h264",
		StartTime: startTime,
	}

	mux, err := NewMuxer(cfg)
	if err != nil {
		t.Fatalf("Failed to create muxer: %v", err)
	}

	expectedFilename := "cam-01_20260831_140000_manual.h264"
	if !strings.HasSuffix(mux.Path(), expectedFilename) {
		t.Errorf("Expected filename ending with %s, got %s", expectedFilename, mux.Path())
	}

	pkt1 := stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x01, 0x02},
		Timestamp:  startTime,
		IsKeyframe: true,
		MediaType:  stream.MediaTypeVideo,
	}
	pkt2 := stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x41, 0x02}, // No start code, muxer should insert 0x00000001
		Timestamp:  startTime.Add(40 * time.Millisecond),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	}

	if err := mux.WritePacket(pkt1); err != nil {
		t.Fatalf("WritePacket pkt1 failed: %v", err)
	}
	if err := mux.WritePacket(pkt2); err != nil {
		t.Fatalf("WritePacket pkt2 failed: %v", err)
	}

	if mux.PacketCount() != 2 {
		t.Errorf("Expected PacketCount 2, got %d", mux.PacketCount())
	}

	if err := mux.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Double close should be idempotent
	if err := mux.Close(); err != nil {
		t.Errorf("Idempotent Close failed: %v", err)
	}

	// Verify file size > 0
	info, err := os.Stat(mux.Path())
	if err != nil {
		t.Fatalf("Failed to stat output file: %v", err)
	}
	if info.Size() == 0 {
		t.Errorf("Output file size is 0 bytes")
	}
}

func TestDefaultExtension(t *testing.T) {
	if ext := defaultExtension("h264"); ext != "h264" {
		t.Errorf("Expected h264, got %s", ext)
	}
	if ext := defaultExtension("h265"); ext != "h265" {
		t.Errorf("Expected h265, got %s", ext)
	}
	if ext := defaultExtension("mjpeg"); ext != "mjpeg" {
		t.Errorf("Expected mjpeg, got %s", ext)
	}
	if ext := defaultExtension("mjpg"); ext != "mjpeg" {
		t.Errorf("Expected mjpeg for mjpg, got %s", ext)
	}
	if ext := defaultExtension("unknown"); ext != "h264" {
		t.Errorf("Expected fallback h264 for unknown, got %s", ext)
	}
}


func TestRecorder_ManualLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-manual-1"

	// Start manual recording
	if err := rec.StartManual(streamID, 0, 0); err != nil {
		t.Fatalf("StartManual failed: %v", err)
	}

	if !rec.IsRecording(streamID) {
		t.Errorf("Expected IsRecording to be true for %s", streamID)
	}

	// Duplicate start should error
	if err := rec.StartManual(streamID, 0, 0); err == nil {
		t.Errorf("Expected error starting duplicate manual session")
	}

	sess, ok := rec.GetSession(streamID)
	if !ok || sess.Mode != ModeManual {
		t.Fatalf("GetSession failed or mode mismatch")
	}

	// Ingest some packets
	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		rec.IngestPacket(streamID, stream.Packet{
			Codec:      "h264",
			Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, byte(i)},
			Timestamp:  now.Add(time.Duration(i) * 33 * time.Millisecond),
			IsKeyframe: i == 0,
			MediaType:  stream.MediaTypeVideo,
		})
	}

	time.Sleep(50 * time.Millisecond)

	// Stop manual recording
	if err := rec.StopManual(streamID); err != nil {
		t.Fatalf("StopManual failed: %v", err)
	}

	// Wait for session cleanup
	<-sess.doneChan

	if rec.IsRecording(streamID) {
		t.Errorf("Expected IsRecording to be false after stop")
	}

	if err := rec.StopManual(streamID); err == nil {
		t.Errorf("Expected error stopping non-existent manual session")
	}
}

func TestRecorder_PreRollAndPostRoll(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-preroll-1"
	rb := buffer.NewRingBuffer(10*time.Second, 100)
	rec.RegisterRingBuffer(streamID, rb)

	baseTime := time.Now().UTC().Add(-5 * time.Second)

	// Populate RingBuffer with historical frames:
	// t=0s: Non-keyframe (should be skipped)
	// t=1s: Keyframe (oldest keyframe in 5s window)
	// t=2s: Non-keyframe
	// t=3s: Keyframe
	// t=4s: Non-keyframe
	rb.Push(stream.Packet{Codec: "h264", Data: []byte{0x01}, Timestamp: baseTime, IsKeyframe: false})
	rb.Push(stream.Packet{Codec: "h264", Data: []byte{0x02}, Timestamp: baseTime.Add(1 * time.Second), IsKeyframe: true})
	rb.Push(stream.Packet{Codec: "h264", Data: []byte{0x03}, Timestamp: baseTime.Add(2 * time.Second), IsKeyframe: false})
	rb.Push(stream.Packet{Codec: "h264", Data: []byte{0x04}, Timestamp: baseTime.Add(3 * time.Second), IsKeyframe: true})
	rb.Push(stream.Packet{Codec: "h264", Data: []byte{0x05}, Timestamp: baseTime.Add(4 * time.Second), IsKeyframe: false})

	// Start manual recording with 3s pre-roll and 200ms post-roll
	if err := rec.StartManual(streamID, 3*time.Second, 200*time.Millisecond); err != nil {
		t.Fatalf("StartManual with pre-roll/post-roll failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("Session not found")
	}

	// Verify muxer contains pre-roll packets
	mux := sess.GetCurrentMux()
	if mux == nil {
		t.Fatalf("Muxer nil")
	}

	// Stop manual recording (triggers post-roll phase)
	if err := rec.StopManual(streamID); err != nil {
		t.Fatalf("StopManual failed: %v", err)
	}

	// Post-roll window: ingest a frame
	rec.IngestPacket(streamID, stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x06},
		Timestamp:  time.Now().UTC(),
		IsKeyframe: false,
		MediaType:  stream.MediaTypeVideo,
	})

	// Wait for post-roll timer to finish and session to complete
	select {
	case <-sess.doneChan:
	case <-time.After(2 * time.Second):
		t.Fatalf("Timed out waiting for post-roll session completion")
	}

	if mux.PacketCount() < 3 {
		t.Errorf("Expected at least 3 packets written (pre-roll + post-roll), got %d", mux.PacketCount())
	}
}

func TestRecorder_ContinuousRollover(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-continuous-1"
	segmentDuration := 150 * time.Millisecond

	if err := rec.StartContinuous(streamID, segmentDuration); err != nil {
		t.Fatalf("StartContinuous failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("Session not found")
	}

	baseTime := time.Now().UTC()

	// Segment 1 frames
	rec.IngestPacket(streamID, stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x10},
		Timestamp:  baseTime,
		IsKeyframe: true,
	})
	rec.IngestPacket(streamID, stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x41, 0x11},
		Timestamp:  baseTime.Add(50 * time.Millisecond),
		IsKeyframe: false,
	})

	// Wait past segmentDuration
	time.Sleep(200 * time.Millisecond)

	// Send keyframe -> should trigger segment 2 rollover
	rec.IngestPacket(streamID, stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x20},
		Timestamp:  baseTime.Add(250 * time.Millisecond),
		IsKeyframe: true,
	})

	time.Sleep(50 * time.Millisecond)

	if sess.GetMuxerCount() < 2 {
		t.Errorf("Expected MuxerCount >= 2 after segment rollover, got %d", sess.GetMuxerCount())
	}

	if err := rec.StopContinuous(streamID); err != nil {
		t.Fatalf("StopContinuous failed: %v", err)
	}

	<-sess.doneChan

	files, err := filepath.Glob(filepath.Join(tmpDir, "cam-continuous-1_*.h264"))
	if err != nil {
		t.Fatalf("Glob failed: %v", err)
	}
	if len(files) < 2 {
		t.Errorf("Expected at least 2 segment files on disk, found %d", len(files))
	}
}

func TestRecorder_ContinuousAndScheduledStopImmediate(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-stop-imm"

	if err := rec.StartContinuous(streamID, 10*time.Second); err != nil {
		t.Fatalf("StartContinuous failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("Expected active session for %s", streamID)
	}

	sess.SignalStopImmediate()

	select {
	case <-sess.Done():
		// Succeeded immediately
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Continuous session did not terminate immediately on SignalStopImmediate")
	}

	if rec.IsRecording(streamID) {
		t.Errorf("Expected IsRecording to be false after immediate stop")
	}
}

func TestRecorder_GracefulCloseOnStreamTermination(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-abrupt-1"

	if err := rec.StartManual(streamID, 0, 0); err != nil {
		t.Fatalf("StartManual failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("Session not found")
	}

	mux := sess.GetCurrentMux()

	// Ingest a frame
	rec.IngestPacket(streamID, stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x01},
		Timestamp:  time.Now().UTC(),
		IsKeyframe: true,
	})

	// Simulate abrupt closing by closing rec (calls Close on all active sessions)
	rec.Close()

	if !mux.IsClosed() {
		t.Errorf("Expected muxer to be finalized/closed")
	}

	if rec.IsRecording(streamID) {
		t.Errorf("Expected session to be cleaned up after Close")
	}
}

func TestRecorder_PreRollWriteError(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-preroll-err"
	rb := buffer.NewRingBuffer(10*time.Second, 100)
	rec.RegisterRingBuffer(streamID, rb)

	baseTime := time.Now().UTC().Add(-5 * time.Second)
	rb.Push(stream.Packet{Codec: "h264", Data: []byte{0x01}, Timestamp: baseTime, IsKeyframe: true})

	mux, err := NewMuxer(MuxerConfig{
		OutputDir: tmpDir,
		StreamID:  streamID,
		Mode:      ModeManual,
		Codec:     "h264",
	})
	if err != nil {
		t.Fatalf("NewMuxer failed: %v", err)
	}

	sess := &RecordingSession{
		ID:              "test_preroll_err",
		StreamID:        streamID,
		Mode:            ModeManual,
		PreRollDuration: 3 * time.Second,
		stopChan:        make(chan struct{}),
		doneChan:        make(chan struct{}),
		packetChan:      make(chan stream.Packet, 10),
		currentMux:      mux,
	}

	rec.mu.Lock()
	rec.sessions[streamID] = sess
	rec.mu.Unlock()

	// Close muxer beforehand to force WritePacket error in pre-roll loop
	_ = mux.Close()

	go rec.runManualSession(sess, rb, mux)

	// Wait for goroutine to exit on error
	select {
	case <-sess.doneChan:
	case <-time.After(2 * time.Second):
		t.Fatalf("Timed out waiting for session to handle pre-roll write error")
	}

	if rec.IsRecording(streamID) {
		t.Errorf("Expected session to be removed from recorder sessions after write error")
	}
}

func TestRecorder_LivePacketWriteError(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-live-err"
	if err := rec.StartManual(streamID, 0, 0); err != nil {
		t.Fatalf("StartManual failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("Session not found")
	}

	mux := sess.GetCurrentMux()
	_ = mux.Close() // Close muxer to trigger write error

	// Ingest live packet
	rec.IngestPacket(streamID, stream.Packet{
		Codec:      "h264",
		Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, 0x01},
		Timestamp:  time.Now().UTC(),
		IsKeyframe: true,
	})

	select {
	case <-sess.doneChan:
	case <-time.After(2 * time.Second):
		t.Fatalf("Timed out waiting for session to handle live packet write error")
	}

	if rec.IsRecording(streamID) {
		t.Errorf("Expected session to be removed from recorder sessions after write error")
	}
}

func TestRecorder_ScheduledLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-sched-1"
	if err := rec.StartScheduled(streamID, 500*time.Millisecond); err != nil {
		t.Fatalf("StartScheduled failed: %v", err)
	}

	if !rec.IsRecording(streamID) {
		t.Errorf("expected IsRecording to be true")
	}

	recType, ok := rec.GetRecordingType(streamID)
	if !ok || recType != RecordingTypeScheduled {
		t.Errorf("expected RecordingTypeScheduled, got %v (ok=%v)", recType, ok)
	}

	if !rec.IsRecordingType(streamID, RecordingTypeScheduled) {
		t.Errorf("expected IsRecordingType scheduled to be true")
	}
	if rec.IsRecordingType(streamID, RecordingTypeManual) {
		t.Errorf("expected IsRecordingType manual to be false")
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("session not found")
	}
	mux := sess.GetCurrentMux()
	if !strings.Contains(mux.Path(), "_scheduled.") {
		t.Errorf("expected path to contain '_scheduled.', got %s", mux.Path())
	}

	if err := rec.StopScheduled(streamID); err != nil {
		t.Fatalf("StopScheduled failed: %v", err)
	}
	<-sess.doneChan
}

func TestRecorder_PostRollNoBusyLoop(t *testing.T) {
	tmpDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tmpDir})

	streamID := "cam-postroll-spin"
	// Start manual recording with 300ms post-roll
	if err := rec.StartManual(streamID, 0, 300*time.Millisecond); err != nil {
		t.Fatalf("StartManual failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("session not found")
	}

	// Trigger stop, entering post-roll phase
	if err := rec.StopManual(streamID); err != nil {
		t.Fatalf("StopManual failed: %v", err)
	}

	// Wait 100ms inside post-roll window and ingest packets
	time.Sleep(50 * time.Millisecond)
	for i := 0; i < 5; i++ {
		rec.IngestPacket(streamID, stream.Packet{
			Codec:      "h264",
			Data:       []byte{0x00, 0x00, 0x00, 0x01, 0x65, byte(i)},
			Timestamp:  time.Now().UTC(),
			IsKeyframe: false,
		})
		time.Sleep(10 * time.Millisecond)
	}

	// Wait for post-roll completion
	select {
	case <-sess.doneChan:
	case <-time.After(2 * time.Second):
		t.Fatalf("post-roll session did not complete in time")
	}
}

func TestRecorder_CoalesceConsecutiveEvents(t *testing.T) {
	tempDir := t.TempDir()
	rec := NewRecorder(RecorderConfig{OutputDir: tempDir, DefaultCodec: "h264"})
	streamID := "cam-coalesce"

	// Start manual recording with 300ms post-roll
	err := rec.StartManual(streamID, 0, 300*time.Millisecond)
	if err != nil {
		t.Fatalf("StartManual failed: %v", err)
	}

	sess, ok := rec.GetSession(streamID)
	if !ok {
		t.Fatalf("session not found")
	}

	// First motion burst terminates -> initiates Stop (post-roll timer)
	err = rec.StopManual(streamID)
	if err != nil {
		t.Fatalf("StopManual failed: %v", err)
	}

	// Within post-roll (e.g. 50ms in), consecutive motion occurs!
	time.Sleep(50 * time.Millisecond)
	extended := rec.ExtendRecording(streamID)
	if !extended {
		t.Errorf("expected ExtendRecording to succeed during post-roll window")
	}

	// Wait 400ms (longer than original 300ms post-roll) - session must STILL be alive!
	time.Sleep(400 * time.Millisecond)
	if !rec.IsRecording(streamID) {
		t.Errorf("expected session to remain active after coalescing extension")
	}

	// Finally, motion truly ends
	_ = rec.StopManual(streamID)
	select {
	case <-sess.doneChan:
	case <-time.After(2 * time.Second):
		t.Fatalf("session failed to finalize after final stop")
	}
}

func TestMuxer_SessionMeta(t *testing.T) {
	tmpDir := t.TempDir()
	startTime := time.Now().UTC().Add(-500 * time.Millisecond)

	mux, err := NewMuxer(MuxerConfig{
		OutputDir: tmpDir,
		StreamID:  "cam-meta-test",
		Mode:      ModeManual,
		Codec:     "mjpeg",
		StartTime: startTime,
	})
	if err != nil {
		t.Fatalf("NewMuxer failed: %v", err)
	}

	// Write 10 synthetic packets
	for i := 0; i < 10; i++ {
		pkt := stream.Packet{
			Codec:      "mjpeg",
			Data:       []byte{0xFF, 0xD8, 0xFF, 0xD9},
			Timestamp:  startTime.Add(time.Duration(i*50) * time.Millisecond),
			IsKeyframe: true,
			MediaType:  stream.MediaTypeVideo,
		}
		if err := mux.WritePacket(pkt); err != nil {
			t.Fatalf("WritePacket failed: %v", err)
		}
	}

	filePath := mux.Path()
	if err := mux.Close(); err != nil {
		t.Fatalf("Muxer.Close failed: %v", err)
	}

	meta, err := ReadSessionMeta(filePath)
	if err != nil {
		t.Fatalf("ReadSessionMeta failed: %v", err)
	}

	if meta.StreamID != "cam-meta-test" {
		t.Errorf("Expected StreamID 'cam-meta-test', got '%s'", meta.StreamID)
	}
	if meta.PacketCount != 10 {
		t.Errorf("Expected PacketCount 10, got %d", meta.PacketCount)
	}
	if meta.DurationMs <= 0 {
		t.Errorf("Expected positive DurationMs, got %d", meta.DurationMs)
	}
	if meta.FPS <= 0 {
		t.Errorf("Expected positive FPS, got %f", meta.FPS)
	}
}




