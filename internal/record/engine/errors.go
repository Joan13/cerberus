package engine

import "errors"

var (
	ErrSessionExists   = errors.New("recording session already exists for stream")
	ErrSessionNotFound = errors.New("recording session not found for stream")
	ErrInvalidDuration = errors.New("invalid duration")
	ErrMuxerClosed     = errors.New("muxer is closed")
	ErrInvalidMode     = errors.New("invalid recording mode")
)
