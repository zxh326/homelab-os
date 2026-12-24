package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// --- Configs (all driven by environment variables; disabled when host is unset) ---

type SSHNodeConfig struct {
	Enabled bool
	Host    string
	User    string
	Port    string
	Name    string
}

func LoadNASConfig() SSHNodeConfig {
	if strings.EqualFold(os.Getenv("NAS_DISABLED"), "1") || strings.EqualFold(os.Getenv("NAS_DISABLED"), "true") {
		return SSHNodeConfig{Enabled: false}
	}
	host := strings.TrimSpace(os.Getenv("NAS_SSH_HOST"))
	if host == "" {
		return SSHNodeConfig{Enabled: false}
	}
	user := strings.TrimSpace(os.Getenv("NAS_SSH_USER"))
	if user == "" {
		user = "admin"
	}
	port := strings.TrimSpace(os.Getenv("NAS_SSH_PORT"))
	if port == "" {
		port = "22"
	}
	name := strings.TrimSpace(os.Getenv("NAS_NAME"))
	if name == "" {
		name = "NAS"
	}
	return SSHNodeConfig{Enabled: true, Host: host, User: user, Port: port, Name: name}
}

func LoadPVEConfig() SSHNodeConfig {
	if strings.EqualFold(os.Getenv("PVE_DISABLED"), "1") || strings.EqualFold(os.Getenv("PVE_DISABLED"), "true") {
		return SSHNodeConfig{Enabled: false}
	}
	host := strings.TrimSpace(os.Getenv("PVE_SSH_HOST"))
	if host == "" {
		return SSHNodeConfig{Enabled: false}
	}
	user := strings.TrimSpace(os.Getenv("PVE_SSH_USER"))
	if user == "" {
		user = "root"
	}
	port := strings.TrimSpace(os.Getenv("PVE_SSH_PORT"))
	if port == "" {
		port = "22"
	}
	name := strings.TrimSpace(os.Getenv("PVE_NAME"))
	if name == "" {
		name = "PVE"
	}
	return SSHNodeConfig{Enabled: true, Host: host, User: user, Port: port, Name: name}
}

// --- Data Models ---

type InfraHistoryPoint struct {
	Ts          int64   `json:"ts"`
	Label       string  `json:"label"`
	CpuPct      float64 `json:"cpuPct"`
	MemPct      float64 `json:"memPct"`
	TempC       float64 `json:"tempC"`
	PowerW      float64 `json:"powerW,omitempty"`
	RxMbps      float64 `json:"rxMbps"`
	TxMbps      float64 `json:"txMbps"`
	DiskReadMBs float64 `json:"diskReadMBs,omitempty"`
	DiskWriteMBs float64 `json:"diskWriteMBs,omitempty"`
}

type NASVolume struct {
	Mount      string  `json:"mount"`
	Device     string  `json:"device"`
	FsType     string  `json:"fsType"`
	TotalBytes int64   `json:"totalBytes"`
	UsedBytes  int64   `json:"usedBytes"`
	AvailBytes int64   `json:"availBytes"`
	UsePct     float64 `json:"usePct"`
}

type NASRaidArray struct {
	Name       string   `json:"name"`
	Level      string   `json:"level"`
	State      string   `json:"state"` // active | degraded | recovering
	Healthy    bool     `json:"healthy"`
	Members    []string `json:"members"`
	Detail     string   `json:"detail"`
	SyncPct    float64  `json:"syncPct,omitempty"`
}

type NASDiskSMART struct {
	Available       bool   `json:"available"`
	Passed          bool   `json:"passed"`
	PowerMode       string `json:"powerMode,omitempty"` // active | standby
	PowerOnHours    int64  `json:"powerOnHours,omitempty"`
	PowerCycles     int64  `json:"powerCycles,omitempty"`
	Reallocated     int64  `json:"reallocated,omitempty"`
	PendingSectors  int64  `json:"pendingSectors,omitempty"`
	Uncorrectable   int64  `json:"uncorrectable,omitempty"`
	CrcErrors       int64  `json:"crcErrors,omitempty"`
	WearPct         int    `json:"wearPct,omitempty"`
	SparePct        int    `json:"sparePct,omitempty"`
	MediaErrors     int64  `json:"mediaErrors,omitempty"`
	DataReadTB      float64 `json:"dataReadTb,omitempty"`
	DataWrittenTB   float64 `json:"dataWrittenTb,omitempty"`
}

type NASDisk struct {
	Name       string       `json:"name"`
	Model      string       `json:"model"`
	SizeBytes  int64        `json:"sizeBytes"`
	Rotational bool         `json:"rotational"`
	Virtual    bool         `json:"virtual,omitempty"`
	TempC      float64      `json:"tempC"`
	Standby    bool         `json:"standby,omitempty"`
	ReadMBs    float64      `json:"readMBs"`
	WriteMBs   float64      `json:"writeMBs"`
	Iops       float64      `json:"iops"`
	RaidArray  string       `json:"raidArray,omitempty"`
	Smart      NASDiskSMART `json:"smart"`
}

type NASShareClient struct {
	IP       string `json:"ip"`
	Name     string `json:"name,omitempty"`
	Protocol string `json:"protocol"` // SMB | NFS
	Conns    int    `json:"conns"`
}

type NASContainer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	State   string `json:"state"` // running | exited | paused | restarting
	Status  string `json:"status"`
	Running bool   `json:"running"`
}

type NASSnapshot struct {
	Enabled                bool                `json:"enabled"`
	Online                 bool                `json:"online"`
	Error                  string              `json:"error,omitempty"`
	UpdatedAt              int64               `json:"updatedAt"`
	Name                   string              `json:"name"`
	Hostname               string              `json:"hostname"`
	Host                   string              `json:"host"`
	OS                     string              `json:"os"`
	Kernel                 string              `json:"kernel"`
	UptimeSec              int64               `json:"uptimeSec"`
	VCPUs                  int                 `json:"vcpus"`
	CpuPct                 float64             `json:"cpuPct"`
	Load1                  float64             `json:"load1"`
	Load5                  float64             `json:"load5"`
	Load15                 float64             `json:"load15"`
	MemTotalGB             float64             `json:"memTotalGb"`
	MemUsedGB              float64             `json:"memUsedGb"`
	MemPct                 float64             `json:"memPct"`
	SwapTotalGB            float64             `json:"swapTotalGb"`
	SwapUsedGB             float64             `json:"swapUsedGb"`
	GpuTempC               float64             `json:"gpuTempC,omitempty"`
	NicName                string              `json:"nicName"`
	RxMbps                 float64             `json:"rxMbps"`
	TxMbps                 float64             `json:"txMbps"`
	TotalReadMBs           float64             `json:"totalReadMBs"`
	TotalWriteMBs          float64             `json:"totalWriteMBs"`
	Volumes                []NASVolume         `json:"volumes"`
	Arrays                 []NASRaidArray      `json:"arrays"`
	Disks                  []NASDisk           `json:"disks"`
	Shares                 []NASShareClient    `json:"shares"`
	Containers             []NASContainer      `json:"containers"`
	SmartAvailable         bool                `json:"smartAvailable"`
	SmartPermissionNeeded  bool                `json:"smartPermissionNeeded"`
	DockerAvailable        bool                `json:"dockerAvailable"`
	DockerPermissionNeeded bool                `json:"dockerPermissionNeeded"`
	History                []InfraHistoryPoint `json:"history"`
}

