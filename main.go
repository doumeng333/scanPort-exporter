package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/spf13/pflag"

	"scanPort-exporter/pkg/config"
	"scanPort-exporter/pkg/scan"
)

const namespace = "scanport_exporter"

// version 由构建时 -ldflags "-X main.version=vX.Y" 注入
var version = "dev"

// Exporter 缓存后台扫描结果, Collect 只读快照, 不在抓取路径上执行扫描,
// 因此 /metrics 响应耗时与扫描规模无关, 不会触发 Prometheus scrape 超时.
type Exporter struct {
	mu       sync.RWMutex
	results  []scan.Result
	duration time.Duration
	lastScan time.Time
	up       float64

	scanPort      *prometheus.Desc
	scanDuration  *prometheus.Desc
	scanTimestamp *prometheus.Desc
	scanUp        *prometheus.Desc
}

func NewExporter() *Exporter {
	return &Exporter{
		scanPort: prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "", "scan_port"),
			"Port connectivity scan result, 0 closed, 1 open (端口连通性扫描, 0 关闭, 1 开放)",
			[]string{"hostname", "node_ip", "node_port"}, nil),
		scanDuration: prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "", "scan_duration_seconds"),
			"Duration of the last background scan in seconds", nil, nil),
		scanTimestamp: prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "", "scan_timestamp_seconds"),
			"Unix timestamp of the last completed background scan", nil, nil),
		scanUp: prometheus.NewDesc(
			prometheus.BuildFQName(namespace, "", "up"),
			"1 if the last background scan finished without errors, 0 otherwise", nil, nil),
	}
}

// Describe implements the prometheus.Collector interface
func (e *Exporter) Describe(ch chan<- *prometheus.Desc) {
	ch <- e.scanPort
	ch <- e.scanDuration
	ch <- e.scanTimestamp
	ch <- e.scanUp
}

// Collect implements the prometheus.Collector interface.
func (e *Exporter) Collect(ch chan<- prometheus.Metric) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, res := range e.results {
		ch <- prometheus.MustNewConstMetric(e.scanPort, prometheus.GaugeValue,
			res.Status, res.Hostname, res.NodeIp, strconv.Itoa(res.NodePort))
	}
	ch <- prometheus.MustNewConstMetric(e.scanDuration, prometheus.GaugeValue, e.duration.Seconds())
	if !e.lastScan.IsZero() {
		ch <- prometheus.MustNewConstMetric(e.scanTimestamp, prometheus.GaugeValue, float64(e.lastScan.Unix()))
	}
	ch <- prometheus.MustNewConstMetric(e.scanUp, prometheus.GaugeValue, e.up)
}

func (e *Exporter) update(results []scan.Result, d time.Duration, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.results = results
	e.duration = d
	e.lastScan = time.Now()
	e.up = 1
	if err != nil {
		e.up = 0
	}
}

// runScanLoop 启动后立即扫描一次, 之后按 scan_interval 周期扫描.
// 每轮读取最新配置快照, /reload 后下一轮自动生效.
func runScanLoop(ctx context.Context, e *Exporter, cfgPtr *atomic.Pointer[config.Config]) {
	scanOnce := func() {
		cfg := cfgPtr.Load()
		start := time.Now()
		results, err := scan.CreateScan(cfg)
		if err != nil {
			log.Printf("scan finished with errors: %v", err)
		}
		e.update(results, time.Since(start), err)
		log.Printf("scan completed: %d results in %.3fs (source=%s)", len(results), time.Since(start).Seconds(), cfg.ScanSource)
	}
	scanOnce()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(cfgPtr.Load().ScanInterval):
			scanOnce()
		}
	}
}

// reloadHandler 热加载配置: 校验通过才原子替换快照, 失败保留旧配置.
func reloadHandler(cfgPtr *atomic.Pointer[config.Config], configFile, scanSource string) http.HandlerFunc {
	var mu sync.Mutex // 串行化并发 reload
	return func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		cfg, err := config.Load(configFile, scanSource)
		if err != nil {
			log.Printf("reload config failed: %v", err)
			http.Error(w, fmt.Sprintf("reload config failed: %v", err), http.StatusInternalServerError)
			return
		}
		cfgPtr.Store(cfg)
		log.Printf("reload config file: %s", configFile)
		fmt.Fprintf(w, "reload config file: %s\n", configFile)
	}
}

func rootHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<html><head><title>scanPort-exporter</title></head>
<body><h1>scanPort-exporter</h1><p>Version: %s</p>
<p>High-performance TCP port connectivity scanner &amp; Prometheus exporter.</p>
<ul><li><a href="/metrics">Metrics</a></li><li><a href="/reload">Reload config</a></li></ul>
</body></html>`, version)
}

func main() {
	versionFlag := pflag.Bool("version", false, "print the version")
	scanSource := pflag.String("scan_source", "configfile", "scan_source configfile/prometheus")
	address := pflag.String("address", ":9106", "Listen address")
	configFile := pflag.String("config_file", "config/config.yaml", "config file")
	pflag.Parse()

	if *versionFlag {
		fmt.Println("scanPort-exporter version: ", version)
		return
	}

	cfg, err := config.Load(*configFile, *scanSource)
	if err != nil {
		log.Fatalf("Fatal error config file: %v", err)
	}
	var cfgPtr atomic.Pointer[config.Config]
	cfgPtr.Store(cfg)

	exporter := NewExporter()
	prometheus.MustRegister(exporter)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go runScanLoop(ctx, exporter, &cfgPtr)

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/reload", reloadHandler(&cfgPtr, *configFile, *scanSource))
	mux.HandleFunc("/", rootHandler)
	srv := &http.Server{
		Addr:              *address,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("scanPort-exporter %s listening on %s (scan_source=%s, scan_interval=%s)", version, *address, cfg.ScanSource, cfg.ScanInterval)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http server error: %v", err)
	}
	log.Println("scanPort-exporter stopped")
}