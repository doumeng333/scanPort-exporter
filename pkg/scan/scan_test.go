package scan

import (
	"net"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"scanPort-exporter/pkg/config"
)

func TestGetAllPort(t *testing.T) {
	s := NewScanIp(100, 2, false)
	cases := []struct {
		name    string
		input   string
		want    []int
		wantErr bool
	}{
		{"single", "80", []int{80}, false},
		{"comma list", "80,81,88", []int{80, 81, 88}, false},
		{"range", "88-90", []int{88, 89, 90}, false},
		{"mixed", "80,88-90", []int{80, 88, 89, 90}, false},
		{"dedup", "80,80,79-81", []int{80, 79, 81}, false},
		{"reversed range keeps start", "90-88", []int{90}, false},
		{"skip invalid", "abc,0,70000,80", []int{80}, false},
		{"trailing comma", "80,", []int{80}, false},
		{"all invalid", "abc,0", nil, true},
		{"empty", "", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.getAllPort(c.input)
			if (err != nil) != c.wantErr {
				t.Fatalf("getAllPort(%q) err = %v, wantErr %v", c.input, err, c.wantErr)
			}
			if !c.wantErr && !reflect.DeepEqual(got, c.want) {
				t.Fatalf("getAllPort(%q) = %v, want %v", c.input, got, c.want)
			}
		})
	}
}

func TestFilterPort(t *testing.T) {
	s := NewScanIp(100, 2, false)
	for _, p := range []string{"1", "65535", "80"} {
		if _, err := s.filterPort(p); err != nil {
			t.Errorf("filterPort(%q) unexpected error: %v", p, err)
		}
	}
	for _, p := range []string{"0", "65536", "-1", "abc", ""} {
		if _, err := s.filterPort(p); err == nil {
			t.Errorf("filterPort(%q) expected error", p)
		}
	}
}

func TestArrayUnique(t *testing.T) {
	s := NewScanIp(100, 2, false)
	got := s.arrayUnique([]int{3, 1, 3, 2, 1})
	want := []int{3, 1, 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("arrayUnique = %v, want %v", got, want)
	}
}

func TestGetAllIp(t *testing.T) {
	s := NewScanIp(100, 2, false)
	cases := []struct {
		name    string
		input   string
		want    []string
		wantErr bool
	}{
		{"single ip", "127.0.0.1", []string{"127.0.0.1"}, false},
		{"range", "192.168.1.10-12", []string{"192.168.1.10", "192.168.1.11", "192.168.1.12"}, false},
		{"end below start", "192.168.1.10-8", []string{"192.168.1.10"}, false},
		{"end capped at 255", "192.168.1.254-300", []string{"192.168.1.254", "192.168.1.255"}, false},
		{"invalid ip", "300.1.1.1", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := s.GetAllIp(c.input)
			if (err != nil) != c.wantErr {
				t.Fatalf("GetAllIp(%q) err = %v, wantErr %v", c.input, err, c.wantErr)
			}
			if !c.wantErr && !reflect.DeepEqual(got, c.want) {
				t.Fatalf("GetAllIp(%q) = %v, want %v", c.input, got, c.want)
			}
		})
	}
}

func TestGetIpOpenPort(t *testing.T) {
	// 起一个本地监听端口作为 "开放" 端口
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	openPort := ln.Addr().(*net.TCPAddr).Port

	// 先监听再关闭, 得到一个大概率空闲的 "关闭" 端口
	tmp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := tmp.Addr().(*net.TCPAddr).Port
	tmp.Close()

	s := NewScanIp(500, 4, false)
	openPorts, allPorts := s.GetIpOpenPort("127.0.0.1", strconv.Itoa(openPort)+","+strconv.Itoa(closedPort))
	if len(allPorts) != 2 {
		t.Fatalf("allPorts = %v, want 2 ports", allPorts)
	}
	found := false
	for _, p := range openPorts {
		if p == openPort {
			found = true
		}
		if p == closedPort {
			t.Fatalf("closed port %d reported as open", closedPort)
		}
	}
	if !found {
		t.Fatalf("open port %d not detected, openPorts = %v", openPort, openPorts)
	}
}

func TestGetIpOpenPortInvalidPorts(t *testing.T) {
	s := NewScanIp(100, 2, false)
	openPorts, allPorts := s.GetIpOpenPort("127.0.0.1", "abc")
	if openPorts != nil || allPorts != nil {
		t.Fatalf("expected nil results for invalid ports, got %v %v", openPorts, allPorts)
	}
}

func TestBuildResults(t *testing.T) {
	got := buildResults("127.0.0.1", "node-a", []int{80}, []int{80, 443})
	want := []Result{
		{Hostname: "node-a", NodeIp: "127.0.0.1", NodePort: 80, Status: 1},
		{Hostname: "node-a", NodeIp: "127.0.0.1", NodePort: 443, Status: 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildResults = %v, want %v", got, want)
	}
}

// CreateScan 应逐节点回调 publish, 而不是整轮结束后一次性返回
func TestCreateScanPublishesPerNode(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	openPort := ln.Addr().(*net.TCPAddr).Port

	cfg := &config.Config{
		ScanSource:  "configfile",
		TimeoutMs:   200,
		Process:     2,
		NodeProcess: 2,
		ScanAddressPort: []config.AddressPort{
			{NodeIp: "127.0.0.1", Ports: strconv.Itoa(openPort), Hostname: "node-a"},
			{NodeIp: "127.0.0.1", Ports: "1", Hostname: "node-b"},
		},
	}

	var (
		mu  sync.Mutex
		got = map[string][]Result{}
	)
	if err := CreateScan(cfg, func(key string, results []Result) {
		mu.Lock()
		defer mu.Unlock()
		got[key] = results
	}); err != nil {
		t.Fatalf("CreateScan error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 per-node publishes, got %d: %v", len(got), got)
	}
	for key, results := range got {
		if len(results) != 1 {
			t.Fatalf("task %q: expected 1 result, got %v", key, results)
		}
	}
}