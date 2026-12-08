package scan

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"scanPort-exporter/pkg/config"
)

// Result is a single port probe outcome, Status: 1 open, 0 closed.
type Result struct {
	Hostname string
	NodeIp   string
	NodePort int
	Status   int
}

// PublishFunc 单个节点扫描完成后立即回调, 用于增量发布指标, 不必等整轮结束.
// key 标识一个扫描任务(同 IP 不同端口串视为不同任务), 同一 key 的新结果覆盖旧结果.
type PublishFunc func(key string, results []Result)

// CreateScan 按配置快照扫描全部目标: 节点级并发 node_process, 每节点完成立即回调 publish.
// 部分目标失败不中断整体, 返回聚合错误.
func CreateScan(cfg *config.Config, publish PublishFunc) error {
	scanIP := NewScanIp(cfg.TimeoutMs, cfg.Process, cfg.Debug)

	var (
		tasks []nodeTask
		errs  []error
	)
	switch cfg.ScanSource {
	case "configfile":
		tasks = configFileTasks(cfg, scanIP)
	case "prometheus":
		tasks, errs = prometheusTasks(cfg, scanIP)
	default:
		return fmt.Errorf("unsupported scan_source: %s", cfg.ScanSource)
	}

	runNodeTasks(cfg, scanIP, tasks, publish)
	return errors.Join(errs...)
}

// nodeTask 一个节点的一次扫描任务.
type nodeTask struct {
	ip       string
	hostname string
	ports    string
}

func (t nodeTask) key() string {
	return t.ip + "|" + t.hostname + "|" + t.ports
}

// configFileTasks 展开静态配置中的 IP 区间为任务列表.
func configFileTasks(cfg *config.Config, scanIP *ScanIp) []nodeTask {
	var tasks []nodeTask
	for _, target := range cfg.ScanAddressPort {
		ips, err := scanIP.GetAllIp(target.NodeIp)
		if err != nil {
			log.Printf("跳过目标 %q: %v", target.NodeIp, err)
			continue
		}
		for _, ip := range ips {
			tasks = append(tasks, nodeTask{ip: ip, hostname: target.Hostname, ports: target.Ports})
		}
	}
	return tasks
}

// prometheusTasks 逐条执行发现查询, 汇总任务列表; 单条查询失败不影响其余.
func prometheusTasks(cfg *config.Config, scanIP *ScanIp) ([]nodeTask, []error) {
	var (
		tasks []nodeTask
		errs  []error
	)
	client := &http.Client{Timeout: 10 * time.Second}
	for i, query := range cfg.Queries {
		metrics, err := queryPrometheus(client, query.API)
		if err != nil {
			errs = append(errs, fmt.Errorf("prometheus query[%d]: %w", i, err))
			continue
		}
		for _, m := range metrics {
			ip := m.Metric[query.Labels.NodeIp]
			if ip == "" {
				log.Printf("prometheus query[%d]: 结果缺少 %q 标签, 跳过", i, query.Labels.NodeIp)
				continue
			}
			hostname := m.Metric[query.Labels.Hostname]
			ips, err := scanIP.GetAllIp(ip)
			if err != nil {
				log.Printf("跳过节点 %q: %v", ip, err)
				continue
			}
			for _, nodeIp := range ips {
				tasks = append(tasks, nodeTask{ip: nodeIp, hostname: hostname, ports: query.Labels.Ports})
			}
		}
	}
	return tasks, errs
}

// runNodeTasks 用 node_process 个 worker 消费任务池, 每个节点扫完立即 publish.
func runNodeTasks(cfg *config.Config, scanIP *ScanIp, tasks []nodeTask, publish PublishFunc) {
	if len(tasks) == 0 {
		return
	}
	workers := cfg.NodeProcess
	if workers > len(tasks) {
		workers = len(tasks)
	}
	ch := make(chan nodeTask)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range ch {
				openPorts, allPorts := scanIP.GetIpOpenPort(task.ip, task.ports)
				if allPorts == nil {
					continue // 无有效端口, GetIpOpenPort 已记日志
				}
				publish(task.key(), buildResults(task.ip, task.hostname, openPorts, allPorts))
			}
		}()
	}
	for _, task := range tasks {
		ch <- task
	}
	close(ch)
	wg.Wait()
}

type instantQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
		} `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

// queryPrometheus 调用 Prometheus instant query API, 返回发现的 metric 标签集.
func queryPrometheus(client *http.Client, api string) ([]struct {
	Metric map[string]string `json:"metric"`
}, error) {
	resp, err := client.Get(api)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}
	var body instantQueryResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	if body.Status != "success" {
		return nil, fmt.Errorf("query failed: %s", body.Error)
	}
	return body.Data.Result, nil
}

func buildResults(nodeIp, hostname string, openPorts, allPorts []int) []Result {
	open := make(map[int]bool, len(openPorts))
	for _, p := range openPorts {
		open[p] = true
	}
	results := make([]Result, 0, len(allPorts))
	for _, p := range allPorts {
		status := 0
		if open[p] {
			status = 1
		}
		results = append(results, Result{Hostname: hostname, NodeIp: nodeIp, NodePort: p, Status: status})
	}
	return results
}