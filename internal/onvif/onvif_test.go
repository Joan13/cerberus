package onvif

import (
	"context"
	"testing"
	"time"
)

func TestParseProbeMatchResponse(t *testing.T) {
	xmlSample := `<?xml version="1.0" encoding="UTF-8"?>
<e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope"
            xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing"
            xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery">
    <e:Header>
        <w:RelatesTo>uuid:84cd5099-0526-4d6d-b873-e380f769018e</w:RelatesTo>
    </e:Header>
    <e:Body>
        <d:ProbeMatches>
            <d:ProbeMatch>
                <w:EndpointReference>
                    <w:Address>urn:uuid:11223344-5566-7788-9900-aabbccddeeff</w:Address>
                </w:EndpointReference>
                <d:Types>dn:NetworkVideoTransmitter</d:Types>
                <d:Scopes>onvif://www.onvif.org/type/NetworkVideoTransmitter onvif://www.onvif.org/name/Bosch%20FLEXIDOME onvif://www.onvif.org/hardware/NDP-5502-Z30 onvif://www.onvif.org/manufacturer/Bosch onvif://www.onvif.org/model/FLEXIDOME</d:Scopes>
                <d:XAddrs>http://192.168.1.150:80/onvif/device_service</d:XAddrs>
            </d:ProbeMatch>
        </d:ProbeMatches>
    </e:Body>
</e:Envelope>`

	dev, err := parseProbeMatchResponse([]byte(xmlSample))
	if err != nil {
		t.Fatalf("failed to parse ProbeMatch XML: %v", err)
	}

	if dev.Manufacturer != "Bosch" {
		t.Errorf("expected manufacturer 'Bosch', got '%s'", dev.Manufacturer)
	}
	if dev.Model != "FLEXIDOME" {
		t.Errorf("expected model 'FLEXIDOME', got '%s'", dev.Model)
	}
	if dev.RTSPURL != "rtsp://192.168.1.150:554/onvif/profile1" {
		t.Errorf("expected RTSP URL 'rtsp://192.168.1.150:554/onvif/profile1', got '%s'", dev.RTSPURL)
	}
}

func TestDiscovery_EmptyNetwork(t *testing.T) {
	service := NewDiscoveryService(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	devices, err := service.Discover(ctx)
	if err != nil {
		t.Fatalf("discovery error: %v", err)
	}

	// In isolated environments without ONVIF cameras, Discover must return a genuine empty list,
	// never fabricating fake camera entries.
	if devices == nil {
		t.Error("expected non-nil slice of discovered devices")
	}
	if len(devices) > 0 {
		for _, d := range devices {
			if d.ID == "urn:uuid:9f34-45a1-89b2-onvif-cam-1" {
				t.Errorf("CRITICAL: discovered fake fallback camera %s", d.ID)
			}
		}
	}
}

