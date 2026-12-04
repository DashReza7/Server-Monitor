package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"
	"infmonitor/internal/model"
)

type Collector struct {
	previous time.Time
	network  map[string]psnet.IOCountersStat
	disks    map[string]disk.IOCountersStat
}

func rate(now, previous uint64, seconds float64) float64 {
	if seconds <= 0 || now < previous {
		return 0
	}
	return float64(now-previous) / seconds
}

func (c *Collector) Collect(ctx context.Context, checks []CheckConfig) model.Sample {
	now := time.Now()
	seconds := now.Sub(c.previous).Seconds()
	if c.previous.IsZero() {
		seconds = 0
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	s := model.Sample{ID: hex.EncodeToString(b), Time: now.Unix(), OS: runtime.GOOS, Arch: runtime.GOARCH, AgentVersion: "0.1.0", Cores: runtime.NumCPU(), Disks: []model.Disk{}, Interfaces: []model.Interface{}, Checks: []model.Check{}, Errors: []string{}}
	networkAvailable, diskAvailable := false, false
	s.NetworkAvailable = &networkAvailable
	s.DiskIOAvailable = &diskAvailable
	if h, e := host.InfoWithContext(ctx); e == nil {
		s.Hostname = h.Hostname
		s.Platform = h.Platform + " " + h.PlatformVersion
		s.Uptime = h.Uptime
	} else {
		s.Errors = append(s.Errors, "Host information unavailable")
	}
	if p, e := cpu.PercentWithContext(ctx, 0, false); e == nil && len(p) > 0 && seconds > 0 {
		s.CPU = &p[0]
	} else if e != nil {
		s.Errors = append(s.Errors, "CPU usage unavailable")
	}
	if p, e := cpu.PercentWithContext(ctx, 0, true); e == nil && seconds > 0 {
		s.PerCore = p
	}
	if runtime.GOOS == "linux" {
		if v, e := load.AvgWithContext(ctx); e == nil {
			s.Load1 = &v.Load1
		}
	}
	if m, e := mem.VirtualMemoryWithContext(ctx); e == nil {
		s.MemoryTotal = m.Total
		s.MemoryAvailable = m.Available
		s.MemoryUsed = m.Total - m.Available
	} else {
		s.Errors = append(s.Errors, "Memory usage unavailable")
	}
	if m, e := mem.SwapMemoryWithContext(ctx); e == nil {
		s.SwapTotal = m.Total
		s.SwapUsed = m.Used
	}
	if parts, e := disk.PartitionsWithContext(ctx, false); e == nil {
		seen := map[string]bool{}
		for _, p := range parts {
			if seen[p.Mountpoint] || len(s.Disks) >= 128 {
				continue
			}
			seen[p.Mountpoint] = true
			if d, e := disk.UsageWithContext(ctx, p.Mountpoint); e == nil && d.Total > 0 {
				v := model.Disk{Mount: p.Mountpoint, Filesystem: p.Fstype, Total: d.Total, Used: d.Used, Free: d.Free}
				if runtime.GOOS == "linux" && d.InodesTotal > 0 {
					v.InodesPercent = &d.InodesUsedPercent
				}
				s.Disks = append(s.Disks, v)
			} else if e != nil {
				s.Errors = append(s.Errors, "Disk usage unavailable: "+p.Mountpoint)
			}
		}
	} else {
		s.Errors = append(s.Errors, "Disk inventory unavailable")
	}
	if counters, e := psnet.IOCountersWithContext(ctx, true); e == nil {
		networkAvailable = seconds > 0 && len(c.network) > 0 && len(counters) > 0
		next := map[string]psnet.IOCountersStat{}
		for _, n := range counters {
			next[n.Name] = n
			v := model.Interface{Name: n.Name, Received: n.BytesRecv, Sent: n.BytesSent, Errors: n.Errin + n.Errout, Drops: n.Dropin + n.Dropout}
			if old, ok := c.network[n.Name]; ok {
				v.ReceiveRate = rate(n.BytesRecv, old.BytesRecv, seconds)
				v.SendRate = rate(n.BytesSent, old.BytesSent, seconds)
			}
			s.NetworkIn += v.ReceiveRate
			s.NetworkOut += v.SendRate
			if len(s.Interfaces) < 128 {
				s.Interfaces = append(s.Interfaces, v)
			}
		}
		c.network = next
	} else {
		s.Errors = append(s.Errors, "Network counters unavailable")
	}
	if counters, e := disk.IOCountersWithContext(ctx); e == nil {
		diskAvailable = seconds > 0 && len(c.disks) > 0 && len(counters) > 0
		for name, d := range counters {
			if old, ok := c.disks[name]; ok {
				s.DiskRead += rate(d.ReadBytes, old.ReadBytes, seconds)
				s.DiskWrite += rate(d.WriteBytes, old.WriteBytes, seconds)
			}
		}
		c.disks = counters
	} else {
		s.Errors = append(s.Errors, "Disk I/O counters unavailable")
	}
	c.previous = now
	s.Checks = runChecks(ctx, checks)
	return s
}