type PVEStoragePool struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Status     string  `json:"status"`
	TotalBytes int64   `json:"totalBytes"`
	UsedBytes  int64   `json:"usedBytes"`
	AvailBytes int64   `json:"availBytes"`
	UsePct     float64 `json:"usePct"`
}

type PVEGuest struct {
	VMID       int     `json:"vmid"`
	Kind       string  `json:"kind"` // qemu | lxc
	Name       string  `json:"name"`
	Status     string  `json:"status"` // running | stopped
	Template   bool    `json:"template,omitempty"`
	Tags       string  `json:"tags,omitempty"`
	CPUs       int     `json:"cpus"`
	CpuPct     float64 `json:"cpuPct"`
	MemUsedGB  float64 `json:"memUsedGb"`
	MemMaxGB   float64 `json:"memMaxGb"`
	MemPct     float64 `json:"memPct"`
	DiskMaxGB  float64 `json:"diskMaxGb"`
	UptimeSec  int64   `json:"uptimeSec"`
	NetInMbps  float64 `json:"netInMbps"`
	NetOutMbps float64 `json:"netOutMbps"`
}

type PVESensorTemp struct {
	Label string  `json:"label"`
	TempC float64 `json:"tempC"`
}

type PVESnapshot struct {
	Enabled      bool                `json:"enabled"`
	Online       bool                `json:"online"`
	Error        string              `json:"error,omitempty"`
	UpdatedAt    int64               `json:"updatedAt"`
	Name         string              `json:"name"`
	Hostname     string              `json:"hostname"`
	Host         string              `json:"host"`
	PVEVersion   string              `json:"pveVersion"`
	Kernel       string              `json:"kernel"`
	CpuModel     string              `json:"cpuModel"`
	CpuCores     int                 `json:"cpuCores"`
	UptimeSec    int64               `json:"uptimeSec"`
	CpuPct       float64             `json:"cpuPct"`
	Load1        float64             `json:"load1"`
	Load5        float64             `json:"load5"`
	Load15       float64             `json:"load15"`
	MemTotalGB   float64             `json:"memTotalGb"`
	MemUsedGB    float64             `json:"memUsedGb"`
	MemPct       float64             `json:"memPct"`
	SwapTotalGB  float64             `json:"swapTotalGb"`
	SwapUsedGB   float64             `json:"swapUsedGb"`
	PkgTempC     float64             `json:"pkgTempC"`
	CoreTempsC   []float64           `json:"coreTempsC"`
	ExtraTemps   []PVESensorTemp     `json:"extraTemps"`
	PkgPowerW    float64             `json:"pkgPowerW"`
	NicName      string              `json:"nicName"`
	RxMbps       float64             `json:"rxMbps"`
	TxMbps       float64             `json:"txMbps"`
	Storages     []PVEStoragePool    `json:"storages"`
	Disks        []NASDisk           `json:"disks"`
	Guests       []PVEGuest          `json:"guests"`
	RunningCount int                 `json:"runningCount"`
	TotalCount   int                 `json:"totalCount"`
	History      []InfraHistoryPoint `json:"history"`
}

type InfraOverviewResp struct {
	OK        bool        `json:"ok"`
	UpdatedAt int64       `json:"updatedAt"`
	NAS       NASSnapshot `json:"nas"`
	PVE       PVESnapshot `json:"pve"`
}

// --- Previous counter state for accurate delta calculations ---

type cpuTickSample struct {
	total int64
	idle  int64
}

type netByteSample struct {
	at time.Time
	rx uint64
	tx uint64
}

type diskIOSample struct {
	at        time.Time
	readSec   uint64
	writeSec  uint64
	readOps   uint64
	writeOps  uint64
}

type raplSample struct {
	at       time.Time
	energyUJ uint64
	maxUJ    uint64
}

type InfraManager struct {
	mu     sync.RWMutex
	nasCfg SSHNodeConfig
	pveCfg SSHNodeConfig

	nasSnap NASSnapshot
	pveSnap PVESnapshot

	nasHist []InfraHistoryPoint
	pveHist []InfraHistoryPoint

	nasPrevCPU   cpuTickSample
	nasPrevNet   netByteSample
	nasPrevDisks map[string]diskIOSample
	nasSmartCache map[string]NASDiskSMART
	nasLastSmart time.Time
	nasSmartPerm bool

	pvePrevCPU    cpuTickSample
	pvePrevNet    netByteSample
	pvePrevRAPL   raplSample
	pvePrevVMNet  map[int]netByteSample
	pveSmartCache map[string]NASDiskSMART
	pveLastSmart  time.Time
	lastPollAt    time.Time

	polling atomicBool
}

type atomicBool struct {
	mu sync.Mutex
	v  bool
}

func (a *atomicBool) TryLock() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.v {
		return false
	}
	a.v = true
	return true
}

func (a *atomicBool) Unlock() {
	a.mu.Lock()
	a.v = false
	a.mu.Unlock()
}

func NewInfraManager() *InfraManager {
	nasCfg := LoadNASConfig()
	pveCfg := LoadPVEConfig()
	return &InfraManager{
		nasCfg:        nasCfg,
		pveCfg:        pveCfg,
		nasSnap:       NASSnapshot{Enabled: nasCfg.Enabled, Name: nasCfg.Name, Host: nasCfg.Host},
		pveSnap:       PVESnapshot{Enabled: pveCfg.Enabled, Name: pveCfg.Name, Host: pveCfg.Host},
		nasPrevDisks:  map[string]diskIOSample{},
		nasSmartCache: map[string]NASDiskSMART{},
		pvePrevVMNet:  map[int]netByteSample{},
		pveSmartCache: map[string]NASDiskSMART{},
	}
}

func (m *InfraManager) Enabled() bool {
	return m.nasCfg.Enabled || m.pveCfg.Enabled
}

func (m *InfraManager) IsStale(maxAge time.Duration) bool {
	m.mu.RLock()
	last := m.lastPollAt
	m.mu.RUnlock()
	return last.IsZero() || time.Since(last) >= maxAge
}

func (m *InfraManager) PollAll(ctx context.Context, forceSmart bool) {
	if !m.Enabled() {
		return
	}
	if !m.polling.TryLock() {
		return
	}
	defer m.polling.Unlock()

	m.mu.Lock()
	m.lastPollAt = time.Now()
	m.mu.Unlock()

	var wg sync.WaitGroup
	if m.nasCfg.Enabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.pollNAS(ctx, forceSmart)
		}()
	}
	if m.pveCfg.Enabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.pollPVE(ctx, forceSmart)
		}()
	}
	wg.Wait()
}

func (m *InfraManager) Snapshot(ipToName map[string]string) InfraOverviewResp {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nas := m.nasSnap
	nas.History = append([]InfraHistoryPoint(nil), m.nasHist...)
	if len(nas.Shares) > 0 && len(ipToName) > 0 {
		shares := make([]NASShareClient, len(nas.Shares))
		copy(shares, nas.Shares)
		for i := range shares {
			if nm, ok := ipToName[shares[i].IP]; ok && nm != "" {
				shares[i].Name = nm
			}
		}
		nas.Shares = shares
	}

	pve := m.pveSnap
	pve.History = append([]InfraHistoryPoint(nil), m.pveHist...)

	updatedAt := nas.UpdatedAt
	if pve.UpdatedAt > updatedAt {
		updatedAt = pve.UpdatedAt
	}
	return InfraOverviewResp{
		OK:        true,
		UpdatedAt: updatedAt,
		NAS:       nas,
		PVE:       pve,
	}
}

