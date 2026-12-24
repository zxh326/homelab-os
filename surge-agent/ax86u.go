package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type APConfig struct {
	Enabled bool
	Host    string
	User    string
	Port    string
	ID      string
	Name    string
}

type APRadioInfo struct {
	Iface             string  `json:"iface"`
	SSID              string  `json:"ssid"`
	Band              string  `json:"band"` // "5 GHz" | "2.4 GHz"
	BandShort         string  `json:"-"`    // "5g" | "2.4g"
	Channel           int     `json:"channel"`
	FreqGhz           string  `json:"freqGhz"`
	WidthMhz          int     `json:"widthMhz"`
	TxPowerDbm        int     `json:"txPowerDbm"`
	NoiseFloorDbm     int     `json:"noiseFloorDbm"`
	MaxRateMbps       int     `json:"maxRateMbps"`
	CoChannelExternal int     `json:"coChannelExternal"`
	StrongNeighbors   int     `json:"strongNeighbors"`
	StrongestDbm      int     `json:"strongestDbm"`
	ClientsCount      int     `json:"clientsCount"`
	TempC             int     `json:"-"`
	ObssPct           int     `json:"-"`
	IdlePct           int     `json:"-"`
}

type APStation struct {
	MAC           string
	Iface         string
	Band          string // "5g" | "2.4g"
	SSID          string
	RSSI          int
	SNR           int
	LinkSpeedMbps int
	InNetworkSec  int64
	IdleSec       int64
	BandwidthMhz  int
	IsWiFi6       bool
}

type APSnapshot struct {
	Online            bool
	UpdatedAt         time.Time
	ID                string
	Name              string
	Model             string
	Firmware          string
	IP                string
	MAC               string
	Backhaul          string
	BackhaulSpeedMbps int
	CPUTempC          float64
	Radios            []APRadioInfo
	Stations          map[string]APStation // uppercase MAC -> station
}

type RadioHistoryPoint struct {
	Ts          int64  `json:"ts"`
	Label       string `json:"label"`
	Noise5g     int    `json:"noise5g"`
	Noise24g    int    `json:"noise24g"`
	CoChan5g    int    `json:"coChan5g"`
	CoChan24g   int    `json:"coChan24g"`
	Neighbors5g int    `json:"neighbors5g"`
	Neighbors24 int    `json:"neighbors24g"`
	Clients5g   int    `json:"clients5g"`
	Clients24g  int    `json:"clients24g"`
	AvgSnr5g    int    `json:"avgSnr5g"`
	AvgSnr24g   int    `json:"avgSnr24g"`
	WeakClients int    `json:"weakClients"`
}

func LoadAPConfig() APConfig {
	if strings.EqualFold(os.Getenv("AP_DISABLED"), "1") || strings.EqualFold(os.Getenv("AP_DISABLED"), "true") {
		return APConfig{Enabled: false}
	}
	host := strings.TrimSpace(os.Getenv("AP_SSH_HOST"))
	if host == "" {
		return APConfig{Enabled: false}
	}
	user := strings.TrimSpace(os.Getenv("AP_SSH_USER"))
	if user == "" {
		user = "admin"
	}
	port := strings.TrimSpace(os.Getenv("AP_SSH_PORT"))
	if port == "" {
		port = "22"
	}
	name := strings.TrimSpace(os.Getenv("AP_NAME"))
	if name == "" {
		name = "ASUS AP"
	}
	return APConfig{
		Enabled: true,
		Host:    host,
		User:    user,
		Port:    port,
		ID:      "ap-main",
		Name:    name,
	}
}

