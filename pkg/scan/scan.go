// Package scan implements a high-concurrency TCP port connectivity scanner.
package scan

import (
	"fmt"
	"log"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ScanIp ip 扫描
type ScanIp struct {
	debug   bool
	timeout int
	process int
}

func NewScanIp(timeout int, process int, debug bool) *ScanIp {
	if timeout <= 0 {
		timeout = 200
	}
	if process <= 0 {
		process = 10
	}
	return &ScanIp{
		debug:   debug,
		timeout: timeout,
		process: process,
	}
}

// GetIpOpenPort 获取开放端口号. 返回 开放端口 和 所有端口
func (s *ScanIp) GetIpOpenPort(ip string, port string) ([]int, []int) {
	ports, err := s.getAllPort(port)
	if err != nil || len(ports) == 0 {
		log.Printf("【%v】没有可扫描的有效端口: %q", ip, port)
		return nil, nil
	}
	total := len(ports)
	pageCount := s.process
	if total < pageCount {
		pageCount = total
	}
	num := int(math.Ceil(float64(total) / float64(pageCount)))

	if s.debug {
		log.Printf("【%v】需要扫描端口总数:%v 个，总协程:%v 个，并发:%v 个，超时:%d 毫秒", ip, total, pageCount, num, s.timeout)
	}

	start := time.Now()
	all := map[int][]int{}
	for i := 1; i <= pageCount; i++ {
		for j := 0; j < num; j++ {
			tmp := (i-1)*num + j
			if tmp < total {
				all[i] = append(all[i], ports[tmp])
			}
		}
	}

	var (
		openPorts []int
		mutex     sync.Mutex
	)
	wg := sync.WaitGroup{}
	for k, v := range all {
		wg.Add(1)
		go func(value []int, key int) {
			defer wg.Done()
			var tmpOpenPorts []int
			for i := 0; i < len(value); i++ {
				opened := s.isOpen(ip, value[i])
				if opened {
					tmpOpenPorts = append(tmpOpenPorts, value[i])
				}
				if s.debug {
					log.Printf("【%v】协程%v 端口:%v 开放:%v", ip, key, value[i], opened)
				}
			}
			mutex.Lock()
			openPorts = append(openPorts, tmpOpenPorts...)
			mutex.Unlock()
		}(v, k)
	}
	wg.Wait()
	if s.debug {
		log.Printf("【%v】扫描结束，执行时长%.3fs，开放端口:%v", ip, time.Since(start).Seconds(), openPorts)
	}
	return openPorts, ports
}

// GetAllIp 获取所有ip, 支持单 IP/域名 与 IPv4 末位区间 (如 192.168.1.10-20)
func (s *ScanIp) GetAllIp(ip string) ([]string, error) {
	var ips []string

	ipTmp := strings.Split(ip, "-")
	firstIp, err := net.ResolveIPAddr("ip", ipTmp[0])
	if err != nil {
		return ips, fmt.Errorf("%s 域名解析失败: %w", ipTmp[0], err)
	}
	if net.ParseIP(firstIp.String()) == nil {
		return ips, fmt.Errorf("%s ip地址有误", ipTmp[0])
	}
	//域名转化成ip再塞回去
	ipTmp[0] = firstIp.String()
	ips = append(ips, ipTmp[0]) //最少有一个ip地址

	if len(ipTmp) == 2 {
		//以切割第一段ip取到最后一位, 仅支持 IPv4
		ipTmp2 := strings.Split(ipTmp[0], ".")
		if len(ipTmp2) != 4 {
			return ips, fmt.Errorf("%s 区间扫描仅支持 IPv4 地址", ipTmp[0])
		}
		startIp, _ := strconv.Atoi(ipTmp2[3])
		endIp, err := strconv.Atoi(ipTmp[1])
		if err != nil || endIp < startIp {
			endIp = startIp
		}
		if endIp > 255 {
			endIp = 255
		}
		totalIp := endIp - startIp + 1
		for i := 1; i < totalIp; i++ {
			ips = append(ips, fmt.Sprintf("%s.%s.%s.%d", ipTmp2[0], ipTmp2[1], ipTmp2[2], startIp+i))
		}
	}
	return ips, nil
}

// getAllPort 获取所有端口
func (s *ScanIp) getAllPort(port string) ([]int, error) {
	var ports []int
	//处理 ","号 如 80,81,88 或 80,88-100
	portArr := strings.Split(strings.Trim(port, ","), ",")
	for _, v := range portArr {
		portArr2 := strings.Split(strings.Trim(v, "-"), "-")
		startPort, err := s.filterPort(portArr2[0])
		if err != nil {
			continue
		}
		//第一个端口先添加
		ports = append(ports, startPort)
		if len(portArr2) > 1 {
			//添加第一个后面的所有端口
			endPort, _ := s.filterPort(portArr2[1])
			if endPort > startPort {
				for i := 1; i <= endPort-startPort; i++ {
					ports = append(ports, startPort+i)
				}
			}
		}
	}
	//去重复
	ports = s.arrayUnique(ports)
	if len(ports) == 0 {
		return nil, fmt.Errorf("没有有效端口: %q", port)
	}
	return ports, nil
}

// filterPort 端口合法性过滤
func (s *ScanIp) filterPort(str string) (int, error) {
	port, err := strconv.Atoi(str)
	if err != nil {
		return 0, err
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("端口号范围超出: %d", port)
	}
	return port, nil
}

// isOpen 查看端口号是否打开
func (s *ScanIp) isOpen(ip string, port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(port)), time.Millisecond*time.Duration(s.timeout))
	if err != nil {
		if strings.Contains(err.Error(), "too many open files") {
			//连接数超出系统限制时仅记录日志, 不能退出 exporter 进程
			log.Printf("连接数超出系统限制, 请调低 process 或提高 ulimit -n: %v", err)
		}
		return false
	}
	_ = conn.Close()
	return true
}

// arrayUnique 数组去重, 保留首次出现顺序
func (s *ScanIp) arrayUnique(arr []int) []int {
	seen := make(map[int]struct{}, len(arr))
	newArr := make([]int, 0, len(arr))
	for _, v := range arr {
		if _, ok := seen[v]; !ok {
			seen[v] = struct{}{}
			newArr = append(newArr, v)
		}
	}
	return newArr
}