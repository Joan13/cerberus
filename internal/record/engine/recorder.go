package engine

import (
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"time"

	"cerberus/internal/record/buffer"
	"cerberus/internal/stream"
)

// RecorderConfig options for configuring background recording engine.
type RecorderConfig struct {
	OutputDir    string
	DefaultCodec string
}

// RecordingSession represents an active background recording session for a stream.
type RecordingSession struct {
	ID               string
	StreamID         string
	Mode             RecordingMode
	PreRollDuration  time.Duration
	PostRollDuration time.Duration
	SegmentDuration  time.Duration
	StartTime        time.Time

	mu                sync.Mutex
	stopping          bool
	stopChan          chan struct{}
	stopImmediateChan chan struct{}
	extendChan        chan struct{}
	doneChan          chan struct{}
	packetChan        chan stream.Packet
	currentMux        *Muxer
	muxerCount        int
}

func (s *RecordingSession) signalStop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopping {
		s.stopping = true
		select {
		case s.stopChan <- struct{}{}:
		default:
		}
	}
}

// SignalStopImmediate terminates this session immediately without waiting for post-roll.
func (s *RecordingSession) SignalStopImmediate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopping = true
	select {
	case s.stopImmediateChan <- struct{}{}:
	default:
	}
}

// Extend cancels any pending stop or post-roll countdown to coalesce consecutive events.
func (s *RecordingSession) Extend() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopping = false
	select {
	case <-s.stopChan:
	default:
	}
	select {
	case s.extendChan <- struct{}{}:
	default:
	}
	return true
}

// SignalStop requests a graceful stop of this session (public API for callers
// outside the engine package that need to stop a session and switch modes).
func (s *RecordingSession) SignalStop() { s.signalStop() }

// Done returns a channel that is closed when the session has fully finished
// writing and its muxer has been flushed. Use this to wait before starting a
// new session on the same stream.
func (s *RecordingSession) Done() <-chan struct{} { return s.doneChan }


func (s *RecordingSession) enqueuePacket(pkt stream.Packet) {
	s.mu.Lock()
	defer s.mu.Unlock()

	select {
	case <-s.doneChan:
		return
	default:
	}

	select {
	case s.packetChan <- pkt:
	default:
		// Non-blocking drop if internal session channel is saturated
	}
}

// GetCurrentMux returns current underlying stream-copy muxer.
func (s *RecordingSession) GetCurrentMux() *Muxer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentMux
}

// GetMuxerCount returns the number of segment files created for this session.
func (s *RecordingSession) GetMuxerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.muxerCount
}

// IsStopping checks if stop signal was sent to session.
func (s *RecordingSession) IsStopping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopping
}

// CurrentFilePath returns the file path currently being written by the session's active muxer, if any.
func (s *RecordingSession) CurrentFilePath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentMux != nil && !s.currentMux.IsClosed() {
		return s.currentMux.Path()
	}
	return ""
}

// Recorder manages manual and continuous stream recording background workers.
type Recorder struct {
	mu           sync.RWMutex
	outputDir    string
	defaultCodec string
	ringBuffers  map[string]*buffer.RingBuffer
	sessions     map[string]*RecordingSession
}

// NewRecorder creates a new thread-safe Recording Engine.
func NewRecorder(cfg ...RecorderConfig) *Recorder {
	outDir := "./recordings"
	defCodec := "h264"
	if len(cfg) > 0 {
		if cfg[0].OutputDir != "" {
			outDir = cfg[0].OutputDir
		}
		if cfg[0].DefaultCodec != "" {
			defCodec = cfg[0].DefaultCodec
		}
	}

	return &Recorder{
		outputDir:    outDir,
		defaultCodec: defCodec,
		ringBuffers:  make(map[string]*buffer.RingBuffer),
		sessions:     make(map[string]*RecordingSession),
	}
}

// RegisterRingBuffer links a stream ID to a RingBuffer for pre-roll frame lookups.
func (r *Recorder) RegisterRingBuffer(streamID string, rb *buffer.RingBuffer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ringBuffers[streamID] = rb
}

// UnregisterRingBuffer unlinks a RingBuffer from a stream ID.
func (r *Recorder) UnregisterRingBuffer(streamID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.ringBuffers, streamID)
}