func runSSHScript(ctx context.Context, role string, cfg SSHNodeConfig, script string, timeout time.Duration) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Keep ControlPath short (<104 bytes on macOS)
	ctrlPath := filepath.Join("/tmp", fmt.Sprintf("hl-%s-%s-%s.sock", role, cfg.Host, cfg.Port))
	args := []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPersist=300",
		"-o", "ControlPath=" + ctrlPath,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=4",
		"-o", "StrictHostKeyChecking=accept-new",
		"-p", cfg.Port,
		cfg.User + "@" + cfg.Host,
		"sh -s",
	}
	cmd := exec.CommandContext(cctx, "ssh", args...)
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return "", fmt.Errorf("%s", msg)
	}
	return string(out), nil
}

// --- NAS Collector ---

const nasProbeBaseScript = `
echo "===META==="
echo "hostname=$(hostname 2>/dev/null)"
echo "kernel=$(uname -r 2>/dev/null)"
echo "vcpus=$(nproc 2>/dev/null)"
echo "uptime=$(awk '{print $1}' /proc/uptime 2>/dev/null)"
echo "load=$(awk '{print $1,$2,$3}' /proc/loadavg 2>/dev/null)"
trim_ver=$(cat /usr/trim/etc/version /etc/trim_version /etc/fnos-release 2>/dev/null | head -n 1)
pretty=$(grep '^PRETTY_NAME=' /etc/os-release 2>/dev/null | head -n 1 | cut -d= -f2- | tr -d '"')
echo "trim_ver=$trim_ver"
echo "os_pretty=$pretty"
echo "===CPU==="
head -n 1 /proc/stat 2>/dev/null
echo "===MEM==="
grep -E '^(MemTotal|MemAvailable|SwapTotal|SwapFree):' /proc/meminfo 2>/dev/null
echo "===HWMON==="
for d in /sys/class/hwmon/hwmon*; do
  [ -d "$d" ] || continue
  n=$(cat "$d/name" 2>/dev/null)
  [ "$n" = "drivetemp" ] && continue
  t=$(cat "$d/temp1_input" 2>/dev/null)
  [ -n "$t" ] && echo "$n=$t"
done
echo "===DF==="
df -B1 -T -x tmpfs -x devtmpfs -x overlay -x squashfs -x fuse.rclone -x efivarfs -x devpts 2>/dev/null | tail -n +2
echo "===MDSTAT==="
cat /proc/mdstat 2>/dev/null
echo "===DISKS==="
for b in /sys/block/sd* /sys/block/nvme*; do
  [ -d "$b" ] || continue
  name=$(basename "$b")
  sec=$(cat "$b/size" 2>/dev/null || echo 0)
  rot=$(cat "$b/queue/rotational" 2>/dev/null || echo 1)
  model=$(cat "$b/device/model" 2>/dev/null | tr '\n' ' ' | xargs)
  hw=$(ls "$b/device/hwmon" 2>/dev/null | head -n 1)
  temp=""
  [ -n "$hw" ] && temp=$(cat "$b/device/hwmon/$hw/temp1_input" 2>/dev/null)
  echo "$name|$sec|$rot|$model|$temp"
done
echo "===DISKSTATS==="
awk '$3 ~ /^(sd[a-z]+|nvme[0-9]+n[0-9]+)$/ {print $3,$4,$6,$8,$10}' /proc/diskstats 2>/dev/null
echo "===NET==="
awk -F'[: ]+' 'NR>2 && $2 ~ /^(ens|enp|eno|eth|bond)/ {print $2,$3,$11}' /proc/net/dev 2>/dev/null
echo "===SHARES==="
ss -tnH state established '( sport = :445 or sport = :2049 )' 2>/dev/null | awk '{print $3,$4}'
echo "===DOCKER==="
if docker ps -a --format '{{.ID}}|{{.Names}}|{{.Image}}|{{.State}}|{{.Status}}' 2>/dev/null; then
  true
elif sudo -n docker ps -a --format '{{.ID}}|{{.Names}}|{{.Image}}|{{.State}}|{{.Status}}' 2>/dev/null; then
  true
else
  echo "__DOCKER_PERM_DENIED__"
fi
`

const nasSmartAddonScript = `
echo "===SMART==="
SMART_BIN=""
for p in /usr/sbin/smartctl /sbin/smartctl /usr/bin/smartctl; do
  [ -x "$p" ] && SMART_BIN="$p" && break
done
if [ -n "$SMART_BIN" ]; then
  for b in /sys/block/sd* /sys/block/nvme*; do
    [ -d "$b" ] || continue
    name=$(basename "$b")
    model=$(cat "$b/device/model" 2>/dev/null | xargs)
    case "$model" in *QEMU*) continue ;; esac
    echo "===SMART_DEV $name==="
    if [ "$(id -u)" = "0" ]; then
      "$SMART_BIN" -n standby -H -A -j "/dev/$name" 2>&1 || true
    else
      OUT=$(sudo -n "$SMART_BIN" -n standby -H -A -j "/dev/$name" 2>&1)
      RC=$?
      if echo "$OUT" | grep -qiE "password is required|not allowed|permission denied"; then
        echo "__SMART_PERM_DENIED__"
        break
      fi
      printf "%s\n" "$OUT"
      echo "__SMART_RC__=$RC"
    fi
  done
fi
`