const ax86uProbeScript = `
echo "===META==="
echo "productid=$(nvram get productid 2>/dev/null)"
echo "buildno=$(nvram get buildno 2>/dev/null)"
echo "lan_hwaddr=$(nvram get lan_hwaddr 2>/dev/null)"
echo "cputemp=$(cat /sys/class/thermal/thermal_zone0/temp 2>/dev/null)"
echo "eth0=$(ethctl eth0 media-type 2>/dev/null | grep -i 'Speed:' | head -n 1)"
for iface in $(nvram get wl1_ifname 2>/dev/null) $(nvram get wl0_ifname 2>/dev/null); do
  [ -n "$iface" ] || continue
  wl -i "$iface" status >/dev/null 2>&1 || continue
  echo "===RADIO $iface==="
  wl -i "$iface" status 2>/dev/null | grep -E '^(SSID:|BSSID:|Mode:|.*Chanspec:|.*Primary channel:)'
  echo "chanspec=$(wl -i "$iface" chanspec 2>/dev/null)"
  echo "noise=$(wl -i "$iface" noise 2>/dev/null)"
  echo "txpwr=$(wl -i "$iface" txpwr1 2>/dev/null)"
  echo "phytemp=$(wl -i "$iface" phy_tempsense 2>/dev/null)"
  echo "chanim=$(wl -i "$iface" chanim_stats 2>/dev/null | awk 'NR==3{print $4,$14}')"
  for mac in $(wl -i "$iface" assoclist 2>/dev/null | awk '{print $2}'); do
    echo "===STA $iface $mac==="
    wl -i "$iface" sta_info "$mac" 2>/dev/null | grep -E '(idle |in network |flags |rate of last tx pkt:|rate of last rx pkt:|smoothed rssi:|link bandwidth )'
  done
done
`

func collectAX86U(ctx context.Context, cfg APConfig, dataDir string) (APSnapshot, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Keep ControlPath short (<104 bytes limit for macOS Unix domain sockets)
	ctrlPath := filepath.Join("/tmp", fmt.Sprintf("hl-ap-%s-%s.sock", cfg.Host, cfg.Port))

	args := []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPersist=300",
		"-o", "ControlPath=" + ctrlPath,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=3",
		"-o", "StrictHostKeyChecking=accept-new",
		"-p", cfg.Port,
		cfg.User + "@" + cfg.Host,
		ax86uProbeScript,
	}

	out, err := exec.CommandContext(cctx, "ssh", args...).Output()
	if err != nil {
		return APSnapshot{}, err
	}
	return parseAX86UOutput(string(out), cfg), nil
}

