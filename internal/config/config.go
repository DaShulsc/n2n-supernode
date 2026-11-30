package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	CoreV3   = "v3"
	CoreN2N6 = "n2n6"
)

// N2N6Config holds independent settings for the lucktu/n2n6 supernode core.
type N2N6Config struct {
	UDPPort      int    `json:"udp_port"`      // -l <port> (also opens port+1 for NAT check)
	IPMode       string `json:"ip_mode"`       // "dual" | "4" | "6"
	PeerToken    string `json:"peer_token"`    // -E <token>
	RelayAdvert  bool   `json:"relay_advert"`  // -Z 1 (true) / -Z 0 (false)
	StatsLimit   bool   `json:"stats_limit"`   // -c <baseDir>/n2n6_stats.dat
	BrotherAddr  string `json:"brother_addr"`  // -b <host:port>
	BrotherToken string `json:"brother_token"` // -B <token>
}

// Config holds all persistent user settings stored in portable config.json.
type Config struct {
	ActiveCore string `json:"active_core"` // "v3" | "n2n6"

	// n2n v3.1.1 settings
	UDPPort         int    `json:"udp_port"`
	ManagementPort  int    `json:"management_port"`
	Federation      string `json:"federation"`
	AutoIPRange     string `json:"auto_ip_range"`
	SpoofProtection bool   `json:"spoof_protection"` // true = default on, false = pass -M

	// lucktu/n2n6 settings
	N2N6 N2N6Config `json:"n2n6"`

	// Shared runtime & UI settings
	AutoStartSvc  bool   `json:"auto_start_svc"`
	AutoRestart   bool   `json:"auto_restart"`
	CloseAction   string `json:"close_action"` // "ask" | "tray" | "exit"
	Theme         string `json:"theme"`        // "dark" | "light"
	LogLevel      string `json:"log_level"`    // "DEBUG" | "INFO" | "WARN" | "ERROR"
	RecordRawLog  bool   `json:"record_raw_log"`
	Verbose       bool   `json:"verbose"`
	LogMaxSizeMB  int    `json:"log_max_size_mb"`
	LogMaxBackups int    `json:"log_max_backups"`
	LogUIBuffer   int    `json:"log_ui_buffer"`
}

func Default() Config {
	return Config{
		ActiveCore:      CoreV3,
		UDPPort:         7654,
		ManagementPort:  5644,
		Federation:      "",
		AutoIPRange:     "10.128.255.0-10.255.255.0/24",
		SpoofProtection: true,
		N2N6: N2N6Config{
			UDPPort:     7654,
			IPMode:      "dual",
			PeerToken:   "",
			RelayAdvert: true,
			StatsLimit:  true,
		},
		AutoStartSvc:  false,
		AutoRestart:   true,
		CloseAction:   "ask",
		Theme:         "dark",
		LogLevel:      "INFO",
		RecordRawLog:  true,
		Verbose:       false,
		LogMaxSizeMB:  10,
		LogMaxBackups: 7,
		LogUIBuffer:   2000,
	}
}

func (c *Config) Sanitize() {
	def := Default()
	if c.ActiveCore != CoreV3 && c.ActiveCore != CoreN2N6 {
		c.ActiveCore = CoreV3
	}
	if c.UDPPort < 1 || c.UDPPort > 65535 {
		c.UDPPort = def.UDPPort
	}
	if c.ManagementPort < 1024 || c.ManagementPort > 65535 || c.ManagementPort == c.UDPPort {
		c.ManagementPort = def.ManagementPort
		if c.ManagementPort == c.UDPPort {
			c.ManagementPort = 5645
		}
	}
	if c.N2N6.UDPPort < 1 || c.N2N6.UDPPort > 65534 {
		c.N2N6.UDPPort = def.N2N6.UDPPort
	}
	// Keep main UDP port synchronized across both cores so switching modes uses the same port seamlessly
	if c.ActiveCore == CoreN2N6 {
		if c.N2N6.UDPPort >= 1 && c.N2N6.UDPPort <= 65534 && c.N2N6.UDPPort != c.ManagementPort {
			c.UDPPort = c.N2N6.UDPPort
		}
	} else {
		if c.UDPPort >= 1 && c.UDPPort <= 65534 && c.UDPPort != 5646 && c.UDPPort+1 != 5646 {
			c.N2N6.UDPPort = c.UDPPort
		}
	}
	switch c.N2N6.IPMode {
	case "dual", "4", "6":
	default:
		c.N2N6.IPMode = "dual"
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
		return errors.New("v3 主端口必须在 1-65535 之间")
	}
	if c.ManagementPort < 1024 || c.ManagementPort > 65535 {
		return errors.New("v3 管理端口必须在 1024-65535 之间")
	}
	if c.UDPPort == c.ManagementPort {
		return errors.New("v3 主端口和管理端口不能相同")
	}
	if c.N2N6.UDPPort < 1 || c.N2N6.UDPPort > 65534 {
		return errors.New("n2n6 主端口必须在 1-65534 之间（需预留 port+1 用于 NAT 探测）")
	}
	if c.N2N6.UDPPort == 5646 || c.N2N6.UDPPort+1 == 5646 {
		return errors.New("n2n6 主端口及 port+1 不能与管理端口 5646 冲突")
	}
	return nil
}

// ActivePorts returns the UDP ports that the currently selected core listens on.
func (c Config) ActivePorts() []int {
	if c.ActiveCore == CoreN2N6 {
		return []int{c.N2N6.UDPPort, c.N2N6.UDPPort + 1}
	}
	return []int{c.UDPPort}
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

func (s *Store) SetActiveCore(core string) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if core != CoreV3 && core != CoreN2N6 {
		return s.cfg, fmt.Errorf("未知内核: %s", core)
	}
	s.cfg.ActiveCore = core
	if err := s.saveLocked(); err != nil {
		return s.cfg, err
	}
	return s.cfg, nil
}

func (s *Store) Path() string {
	return s.path
}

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
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}