func (m *InfraManager) pollNAS(ctx context.Context, forceSmart bool) {
	m.mu.RLock()
	needSmart := forceSmart || m.nasLastSmart.IsZero() || time.Since(m.nasLastSmart) >= 5*time.Minute
	cfg := m.nasCfg
	m.mu.RUnlock()

	script := nasProbeBaseScript
	if needSmart {
		script += nasSmartAddonScript
	}

	raw, err := runSSHScript(ctx, "nas", cfg, script, 8*time.Second)
	now := time.Now()
	if err != nil {
		m.mu.Lock()
		m.nasSnap.Enabled = true
		m.nasSnap.Online = false
		m.nasSnap.Error = err.Error()
		m.nasSnap.UpdatedAt = now.UnixMilli()
		m.mu.Unlock()
		return
	}

	sections := splitSections(raw)
	snap := NASSnapshot{
		Enabled:   true,
		Online:    true,
		UpdatedAt: now.UnixMilli(),
		Name:      cfg.Name,
		Host:      cfg.Host,
		Volumes:   []NASVolume{},
		Arrays:    []NASRaidArray{},
		Disks:     []NASDisk{},
		Shares:    []NASShareClient{},
		Containers: []NASContainer{},
	}

	// META
	meta := parseKVLines(sections["META"])
	snap.Hostname = meta["hostname"]
	snap.Kernel = meta["kernel"]
	snap.VCPUs, _ = strconv.Atoi(meta["vcpus"])
	if up, err := strconv.ParseFloat(meta["uptime"], 64); err == nil {
		snap.UptimeSec = int64(up)
	}
	if fields := strings.Fields(meta["load"]); len(fields) >= 3 {
		snap.Load1, _ = strconv.ParseFloat(fields[0], 64)
		snap.Load5, _ = strconv.ParseFloat(fields[1], 64)
		snap.Load15, _ = strconv.ParseFloat(fields[2], 64)
	}
	if meta["trim_ver"] != "" {
		snap.OS = "fnOS " + meta["trim_ver"]
		if meta["os_pretty"] != "" {
			snap.OS += " · " + strings.Replace(meta["os_pretty"], "Debian GNU/Linux ", "Debian ", 1)
		}
	} else {
		snap.OS = meta["os_pretty"]
	}

	// MEM
	memKB := parseMemInfo(sections["MEM"])
	if memKB["MemTotal"] > 0 {
		tot := float64(memKB["MemTotal"]) / (1024 * 1024)
		avail := float64(memKB["MemAvailable"]) / (1024 * 1024)
		used := math.Max(0, tot-avail)
		snap.MemTotalGB = round2(tot)
		snap.MemUsedGB = round2(used)
		snap.MemPct = round1((used / tot) * 100)
	}
	if memKB["SwapTotal"] > 0 {
		st := float64(memKB["SwapTotal"]) / (1024 * 1024)
		sf := float64(memKB["SwapFree"]) / (1024 * 1024)
		snap.SwapTotalGB = round2(st)
		snap.SwapUsedGB = round2(math.Max(0, st-sf))
	}

	// HWMON (GPU / board temp)
	for _, line := range strings.Split(sections["HWMON"], "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		if mv, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && mv > 0 {
			c := mv / 1000.0
			if strings.Contains(k, "i915") || strings.Contains(k, "amdgpu") || snap.GpuTempC == 0 {
				snap.GpuTempC = round1(c)
			}
		}
	}

	// DF (volumes)
	seenMount := map[string]bool{}
	for _, line := range strings.Split(sections["DF"], "\n") {
		f := strings.Fields(line)
		if len(f) < 7 {
			continue
		}
		dev, fsType := f[0], f[1]
		mount := strings.Join(f[6:], " ")
		if fsType == "trimafs" || strings.HasPrefix(mount, "/boot") || seenMount[mount] {
			continue
		}
		tot, _ := strconv.ParseInt(f[2], 10, 64)
		used, _ := strconv.ParseInt(f[3], 10, 64)
		avail, _ := strconv.ParseInt(f[4], 10, 64)
		if tot <= 0 {
			continue
		}
		seenMount[mount] = true
		pct := round1(float64(used) / float64(tot) * 100)
		snap.Volumes = append(snap.Volumes, NASVolume{
			Mount:      mount,
			Device:     dev,
			FsType:     fsType,
			TotalBytes: tot,
			UsedBytes:  used,
			AvailBytes: avail,
			UsePct:     pct,
		})
	}
	sort.Slice(snap.Volumes, func(i, j int) bool {
		// Put /vol* before /
		vi := strings.HasPrefix(snap.Volumes[i].Mount, "/vol")
		vj := strings.HasPrefix(snap.Volumes[j].Mount, "/vol")
		if vi != vj {
			return vi
		}
		return snap.Volumes[i].Mount < snap.Volumes[j].Mount
	})

	// MDSTAT (RAID arrays + disk->raid lookup)
	diskToRaid := map[string]string{}
	snap.Arrays = parseMDStat(sections["MDSTAT"], diskToRaid)

	// SMART parsing (if fetched this tick)
	smartUpdates := map[string]NASDiskSMART{}
	smartPermDenied := false
	if needSmart {
		if strings.Contains(sections["SMART"], "__SMART_PERM_DENIED__") {
			smartPermDenied = true
		} else {
			for secName, body := range sections {
				if !strings.HasPrefix(secName, "SMART_DEV ") {
					continue
				}
				devName := strings.TrimSpace(strings.TrimPrefix(secName, "SMART_DEV "))
				if strings.Contains(body, "__SMART_PERM_DENIED__") {
					smartPermDenied = true
					break
				}
				if st, ok := parseSmartctlJSON(body); ok {
					smartUpdates[devName] = st
				}
			}
		}
	}

	// DISKSTATS raw values
	diskIO := map[string]diskIOSample{}
	for _, line := range strings.Split(sections["DISKSTATS"], "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		rOps, _ := strconv.ParseUint(f[1], 10, 64)
		rSec, _ := strconv.ParseUint(f[2], 10, 64)
		wOps, _ := strconv.ParseUint(f[3], 10, 64)
		wSec, _ := strconv.ParseUint(f[4], 10, 64)
		diskIO[f[0]] = diskIOSample{
			at:       now,
			readOps:  rOps,
			readSec:  rSec,
			writeOps: wOps,
			writeSec: wSec,
		}
	}

	// SHARES (SMB/NFS established peers)
	shareMap := map[string]*NASShareClient{}
	for _, line := range strings.Split(sections["SHARES"], "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		localAddr, peerAddr := f[0], f[1]
		proto := "SMB"
		if strings.HasSuffix(localAddr, ":2049") {
			proto = "NFS"
		}
		peerIP := extractIPFromAddrPort(peerAddr)
		if peerIP == "" {
			continue
		}
		key := proto + "|" + peerIP
		if item, ok := shareMap[key]; ok {
			item.Conns++
		} else {
			shareMap[key] = &NASShareClient{IP: peerIP, Protocol: proto, Conns: 1}
		}
	}
	for _, item := range shareMap {
		snap.Shares = append(snap.Shares, *item)
	}
	sort.Slice(snap.Shares, func(i, j int) bool {
		if snap.Shares[i].Protocol != snap.Shares[j].Protocol {
			return snap.Shares[i].Protocol < snap.Shares[j].Protocol
		}
		return snap.Shares[i].IP < snap.Shares[j].IP
	})

	// DOCKER
	dockerSec := strings.TrimSpace(sections["DOCKER"])
	if strings.Contains(dockerSec, "__DOCKER_PERM_DENIED__") {
		snap.DockerAvailable = false
		snap.DockerPermissionNeeded = true
	} else {
		snap.DockerAvailable = true
		snap.DockerPermissionNeeded = false
		for _, line := range strings.Split(dockerSec, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			parts := strings.SplitN(line, "|", 5)
			if len(parts) < 5 {
				continue
			}
			state := strings.ToLower(strings.TrimSpace(parts[3]))
			snap.Containers = append(snap.Containers, NASContainer{
				ID:      parts[0],
				Name:    parts[1],
				Image:   parts[2],
				State:   state,
				Status:  parts[4],
				Running: state == "running",
			})
		}
		sort.Slice(snap.Containers, func(i, j int) bool {
			if snap.Containers[i].Running != snap.Containers[j].Running {
				return snap.Containers[i].Running
			}
			return snap.Containers[i].Name < snap.Containers[j].Name
		})
	}

	// Lock state to compute deltas and update caches
	m.mu.Lock()
	defer m.mu.Unlock()

	// CPU delta
	curCPU := parseCPUTicks(sections["CPU"])
	snap.CpuPct = computeCPUPct(m.nasPrevCPU, curCPU)
	if curCPU.total > 0 {
		m.nasPrevCPU = curCPU
	}

	// NET delta (pick first interface with traffic or ens18)
	var nicName string
	var rxBytes, txBytes uint64
	for _, line := range strings.Split(sections["NET"], "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		r, _ := strconv.ParseUint(f[1], 10, 64)
		t, _ := strconv.ParseUint(f[2], 10, 64)
		if nicName == "" || (r+t) > (rxBytes+txBytes) {
			nicName, rxBytes, txBytes = f[0], r, t
		}
	}
	snap.NicName = nicName
	if nicName != "" {
		if !m.nasPrevNet.at.IsZero() {
			dt := now.Sub(m.nasPrevNet.at).Seconds()
			if dt > 0.5 && rxBytes >= m.nasPrevNet.rx && txBytes >= m.nasPrevNet.tx {
				snap.RxMbps = round2(float64(rxBytes-m.nasPrevNet.rx) * 8 / 1e6 / dt)
				snap.TxMbps = round2(float64(txBytes-m.nasPrevNet.tx) * 8 / 1e6 / dt)
			}
		}
		m.nasPrevNet = netByteSample{at: now, rx: rxBytes, tx: txBytes}
	}

	// SMART cache update
	if needSmart {
		m.nasLastSmart = now
		m.nasSmartPerm = smartPermDenied
		for k, v := range smartUpdates {
			m.nasSmartCache[k] = v
		}
	}
	snap.SmartPermissionNeeded = m.nasSmartPerm
	snap.SmartAvailable = len(m.nasSmartCache) > 0

	// DISKS + delta I/O + SMART merge
	var maxDiskTemp float64
	for _, line := range strings.Split(sections["DISKS"], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 5 {
			continue
		}
		name := parts[0]
		sectors, _ := strconv.ParseInt(parts[1], 10, 64)
		rot := parts[2] != "0"
		model := strings.TrimSpace(parts[3])
		tempRaw := strings.TrimSpace(parts[4])

		isVirt := strings.Contains(strings.ToUpper(model), "QEMU") || strings.Contains(strings.ToUpper(model), "VIRTIO")
		var tempC float64
		if mv, err := strconv.ParseFloat(tempRaw, 64); err == nil && mv > 0 {
			tempC = round1(mv / 1000.0)
			if !isVirt && tempC > maxDiskTemp {
				maxDiskTemp = tempC
			}
		}

		var readMBs, writeMBs, iops float64
		if cur, ok := diskIO[name]; ok {
			if prev, had := m.nasPrevDisks[name]; had {
				dt := cur.at.Sub(prev.at).Seconds()
				if dt > 0.5 && cur.readSec >= prev.readSec && cur.writeSec >= prev.writeSec {
					readMBs = round2(float64(cur.readSec-prev.readSec) * 512 / (1024 * 1024) / dt)
					writeMBs = round2(float64(cur.writeSec-prev.writeSec) * 512 / (1024 * 1024) / dt)
					iops = round1(float64((cur.readOps-prev.readOps)+(cur.writeOps-prev.writeOps)) / dt)
				}
			}
			m.nasPrevDisks[name] = cur
		}

		smart := m.nasSmartCache[name]
		standby := smart.PowerMode == "standby" || (!isVirt && rot && tempC == 0 && readMBs == 0 && writeMBs == 0)

		if !isVirt {
			snap.TotalReadMBs = round2(snap.TotalReadMBs + readMBs)
			snap.TotalWriteMBs = round2(snap.TotalWriteMBs + writeMBs)
		}

		snap.Disks = append(snap.Disks, NASDisk{
			Name:       name,
			Model:      model,
			SizeBytes:  sectors * 512,
			Rotational: rot,
			Virtual:    isVirt,
			TempC:      tempC,
			Standby:    standby,
			ReadMBs:    readMBs,
			WriteMBs:   writeMBs,
			Iops:       iops,
			RaidArray:  diskToRaid[name],
			Smart:      smart,
		})
	}
	// Sort physical disks before virtual boot disk
	sort.Slice(snap.Disks, func(i, j int) bool {
		if snap.Disks[i].Virtual != snap.Disks[j].Virtual {
			return !snap.Disks[i].Virtual
		}
		return snap.Disks[i].Name < snap.Disks[j].Name
	})

	m.nasSnap = snap
	refTemp := maxDiskTemp
	if snap.GpuTempC > refTemp {
		refTemp = snap.GpuTempC
	}
	m.nasHist = appendInfraHist(m.nasHist, InfraHistoryPoint{
		Ts:           now.UnixMilli(),
		Label:        now.Format("15:04"),
		CpuPct:       snap.CpuPct,
		MemPct:       snap.MemPct,
		TempC:        refTemp,
		RxMbps:       snap.RxMbps,
		TxMbps:       snap.TxMbps,
		DiskReadMBs:  snap.TotalReadMBs,
		DiskWriteMBs: snap.TotalWriteMBs,
	}, 60)
}

