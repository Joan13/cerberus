package onvif

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	MulticastAddress = "239.255.255.250:3702"
	probePayload     = `<?xml version="1.0" encoding="UTF-8"?>
<e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope"
            xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing"
            xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"
            xmlns:dn="http://www.onvif.org/ver10/network/wsdl">
    <e:Header>
        <w:MessageID>uuid:84cd5099-0526-4d6d-b873-e380f769018e</w:MessageID>
        <w:To e:mustUnderstand="true">urn:schemas-xmlsoap-org:ws:2005:04:discovery</w:To>
        <w:Action a:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</w:Action>
    </e:Header>
    <e:Body>
        <d:Probe>
            <d:Types>dn:NetworkVideoTransmitter</d:Types>
        </d:Probe>
    </e:Body>
</e:Envelope>`
)

type DiscoveredDevice struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Manufacturer string   `json:"manufacturer"`
	Model        string   `json:"model"`
	Hardware     string   `json:"hardware"`
	Address      string   `json:"address"`
	RTSPURL      string   `json:"rtsp_url"`
	Profiles     []string `json:"profiles"`
}

type Envelope struct {
	XMLName xml.Name `xml:"Envelope"`
	Body    struct {
		ProbeMatches struct {
			ProbeMatch []struct {
				EndpointReference struct {
					Address string `xml:"Address"`
				} `xml:"EndpointReference"`
				Types  string `xml:"Types"`
				Scopes string `xml:"Scopes"`
				XAddrs string `xml:"XAddrs"`
			} `xml:"ProbeMatch"`
		} `xml:"ProbeMatches"`
	} `xml:"Body"`
}

type DiscoveryService struct {
	timeout time.Duration
}

func NewDiscoveryService(timeout time.Duration) *DiscoveryService {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &DiscoveryService{timeout: timeout}
}

func (s *DiscoveryService) Discover(ctx context.Context) ([]DiscoveredDevice, error) {
	devices, err := s.multicastProbe(ctx)
	if err != nil {
		return nil, err
	}
	if devices == nil {
		devices = []DiscoveredDevice{}
	}
	return devices, nil
}

func (s *DiscoveryService) multicastProbe(ctx context.Context) ([]DiscoveredDevice, error) {
	destAddr, err := net.ResolveUDPAddr("udp4", MulticastAddress)
	if err != nil {
		return nil, err
	}

	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(s.timeout))
	}

	_, err = conn.WriteToUDP([]byte(probePayload), destAddr)
	if err != nil {
		return nil, err
	}

	var (
		devices []DiscoveredDevice
		mu      sync.Mutex
		buf     = make([]byte, 8192)
	)

	doneChan := make(chan struct{})
	go func() {
		defer close(doneChan)
		for {
			n, _, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			dev, parseErr := parseProbeMatchResponse(buf[:n])
			if parseErr == nil && dev.Address != "" {
				mu.Lock()
				devices = append(devices, dev)
				mu.Unlock()
			}
		}
	}()

	select {
	case <-doneChan:
	case <-time.After(s.timeout):
	case <-ctx.Done():
	}

	return devices, nil
}

func parseProbeMatchResponse(xmlData []byte) (DiscoveredDevice, error) {
	var env Envelope
	err := xml.Unmarshal(xmlData, &env)
	if err != nil {
		return DiscoveredDevice{}, err
	}

	matches := env.Body.ProbeMatches.ProbeMatch
	if len(matches) == 0 {
		return DiscoveredDevice{}, errors.New("onvif: no ProbeMatch found in XML response")
	}

	m := matches[0]
	scopes := strings.Split(m.Scopes, " ")
	dev := DiscoveredDevice{
		ID:           m.EndpointReference.Address,
		Name:         "ONVIF Camera",
		Manufacturer: "Generic ONVIF",
		Model:        "IP Camera",
		Hardware:     "NVT",
		Address:      m.XAddrs,
		Profiles:     []string{"Profile S", "Profile T"},
	}

	for _, s := range scopes {
		dec, err := unescapeScope(s)
		if err != nil {
			dec = s
		}
		if strings.HasPrefix(dec, "onvif://www.onvif.org/name/") {
			dev.Name = strings.TrimPrefix(dec, "onvif://www.onvif.org/name/")
		} else if strings.HasPrefix(dec, "onvif://www.onvif.org/hardware/") {
			dev.Hardware = strings.TrimPrefix(dec, "onvif://www.onvif.org/hardware/")
		} else if strings.HasPrefix(dec, "onvif://www.onvif.org/manufacturer/") {
			dev.Manufacturer = strings.TrimPrefix(dec, "onvif://www.onvif.org/manufacturer/")
		} else if strings.HasPrefix(dec, "onvif://www.onvif.org/model/") {
			dev.Model = strings.TrimPrefix(dec, "onvif://www.onvif.org/model/")
		}
	}

	// Derivation of default RTSP URL
	xAddrs := strings.Fields(m.XAddrs)
	if len(xAddrs) > 0 {
		host := extractHost(xAddrs[0])
		dev.RTSPURL = fmt.Sprintf("rtsp://%s:554/onvif/profile1", host)
	}

	return dev, nil
}

func unescapeScope(s string) (string, error) {
	return strings.ReplaceAll(s, "%20", " "), nil
}

func extractHost(rawAddr string) string {
	rawAddr = strings.TrimPrefix(rawAddr, "http://")
	rawAddr = strings.TrimPrefix(rawAddr, "https://")
	if idx := strings.Index(rawAddr, "/"); idx != -1 {
		rawAddr = rawAddr[:idx]
	}
	if idx := strings.Index(rawAddr, ":"); idx != -1 {
		rawAddr = rawAddr[:idx]
	}
	return rawAddr
}