// IngestPacket forwards incoming stream frames to active recording sessions and registered ring buffer.
func (r *Recorder) IngestPacket(streamID string, pkt stream.Packet) {
	r.mu.RLock()
	rb := r.ringBuffers[streamID]
	sess := r.sessions[streamID]
	r.mu.RUnlock()

	if rb != nil {
		rb.Push(pkt)
	}

	if sess != nil {
		sess.enqueuePacket(pkt)
	}
}

// StartManual starts an independent background manual recording session for streamID with pre-roll and post-roll.
func (r *Recorder) StartManual(streamID string, preRollDuration time.Duration, postRollDuration time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if streamID == "" {
		return fmt.Errorf("%w: streamID cannot be empty", ErrInvalidMode)
	}
	if _, exists := r.sessions[streamID]; exists {
		return fmt.Errorf("%w: stream %s", ErrSessionExists, streamID)
	}

	rb := r.ringBuffers[streamID]
	codec := r.defaultCodec
	if rb != nil {
		if kf, ok := rb.GetLastKeyframe(); ok && kf.Codec != "" {
			codec = kf.Codec
		}
	}

	startTime := time.Now().UTC()
	mux, err := NewMuxer(MuxerConfig{
		OutputDir: r.outputDir,
		StreamID:  streamID,
		Mode:      ModeManual,
		Codec:     codec,
		StartTime: startTime,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize muxer: %w", err)
	}

	sess := &RecordingSession{
		ID:               fmt.Sprintf("%s_manual_%d", streamID, time.Now().UnixNano()),
		StreamID:         streamID,
		Mode:             ModeManual,
		PreRollDuration:  preRollDuration,
		PostRollDuration: postRollDuration,
		StartTime:        startTime,
		stopChan:          make(chan struct{}, 1),
		stopImmediateChan: make(chan struct{}, 1),
		extendChan:        make(chan struct{}, 1),
		doneChan:         make(chan struct{}),
		packetChan:       make(chan stream.Packet, 1000),
		currentMux:       mux,
		muxerCount:       1,
	}

	r.sessions[streamID] = sess

	go r.runManualSession(sess, rb, mux)
	return nil
}

// StopManual stops an active manual recording session for streamID, honoring configured post-roll duration.
func (r *Recorder) StopManual(streamID string) error {
	r.mu.Lock()
	sess, exists := r.sessions[streamID]
	if !exists {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s", ErrSessionNotFound, streamID)
	}
	if sess.Mode != ModeManual {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s is not in manual mode", ErrInvalidMode, streamID)
	}
	r.mu.Unlock()

	sess.signalStop()
	return nil
}

// StartMotion starts an independent background motion-triggered recording session for streamID with pre-roll and post-roll.
func (r *Recorder) StartMotion(streamID string, preRollDuration time.Duration, postRollDuration time.Duration) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if streamID == "" {
		return "", fmt.Errorf("%w: streamID cannot be empty", ErrInvalidMode)
	}
	if _, exists := r.sessions[streamID]; exists {
		return "", fmt.Errorf("%w: stream %s", ErrSessionExists, streamID)
	}

	rb := r.ringBuffers[streamID]
	codec := r.defaultCodec
	if rb != nil {
		if kf, ok := rb.GetLastKeyframe(); ok && kf.Codec != "" {
			codec = kf.Codec
		}
	}

	startTime := time.Now().UTC()
	mux, err := NewMuxer(MuxerConfig{
		OutputDir: r.outputDir,
		StreamID:  streamID,
		Mode:      ModeMotion,
		Codec:     codec,
		StartTime: startTime,
	})
	if err != nil {
		return "", fmt.Errorf("failed to initialize muxer: %w", err)
	}

	sess := &RecordingSession{
		ID:               fmt.Sprintf("%s_motion_%d", streamID, time.Now().UnixNano()),
		StreamID:         streamID,
		Mode:             ModeMotion,
		PreRollDuration:  preRollDuration,
		PostRollDuration: postRollDuration,
		StartTime:        startTime,
		stopChan:          make(chan struct{}, 1),
		stopImmediateChan: make(chan struct{}, 1),
		extendChan:        make(chan struct{}, 1),
		doneChan:         make(chan struct{}),
		packetChan:       make(chan stream.Packet, 1000),
		currentMux:       mux,
		muxerCount:       1,
	}

	r.sessions[streamID] = sess

	go r.runManualSession(sess, rb, mux)
	return sess.ID, nil
}

