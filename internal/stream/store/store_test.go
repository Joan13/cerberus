package store

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAddDuplicateID(t *testing.T) {
	st := NewStore()

	cfg1 := StreamConfig{
		ID:       "custom-id-123",
		Name:     "Camera One",
		URL:      "rtsp://192.168.1.10/stream1",
		Protocol: ProtocolRTSP,
		Enabled:  true,
	}

	_, err1 := st.Add(cfg1)
	if err1 != nil {
		t.Fatalf("failed to add first stream: %v", err1)
	}

	cfg2 := StreamConfig{
		ID:       "custom-id-123", // Duplicate ID
		Name:     "Camera Two Override",
		URL:      "rtsp://192.168.1.20/stream2",
		Protocol: ProtocolRTSP,
		Enabled:  true,
	}

	_, err2 := st.Add(cfg2)
	if !errors.Is(err2, ErrAlreadyExists) {
		t.Errorf("expected ErrAlreadyExists on duplicate Add, got %v", err2)
	}

	// Verify original stream was not modified
	fetched, errGet := st.Get("custom-id-123")
	if errGet != nil {
		t.Fatalf("failed to get stream: %v", errGet)
	}
	if fetched.Name != "Camera One" {
		t.Errorf("expected original stream name 'Camera One', got '%s'", fetched.Name)
	}
}

func TestStoreCRUD(t *testing.T) {
	st := NewStore()

	cfg := StreamConfig{
		Name:     "Front Gate Camera",
		URL:      "rtsp://192.168.1.10/stream1",
		Protocol: ProtocolRTSP,
		Enabled:  true,
		Tags:     []string{"entrance", "exterior"},
		Credentials: Credentials{
			Type:     CredBasic,
			Username: "admin",
			Password: "secretpassword123",
		},
	}

	created, err := st.Add(cfg)
	if err != nil {
		t.Fatalf("failed to add stream: %v", err)
	}

	if created.ID == "" {
		t.Error("expected non-empty UUID for stream")
	}

	fetched, err := st.Get(created.ID)
	if err != nil {
		t.Fatalf("failed to get stream: %v", err)
	}
	if fetched.Name != "Front Gate Camera" {
		t.Errorf("expected name 'Front Gate Camera', got '%s'", fetched.Name)
	}

	// Test Sanitization
	sanitized := fetched.Sanitize()
	if sanitized.Credentials.Password != "******" {
		t.Errorf("expected redacted password, got '%s'", sanitized.Credentials.Password)
	}

	// Test Update
	fetched.Name = "Front Gate Camera Updated"
	updated, err := st.Update(created.ID, fetched)
	if err != nil {
		t.Fatalf("failed to update stream: %v", err)
	}
	if updated.Name != "Front Gate Camera Updated" {
		t.Errorf("expected updated name, got '%s'", updated.Name)
	}

	// Test Toggle
	toggled, err := st.Toggle(created.ID)
	if err != nil {
		t.Fatalf("failed to toggle stream: %v", err)
	}
	if toggled.Enabled != false {
		t.Error("expected stream to be disabled after toggle")
	}

	// Test Delete with storage purge
	err = st.Delete(created.ID, true)
	if err != nil {
		t.Fatalf("failed to delete stream: %v", err)
	}
	if !st.IsPurged(created.ID) {
		t.Error("expected storage purge flag to be set for stream")
	}

	_, err = st.Get(created.ID)
	if err != ErrStreamNotFound {
		t.Errorf("expected ErrStreamNotFound, got %v", err)
	}
}

