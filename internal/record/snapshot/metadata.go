package snapshot

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"time"
)

type Format string

const (
	FormatJPEG Format = "jpeg"
	FormatPNG  Format = "png"
)

type Metadata struct {
	CameraID  string    `json:"camera_id"`
	Timestamp time.Time `json:"timestamp"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Codec     string    `json:"codec,omitempty"`
	Latitude  *float64  `json:"latitude,omitempty"`
	Longitude *float64  `json:"longitude,omitempty"`
	MGRS      string    `json:"mgrs,omitempty"`
}

// EmbedJPEGMetadata embeds EXIF APP1 and COM metadata segments into raw JPEG bytes.
func EmbedJPEGMetadata(jpegBytes []byte, meta Metadata) []byte {
	if len(jpegBytes) < 2 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return jpegBytes
	}

	var buf bytes.Buffer
	buf.Write([]byte{0xFF, 0xD8})

	commentStr := fmt.Sprintf("CameraID=%s;Timestamp=%s;Width=%d;Height=%d;Codec=%s",
		meta.CameraID, meta.Timestamp.Format(time.RFC3339), meta.Width, meta.Height, meta.Codec)
	if meta.Latitude != nil && meta.Longitude != nil {
		commentStr += fmt.Sprintf(";Lat=%.6f;Long=%.6f", *meta.Latitude, *meta.Longitude)
	}
	if meta.MGRS != "" {
		commentStr += fmt.Sprintf(";MGRS=%s", meta.MGRS)
	}

	comData := []byte(commentStr)
	comLen := uint16(len(comData) + 2)

	buf.Write([]byte{0xFF, 0xFE})
	binary.Write(&buf, binary.BigEndian, comLen)
	buf.Write(comData)

	exifBytes := buildEXIFPayload(meta)
	app1Len := uint16(len(exifBytes) + 2)

	buf.Write([]byte{0xFF, 0xE1})
	binary.Write(&buf, binary.BigEndian, app1Len)
	buf.Write(exifBytes)

	buf.Write(jpegBytes[2:])
	return buf.Bytes()
}

func buildEXIFPayload(meta Metadata) []byte {
	var buf bytes.Buffer
	buf.WriteString("Exif\x00\x00")
	buf.Write([]byte{0x49, 0x49, 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00})

	timeStr := meta.Timestamp.Format("2006:01:02 15:04:05\x00")
	camStr := meta.CameraID + "\x00"

	dataOffset := uint32(50)
	entriesCount := uint16(3)
	binary.Write(&buf, binary.LittleEndian, entriesCount)

	binary.Write(&buf, binary.LittleEndian, uint16(0x0110))
	binary.Write(&buf, binary.LittleEndian, uint16(2))
	binary.Write(&buf, binary.LittleEndian, uint32(len(camStr)))
	binary.Write(&buf, binary.LittleEndian, dataOffset)
	dataOffset += uint32(len(camStr))

	binary.Write(&buf, binary.LittleEndian, uint16(0x0132))
	binary.Write(&buf, binary.LittleEndian, uint16(2))
	binary.Write(&buf, binary.LittleEndian, uint32(len(timeStr)))
	binary.Write(&buf, binary.LittleEndian, dataOffset)
	dataOffset += uint32(len(timeStr))

	binary.Write(&buf, binary.LittleEndian, uint16(0x0100))
	binary.Write(&buf, binary.LittleEndian, uint16(4))
	binary.Write(&buf, binary.LittleEndian, uint32(1))
	binary.Write(&buf, binary.LittleEndian, uint32(meta.Width))

	binary.Write(&buf, binary.LittleEndian, uint32(0))

	buf.WriteString(camStr)
	buf.WriteString(timeStr)

	return buf.Bytes()
}

// EmbedPNGMetadata embeds tEXt metadata chunks into raw PNG bytes.
func EmbedPNGMetadata(pngBytes []byte, meta Metadata) []byte {
	if len(pngBytes) < 8 || string(pngBytes[:8]) != "\x89PNG\r\n\x1a\n" {
		return pngBytes
	}

	var buf bytes.Buffer
	buf.Write(pngBytes[:8])

	buf.Write(buildPNGtEXtChunk("CameraID", meta.CameraID))
	buf.Write(buildPNGtEXtChunk("Timestamp", meta.Timestamp.Format(time.RFC3339)))
	buf.Write(buildPNGtEXtChunk("Resolution", fmt.Sprintf("%dx%d", meta.Width, meta.Height)))
	if meta.Codec != "" {
		buf.Write(buildPNGtEXtChunk("Codec", meta.Codec))
	}
	if meta.Latitude != nil {
		buf.Write(buildPNGtEXtChunk("Latitude", fmt.Sprintf("%.6f", *meta.Latitude)))
	}
	if meta.Longitude != nil {
		buf.Write(buildPNGtEXtChunk("Longitude", fmt.Sprintf("%.6f", *meta.Longitude)))
	}
	if meta.MGRS != "" {
		buf.Write(buildPNGtEXtChunk("MGRS", meta.MGRS))
	}

	buf.Write(pngBytes[8:])
	return buf.Bytes()
}

func buildPNGtEXtChunk(keyword, val string) []byte {
	var chunkData bytes.Buffer
	chunkData.WriteString(keyword)
	chunkData.WriteByte(0)
	chunkData.WriteString(val)

	payload := chunkData.Bytes()
	length := uint32(len(payload))

	var chunk bytes.Buffer
	binary.Write(&chunk, binary.BigEndian, length)
	chunk.WriteString("tEXt")
	chunk.Write(payload)

	crcInput := append([]byte("tEXt"), payload...)
	crcVal := crc32.ChecksumIEEE(crcInput)
	binary.Write(&chunk, binary.BigEndian, crcVal)

	return chunk.Bytes()
}
