// Package config loads and validates the exporter configuration.
// Each Load returns an immutable snapshot backed by a private viper
// instance, so hot reloads never race with in-flight scans.
package config

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

// AddressPort is a static scan target defined in the config file.
type AddressPort struct {
	NodeIp   string `mapstructure:"node_ip"`
	Ports    string `mapstructure:"ports"`
	Hostname string `mapstructure:"hostname"`
}

// Query is a Prometheus API query used to discover scan targets.
type Query struct {
	API    string `mapstructure:"api"`
	Labels struct {
		Hostname string `mapstructure:"hostname"`
		NodeIp   string `mapstructure:"node_ip"`
		Ports    string `mapstructure:"ports"`
	} `mapstructure:"labels"`
}

// Config is an immutable snapshot of the exporter configuration.
type Config struct {
	ScanSource      string
	TimeoutMs       int
	Process         int
	NodeProcess     int
	Debug           bool
	ScanInterval    time.Duration
	ScanAddressPort []AddressPort
	Queries         []Query
}

// Load reads file into a validated Config snapshot.
// scanSource comes from the --scan_source flag (configfile/prometheus).
func Load(file, scanSource string) (*Config, error) {
	v := viper.New()
	v.SetConfigType("yaml")
	v.SetConfigFile(file)
	v.SetDefault("timeout_ms", 200)
	v.SetDefault("process", 10)
	v.SetDefault("node_process", 4)
	v.SetDefault("scan_interval", 60)
	v.SetDefault("debug", false)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	cfg := &Config{
		ScanSource:   scanSource,
		TimeoutMs:    v.GetInt("timeout_ms"),
		Process:      v.GetInt("process"),
		NodeProcess:  v.GetInt("node_process"),
		Debug:        v.GetBool("debug"),
		ScanInterval: time.Duration(v.GetInt("scan_interval")) * time.Second,
	}
	// UnmarshalKey tolerates missing keys (nil slice) instead of panicking.
	if err := v.UnmarshalKey("scan_address_port", &cfg.ScanAddressPort); err != nil {
		return nil, fmt.Errorf("parse scan_address_port: %w", err)
	}
	if err := v.UnmarshalKey("prometheus.query", &cfg.Queries); err != nil {
		return nil, fmt.Errorf("parse prometheus.query: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.ScanSource != "configfile" && c.ScanSource != "prometheus" {
		return fmt.Errorf("invalid scan_source %q, want configfile or prometheus", c.ScanSource)
	}
	if c.TimeoutMs <= 0 {
		c.TimeoutMs = 200
	}
	if c.Process <= 0 {
		c.Process = 10
	}
	if c.NodeProcess <= 0 {
		c.NodeProcess = 4
	}
	if c.ScanInterval <= 0 {
		c.ScanInterval = 60 * time.Second
	}
	switch c.ScanSource {
	case "configfile":
		if len(c.ScanAddressPort) == 0 {
			return fmt.Errorf("scan_source=configfile but scan_address_port is empty")
		}
	case "prometheus":
		if len(c.Queries) == 0 {
			return fmt.Errorf("scan_source=prometheus but prometheus.query is empty")
		}
		for i, q := range c.Queries {
			if q.API == "" || q.Labels.NodeIp == "" || q.Labels.Ports == "" {
				return fmt.Errorf("prometheus.query[%d] requires api, labels.node_ip and labels.ports", i)
			}
		}
	}
	return nil
}