func parseAX86UOutput(raw string, cfg APConfig) APSnapshot {
	snap := APSnapshot{
		Online:            true,
		UpdatedAt:         time.Now(),
		ID:                cfg.ID,
		Name:              cfg.Name,
		Model:             "ASUS RT-AX86U",
		IP:                cfg.Host,
		Backhaul:          "ETH0 1G",
		BackhaulSpeedMbps: 1000,
		Stations:          map[string]APStation{},
	}

	section := ""
	curIface := ""
	curMAC := ""
	radioByIface := map[string]*APRadioInfo{}
	var radioOrder []string

	reSSID := regexp.MustCompile(`^SSID:\s*"([^"]*)"`)
	reChanspec := regexp.MustCompile(`(\d+)(?:/(\d+))?`)
	reTxPwr := regexp.MustCompile(`([\d.]+)\s*dbm`)
	reNum := regexp.MustCompile(`-?\d+`)
	reKbps := regexp.MustCompile(`(\d+)\s*kbps`)

	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "===") && strings.HasSuffix(s, "===") {
			hdr := strings.TrimSpace(strings.Trim(s, "="))
			f := strings.Fields(hdr)
			if len(f) == 0 {
				continue
			}
			section = f[0]
			if section == "RADIO" && len(f) >= 2 {
				curIface = f[1]
				if _, ok := radioByIface[curIface]; !ok {
					radioByIface[curIface] = &APRadioInfo{Iface: curIface}
					radioOrder = append(radioOrder, curIface)
				}
			} else if section == "STA" && len(f) >= 3 {
				curIface = f[1]
				curMAC = normalizeMAC(f[2])
				if curMAC != "" {
					bandShort := "5g"
					ssid := ""
					if r, ok := radioByIface[curIface]; ok {
						if r.BandShort != "" {
							bandShort = r.BandShort
						}
						ssid = r.SSID
					}
					snap.Stations[curMAC] = APStation{
						MAC:   curMAC,
						Iface: curIface,
						Band:  bandShort,
						SSID:  ssid,
					}
				}
			}
			continue
		}

		switch section {
		case "META":
			k, v, ok := strings.Cut(s, "=")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			switch k {
			case "productid":
				if v != "" {
					snap.Name = v
					snap.Model = "ASUS " + v
				}
			case "buildno":
				if v != "" {
					snap.Firmware = "Merlin " + v
					snap.Model = snap.Model + " (" + snap.Firmware + ")"
				}
			case "lan_hwaddr":
				snap.MAC = normalizeMAC(v)
			case "cputemp":
				if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
					if n > 1000 {
						n = n / 1000.0
					}
					snap.CPUTempC = roundTo(n, 1)
				}
			case "eth0":
				if strings.Contains(v, "2.5G") || strings.Contains(v, "2500") {
					snap.Backhaul = "ETH0 2.5G"
					snap.BackhaulSpeedMbps = 2500
				} else if strings.Contains(v, "1G") || strings.Contains(v, "1000") {
					snap.Backhaul = "ETH0 1G"
					snap.BackhaulSpeedMbps = 1000
				} else if strings.Contains(v, "100M") {
					snap.Backhaul = "ETH0 100M"
					snap.BackhaulSpeedMbps = 100
				}
			}

		case "RADIO":
			r := radioByIface[curIface]
			if r == nil {
				continue
			}
			if m := reSSID.FindStringSubmatch(s); len(m) == 2 {
				r.SSID = m[1]
			} else if strings.HasPrefix(s, "Chanspec:") {
				if strings.Contains(s, "5GHz") {
					r.Band = "5 GHz"
					r.BandShort = "5g"
					r.MaxRateMbps = 4804
				} else {
					r.Band = "2.4 GHz"
					r.BandShort = "2.4g"
					r.MaxRateMbps = 861
				}
				if strings.Contains(s, "160MHz") {
					r.WidthMhz = 160
				} else if strings.Contains(s, "80MHz") {
					r.WidthMhz = 80
				} else if strings.Contains(s, "40MHz") {
					r.WidthMhz = 40
				} else if strings.Contains(s, "20MHz") {
					r.WidthMhz = 20
				}
			} else if strings.HasPrefix(s, "Primary channel:") {
				if m := reNum.FindString(s); m != "" {
					r.Channel, _ = strconv.Atoi(m)
				}
			} else if strings.HasPrefix(s, "chanspec=") {
				val := strings.TrimPrefix(s, "chanspec=")
				if m := reChanspec.FindStringSubmatch(val); len(m) >= 2 {
					ch, _ := strconv.Atoi(m[1])
					if r.Channel == 0 && ch > 0 {
						r.Channel = ch
					}
					if r.WidthMhz == 0 && len(m) >= 3 && m[2] != "" {
						r.WidthMhz, _ = strconv.Atoi(m[2])
					}
					if r.Band == "" {
						if ch > 14 {
							r.Band = "5 GHz"
							r.BandShort = "5g"
							r.MaxRateMbps = 4804
						} else {
							r.Band = "2.4 GHz"
							r.BandShort = "2.4g"
							r.MaxRateMbps = 861
						}
					}
				}
			} else if strings.HasPrefix(s, "noise=") {
				if m := reNum.FindString(strings.TrimPrefix(s, "noise=")); m != "" {
					r.NoiseFloorDbm, _ = strconv.Atoi(m)
				}
			} else if strings.HasPrefix(s, "txpwr=") {
				if m := reTxPwr.FindStringSubmatch(s); len(m) == 2 {
					if f, err := strconv.ParseFloat(m[1], 64); err == nil {
						r.TxPowerDbm = int(math.Round(f))
					}
				}
			} else if strings.HasPrefix(s, "phytemp=") {
				if m := reNum.FindString(strings.TrimPrefix(s, "phytemp=")); m != "" {
					r.TempC, _ = strconv.Atoi(m)
				}
			} else if strings.HasPrefix(s, "chanim=") {
				f := strings.Fields(strings.TrimPrefix(s, "chanim="))
				if len(f) >= 2 {
					r.ObssPct, _ = strconv.Atoi(f[0])
					r.IdlePct, _ = strconv.Atoi(f[1])
					// Map high OBSS utilization to external co-channel interference count indicator
					if r.ObssPct >= 15 {
						r.CoChannelExternal = 3
					} else if r.ObssPct >= 8 {
						r.CoChannelExternal = 2
					} else if r.ObssPct >= 4 {
						r.CoChannelExternal = 1
					}
				}
			}

		case "STA":
			if curMAC == "" {
				continue
			}
			st := snap.Stations[curMAC]
			switch {
			case strings.HasPrefix(s, "idle "):
				if m := reNum.FindString(s); m != "" {
					st.IdleSec, _ = strconv.ParseInt(m, 10, 64)
				}
			case strings.HasPrefix(s, "in network "):
				if m := reNum.FindString(s); m != "" {
					st.InNetworkSec, _ = strconv.ParseInt(m, 10, 64)
				}
			case strings.HasPrefix(s, "flags "):
				if strings.Contains(s, "HE_CAP") {
					st.IsWiFi6 = true
				}
			case strings.HasPrefix(s, "smoothed rssi:"):
				if m := reNum.FindString(s); m != "" {
					st.RSSI, _ = strconv.Atoi(m)
				}
			case strings.HasPrefix(s, "rate of last tx pkt:"):
				if m := reKbps.FindStringSubmatch(s); len(m) == 2 {
					if kbps, err := strconv.Atoi(m[1]); err == nil && kbps > 0 {
						st.LinkSpeedMbps = int(math.Round(float64(kbps) / 1000.0))
					}
				}
			case strings.HasPrefix(s, "rate of last rx pkt:"):
				if st.LinkSpeedMbps == 0 {
					if m := reKbps.FindStringSubmatch(s); len(m) == 2 {
						if kbps, err := strconv.Atoi(m[1]); err == nil && kbps > 0 {
							st.LinkSpeedMbps = int(math.Round(float64(kbps) / 1000.0))
						}
					}
				}
			case strings.HasPrefix(s, "link bandwidth"):
				if m := reNum.FindString(s); m != "" {
					st.BandwidthMhz, _ = strconv.Atoi(m)
				}
			}
			if r := radioByIface[curIface]; r != nil && st.RSSI < 0 && r.NoiseFloorDbm < 0 {
				snr := st.RSSI - r.NoiseFloorDbm
				if snr > 0 {
					st.SNR = snr
				}
			}
			snap.Stations[curMAC] = st
		}
	}

	// Finalize radios with frequency and client counts
	for _, ifc := range radioOrder {
		r := radioByIface[ifc]
		if r.WidthMhz == 0 {
			r.WidthMhz = 20
		}
		r.FreqGhz = channelToFreqGhz(r.Channel, r.BandShort)
		cnt := 0
		for _, st := range snap.Stations {
			if st.Iface == ifc {
				cnt++
			}
		}
		r.ClientsCount = cnt
		snap.Radios = append(snap.Radios, *r)
	}

	return snap
}

func channelToFreqGhz(ch int, bandShort string) string {
	if ch <= 0 {
		if bandShort == "5g" {
			return "5.000 GHz"
		}
		return "2.412 GHz"
	}
	if bandShort == "5g" || ch > 14 {
		mhz := 5000 + ch*5
		return fmt.Sprintf("%.3f GHz", float64(mhz)/1000.0)
	}
	if ch == 14 {
		return "2.484 GHz"
	}
	mhz := 2407 + ch*5
	return fmt.Sprintf("%.3f GHz", float64(mhz)/1000.0)
}
