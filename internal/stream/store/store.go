package store

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"cerberus/internal/security/crypto"
	"cerberus/internal/security/ssrf"
)

var (
	ErrStreamNotFound = errors.New("stream not found")
	ErrInvalidURL     = errors.New("invalid stream URL")
	ErrInvalidName    = errors.New("stream name cannot be empty")
	ErrAlreadyExists  = errors.New("stream with given ID already exists")
)

type StreamProtocol string

const (
	ProtocolRTSP  StreamProtocol = "RTSP"
	ProtocolRTSPS StreamProtocol = "RTSPS"
	ProtocolMJPEG StreamProtocol = "MJPEG"
)

type CredentialType string

const (
	CredNone   CredentialType = "none"
	CredBasic  CredentialType = "basic"
	CredDigest CredentialType = "digest"
	CredBearer CredentialType = "bearer"
	CredInURL  CredentialType = "in_url"
)

type Credentials struct {
	Type     CredentialType `json:"type" yaml:"type"`
	Username string         `json:"username,omitempty" yaml:"username,omitempty"`
	Password string         `json:"password,omitempty" yaml:"password,omitempty"`
	Token    string         `json:"token,omitempty" yaml:"token,omitempty"`
}

type StreamConfig struct {
	ID              string         `json:"id" yaml:"id"`
	Name            string         `json:"name" yaml:"name"`
	URL             string         `json:"url" yaml:"url"`
	Protocol        StreamProtocol `json:"protocol" yaml:"protocol"`
	Enabled         bool           `json:"enabled" yaml:"enabled"`
	Tags            []string       `json:"tags" yaml:"tags"`
	PreRollSeconds  int            `json:"pre_roll_seconds,omitempty" yaml:"pre_roll_seconds,omitempty"`
	PostRollSeconds int            `json:"post_roll_seconds,omitempty" yaml:"post_roll_seconds,omitempty"`
	Credentials     Credentials    `json:"credentials" yaml:"credentials"`
	CreatedAt       time.Time      `json:"created_at" yaml:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at" yaml:"updated_at"`
}

// Sanitize returns a copy of StreamConfig with sensitive password/token fields redacted.
func (s StreamConfig) Sanitize() StreamConfig {
	cpy := s
	if cpy.Credentials.Password != "" {
		cpy.Credentials.Password = "******"
	}
	if cpy.Credentials.Token != "" {
		cpy.Credentials.Token = "******"
	}
	return cpy
}

type Store struct {
	mu            sync.RWMutex
	streams       map[string]StreamConfig
	purgedStorage map[string]bool
	persistPath   string
}

func NewStore() *Store {
	return &Store{
		streams:       make(map[string]StreamConfig),
		purgedStorage: make(map[string]bool),
	}
}

// SetPersistPath sets a file path (.yaml, .yml, or .json) to automatically persist changes to.
func (s *Store) SetPersistPath(path string) {
	s.mu.Lock()
	s.persistPath = path
	s.mu.Unlock()
}

// PersistPath returns the current file path used for auto-persistence.
func (s *Store) PersistPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.persistPath
}

func (s *Store) encryptedList() []StreamConfig {
	list := s.List("", nil)
	out := make([]StreamConfig, len(list))
	for i, item := range list {
		cpy := item
		if cpy.Credentials.Password != "" {
			if enc, err := crypto.Encrypt(cpy.Credentials.Password); err == nil {
				cpy.Credentials.Password = enc
			}
		}
		if cpy.Credentials.Token != "" {
			if enc, err := crypto.Encrypt(cpy.Credentials.Token); err == nil {
				cpy.Credentials.Token = enc
			}
		}
		out[i] = cpy
	}
	return out
}

func (s *Store) persist() {
	p := s.PersistPath()
	if p == "" {
		return
	}
	ext := strings.ToLower(filepath.Ext(p))
	var data []byte
	var err error
	if ext == ".json" {
		data, err = json.MarshalIndent(s.encryptedList(), "", "  ")
	} else {
		data, err = yaml.Marshal(s.encryptedList())
	}
	if err == nil {
		_ = os.WriteFile(p, data, 0644)
	}
}

// DetectProtocol tries to infer protocol from URL scheme.
func DetectProtocol(rawURL string) StreamProtocol {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ProtocolRTSP
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "rtsps":
		return ProtocolRTSPS
	case "http", "https":
		return ProtocolMJPEG
	default:
		return ProtocolRTSP
	}
}