// --- PVE Collector ---

const pveProbeBaseScript = `
echo "===META==="
HN=$(hostname 2>/dev/null)
echo "hostname=$HN"
echo "kernel=$(uname -r 2>/dev/null)"
echo "pveversion=$(pveversion 2>/dev/null | head -n 1)"
echo "cpumodel=$(awk -F: '/^model name/{print $2; exit}' /proc/cpuinfo 2>/dev/null | xargs)"
echo "cpucores=$(nproc 2>/dev/null)"
echo "uptime=$(awk '{print $1}' /proc/uptime 2>/dev/null)"
echo "load=$(awk '{print $1,$2,$3}' /proc/loadavg 2>/dev/null)"
echo "===CPU==="
head -n 1 /proc/stat 2>/dev/null
echo "===MEM==="
grep -E '^(MemTotal|MemAvailable|SwapTotal|SwapFree):' /proc/meminfo 2>/dev/null
echo "===RAPL==="
if [ -r /sys/class/powercap/intel-rapl:0/energy_uj ]; then
  echo "energy_uj=$(cat /sys/class/powercap/intel-rapl:0/energy_uj 2>/dev/null)"
  echo "max_uj=$(cat /sys/class/powercap/intel-rapl:0/max_energy_range_uj 2>/dev/null)"
fi
echo "===HWMON==="
for d in /sys/class/hwmon/hwmon*; do
  [ -d "$d" ] || continue
  n=$(cat "$d/name" 2>/dev/null)
  for f in "$d"/temp*_input; do
    [ -r "$f" ] || continue
    base=$(basename "$f" _input)
    lbl=$(cat "$d/${base}_label" 2>/dev/null)
    val=$(cat "$f" 2>/dev/null)
    echo "$n|$lbl|$val"
  done
done
echo "===NET==="
awk -F'[: ]+' 'NR>2 && $2 ~ /^(nic|enp|eno|eth|vmbr0)/ {print $2,$3,$11}' /proc/net/dev 2>/dev/null
echo "===RESOURCES==="
pvesh get /cluster/resources --output-format json 2>/dev/null || echo "[]"
echo ""
echo "===DISKS==="
for b in /sys/block/nvme* /sys/block/sd*; do
  [ -d "$b" ] || continue
  name=$(basename "$b")
  sec=$(cat "$b/size" 2>/dev/null || echo 0)
  rot=$(cat "$b/queue/rotational" 2>/dev/null || echo 0)
  model=$(cat "$b/device/model" 2>/dev/null | tr '\n' ' ' | xargs)
  echo "$name|$sec|$rot|$model"
done
`

const pveSmartAddonScript = `
echo "===SMART==="
SMART_BIN=""
for p in /usr/sbin/smartctl /sbin/smartctl /usr/bin/smartctl; do
  [ -x "$p" ] && SMART_BIN="$p" && break
done
if [ -n "$SMART_BIN" ]; then
  for b in /sys/block/nvme* /sys/block/sd*; do
    [ -d "$b" ] || continue
    name=$(basename "$b")
    echo "===SMART_DEV $name==="
    "$SMART_BIN" -n standby -H -A -j "/dev/$name" 2>&1 || true
  done
fi
`

