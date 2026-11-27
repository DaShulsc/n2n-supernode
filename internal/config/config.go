package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Config holds all persistent user settings stored in portable config.json.
type Config struct {
	UDPPort         int    `json:"udp_port"`
	ManagementPort  int    `json:"management_port"`
	Federation      string `json:"federation"`
	AutoIPRange     string `json:"auto_ip_range"`
	SpoofProtection bool   `json:"spoof_protection"` // true = default on, false = pass -M
	AutoStartSvc    bool   `json:"auto_start_svc"`
	AutoRestart     bool   `json:"auto_restart"`
	CloseAction     string `json:"close_action"` // "ask" | "tray" | "exit"
	Theme           string `json:"theme"`        // "dark" | "light"
	LogLevel        string `json:"log_level"`    // "DEBUG" | "INFO" | "WARN" | "ERROR"
	RecordRawLog    bool   `json:"record_raw_log"`
	Verbose         bool   `json:"verbose"`
	LogMaxSizeMB    int    `json:"log_max_size_mb"`
	LogMaxBackups   int    `json:"log_max_backups"`
	LogUIBuffer     int    `json:"log_ui_buffer"`
}

func Default() Config {
	return Config{
		UDPPort:         7654,
		ManagementPort:  5644,
		Federation:      "",
		AutoIPRange:     "10.128.255.0-10.255.255.0/24",
		SpoofProtection: true,
		AutoStartSvc:    false,
		AutoRestart:     true,
		CloseAction:     "ask",
		Theme:           "dark",
		LogLevel:        "INFO",
		RecordRawLog:    true,
		Verbose:         false,
		LogMaxSizeMB:    10,
		LogMaxBackups:   7,
		LogUIBuffer:     2000,
	}
}

func (c *Config) Sanitize() {
	def := Default()
	if c.UDPPort < 1 || c.UDPPort > 65535 {
		c.UDPPort = def.UDPPort
	}
	if c.ManagementPort < 1024 || c.ManagementPort > 65535 || c.ManagementPort == c.UDPPort {
		c.ManagementPort = def.ManagementPort
		if c.ManagementPort == c.UDPPort {
			c.ManagementPort = 5645
		}
	}
	switch c.CloseAction {
	case "ask", "tray", "exit":
	default:
		c.CloseAction = def.CloseAction
	}
	switch c.Theme {
	case "dark", "light":
	default:
		c.Theme = def.Theme
	}
	switch c.LogLevel {
	case "DEBUG", "INFO", "WARN", "ERROR":
	default:
		c.LogLevel = def.LogLevel
	}
	if c.LogMaxSizeMB < 1 || c.LogMaxSizeMB > 200 {
		c.LogMaxSizeMB = def.LogMaxSizeMB
	}
	if c.LogMaxBackups < 1 || c.LogMaxBackups > 50 {
		c.LogMaxBackups = def.LogMaxBackups
	}
	if c.LogUIBuffer < 200 || c.LogUIBuffer > 10000 {
		c.LogUIBuffer = def.LogUIBuffer
	}
}

func (c Config) Validate() error {
	if c.UDPPort < 1 || c.UDPPort > 65535 {
		return errors.New("主端口必须在 1-65535 之间")
	}
	if c.ManagementPort < 1024 || c.ManagementPort > 65535 {
		return errors.New("管理端口必须在 1024-65535 之间")
	}
	if c.UDPPort == c.ManagementPort {
		return errors.New("主端口和管理端口不能相同")
	}
	return nil
}

// Store manages thread-safe loading and atomic saving of Config.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func NewStore(baseDir string) (*Store, error) {
	s := &Store{
		path: filepath.Join(baseDir, "config.json"),
		cfg:  Default(),
	}
	if data, err := os.ReadFile(s.path); err == nil {
		if err := json.Unmarshal(data, &s.cfg); err != nil {
			// Backup corrupted config and fall back to defaults
			_ = os.WriteFile(s.path+".bak", data, 0644)
			s.cfg = Default()
		}
		s.cfg.Sanitize()
	} else if os.IsNotExist(err) {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	return s, nil
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Store) Update(next Config) (Config, error) {
	if err := next.Validate(); err != nil {
		return s.Get(), err
	}
	next.Sanitize()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = next
	if err := s.saveLocked(); err != nil {
		return s.cfg, err
	}
	return s.cfg, nil
}

func (s *Store) Path() string {
	return s.path
}

// saveLocked writes to a temp file in the same directory and atomically renames it.
func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("sync temp config: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// On Windows os.Rename replaces existing destination atomically since Go 1.5 (MoveFileExW MOVEFILE_REPLACE_EXISTING)
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}