func ValidateStreamConfig(cfg *StreamConfig) error {
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		return ErrInvalidName
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.URL == "" {
		return ErrInvalidURL
	}
	if err := ssrf.ValidateStreamURL(cfg.URL); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}

	if cfg.Protocol == "" {
		cfg.Protocol = DetectProtocol(cfg.URL)
	}

	if cfg.Credentials.Type == "" {
		cfg.Credentials.Type = CredNone
	}

	return nil
}

func (s *Store) Add(cfg StreamConfig) (StreamConfig, error) {
	if err := ValidateStreamConfig(&cfg); err != nil {
		return StreamConfig{}, err
	}

	if crypto.IsEncrypted(cfg.Credentials.Password) {
		if dec, err := crypto.Decrypt(cfg.Credentials.Password); err == nil {
			cfg.Credentials.Password = dec
		}
	}
	if crypto.IsEncrypted(cfg.Credentials.Token) {
		if dec, err := crypto.Decrypt(cfg.Credentials.Token); err == nil {
			cfg.Credentials.Token = dec
		}
	}

	s.mu.Lock()
	if cfg.ID != "" {
		if _, exists := s.streams[cfg.ID]; exists {
			s.mu.Unlock()
			return StreamConfig{}, ErrAlreadyExists
		}
	} else {
		cfg.ID = uuid.New().String()
	}

	now := time.Now().UTC()
	cfg.CreatedAt = now
	cfg.UpdatedAt = now

	s.streams[cfg.ID] = cfg
	s.mu.Unlock()
	s.persist()
	return cfg, nil
}

func (s *Store) Get(id string) (StreamConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cfg, exists := s.streams[id]
	if !exists {
		return StreamConfig{}, ErrStreamNotFound
	}
	return cfg, nil
}

func (s *Store) Update(id string, cfg StreamConfig) (StreamConfig, error) {
	if err := ValidateStreamConfig(&cfg); err != nil {
		return StreamConfig{}, err
	}

	if crypto.IsEncrypted(cfg.Credentials.Password) {
		if dec, err := crypto.Decrypt(cfg.Credentials.Password); err == nil {
			cfg.Credentials.Password = dec
		}
	}
	if crypto.IsEncrypted(cfg.Credentials.Token) {
		if dec, err := crypto.Decrypt(cfg.Credentials.Token); err == nil {
			cfg.Credentials.Token = dec
		}
	}

	s.mu.Lock()
	existing, exists := s.streams[id]
	if !exists {
		s.mu.Unlock()
		return StreamConfig{}, ErrStreamNotFound
	}

	cfg.ID = id
	cfg.CreatedAt = existing.CreatedAt
	cfg.UpdatedAt = time.Now().UTC()

	// Preserve password if blank in update payload
	if cfg.Credentials.Password == "" || cfg.Credentials.Password == "******" {
		cfg.Credentials.Password = existing.Credentials.Password
	}
	if cfg.Credentials.Token == "" || cfg.Credentials.Token == "******" {
		cfg.Credentials.Token = existing.Credentials.Token
	}

	s.streams[id] = cfg
	s.mu.Unlock()
	s.persist()
	return cfg, nil
}

func (s *Store) Toggle(id string) (StreamConfig, error) {
	s.mu.Lock()
	cfg, exists := s.streams[id]
	if !exists {
		s.mu.Unlock()
		return StreamConfig{}, ErrStreamNotFound
	}

	cfg.Enabled = !cfg.Enabled
	cfg.UpdatedAt = time.Now().UTC()
	s.streams[id] = cfg
	s.mu.Unlock()
	s.persist()
	return cfg, nil
}

func (s *Store) Delete(id string, purgeStorage bool) error {
	s.mu.Lock()
	if _, exists := s.streams[id]; !exists {
		s.mu.Unlock()
		return ErrStreamNotFound
	}

	delete(s.streams, id)
	if purgeStorage {
		s.purgedStorage[id] = true
	}
	s.mu.Unlock()
	s.persist()
	return nil
}