func (m *InfraManager) pollPVE(ctx context.Context, forceSmart bool) {
	m.mu.RLock()
	needSmart := forceSmart || m.pveLastSmart.IsZero() || time.Since(m.pveLastSmart) >= 5*time.Minute
	cfg := m.pveCfg
	m.mu.RUnlock()

	script := pveProbeBaseScript
	if needSmart {
		script += pveSmartAddonScript
	}

	raw, err := runSSHScript(ctx, "pve", cfg, script, 8*time.Second)
	now := time.Now()
	if err != nil {
		m.mu.Lock()
		m.pveSnap.Enabled = true
		m.pveSnap.Online = false
		m.pveSnap.Error = err.Error()
		m.pveSnap.UpdatedAt = now.UnixMilli()
		m.mu.Unlock()
		return
	}

	sections := splitSections(raw)
	snap := PVESnapshot{
		Enabled:    true,
		Online:     true,
		UpdatedAt:  now.UnixMilli(),
		Name:       cfg.Name,
		Host:       cfg.Host,
		CoreTempsC: []float64{},
		ExtraTemps: []PVESensorTemp{},
		Storages:   []PVEStoragePool{},
		Disks:      []NASDisk{},
		Guests:     []PVEGuest{},
	}

	// META
	meta := parseKVLines(sections["META"])
	snap.Hostname = meta["hostname"]
	snap.Kernel = meta["kernel"]
	snap.PVEVersion = strings.Split(meta["pveversion"], " ")[0]
	snap.CpuModel = cleanCPUModel(meta["cpumodel"])
	snap.CpuCores, _ = strconv.Atoi(meta["cpucores"])
	if up, err := strconv.ParseFloat(meta["uptime"], 64); err == nil {
		snap.UptimeSec = int64(up)
	}
	if fields := strings.Fields(meta["load"]); len(fields) >= 3 {
		snap.Load1, _ = strconv.ParseFloat(fields[0], 64)
		snap.Load5, _ = strconv.ParseFloat(fields[1], 64)
		snap.Load15, _ = strconv.ParseFloat(fields[2], 64)
	}

	// MEM
	memKB := parseMemInfo(sections["MEM"])
	if memKB["MemTotal"] > 0 {
		tot := float64(memKB["MemTotal"]) / (1024 * 1024)
		avail := float64(memKB["MemAvailable"]) / (1024 * 1024)
		used := math.Max(0, tot-avail)
		snap.MemTotalGB = round2(tot)
		snap.MemUsedGB = round2(used)
		snap.MemPct = round1((used / tot) * 100)
	}
	if memKB["SwapTotal"] > 0 {
		st := float64(memKB["SwapTotal"]) / (1024 * 1024)
		sf := float64(memKB["SwapFree"]) / (1024 * 1024)
		snap.SwapTotalGB = round2(st)
		snap.SwapUsedGB = round2(math.Max(0, st-sf))
	}

	// HWMON
	var nvmeTemp float64
	nicIdx := 0
	for _, line := range strings.Split(sections["HWMON"], "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		if len(parts) < 3 {
			continue
		}
		chip, lbl, valStr := parts[0], strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		mv, err := strconv.ParseFloat(valStr, 64)
		if err != nil || mv <= 0 {
			continue
		}
		c := round1(mv / 1000.0)
		switch {
		case chip == "coretemp":
			if strings.HasPrefix(lbl, "Package") {
				snap.PkgTempC = c
			} else if strings.HasPrefix(lbl, "Core") {
				snap.CoreTempsC = append(snap.CoreTempsC, c)
			}
		case chip == "nvme":
			if lbl == "Composite" || nvmeTemp == 0 {
				nvmeTemp = c
			}
		case strings.HasPrefix(chip, "r8169") || strings.HasPrefix(chip, "igc") || strings.HasPrefix(chip, "e1000"):
			nicIdx++
			snap.ExtraTemps = append(snap.ExtraTemps, PVESensorTemp{
				Label: fmt.Sprintf("NIC %d", nicIdx),
				TempC: c,
			})
		}
	}
	if nvmeTemp > 0 {
		snap.ExtraTemps = append([]PVESensorTemp{{Label: "NVMe", TempC: nvmeTemp}}, snap.ExtraTemps...)
	}
	if snap.PkgTempC == 0 && len(snap.CoreTempsC) > 0 {
		for _, c := range snap.CoreTempsC {
			if c > snap.PkgTempC {
				snap.PkgTempC = c
			}
		}
	}

	// Single /cluster/resources JSON covers storage pools + QEMU VMs + LXC containers
	type pveClusterResource struct {
		Type       string  `json:"type"` // storage | qemu | lxc | node
		Node       string  `json:"node"`
		Storage    string  `json:"storage"`
		PluginType string  `json:"plugintype"`
		VMID       int     `json:"vmid"`
		Name       string  `json:"name"`
		Status     string  `json:"status"`
		Template   int     `json:"template"`
		Tags       string  `json:"tags"`
		MaxCPU     int     `json:"maxcpu"`
		CPU        float64 `json:"cpu"`
		Mem        int64   `json:"mem"`
		MaxMem     int64   `json:"maxmem"`
		Disk       int64   `json:"disk"`
		MaxDisk    int64   `json:"maxdisk"`
		Uptime     int64   `json:"uptime"`
		NetIn      uint64  `json:"netin"`
		NetOut     uint64  `json:"netout"`
	}
	var resources []pveClusterResource
	_ = json.Unmarshal([]byte(strings.TrimSpace(sections["RESOURCES"])), &resources)

	var rawGuests []pveClusterResource
	for _, r := range resources {
		if r.Node != "" && snap.Hostname != "" && r.Node != snap.Hostname {
			continue
		}
		switch r.Type {
		case "storage":
			tot := r.MaxDisk
			used := r.Disk
			avail := tot - used
			if avail < 0 {
				avail = 0
			}
			var pct float64
			if tot > 0 {
				pct = round1(float64(used) / float64(tot) * 100)
			}
			snap.Storages = append(snap.Storages, PVEStoragePool{
				Name:       r.Storage,
				Type:       r.PluginType,
				Status:     r.Status,
				TotalBytes: tot,
				UsedBytes:  used,
				AvailBytes: avail,
				UsePct:     pct,
			})
		case "qemu", "lxc":
			rawGuests = append(rawGuests, r)
		}
	}
	sort.Slice(snap.Storages, func(i, j int) bool {
		return snap.Storages[i].Name < snap.Storages[j].Name
	})

	// SMART updates for PVE host disks
	smartUpdates := map[string]NASDiskSMART{}
	if needSmart {
		for secName, body := range sections {
			if !strings.HasPrefix(secName, "SMART_DEV ") {
				continue
			}
			devName := strings.TrimSpace(strings.TrimPrefix(secName, "SMART_DEV "))
			if st, ok := parseSmartctlJSON(body); ok {
				smartUpdates[devName] = st
			}
		}
	}

	// Lock state for delta calculations
	m.mu.Lock()
	defer m.mu.Unlock()

	// CPU delta
	curCPU := parseCPUTicks(sections["CPU"])
	snap.CpuPct = computeCPUPct(m.pvePrevCPU, curCPU)
	if curCPU.total > 0 {
		m.pvePrevCPU = curCPU
	}

	// RAPL power delta
	raplMeta := parseKVLines(sections["RAPL"])
	if euj, err := strconv.ParseUint(raplMeta["energy_uj"], 10, 64); err == nil && euj > 0 {
		maxUJ, _ := strconv.ParseUint(raplMeta["max_uj"], 10, 64)
		if !m.pvePrevRAPL.at.IsZero() {
			dt := now.Sub(m.pvePrevRAPL.at).Seconds()
			if dt > 0.5 {
				var diff uint64
				if euj >= m.pvePrevRAPL.energyUJ {
					diff = euj - m.pvePrevRAPL.energyUJ
				} else if maxUJ > m.pvePrevRAPL.energyUJ {
					diff = (maxUJ - m.pvePrevRAPL.energyUJ) + euj
				}
				watts := float64(diff) / 1e6 / dt
				if watts >= 0.1 && watts < 400 {
					snap.PkgPowerW = round1(watts)
				}
			}
		}
		m.pvePrevRAPL = raplSample{at: now, energyUJ: euj, maxUJ: maxUJ}
	}

	// NET delta (prefer physical nic0/enp* over vmbr0)
	var nicName string
	var rxBytes, txBytes uint64
	for _, line := range strings.Split(sections["NET"], "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		r, _ := strconv.ParseUint(f[1], 10, 64)
		t, _ := strconv.ParseUint(f[2], 10, 64)
		isBridge := strings.HasPrefix(f[0], "vmbr")
		if nicName == "" || (strings.HasPrefix(nicName, "vmbr") && !isBridge && (r+t) > 0) || (!isBridge && (r+t) > (rxBytes+txBytes)) {
			nicName, rxBytes, txBytes = f[0], r, t
		}
	}
	snap.NicName = nicName
	if nicName != "" {
		if !m.pvePrevNet.at.IsZero() {
			dt := now.Sub(m.pvePrevNet.at).Seconds()
			if dt > 0.5 && rxBytes >= m.pvePrevNet.rx && txBytes >= m.pvePrevNet.tx {
				snap.RxMbps = round2(float64(rxBytes-m.pvePrevNet.rx) * 8 / 1e6 / dt)
				snap.TxMbps = round2(float64(txBytes-m.pvePrevNet.tx) * 8 / 1e6 / dt)
			}
		}
		m.pvePrevNet = netByteSample{at: now, rx: rxBytes, tx: txBytes}
	}

	// Guests + per-guest net rate delta
	for _, g := range rawGuests {
		isTmpl := g.Template == 1
		memMaxGB := float64(g.MaxMem) / (1024 * 1024 * 1024)
		memUsedGB := float64(g.Mem) / (1024 * 1024 * 1024)
		var memPct float64
		if memMaxGB > 0 {
			memPct = round1(math.Min(100, (memUsedGB/memMaxGB)*100))
		}
		var inMbps, outMbps float64
		if g.Status == "running" {
			if prev, ok := m.pvePrevVMNet[g.VMID]; ok {
				dt := now.Sub(prev.at).Seconds()
				if dt > 0.5 && g.NetIn >= prev.rx && g.NetOut >= prev.tx {
					inMbps = round2(float64(g.NetIn-prev.rx) * 8 / 1e6 / dt)
					outMbps = round2(float64(g.NetOut-prev.tx) * 8 / 1e6 / dt)
				}
			}
			m.pvePrevVMNet[g.VMID] = netByteSample{at: now, rx: g.NetIn, tx: g.NetOut}
		}
		if !isTmpl {
			snap.TotalCount++
			if g.Status == "running" {
				snap.RunningCount++
			}
		}
		snap.Guests = append(snap.Guests, PVEGuest{
			VMID:       g.VMID,
			Kind:       g.Type,
			Name:       g.Name,
			Status:     g.Status,
			Template:   isTmpl,
			Tags:       g.Tags,
			CPUs:       g.MaxCPU,
			CpuPct:     round1(g.CPU * 100),
			MemUsedGB:  round2(memUsedGB),
			MemMaxGB:   round2(memMaxGB),
			MemPct:     memPct,
			DiskMaxGB:  round1(float64(g.MaxDisk) / (1024 * 1024 * 1024)),
			UptimeSec:  g.Uptime,
			NetInMbps:  inMbps,
			NetOutMbps: outMbps,
		})
	}
	sort.Slice(snap.Guests, func(i, j int) bool {
		if snap.Guests[i].Template != snap.Guests[j].Template {
			return !snap.Guests[i].Template
		}
		if (snap.Guests[i].Status == "running") != (snap.Guests[j].Status == "running") {
			return snap.Guests[i].Status == "running"
		}
		return snap.Guests[i].VMID < snap.Guests[j].VMID
	})

	// PVE host disks + SMART
	if needSmart {
		m.pveLastSmart = now
		for k, v := range smartUpdates {
			m.pveSmartCache[k] = v
		}
	}
	for _, line := range strings.Split(sections["DISKS"], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 4 {
			continue
		}
		name := parts[0]
		sectors, _ := strconv.ParseInt(parts[1], 10, 64)
		rot := parts[2] != "0"
		model := strings.TrimSpace(parts[3])
		st := m.pveSmartCache[name]
		tC := nvmeTemp
		if !strings.HasPrefix(name, "nvme") {
			tC = 0
		}
		snap.Disks = append(snap.Disks, NASDisk{
			Name:       name,
			Model:      model,
			SizeBytes:  sectors * 512,
			Rotational: rot,
			TempC:      tC,
			Smart:      st,
		})
	}

	m.pveSnap = snap
	m.pveHist = appendInfraHist(m.pveHist, InfraHistoryPoint{
		Ts:     now.UnixMilli(),
		Label:  now.Format("15:04"),
		CpuPct: snap.CpuPct,
		MemPct: snap.MemPct,
		TempC:  snap.PkgTempC,
		PowerW: snap.PkgPowerW,
		RxMbps: snap.RxMbps,
		TxMbps: snap.TxMbps,
	}, 60)
}