// GetActiveSessionID retrieves the ID of an active recording session for streamID if one is currently recording.
func (r *Recorder) GetActiveSessionID(streamID string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if sess, ok := r.sessions[streamID]; ok {
		return sess.ID
	}
	return ""
}

// StartContinuous starts an independent continuous recording session for streamID with keyframe-aligned segment rollover.
func (r *Recorder) StartContinuous(streamID string, segmentDuration time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if streamID == "" {
		return fmt.Errorf("%w: streamID cannot be empty", ErrInvalidMode)
	}
	if segmentDuration <= 0 {
		return fmt.Errorf("%w: segment duration must be positive", ErrInvalidDuration)
	}
	if _, exists := r.sessions[streamID]; exists {
		return fmt.Errorf("%w: stream %s", ErrSessionExists, streamID)
	}

	rb := r.ringBuffers[streamID]
	codec := r.defaultCodec
	if rb != nil {
		if kf, ok := rb.GetLastKeyframe(); ok && kf.Codec != "" {
			codec = kf.Codec
		}
	}

	startTime := time.Now().UTC()
	mux, err := NewMuxer(MuxerConfig{
		OutputDir: r.outputDir,
		StreamID:  streamID,
		Mode:      ModeContinuous,
		Codec:     codec,
		StartTime: startTime,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize muxer: %w", err)
	}

	sess := &RecordingSession{
		ID:              fmt.Sprintf("%s_continuous_%d", streamID, time.Now().UnixNano()),
		StreamID:        streamID,
		Mode:            ModeContinuous,
		SegmentDuration: segmentDuration,
		StartTime:       startTime,
		stopChan:          make(chan struct{}, 1),
		stopImmediateChan: make(chan struct{}, 1),
		extendChan:        make(chan struct{}, 1),
		doneChan:        make(chan struct{}),
		packetChan:      make(chan stream.Packet, 1000),
		currentMux:      mux,
		muxerCount:      1,
	}

	r.sessions[streamID] = sess

	go r.runContinuousSession(sess, rb, mux)
	return nil
}

// StartScheduled starts an independent scheduled recording session for streamID with keyframe-aligned segment rollover.
func (r *Recorder) StartScheduled(streamID string, segmentDuration time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if streamID == "" {
		return fmt.Errorf("%w: streamID cannot be empty", ErrInvalidMode)
	}
	if segmentDuration <= 0 {
		return fmt.Errorf("%w: segment duration must be positive", ErrInvalidDuration)
	}
	if _, exists := r.sessions[streamID]; exists {
		return fmt.Errorf("%w: stream %s", ErrSessionExists, streamID)
	}

	rb := r.ringBuffers[streamID]
	codec := r.defaultCodec
	if rb != nil {
		if kf, ok := rb.GetLastKeyframe(); ok && kf.Codec != "" {
			codec = kf.Codec
		}
	}

	startTime := time.Now().UTC()
	mux, err := NewMuxer(MuxerConfig{
		OutputDir: r.outputDir,
		StreamID:  streamID,
		Mode:      ModeScheduled,
		Codec:     codec,
		StartTime: startTime,
	})
	if err != nil {
		return fmt.Errorf("failed to initialize muxer: %w", err)
	}

	sess := &RecordingSession{
		ID:              fmt.Sprintf("%s_scheduled_%d", streamID, time.Now().UnixNano()),
		StreamID:        streamID,
		Mode:            ModeScheduled,
		SegmentDuration: segmentDuration,
		StartTime:       startTime,
		stopChan:          make(chan struct{}, 1),
		stopImmediateChan: make(chan struct{}, 1),
		extendChan:        make(chan struct{}, 1),
		doneChan:        make(chan struct{}),
		packetChan:      make(chan stream.Packet, 1000),
		currentMux:      mux,
		muxerCount:      1,
	}

	r.sessions[streamID] = sess

	go r.runContinuousSession(sess, rb, mux)
	return nil
}

// StopContinuous stops an active continuous recording session for streamID.
func (r *Recorder) StopContinuous(streamID string) error {
	r.mu.Lock()
	sess, exists := r.sessions[streamID]
	if !exists {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s", ErrSessionNotFound, streamID)
	}
	if sess.Mode != ModeContinuous {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s is not in continuous mode", ErrInvalidMode, streamID)
	}
	r.mu.Unlock()

	sess.signalStop()
	return nil
}

// StopScheduled stops an active scheduled recording session for streamID.
func (r *Recorder) StopScheduled(streamID string) error {
	r.mu.Lock()
	sess, exists := r.sessions[streamID]
	if !exists {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s", ErrSessionNotFound, streamID)
	}
	if sess.Mode != ModeScheduled {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s is not in scheduled mode", ErrInvalidMode, streamID)
	}
	r.mu.Unlock()

	sess.signalStop()
	return nil
}

// Stop terminates any active recording session for streamID.
func (r *Recorder) Stop(streamID string) error {
	r.mu.Lock()
	sess, exists := r.sessions[streamID]
	if !exists {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s", ErrSessionNotFound, streamID)
	}
	r.mu.Unlock()

	sess.signalStop()
	return nil
}

// StopImmediate terminates any active recording session for streamID immediately without post-roll.
func (r *Recorder) StopImmediate(streamID string) error {
	r.mu.Lock()
	sess, exists := r.sessions[streamID]
	if !exists {
		r.mu.Unlock()
		return fmt.Errorf("%w: stream %s", ErrSessionNotFound, streamID)
	}
	r.mu.Unlock()

	sess.SignalStopImmediate()
	return nil
}

// IsRecording returns true if a recording session is active for streamID.
func (r *Recorder) IsRecording(streamID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, exists := r.sessions[streamID]
	return exists
}

// IsActiveFile reports whether the given file path is currently being written by an active recording session.
func (r *Recorder) IsActiveFile(filePath string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	for _, sess := range r.sessions {
		curr := sess.CurrentFilePath()
		if curr != "" {
			currAbs, err := filepath.Abs(curr)
			if err != nil {
				currAbs = curr
			}
			if currAbs == absPath || curr == filePath {
				return true
			}
		}
	}
	return false
}

// GetRecordingType retrieves the active RecordingType for streamID if present.
func (r *Recorder) GetRecordingType(streamID string) (RecordingType, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sess, exists := r.sessions[streamID]
	if !exists {
		return "", false
	}
	return sess.Mode, true
}

// IsRecordingType checks if an active session for streamID matches the specified RecordingType.
func (r *Recorder) IsRecordingType(streamID string, typ RecordingType) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sess, exists := r.sessions[streamID]
	if !exists {
		return false
	}
	return sess.Mode == typ
}