func (s *Store) List(tagFilter string, enabledFilter *bool) []StreamConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []StreamConfig
	for _, cfg := range s.streams {
		if enabledFilter != nil && cfg.Enabled != *enabledFilter {
			continue
		}
		if tagFilter != "" {
			matched := false
			for _, t := range cfg.Tags {
				if strings.EqualFold(t, tagFilter) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		result = append(result, cfg)
	}

	return result
}

func (s *Store) ImportJSON(data []byte) (int, error) {
	var items []StreamConfig
	err := json.Unmarshal(data, &items)
	if err != nil {
		var single StreamConfig
		if errSingle := json.Unmarshal(data, &single); errSingle == nil {
			items = []StreamConfig{single}
		} else {
			return 0, fmt.Errorf("invalid JSON stream import format: %w", err)
		}
	}

	count := 0
	for _, item := range items {
		_, err := s.Add(item)
		if err == nil {
			count++
		}
	}
	return count, nil
}

// ExportJSON serialises the store. Credentials are redacted unless the caller
// asks for them: a redacted export cannot be re-imported, so a backup that is
// meant to round-trip has to opt in explicitly.
func (s *Store) ExportJSON(includeCredentials bool) ([]byte, error) {
	return json.MarshalIndent(s.exportList(includeCredentials), "", "  ")
}

func (s *Store) exportList(includeCredentials bool) []StreamConfig {
	list := s.List("", nil)
	if includeCredentials {
		return list
	}
	out := make([]StreamConfig, len(list))
	for i, item := range list {
		out[i] = item.Sanitize()
	}
	return out
}

func (s *Store) ImportYAML(data []byte) (int, error) {
	var items []StreamConfig
	err := yaml.Unmarshal(data, &items)
	if err != nil {
		var single StreamConfig
		if errSingle := yaml.Unmarshal(data, &single); errSingle == nil {
			items = []StreamConfig{single}
		} else {
			return 0, fmt.Errorf("invalid YAML stream import format: %w", err)
		}
	}

	count := 0
	for _, item := range items {
		_, err := s.Add(item)
		if err == nil {
			count++
		}
	}
	return count, nil
}

func (s *Store) ExportYAML(includeCredentials bool) ([]byte, error) {
	return yaml.Marshal(s.exportList(includeCredentials))
}

func (s *Store) ImportCSV(data []byte) (int, error) {
	r := csv.NewReader(bytes.NewReader(data))
	records, err := r.ReadAll()
	if err != nil {
		return 0, err
	}
	if len(records) < 2 {
		return 0, errors.New("CSV must contain a header and at least one data row")
	}

	count := 0
	// Header format: Name,URL,Protocol,Enabled,Tags,CredType,Username,Password
	for i, row := range records {
		if i == 0 {
			continue // skip header
		}
		if len(row) < 2 {
			continue
		}

		cfg := StreamConfig{
			Name: row[0],
			URL:  row[1],
		}
		if len(row) > 2 && row[2] != "" {
			cfg.Protocol = StreamProtocol(strings.ToUpper(row[2]))
		}
		if len(row) > 3 {
			cfg.Enabled = strings.ToLower(row[3]) == "true" || row[3] == "1"
		} else {
			cfg.Enabled = true
		}
		if len(row) > 4 && row[4] != "" {
			cfg.Tags = strings.Split(row[4], ";")
		}
		if len(row) > 5 {
			cfg.Credentials.Type = CredentialType(row[5])
		}
		if len(row) > 6 {
			cfg.Credentials.Username = row[6]
		}
		if len(row) > 7 {
			cfg.Credentials.Password = row[7]
		}

		_, err := s.Add(cfg)
		if err == nil {
			count++
		}
	}
	return count, nil
}

func (s *Store) ExportCSV(includeCredentials bool) ([]byte, error) {
	list := s.exportList(includeCredentials)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)

	// Write header
	err := w.Write([]string{"Name", "URL", "Protocol", "Enabled", "Tags", "CredType", "Username", "Password"})
	if err != nil {
		return nil, err
	}

	for _, item := range list {
		tags := strings.Join(item.Tags, ";")
		record := []string{
			item.Name,
			item.URL,
			string(item.Protocol),
			fmt.Sprintf("%t", item.Enabled),
			tags,
			string(item.Credentials.Type),
			item.Credentials.Username,
			item.Credentials.Password,
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// IsPurged returns true if the stream's storage was requested to be purged upon deletion.
func (s *Store) IsPurged(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.purgedStorage[id]
}