// --- Parsing helpers ---

func splitSections(raw string) map[string]string {
	res := map[string]string{}
	var cur string
	var sb strings.Builder
	flush := func() {
		if cur != "" {
			res[cur] = strings.TrimSpace(sb.String())
		}
		sb.Reset()
	}
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "===") && strings.HasSuffix(trimmed, "===") && len(trimmed) > 6 {
			flush()
			cur = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "==="), "==="))
			continue
		}
		if cur != "" {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
	}
	flush()
	return res
}

func parseKVLines(raw string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

func parseCPUTicks(raw string) cpuTickSample {
	f := strings.Fields(raw)
	if len(f) < 5 || f[0] != "cpu" {
		return cpuTickSample{}
	}
	var vals []int64
	for _, s := range f[1:] {
		v, _ := strconv.ParseInt(s, 10, 64)
		vals = append(vals, v)
	}
	var total int64
	for _, v := range vals {
		total += v
	}
	idle := vals[3]
	if len(vals) > 4 {
		idle += vals[4] // iowait
	}
	return cpuTickSample{total: total, idle: idle}
}

func computeCPUPct(prev, cur cpuTickSample) float64 {
	if prev.total <= 0 || cur.total <= prev.total {
		return 0
	}
	dTot := float64(cur.total - prev.total)
	dIdle := float64(cur.idle - prev.idle)
	if dTot <= 0 {
		return 0
	}
	pct := (1.0 - dIdle/dTot) * 100.0
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return round1(pct)
}

func parseMemInfo(raw string) map[string]int64 {
	m := map[string]int64{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		k := strings.TrimSuffix(f[0], ":")
		v, _ := strconv.ParseInt(f[1], 10, 64)
		m[k] = v
	}
	return m
}

func parseMDStat(raw string, diskToRaid map[string]string) []NASRaidArray {
	var arrays []NASRaidArray
	lines := strings.Split(raw, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "md") || !strings.Contains(line, ":") {
			continue
		}
		colon := strings.Index(line, ":")
		name := strings.TrimSpace(line[:colon])
		rest := strings.Fields(line[colon+1:])
		if len(rest) < 2 {
			continue
		}
		state := rest[0]
		level := rest[1]
		var members []string
		for _, tok := range rest[2:] {
			if idx := strings.Index(tok, "["); idx > 0 {
				dev := tok[:idx]
				members = append(members, dev)
				// Map partition sdd1 -> sdd
				base := strings.TrimRight(dev, "0123456789")
				if base != "" {
					diskToRaid[base] = name
				}
			}
		}
		healthy := state == "active"
		detail := strings.ToUpper(level)
		var syncPct float64
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			sub := strings.TrimSpace(lines[j])
			if sub == "" || strings.HasPrefix(sub, "md") {
				break
			}
			if strings.Contains(sub, "blocks") && strings.Contains(sub, "[") && strings.Contains(sub, "]") {
				if idx := strings.LastIndex(sub, "["); idx >= 0 {
					end := strings.Index(sub[idx:], "]")
					if end > 1 {
						bracket := sub[idx+1 : idx+end]
						if strings.Contains(bracket, "_") {
							healthy = false
							state = "degraded"
						}
						detail = fmt.Sprintf("%s · [%s]", strings.ToUpper(level), bracket)
					}
				}
			}
			if strings.Contains(sub, "recovery") || strings.Contains(sub, "resync") {
				state = "recovering"
				for _, tok := range strings.Fields(sub) {
					if strings.HasSuffix(tok, "%") {
						syncPct, _ = strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
					}
				}
			}
		}
		arrays = append(arrays, NASRaidArray{
			Name:    name,
			Level:   level,
			State:   state,
			Healthy: healthy,
			Members: members,
			Detail:  detail,
			SyncPct: syncPct,
		})
	}
	return arrays
}