func TestStoreImportExport(t *testing.T) {
	st := NewStore()

	// 1. JSON Import/Export
	jsonPayload := `[
		{
			"name": "Lobby Cam",
			"url": "rtsp://10.0.0.5/live",
			"protocol": "RTSP",
			"enabled": true,
			"tags": ["lobby", "indoor"]
		}
	]`
	count, err := st.ImportJSON([]byte(jsonPayload))
	if err != nil {
		t.Fatalf("failed to import JSON: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 imported stream, got %d", count)
	}

	exportedJSON, err := st.ExportJSON(false)
	if err != nil {
		t.Fatalf("failed to export JSON: %v", err)
	}
	if len(exportedJSON) == 0 {
		t.Error("expected non-empty exported JSON")
	}

	// 2. YAML Import/Export
	yamlPayload := `
- name: Parking Lot Cam
  url: rtsps://10.0.0.6/sec
  protocol: RTSPS
  enabled: true
  tags:
    - outdoor
    - parking
`
	countYAML, err := st.ImportYAML([]byte(yamlPayload))
	if err != nil {
		t.Fatalf("failed to import YAML: %v", err)
	}
	if countYAML != 1 {
		t.Errorf("expected 1 imported YAML stream, got %d", countYAML)
	}

	exportedYAML, err := st.ExportYAML(false)
	if err != nil {
		t.Fatalf("failed to export YAML: %v", err)
	}
	if len(exportedYAML) == 0 {
		t.Error("expected non-empty exported YAML")
	}

	// 3. CSV Import/Export
	csvPayload := "Name,URL,Protocol,Enabled,Tags,CredType,Username,Password\nWarehouse Cam,http://10.0.0.7/mjpeg,MJPEG,true,warehouse;storage,none,,\n"
	countCSV, err := st.ImportCSV([]byte(csvPayload))
	if err != nil {
		t.Fatalf("failed to import CSV: %v", err)
	}
	if countCSV != 1 {
		t.Errorf("expected 1 imported CSV stream, got %d", countCSV)
	}

	exportedCSV, err := st.ExportCSV(false)
	if err != nil {
		t.Fatalf("failed to export CSV: %v", err)
	}
	if len(exportedCSV) == 0 {
		t.Error("expected non-empty exported CSV")
	}

	// Filter test
	lobbyStreams := st.List("lobby", nil)
	if len(lobbyStreams) != 1 {
		t.Errorf("expected 1 stream for tag 'lobby', got %d", len(lobbyStreams))
	}
}

func TestStore_EncryptedPersistence(t *testing.T) {
	tempFile := t.TempDir() + "/cameras.yaml"
	st := NewStore()
	st.SetPersistPath(tempFile)

	rawPass := "MySuperConfidentialPassword99!"
	_, err := st.Add(StreamConfig{
		Name: "Secure Vault",
		URL:  "rtsp://192.168.1.200/live",
		Credentials: Credentials{
			Type:     CredBasic,
			Username: "vaultadmin",
			Password: rawPass,
		},
	})
	if err != nil {
		t.Fatalf("failed to add stream: %v", err)
	}

	// Read file from disk directly: plaintext password must NOT appear anywhere on disk!
	fileBytes, err := os.ReadFile(tempFile)
	if err != nil {
		t.Fatalf("failed to read persisted file: %v", err)
	}
	content := string(fileBytes)

	if strings.Contains(content, rawPass) {
		t.Errorf("SECURITY FAILURE: raw password %q found in plain text in persisted file %s", rawPass, tempFile)
	}
	if !strings.Contains(content, "enc:v1:") {
		t.Errorf("expected persisted file to contain enc:v1: encrypted token, got:\n%s", content)
	}

	// Now create a fresh store and import from the persisted file
	st2 := NewStore()
	count, err := st2.ImportYAML(fileBytes)
	if err != nil {
		t.Fatalf("failed to load encrypted YAML: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 loaded stream, got %d", count)
	}

	// In memory, the stream should have the raw password decrypted so the camera driver can connect!
	streams := st2.List("", nil)
	if len(streams) != 1 {
		t.Fatalf("expected 1 stream in memory, got %d", len(streams))
	}
	if streams[0].Credentials.Password != rawPass {
		t.Errorf("expected decrypted in-memory password %q, got %q", rawPass, streams[0].Credentials.Password)
	}
}

