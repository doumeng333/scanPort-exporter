package scan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"scanPort-exporter/pkg/config"
)

// Result 单个 (节点, 端口) 的连通性结果, Status: 0 关闭, 1 开放
type Result struct {
	Hostname string
	NodeIp   string
	NodePort int
	Status   float64
}

// CreateScan 按配置快照扫描所有目标. 部分目标失败时返回已成功的结果和聚合错误.
func CreateScan(cfg *config.Config) ([]Result, error) {
	scanIP := NewScanIp(cfg.TimeoutMs, cfg.Process, cfg.Debug)
	switch cfg.ScanSource {
	case "configfile":
		return scanConfigFile(cfg, scanIP), nil
	case "prometheus":
		return scanPrometheus(cfg, scanIP)
	default:
		return nil, fmt.Errorf("unsupported scan_source: %s", cfg.ScanSource)
	}
}

// scanConfigFile 扫描静态配置的节点
func scanConfigFile(cfg *config.Config, scanIP *ScanIp) []Result {
	var results []Result
	for _, target := range cfg.ScanAddressPort {
		ips, err := scanIP.GetAllIp(target.NodeIp)
		if err != nil {
			log.Printf("Failed scanIP GetAllIp %s is err: %s", target.NodeIp, err.Error())
			continue
		}
		for _, ip := range ips {
			openPorts, allPorts := scanIP.GetIpOpenPort(ip, target.Ports)
			results = append(results, buildResults(ip, target.Hostname, openPorts, allPorts)...)
		}
	}
	return results
}

type prometheusApiRes struct {
	Status    string               `json:"status"`
	Data      prometheusApiResData `json:"data"`
	ErrorType string               `json:"errorType"`
	Error     string               `json:"error"`
}

type prometheusApiResData struct {
	ResultType string         `json:"resultType"`
	Result     []resultMetric `json:"result"`
}

type resultMetric struct {
	Metric map[string]string `json:"metric"`
	Value  []interface{}     `json:"value"`
}

// scanPrometheus 从 Prometheus API 动态发现节点并扫描
func scanPrometheus(cfg *config.Config, scanIP *ScanIp) ([]Result, error) {
	var (
		results []Result
		errs    []error
	)
	client := http.Client{Timeout: 10 * time.Second}
	for i, query := range cfg.Queries {
		metrics, err := queryPrometheus(&client, query.API)
		if err != nil {
			errs = append(errs, fmt.Errorf("prometheus.query[%d]: %w", i, err))
			continue
		}
		for _, m := range metrics {
			ip := m.Metric[query.Labels.NodeIp]
			if ip == "" {
				log.Printf("prometheus.query[%d] 结果缺少 %s 标签, 跳过", i, query.Labels.NodeIp)
				continue
			}
			hostname := m.Metric[query.Labels.Hostname]
			ips, err := scanIP.GetAllIp(ip)
			if err != nil {
				log.Printf("Failed scanIP GetAllIp %s is err: %s", ip, err.Error())
				continue
			}
			for _, nodeIp := range ips {
				openPorts, allPorts := scanIP.GetIpOpenPort(nodeIp, query.Labels.Ports)
				results = append(results, buildResults(nodeIp, hostname, openPorts, allPorts)...)
			}
		}
	}
	return results, errors.Join(errs...)
}

func queryPrometheus(client *http.Client, api string) ([]resultMetric, error) {
	resp, err := client.Get(api)
	if err != nil {
		return nil, fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	node := prometheusApiRes{}
	if err = json.Unmarshal(body, &node); err != nil {
		return nil, fmt.Errorf("json unmarshal: %w", err)
	}
	if node.Status != "success" {
		return nil, fmt.Errorf("api status %q: %s %s", node.Status, node.ErrorType, node.Error)
	}
	return node.Data.Result, nil
}

// buildResults 将开放端口列表展开为逐端口结果
func buildResults(nodeIp string, hostname string, openPorts []int, allPorts []int) []Result {
	open := make(map[int]struct{}, len(openPorts))
	for _, p := range openPorts {
		open[p] = struct{}{}
	}
	results := make([]Result, 0, len(allPorts))
	for _, port := range allPorts {
		status := float64(0)
		if _, ok := open[port]; ok {
			status = 1
		}
		results = append(results, Result{
			Hostname: hostname,
			NodeIp:   nodeIp,
			NodePort: port,
			Status:   status,
		})
	}
	return results
}