// GetSession retrieves the active RecordingSession for streamID if present.
func (r *Recorder) GetSession(streamID string) (*RecordingSession, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sess, exists := r.sessions[streamID]
	return sess, exists
}

// ExtendRecording extends an active or stopping session on streamID, coalescing consecutive events.
func (r *Recorder) ExtendRecording(streamID string) bool {
	r.mu.RLock()
	sess, exists := r.sessions[streamID]
	r.mu.RUnlock()
	if !exists {
		return false
	}
	return sess.Extend()
}

// Close gracefully stops all running recording sessions and flushes files.
func (r *Recorder) Close() {
	r.mu.Lock()
	activeSessions := make([]*RecordingSession, 0, len(r.sessions))
	for _, sess := range r.sessions {
		activeSessions = append(activeSessions, sess)
	}
	r.mu.Unlock()

	for _, sess := range activeSessions {
		sess.signalStop()
		<-sess.doneChan
	}

	r.mu.Lock()
	r.sessions = make(map[string]*RecordingSession)
	r.mu.Unlock()
}

func getPreRollForDuration(rb *buffer.RingBuffer, duration time.Duration) []stream.Packet {
	if rb == nil || duration <= 0 {
		return nil
	}
	allPreRoll := rb.GetPreRoll()
	if len(allPreRoll) == 0 {
		return nil
	}

	latestTS := allPreRoll[len(allPreRoll)-1].Timestamp
	cutoff := latestTS.Add(-duration)

	bestKeyframeIdx := 0
	for i, pkt := range allPreRoll {
		if pkt.IsKeyframe {
			if !pkt.Timestamp.Before(cutoff) {
				bestKeyframeIdx = i
				break
			}
			bestKeyframeIdx = i
		}
	}

	return allPreRoll[bestKeyframeIdx:]
}