func parseSmartctlJSON(body string) (NASDiskSMART, bool) {
	// Strip optional __SMART_RC__ trailer and find JSON start
	start := strings.Index(body, "{")
	end := strings.LastIndex(body, "}")
	if start < 0 || end <= start {
		if strings.Contains(strings.ToUpper(body), "STANDBY") {
			return NASDiskSMART{Available: true, Passed: true, PowerMode: "standby"}, true
		}
		return NASDiskSMART{}, false
	}
	js := body[start : end+1]
	var raw struct {
		Smartctl struct {
			ExitStatus int `json:"exit_status"`
			Messages   []struct {
				String string `json:"string"`
			} `json:"messages"`
		} `json:"smartctl"`
		SmartStatus struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		PowerOnTime struct {
			Hours int64 `json:"hours"`
		} `json:"power_on_time"`
		PowerCycleCount int64 `json:"power_cycle_count"`
		AtaSmartAttrs   struct {
			Table []struct {
				ID  int `json:"id"`
				Raw struct {
					Value int64 `json:"value"`
				} `json:"raw"`
			} `json:"table"`
		} `json:"ata_smart_attributes"`
		NvmeLog struct {
			PercentageUsed   int   `json:"percentage_used"`
			AvailableSpare   int   `json:"available_spare"`
			MediaErrors      int64 `json:"media_errors"`
			DataUnitsRead    int64 `json:"data_units_read"`
			DataUnitsWritten int64 `json:"data_units_written"`
			PowerOnHours     int64 `json:"power_on_hours"`
			PowerCycles      int64 `json:"power_cycles"`
		} `json:"nvme_smart_health_information_log"`
	}
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		return NASDiskSMART{}, false
	}

	st := NASDiskSMART{
		Available:    true,
		Passed:       raw.SmartStatus.Passed,
		PowerMode:    "active",
		PowerOnHours: raw.PowerOnTime.Hours,
		PowerCycles:  raw.PowerCycleCount,
	}

	for _, msg := range raw.Smartctl.Messages {
		if strings.Contains(strings.ToUpper(msg.String), "STANDBY") {
			st.PowerMode = "standby"
			st.Passed = true
			return st, true
		}
	}

	for _, attr := range raw.AtaSmartAttrs.Table {
		switch attr.ID {
		case 5:
			st.Reallocated = attr.Raw.Value
		case 197:
			st.PendingSectors = attr.Raw.Value
		case 198:
			st.Uncorrectable = attr.Raw.Value
		case 199:
			st.CrcErrors = attr.Raw.Value
		}
	}

	if raw.NvmeLog.AvailableSpare > 0 || raw.NvmeLog.DataUnitsRead > 0 || raw.NvmeLog.PercentageUsed > 0 {
		st.WearPct = raw.NvmeLog.PercentageUsed
		st.SparePct = raw.NvmeLog.AvailableSpare
		st.MediaErrors = raw.NvmeLog.MediaErrors
		// NVMe data unit = 512,000 bytes
		st.DataReadTB = round2(float64(raw.NvmeLog.DataUnitsRead) * 512000.0 / 1e12)
		st.DataWrittenTB = round2(float64(raw.NvmeLog.DataUnitsWritten) * 512000.0 / 1e12)
		if st.PowerOnHours == 0 {
			st.PowerOnHours = raw.NvmeLog.PowerOnHours
		}
		if st.PowerCycles == 0 {
			st.PowerCycles = raw.NvmeLog.PowerCycles
		}
	}
	return st, true
}

func extractIPFromAddrPort(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "[") {
		if idx := strings.Index(s, "]"); idx > 1 {
			ip := s[1:idx]
			return strings.TrimPrefix(ip, "::ffff:")
		}
	}
	if idx := strings.LastIndex(s, ":"); idx > 0 {
		ip := s[:idx]
		return strings.TrimPrefix(ip, "::ffff:")
	}
	return s
}

func cleanCPUModel(s string) string {
	s = strings.ReplaceAll(s, "(R)", "")
	s = strings.ReplaceAll(s, "(TM)", "")
	s = strings.ReplaceAll(s, "CPU ", "")
	return strings.Join(strings.Fields(s), " ")
}

func appendInfraHist(hist []InfraHistoryPoint, pt InfraHistoryPoint, maxLen int) []InfraHistoryPoint {
	hist = append(hist, pt)
	if len(hist) > maxLen {
		hist = hist[len(hist)-maxLen:]
	}
	return hist
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

func (s *AgentState) BuildInfraOverview() InfraOverviewResp {
	s.mu.RLock()
	ipToName := make(map[string]string, len(s.devices)+4)
	if s.host.LanIP != "" {
		ipToName[s.host.LanIP] = "Mac mini"
	}
	if s.apCfg.Enabled && s.apCfg.Host != "" {
		ipToName[s.apCfg.Host] = s.apCfg.Name
	}
	if s.infra != nil {
		if s.infra.pveCfg.Enabled && s.infra.pveCfg.Host != "" {
			ipToName[s.infra.pveCfg.Host] = s.infra.pveCfg.Name
		}
		if s.infra.nasCfg.Enabled && s.infra.nasCfg.Host != "" {
			ipToName[s.infra.nasCfg.Host] = s.infra.nasCfg.Name
		}
	}
	for _, d := range s.devices {
		ip := strings.TrimSpace(d.DisplayIPAddress)
		if ip == "" {
			ip = strings.TrimSpace(d.DHCPLastIP)
		}
		if ip == "" && d.DHCPDevice != nil {
			ip = strings.TrimSpace(d.DHCPDevice.CurrentIP)
		}
		if ip == "" {
			continue
		}
		name := strings.TrimSpace(d.Name)
		if name == "" && d.DHCPDevice != nil {
			name = strings.TrimSpace(d.DHCPDevice.DHCPHostname)
		}
		if name != "" {
			ipToName[ip] = name
		}
	}
	s.mu.RUnlock()
	if s.infra.Enabled() && s.infra.IsStale(12*time.Second) {
		go s.infra.PollAll(context.Background(), false)
	}
	return s.infra.Snapshot(ipToName)
}

