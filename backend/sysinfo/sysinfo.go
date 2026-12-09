// Package sysinfo pulls device state from the Linux kernel surfaces that
// don't require QMI: /proc, /sys, and dmesg. Safe to call concurrently;
// results reflect a live snapshot.
package sysinfo

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type Device struct {
	Model     string `json:"model"`
	Hardware  string `json:"hardware"`
	Kernel    string `json:"kernel"`
	Hostname  string `json:"hostname"`
	Serial    string `json:"serial"`
	Firmware  string `json:"firmware"`
	BuildDate string `json:"buildDate"`
}

func ReadDevice() (Device, error) {
	d := Device{Model: "Orbic Speed RC400L", Firmware: "ORB400L_V1.2.0_BVZRT"}
	d.Hostname, _ = os.Hostname()
	if b, err := os.ReadFile("/proc/version"); err == nil {
		d.Kernel = firstLine(string(b))
	}
	if b, err := os.ReadFile("/proc/cmdline"); err == nil {
		if m := reSerial.FindStringSubmatch(string(b)); len(m) == 2 {
			d.Serial = m[1]
		}
	}
	if b, err := os.ReadFile("/build.prop"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "ro.build.version.release=") {
				d.BuildDate = strings.TrimPrefix(line, "ro.build.version.release=")
			}
		}
	}
	d.Hardware = fmt.Sprintf("%s / %dMB RAM", cpuHardware(), memInfo()["MemTotal"]/1024)
	return d, nil
}

type Stats struct {
	UptimeSec    float64 `json:"uptimeSec"`
	Load1        float64 `json:"load1"`
	Load5        float64 `json:"load5"`
	Load15       float64 `json:"load15"`
	MemTotalKB   int     `json:"memTotalKB"`
	MemFreeKB    int     `json:"memFreeKB"`
	MemAvailKB   int     `json:"memAvailKB"`
	MemCachedKB  int     `json:"memCachedKB"`
	Processes    int     `json:"processes"`
	BatteryLevel int     `json:"batteryLevel"` // 0-100 percent
	BatteryMV    int     `json:"batteryMv"`
	BatteryTempC int     `json:"batteryTempC"`
}

func ReadStats() (Stats, error) {
	var s Stats
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		fmt.Sscanf(string(b), "%f", &s.UptimeSec)
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		fmt.Sscanf(string(b), "%f %f %f", &s.Load1, &s.Load5, &s.Load15)
	}
	mi := memInfo()
	s.MemTotalKB  = mi["MemTotal"]
	s.MemFreeKB   = mi["MemFree"]
	s.MemAvailKB  = mi["MemAvailable"]
	s.MemCachedKB = mi["Cached"]
	s.Processes   = procCount()
	if lvl, mv, tc, ok := lastBattery(); ok {
		s.BatteryLevel = lvl * 20 // 0..5 bars -> 0..100 percent
		s.BatteryMV = mv
		s.BatteryTempC = tc
	}
	return s, nil
}

type Client struct {
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
	Iface string `json:"iface"`
	Flags string `json:"flags"`
}

func ReadClients() ([]Client, error) {
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cs []Client
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 || fields[5] != "bridge0" || fields[2] == "0x0" {
			continue
		}
		cs = append(cs, Client{IP: fields[0], MAC: fields[3], Iface: fields[5], Flags: fields[2]})
	}
	return cs, sc.Err()
}

var (
	reSerial    = regexp.MustCompile(`androidboot\.serialno=([a-zA-Z0-9]+)`)
	reBattery   = regexp.MustCompile(`odm_notify:\s+volt_avg=(\d+)\s+bat_level=(\d+)\s+bat_temperature=(\d+)`)
)

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func cpuHardware() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "unknown"
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(ln, "Hardware") {
			parts := strings.SplitN(ln, ":", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1])
			}
		}
	}
	return "ARMv7"
}

func memInfo() map[string]int {
	m := map[string]int{}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return m
	}
	for _, ln := range strings.Split(string(b), "\n") {
		parts := strings.Fields(ln)
		if len(parts) < 2 {
			continue
		}
		k := strings.TrimSuffix(parts[0], ":")
		v, _ := strconv.Atoi(parts[1])
		m[k] = v
	}
	return m
}

func procCount() int {
	f, err := os.Open("/proc")
	if err != nil {
		return 0
	}
	defer f.Close()
	names, _ := f.Readdirnames(-1)
	n := 0
	for _, name := range names {
		if _, err := strconv.Atoi(name); err == nil {
			n++
		}
	}
	return n
}

func lastBattery() (level, mv, tempC int, ok bool) {
	out, err := exec.Command("dmesg").Output()
	if err != nil {
		return
	}
	m := reBattery.FindAllStringSubmatch(string(out), -1)
	if len(m) == 0 {
		return
	}
	last := m[len(m)-1]
	mv, _ = strconv.Atoi(last[1])
	level, _ = strconv.Atoi(last[2])
	tempC, _ = strconv.Atoi(last[3])
	ok = true
	return
}
