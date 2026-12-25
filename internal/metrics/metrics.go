package metrics

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Point struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	Memory    float64   `json:"memory"`
}

type Snapshot struct {
	PanelRSS      uint64    `json:"panel_rss"`
	RXRate        float64   `json:"rx_rate"`
	TXRate        float64   `json:"tx_rate"`
	History       []Point   `json:"history"`
	Timestamp     time.Time `json:"timestamp"`
	Hostname      string    `json:"hostname"`
	OS            string    `json:"os"`
	Kernel        string    `json:"kernel"`
	Arch          string    `json:"arch"`
	CPUCores      int       `json:"cpu_cores"`
	CPUPercent    float64   `json:"cpu_percent"`
	Load1         float64   `json:"load_1"`
	Load5         float64   `json:"load_5"`
	Load15        float64   `json:"load_15"`
	UptimeSeconds uint64    `json:"uptime_seconds"`
	MemTotalBytes uint64    `json:"mem_total_bytes"`
	MemUsedBytes  uint64    `json:"mem_used_bytes"`
	MemPercent    float64   `json:"mem_percent"`
	SwapTotal     uint64    `json:"swap_total_bytes"`
	SwapUsed      uint64    `json:"swap_used_bytes"`
	DiskTotal     uint64    `json:"disk_total_bytes"`
	DiskUsed      uint64    `json:"disk_used_bytes"`
	DiskPercent   float64   `json:"disk_percent"`
	NetRxBytes    uint64    `json:"net_rx_bytes"`
	NetTxBytes    uint64    `json:"net_tx_bytes"`
	TempCelsius   *float64  `json:"temp_celsius,omitempty"`
}

type cpuSample struct {
	idle  uint64
	total uint64
}

type Collector struct {
	mu      sync.Mutex
	latest  Snapshot
	lastCPU cpuSample
	hasLast bool
}

func NewCollector() *Collector {
	c := &Collector{}
	if sample, ok := readCPUSample(); ok {
		c.lastCPU = sample
		c.hasLast = true
	}
	c.sample()
	return c
}

func (c *Collector) Run() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		c.sample()
	}
}

func (c *Collector) Current() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latest
}

func (c *Collector) sample() {
	snap := Snapshot{
		Timestamp: time.Now().UTC(),
		Hostname:  readHostname(),
		OS:        readOSPrettyName(),
		Kernel:    readKernelRelease(),
		Arch:      runtime.GOARCH,
		CPUCores:  runtime.NumCPU(),
	}

	c.mu.Lock()
	if cur, ok := readCPUSample(); ok {
		if c.hasLast && cur.total > c.lastCPU.total && cur.idle >= c.lastCPU.idle {
			totalDelta := float64(cur.total - c.lastCPU.total)
			idleDelta := float64(cur.idle - c.lastCPU.idle)
			usage := (1.0 - idleDelta/totalDelta) * 100.0
			if usage < 0 {
				usage = 0
			}
			if usage > 100 {
				usage = 100
			}
			snap.CPUPercent = round1(usage)
		}
		c.lastCPU = cur
		c.hasLast = true
	}
	defer c.mu.Unlock()

	snap.Load1, snap.Load5, snap.Load15 = readLoadAvg()
	snap.UptimeSeconds = readUptime()
	snap.MemTotalBytes, snap.MemUsedBytes, snap.SwapTotal, snap.SwapUsed = readMemInfo()
	if snap.MemTotalBytes > 0 {
		snap.MemPercent = round1(float64(snap.MemUsedBytes) / float64(snap.MemTotalBytes) * 100.0)
	}
	snap.DiskTotal, snap.DiskUsed = readDiskUsage("/")
	if snap.DiskTotal > 0 {
		snap.DiskPercent = round1(float64(snap.DiskUsed) / float64(snap.DiskTotal) * 100.0)
	}
	snap.NetRxBytes, snap.NetTxBytes = readNetDev()
	snap.TempCelsius = readThermalCelsius()

	if self, err := readProcess("/proc/self/status"); err == nil {
		snap.PanelRSS = self.RSS
	}
	prev := c.latest
	if !prev.Timestamp.IsZero() {
		dt := snap.Timestamp.Sub(prev.Timestamp).Seconds()
		if dt > 0 && snap.NetRxBytes >= prev.NetRxBytes && snap.NetTxBytes >= prev.NetTxBytes {
			snap.RXRate = float64(snap.NetRxBytes-prev.NetRxBytes) / dt
			snap.TXRate = float64(snap.NetTxBytes-prev.NetTxBytes) / dt
		}
		// Published slices are immutable while handlers encode them.
		snap.History = append([]Point(nil), prev.History...)
		if len(snap.History) >= 61 {
			snap.History = snap.History[1:]
		}
		snap.History = append(snap.History, Point{snap.Timestamp, snap.CPUPercent, snap.MemPercent})
	}
	c.latest = snap
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}

func readHostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "unknown"
	}
	return h
}

func readOSPrettyName() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return runtime.GOOS
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			val := strings.TrimPrefix(line, "PRETTY_NAME=")
			return strings.Trim(val, `"'`)
		}
	}
	return runtime.GOOS
}

func readKernelRelease() string {
	raw, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func readCPUSample() (cpuSample, bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuSample{}, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return cpuSample{}, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuSample{}, false
	}
	var vals []uint64
	// Linux already includes guest time in user and nice.
	for _, s := range fields[1:min(9, len(fields))] {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}
		vals = append(vals, v)
	}
	if len(vals) < 4 {
		return cpuSample{}, false
	}
	var total uint64
	for _, v := range vals {
		total += v
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}
	return cpuSample{idle: idle, total: total}, true
}

func readLoadAvg() (float64, float64, float64) {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 3 {
		return 0, 0, 0
	}
	l1, _ := strconv.ParseFloat(fields[0], 64)
	l5, _ := strconv.ParseFloat(fields[1], 64)
	l15, _ := strconv.ParseFloat(fields[2], 64)
	return l1, l5, l15
}

func readUptime() uint64 {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || sec < 0 {
		return 0
	}
	return uint64(sec)
}

func readMemInfo() (memTotal, memUsed, swapTotal, swapUsed uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, 0, 0
	}
	defer f.Close()
	values := make(map[string]uint64)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		values[key] = val * 1024 // kB to bytes
	}
	memTotal = values["MemTotal"]
	memAvail := values["MemAvailable"]
	if memAvail == 0 {
		memAvail = values["MemFree"] + values["Buffers"] + values["Cached"]
	}
	if memTotal > memAvail {
		memUsed = memTotal - memAvail
	}
	swapTotal = values["SwapTotal"]
	swapFree := values["SwapFree"]
	if swapTotal > swapFree {
		swapUsed = swapTotal - swapFree
	}
	return
}

func readDiskUsage(path string) (total, used uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0
	}
	total = uint64(st.Blocks) * uint64(st.Bsize)
	free := uint64(st.Bfree) * uint64(st.Bsize)
	if total > free {
		used = total - free
	}
	return total, used
}

func readNetDev() (rx, tx uint64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		if lineNo <= 2 {
			continue
		}
		parts := strings.SplitN(sc.Text(), ":", 2)
		if len(parts) != 2 {
			continue
		}
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(fields[0], 10, 64)
		t, _ := strconv.ParseUint(fields[8], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx
}

// readThermalCelsius reads SoC temperature (ideal for Raspberry Pi / ARM SBCs).
func readThermalCelsius() *float64 {
	raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp")
	if err != nil {
		return nil
	}
	milli, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil || milli <= 0 {
		return nil
	}
	c := round1(milli / 1000.0)
	return &c
}
