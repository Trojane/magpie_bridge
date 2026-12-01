package main

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 概览页要显示 CPU / 内存 / PID / 运行时间。
// 目标运行环境是飞牛（Linux），所以主路径读 /proc；其它平台给能拿到的部分，
// 拿不到的字段返回 -1，前端据此隐藏，而不是显示一个假的 0。

type SysStats struct {
	OS           string  `json:"os"`
	Arch         string  `json:"arch"`
	Hostname     string  `json:"hostname"`
	CPUPercent   float64 `json:"cpuPercent"`   // -1 = 未知
	MemUsedMB    float64 `json:"memUsedMB"`    // 控制台进程
	MemTotalMB   float64 `json:"memTotalMB"`   // 机器内存
	MemUsedSysMB float64 `json:"memUsedSysMB"` // 机器已用内存
	LoadAvg      float64 `json:"loadAvg"`      // -1 = 未知
	NumCPU       int     `json:"numCpu"`
}

type cpuSampler struct {
	mu       sync.Mutex
	lastIdle uint64
	lastAll  uint64
	lastAt   time.Time
	percent  float64
}

var sysCPU = &cpuSampler{percent: -1}

func (c *cpuSampler) sample() float64 {
	if runtime.GOOS != "linux" {
		return -1
	}
	idle, all, ok := readProcStat()
	if !ok {
		return -1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastAll != 0 && all > c.lastAll {
		dAll := all - c.lastAll
		dIdle := idle - c.lastIdle
		if dAll > 0 {
			p := 100 * (1 - float64(dIdle)/float64(dAll))
			if p < 0 {
				p = 0
			}
			if p > 100 {
				p = 100
			}
			c.percent = p
		}
	}
	c.lastIdle, c.lastAll, c.lastAt = idle, all, time.Now()
	return c.percent
}

func readProcStat() (idle, total uint64, ok bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	var vals []uint64
	for _, fld := range fields[1:] {
		v, err := strconv.ParseUint(fld, 10, 64)
		if err != nil {
			break
		}
		vals = append(vals, v)
	}
	if len(vals) < 4 {
		return 0, 0, false
	}
	// user nice system idle iowait irq softirq steal
	for _, v := range vals {
		total += v
	}
	idle = vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait 也算空闲
	}
	return idle, total, true
}

func readMemInfo() (usedMB, totalMB float64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return -1, -1
	}
	defer f.Close()
	var total, avail float64 = -1, -1
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			total = parseKB(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			avail = parseKB(line)
		}
	}
	if total <= 0 || avail < 0 {
		return -1, -1
	}
	return (total - avail) / 1024, total / 1024
}

func parseKB(line string) float64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return -1
	}
	v, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return -1
	}
	return v
}

// procRSSMB 读某个进程的常驻内存（MB）。非 Linux 返回 -1。
func procRSSMB(pid int) float64 {
	if runtime.GOOS != "linux" || pid <= 0 {
		return -1
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			return parseKB(line) / 1024
		}
	}
	return -1
}

// procStartTime 返回进程启动时刻；非 Linux 或读不到时返回零值。
func procStartTime(pid int) time.Time {
	if runtime.GOOS != "linux" || pid <= 0 {
		return time.Time{}
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return time.Time{}
	}
	s := string(b)
	// comm 字段可能含空格与括号，从最后一个 ')' 之后开始数。
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return time.Time{}
	}
	fields := strings.Fields(s[i+1:])
	// starttime 是第 22 个字段，去掉 pid 与 comm 后是第 20 个（0-based 19）。
	if len(fields) < 20 {
		return time.Time{}
	}
	startTicks, err := strconv.ParseFloat(fields[19], 64)
	if err != nil {
		return time.Time{}
	}
	btime, ok := readBootTime()
	if !ok {
		return time.Time{}
	}
	hz := 100.0 // Linux 用户态默认 USER_HZ
	return btime.Add(time.Duration(startTicks / hz * float64(time.Second)))
}

func readBootTime() (time.Time, bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "btime ") {
			v, err := strconv.ParseInt(strings.TrimSpace(line[6:]), 10, 64)
			if err != nil {
				return time.Time{}, false
			}
			return time.Unix(v, 0), true
		}
	}
	return time.Time{}, false
}

func readLoadAvg() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return -1
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return -1
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return -1
	}
	return v
}

func collectSysStats() SysStats {
	host, _ := os.Hostname()
	usedSys, total := readMemInfo()
	return SysStats{
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		Hostname:     host,
		CPUPercent:   sysCPU.sample(),
		MemUsedMB:    procRSSMB(os.Getpid()),
		MemTotalMB:   total,
		MemUsedSysMB: usedSys,
		LoadAvg:      readLoadAvg(),
		NumCPU:       runtime.NumCPU(),
	}
}