func (r *Recorder) runManualSession(sess *RecordingSession, rb *buffer.RingBuffer, initialMux *Muxer) {
	mux := initialMux
	var postRollTimer *time.Timer
	var postRollCh <-chan time.Time
	defer func() {
		if postRollTimer != nil {
			postRollTimer.Stop()
		}
		if mux != nil {
			_ = mux.Close()
		}
		r.mu.Lock()
		if existing, ok := r.sessions[sess.StreamID]; ok && existing == sess {
			delete(r.sessions, sess.StreamID)
		}
		r.mu.Unlock()
		close(sess.doneChan)
	}()

	// Prepend pre-roll historical frames from RingBuffer
	if sess.PreRollDuration > 0 && rb != nil {
		preRollPackets := getPreRollForDuration(rb, sess.PreRollDuration)
		for _, pkt := range preRollPackets {
			if err := mux.WritePacket(pkt); err != nil {
				log.Printf("[Recorder] Failed writing pre-roll packet for manual session on stream %s: %v", sess.StreamID, err)
				_ = mux.Close()
				return
			}
		}
	}

	drainPackets := func() {
		for {
			select {
			case pkt, ok := <-sess.packetChan:
				if ok {
					_ = mux.WritePacket(pkt)
				} else {
					return
				}
			default:
				return
			}
		}
	}

	for {
		select {
		case <-sess.stopImmediateChan:
			drainPackets()
			_ = mux.Close()
			return

		case <-sess.stopChan:
			if postRollCh == nil {
				if sess.PostRollDuration > 0 {
					postRollTimer = time.NewTimer(sess.PostRollDuration)
					postRollCh = postRollTimer.C
				} else {
					drainPackets()
					_ = mux.Close()
					return
				}
			}

		case <-sess.extendChan:
			// Coalescing: consecutive motion event resumed, cancel post-roll countdown
			if postRollTimer != nil {
				postRollTimer.Stop()
				postRollTimer = nil
				postRollCh = nil
			}

		case <-postRollCh:
			drainPackets()
			_ = mux.Close()
			return

		case pkt, ok := <-sess.packetChan:
			if !ok {
				// Clean file finalization on abrupt stream termination
				_ = mux.Close()
				return
			}
			if err := mux.WritePacket(pkt); err != nil {
				log.Printf("[Recorder] Failed writing live packet for manual session on stream %s: %v", sess.StreamID, err)
				_ = mux.Close()
				return
			}
		}
	}
}

func (r *Recorder) runContinuousSession(sess *RecordingSession, rb *buffer.RingBuffer, initialMux *Muxer) {
	mux := initialMux
	defer func() {
		if mux != nil {
			_ = mux.Close()
		}
		r.mu.Lock()
		if existing, ok := r.sessions[sess.StreamID]; ok && existing == sess {
			delete(r.sessions, sess.StreamID)
		}
		r.mu.Unlock()
		close(sess.doneChan)
	}()

	segmentStart := sess.StartTime

	drainPackets := func() {
		for {
			select {
			case pkt, ok := <-sess.packetChan:
				if ok {
					_ = mux.WritePacket(pkt)
				} else {
					return
				}
			default:
				return
			}
		}
	}

	for {
		select {
		case <-sess.stopImmediateChan:
			drainPackets()
			_ = mux.Close()
			return

		case <-sess.stopChan:
			drainPackets()
			_ = mux.Close()
			return

		case pkt, ok := <-sess.packetChan:
			if !ok {
				// Clean file finalization on stream termination
				_ = mux.Close()
				return
			}

			pktTime := pkt.Timestamp
			if pktTime.IsZero() {
				pktTime = time.Now().UTC()
			}

			// Keyframe-aligned seamless segment rollover
			elapsed := pktTime.Sub(segmentStart)
			if (elapsed >= sess.SegmentDuration && pkt.IsKeyframe) || (elapsed >= sess.SegmentDuration*2) {
				_ = mux.Close()

				segmentStart = pktTime
				newMux, err := NewMuxer(MuxerConfig{
					OutputDir: r.outputDir,
					StreamID:  sess.StreamID,
					Mode:      sess.Mode,
					Codec:     pkt.Codec,
					StartTime: segmentStart,
				})
				if err != nil {
					log.Printf("[Recorder] Failed initializing new muxer for continuous session on stream %s: %v", sess.StreamID, err)
					return
				}
				mux = newMux

				sess.mu.Lock()
				sess.currentMux = mux
				sess.muxerCount++
				sess.mu.Unlock()
			}

			if err := mux.WritePacket(pkt); err != nil {
				log.Printf("[Recorder] Failed writing live packet for continuous session on stream %s: %v", sess.StreamID, err)
				_ = mux.Close()
				return
			}
		}
	}
}
