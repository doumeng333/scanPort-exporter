package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

const staticCfg = `
scan_address_port:
  - node_ip: 127.0.0.1
    ports: 80,443
    hostname: node-a
`

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(writeConfig(t, staticCfg), "configfile")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TimeoutMs != 200 || cfg.Process != 10 || cfg.NodeProcess != 4 || cfg.ScanInterval != 60*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if len(cfg.ScanAddressPort) != 1 || cfg.ScanAddressPort[0].Hostname != "node-a" {
		t.Fatalf("unexpected targets: %+v", cfg.ScanAddressPort)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(writeConfig(t, staticCfg+`
timeout_ms: 500
process: 20
node_process: 8
scan_interval: 30
debug: true
`), "configfile")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TimeoutMs != 500 || cfg.Process != 20 || cfg.NodeProcess != 8 || cfg.ScanInterval != 30*time.Second || !cfg.Debug {
		t.Fatalf("overrides not applied: %+v", cfg)
	}
}

// 缺失配置段时应返回错误而不是 panic
func TestLoadMissingSections(t *testing.T) {
	if _, err := Load(writeConfig(t, "timeout_ms: 200\n"), "configfile"); err == nil {
		t.Fatal("expected error for empty scan_address_port")
	}
	if _, err := Load(writeConfig(t, staticCfg), "prometheus"); err == nil {
		t.Fatal("expected error for empty prometheus.query")
	}
}

func TestLoadPrometheusQuery(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
prometheus:
  query:
    - api: http://127.0.0.1:9090/api/v1/query?query=up
      labels:
        hostname: node_host
        node_ip: node_ip
        ports: 80,50001-50005
`), "prometheus")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Queries) != 1 || cfg.Queries[0].Labels.NodeIp != "node_ip" || cfg.Queries[0].Labels.Ports != "80,50001-50005" {
		t.Fatalf("unexpected queries: %+v", cfg.Queries)
	}
}

func TestLoadPrometheusQueryInvalid(t *testing.T) {
	_, err := Load(writeConfig(t, `
prometheus:
  query:
    - api: http://127.0.0.1:9090/api/v1/query?query=up
      labels:
        hostname: node_host
`), "prometheus")
	if err == nil {
		t.Fatal("expected error for query missing node_ip/ports")
	}
}

func TestLoadInvalidSource(t *testing.T) {
	if _, err := Load(writeConfig(t, staticCfg), "redis"); err == nil {
		t.Fatal("expected error for invalid scan_source")
	}
}

func TestLoadFileNotFound(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml"), "configfile"); err == nil {
		t.Fatal("expected error for missing file")
	}
}