package rtsp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cerberus/internal/stream"

	"github.com/bluenviron/gortsplib/v4"
	"github.com/bluenviron/gortsplib/v4/pkg/base"
	"github.com/bluenviron/gortsplib/v4/pkg/description"
	"github.com/bluenviron/gortsplib/v4/pkg/format"
	"github.com/pion/rtp"
)

// TransportMode defines TCP or UDP RTP transport.
type TransportMode string

const (
	TransportTCP TransportMode = "tcp"
	TransportUDP TransportMode = "udp"
)

// Config holds configuration options for an RTSP/RTSPS stream source.
type Config struct {
	URL                string
	Transport          TransportMode
	TLSConfig          *tls.Config
	InsecureSkipVerify bool
	ReadBufferSize     int
	ConnectTimeout     time.Duration
}

// Driver implements stream.StreamSource for RTSP/RTSPS streams.
type Driver struct {
	cfg        Config
	client     *gortsplib.Client
	packetChan chan stream.Packet
	status     atomic.Value
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	started    atomic.Bool
	closed     atomic.Bool
}

// NewDriver instantiates a new RTSP stream driver.
func NewDriver(cfg Config) (*Driver, error) {
	if cfg.URL == "" {
		return nil, errors.New("rtsp: URL cannot be empty")
	}

	if cfg.ReadBufferSize <= 0 {
		cfg.ReadBufferSize = 100
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = 10 * time.Second
	}

	d := &Driver{
		cfg:        cfg,
		packetChan: make(chan stream.Packet, cfg.ReadBufferSize),
	}
	d.status.Store(stream.StatusDisconnected)
	return d, nil
}

// Status returns the current stream connection status.
func (d *Driver) Status() stream.StreamStatus {
	if s, ok := d.status.Load().(stream.StreamStatus); ok {
		return s
	}
	return stream.StatusDisconnected
}

// Start connects to the RTSP/RTSPS endpoint and begins receiving media packets.
func (d *Driver) Start(ctx context.Context) error {
	if d.closed.Load() {
		return stream.ErrStreamClosed
	}
	if !d.started.CompareAndSwap(false, true) {
		return errors.New("rtsp: driver already started")
	}

	d.ctx, d.cancel = context.WithCancel(ctx)

	parsedURL, err := base.ParseURL(d.cfg.URL)
	if err != nil {
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("rtsp: invalid URL %q: %w", d.cfg.URL, err)
	}

	var tlsConfig *tls.Config
	if d.cfg.TLSConfig != nil {
		tlsConfig = d.cfg.TLSConfig.Clone()
	}
	if d.cfg.InsecureSkipVerify {
		if tlsConfig == nil {
			tlsConfig = &tls.Config{}
		}
		tlsConfig.InsecureSkipVerify = true
	}

	d.client = &gortsplib.Client{
		TLSConfig: tlsConfig,
	}

	switch d.cfg.Transport {
	case TransportUDP:
		tp := gortsplib.TransportUDP
		d.client.Transport = &tp
	default:
		tp := gortsplib.TransportTCP
		d.client.Transport = &tp
	}

	err = d.client.Start(parsedURL.Scheme, parsedURL.Host)
	if err != nil {
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("rtsp: client start failed: %w", err)
	}

	desc, _, err := d.client.Describe(parsedURL)
	if err != nil {
		d.client.Close()
		if isAuthError(err) {
			d.status.Store(stream.StatusUnauthorized)
		} else {
			d.status.Store(stream.StatusDisconnected)
		}
		return fmt.Errorf("rtsp: describe failed: %w", err)
	}

	var formaH264 *format.H264
	var formaH265 *format.H265
	var selectedMedia *description.Media

searchMedia:
	for _, media := range desc.Medias {
		if media.Type == description.MediaTypeVideo {
			for _, forma := range media.Formats {
				switch f := forma.(type) {
				case *format.H264:
					formaH264 = f
					selectedMedia = media
					break searchMedia
				case *format.H265:
					formaH265 = f
					selectedMedia = media
					break searchMedia
				}
			}
		}
	}

	if selectedMedia == nil {
		d.client.Close()
		d.status.Store(stream.StatusDegraded)
		return errors.New("rtsp: no supported H.264 or H.265 video tracks found")
	}

	_, err = d.client.Setup(desc.BaseURL, selectedMedia, 0, 0)
	if err != nil {
		d.client.Close()
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("rtsp: setup failed: %w", err)
	}

	if formaH264 != nil {
		d.client.OnPacketRTP(selectedMedia, formaH264, func(pkt *rtp.Packet) {
			d.enqueuePacket("h264", pkt.Payload, isH264Keyframe(pkt.Payload))
		})
	} else if formaH265 != nil {
		d.client.OnPacketRTP(selectedMedia, formaH265, func(pkt *rtp.Packet) {
			d.enqueuePacket("h265", pkt.Payload, isH265Keyframe(pkt.Payload))
		})
	}

	_, err = d.client.Play(nil)
	if err != nil {
		d.client.Close()
		d.status.Store(stream.StatusDisconnected)
		return fmt.Errorf("rtsp: play failed: %w", err)
	}

	d.status.Store(stream.StatusConnected)

	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		<-d.ctx.Done()
		d.client.Close()
	}()

	return nil
}

