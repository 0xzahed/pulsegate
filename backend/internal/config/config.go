// Package config loads config/pulsegate.yaml.
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Gateway Gateway `yaml:"gateway"`
	Health  Health  `yaml:"health"`
	Alerts  Alerts  `yaml:"alerts"`
	Seed    Seed    `yaml:"seed"`
}

type Gateway struct {
	Listen         string        `yaml:"listen"`
	RateLimit      RateLimit     `yaml:"rate_limit"`
	RetryAttempts  int           `yaml:"retry_attempts"`
	RequestTimeout time.Duration `yaml:"request_timeout"`
	// EjectAfter consecutive proxy failures take a backend out locally for EjectFor,
	// before Pulse has even noticed. This is the fast half of failover.
	EjectAfter int           `yaml:"eject_after"`
	EjectFor   time.Duration `yaml:"eject_for"`
}

type RateLimit struct {
	RPS   float64 `yaml:"rps"` // 0 disables rate limiting
	Burst int     `yaml:"burst"`
}

type Health struct {
	Path          string        `yaml:"path"`
	Interval      time.Duration `yaml:"interval"`
	Timeout       time.Duration `yaml:"timeout"`
	FailThreshold int           `yaml:"fail_threshold"`
	PassThreshold int           `yaml:"pass_threshold"`
	TargetLatency time.Duration `yaml:"target_latency"`
	SlowStart     time.Duration `yaml:"slow_start"`
	EWMAAlpha     float64       `yaml:"ewma_alpha"`
}

type Alerts struct {
	Cooldown time.Duration `yaml:"cooldown"`
}

type Seed struct {
	Pools      []SeedPool      `yaml:"pools"`
	Monitors   []SeedMonitor   `yaml:"monitors"`
	StatusPage *SeedStatusPage `yaml:"status_page"`
}

type SeedPool struct {
	Name       string        `yaml:"name"`
	PathPrefix string        `yaml:"path_prefix"`
	Algorithm  string        `yaml:"algorithm"`
	Backends   []SeedBackend `yaml:"backends"`
}

type SeedBackend struct {
	Name   string `yaml:"name"`
	URL    string `yaml:"url"`
	Weight int    `yaml:"weight"`
}

type SeedMonitor struct {
	Name   string `yaml:"name"`
	Type   string `yaml:"type"`
	Target string `yaml:"target"`
}

type SeedStatusPage struct {
	Slug        string `yaml:"slug"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
}

// Default returns the settings used when a field is missing from the file.
func Default() Config {
	return Config{
		Gateway: Gateway{
			Listen:         ":8080",
			RetryAttempts:  1,
			RequestTimeout: 15 * time.Second,
			EjectAfter:     3,
			EjectFor:       10 * time.Second,
		},
		Health: Health{
			Path:          "/health",
			Interval:      10 * time.Second,
			Timeout:       2 * time.Second,
			FailThreshold: 3,
			PassThreshold: 3,
			TargetLatency: 200 * time.Millisecond,
			SlowStart:     60 * time.Second,
			EWMAAlpha:     0.3,
		},
		Alerts: Alerts{Cooldown: 15 * time.Minute},
	}
}

// Load reads path (if it exists) over the defaults and validates the result.
func Load(path string) (Config, error) {
	c := Default()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil
		}
		return c, err
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", path, err)
	}
	return c, c.validate()
}

func (c *Config) validate() error {
	h := &c.Health
	if !strings.HasPrefix(h.Path, "/") {
		return fmt.Errorf("health.path must start with /")
	}
	if h.Interval < time.Second || h.Timeout <= 0 || h.Timeout >= h.Interval {
		return fmt.Errorf("health.interval must be >= 1s and health.timeout below it")
	}
	if h.FailThreshold < 1 || h.PassThreshold < 1 {
		return fmt.Errorf("health thresholds must be >= 1")
	}
	if h.EWMAAlpha <= 0 || h.EWMAAlpha > 1 {
		return fmt.Errorf("health.ewma_alpha must be in (0,1]")
	}
	if h.TargetLatency <= 0 {
		return fmt.Errorf("health.target_latency must be > 0")
	}
	if c.Gateway.RetryAttempts < 0 || c.Gateway.RetryAttempts > 3 {
		return fmt.Errorf("gateway.retry_attempts must be 0..3")
	}
	return nil
}

// Path returns the config file location from PULSEGATE_CONFIG or the default.
func Path() string {
	if p := os.Getenv("PULSEGATE_CONFIG"); p != "" {
		return p
	}
	return "config/pulsegate.yaml"
}