// ReadPacket returns the next available media packet.
func (d *Driver) ReadPacket(ctx context.Context) (stream.Packet, error) {
	if !d.started.Load() {
		return stream.Packet{}, stream.ErrStreamNotStarted
	}

	select {
	case pkt, ok := <-d.packetChan:
		if !ok {
			return stream.Packet{}, stream.ErrStreamClosed
		}
		return pkt, nil
	case <-ctx.Done():
		return stream.Packet{}, ctx.Err()
	case <-d.ctx.Done():
		return stream.Packet{}, stream.ErrStreamClosed
	}
}

// Stop terminates the RTSP connection and releases resources.
func (d *Driver) Stop() error {
	if !d.closed.CompareAndSwap(false, true) {
		return nil
	}

	d.status.Store(stream.StatusDisconnected)

	if d.cancel != nil {
		d.cancel()
	}

	d.wg.Wait()
	close(d.packetChan)
	return nil
}

func (d *Driver) enqueuePacket(codec string, payload []byte, isKeyframe bool) {
	if d.closed.Load() {
		return
	}

	p := stream.Packet{
		Codec:      codec,
		Data:       append([]byte(nil), payload...),
		Timestamp:  time.Now(),
		IsKeyframe: isKeyframe,
		MediaType:  stream.MediaTypeVideo,
	}

	select {
	case d.packetChan <- p:
		if d.Status() == stream.StatusDegraded {
			d.status.Store(stream.StatusConnected)
		}
	default:
		d.status.Store(stream.StatusDegraded)
	}
}

func isH264Keyframe(payload []byte) bool {
	if len(payload) == 0 {
		return false
	}
	nalType := payload[0] & 0x1F

	switch nalType {
	case 5: // IDR slice
		return true
	case 7: // SPS (Sequence Parameter Set, signals keyframe boundary)
		return true
	case 28: // FU-A (Fragmentation Unit A - RFC 6184 §5.8)
		if len(payload) >= 2 {
			fuHeader := payload[1]
			innerType := fuHeader & 0x1F
			if innerType == 5 || innerType == 7 {
				return true
			}
		}
	case 24: // STAP-A (Single-Time Aggregation Packet)
		offset := 1
		for offset+2 < len(payload) {
			size := int(payload[offset])<<8 | int(payload[offset+1])
			offset += 2
			if offset >= len(payload) {
				break
			}
			innerType := payload[offset] & 0x1F
			if innerType == 5 || innerType == 7 {
				return true
			}
			offset += size
		}
	}
	return false
}

func isH265Keyframe(payload []byte) bool {
	if len(payload) < 2 {
		return false
	}
	nalType := (payload[0] >> 1) & 0x3F
	if nalType >= 16 && nalType <= 21 { // IDR / CRA / BLA NAL units
		return true
	}
	if nalType == 32 || nalType == 33 { // VPS / SPS
		return true
	}
	// Fragmented NAL unit: type 49 is FU in H.265 (RFC 7798 §4.4.3)
	if nalType == 49 && len(payload) >= 3 {
		fuHeader := payload[2]
		innerType := fuHeader & 0x3F
		if (innerType >= 16 && innerType <= 21) || innerType == 32 || innerType == 33 {
			return true
		}
	}
	return false
}

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	str := strings.ToLower(err.Error())
	return strings.Contains(str, "401") || strings.Contains(str, "unauthorized") || strings.Contains(str, "forbidden")
}

// ParseCredentials extracts credentials from an RTSP URL if provided.
func ParseCredentials(rawURL string) (username, password string, cleanURL string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", rawURL, err
	}
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
		u.User = nil
	}
	return username, password, u.String(), nil
}
