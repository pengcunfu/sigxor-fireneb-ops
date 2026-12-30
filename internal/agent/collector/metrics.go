package collector

import (
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"SigxorOperations/internal/agentproto"
)

// collectCPU returns overall CPU usage (%) and logical core count.
// cpu.Percent(0) uses delta semantics: the average between this and the
// previous call.
func collectCPU() (float64, int) {
	pct := float64(0)
	if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
		pct = p[0]
	}
	cores, err := cpu.Counts(true)
	if err != nil || cores <= 0 {
		cores = 1
	}
	return pct, cores
}

// collectMem returns memory/swap usage; usage is the memory percentage.
func collectMem() (total, used, avail, swapTotal, swapUsed uint64, usage float64) {
	if vm, err := mem.VirtualMemory(); err == nil {
		total, used, avail, usage = vm.Total, vm.Used, vm.Available, vm.UsedPercent
	}
	if sm, err := mem.SwapMemory(); err == nil {
		swapTotal, swapUsed = sm.Total, sm.Used
	}
	return
}

// collectLoad returns the 1/5/15 minute load averages; zero on non-Linux.
func collectLoad() (l1, l5, l15 float64) {
	if runtime.GOOS != "linux" {
		return 0, 0, 0
	}
	la, err := load.Avg()
	if err != nil {
		return 0, 0, 0
	}
	return la.Load1, la.Load5, la.Load15
}

// collectDiskUsage walks the mounted filesystems.
func collectDiskUsage() []agentproto.DiskUsage {
	parts, err := disk.Partitions(false)
	if err != nil {
		return nil
	}
	var out []agentproto.DiskUsage
	seen := make(map[string]bool, len(parts))
	for _, p := range parts {
		if seen[p.Mountpoint] {
			continue
		}
		seen[p.Mountpoint] = true
		u, err := disk.Usage(p.Mountpoint)
		if err != nil || u == nil {
			continue
		}
		out = append(out, agentproto.DiskUsage{
			Mount:   p.Mountpoint,
			Total:   int64(u.Total),
			Used:    int64(u.Used),
			UsedPct: u.UsedPercent,
		})
	}
	return out
}

// collectDiskIORates computes per-device read/write rates (counter delta / ΔT).
func (c *Collector) collectDiskIORates(now time.Time) []agentproto.DiskIORate {
	cur, err := disk.IOCounters()
	if err != nil {
		return nil
	}
	var out []agentproto.DiskIORate
	for dev, s := range cur {
		rate := agentproto.DiskIORate{Device: dev}
		if prev, ok := c.ioPrev[dev]; ok && !c.ioPrevT.IsZero() {
			dt := now.Sub(c.ioPrevT).Seconds()
			if dt > 0 && s.ReadBytes >= prev.ReadBytes && s.WriteBytes >= prev.WriteBytes {
				rate.ReadBps = float64(s.ReadBytes-prev.ReadBytes) / dt
				rate.WriteBps = float64(s.WriteBytes-prev.WriteBytes) / dt
			}
		}
		out = append(out, rate)
	}
	c.ioPrev = cur
	c.ioPrevT = now
	return out
}

// collectNetRates computes per-nic rates (counter delta / ΔT), excluding the
// loopback interface from the totals. Counter regressions (interface resets)
// are skipped for one interval.
func (c *Collector) collectNetRates(now time.Time) ([]agentproto.NetRate, uint64, uint64) {
	cur, err := net.IOCounters(true)
	if err != nil {
		return nil, 0, 0
	}
	var out []agentproto.NetRate
	var rxSum, txSum uint64
	for _, s := range cur {
		if s.Name == "lo" { // loopback is excluded from the totals
			continue
		}
		nr := agentproto.NetRate{Name: s.Name}
		if prev, ok := c.netPrev[s.Name]; ok && !c.netPrevT.IsZero() {
			dt := now.Sub(c.netPrevT).Seconds()
			if dt > 0 && s.BytesRecv >= prev.BytesRecv && s.BytesSent >= prev.BytesSent {
				nr.RxBps = float64(s.BytesRecv-prev.BytesRecv) / dt
				nr.TxBps = float64(s.BytesSent-prev.BytesSent) / dt
			}
		}
		out = append(out, nr)
		rxSum += uint64(nr.RxBps)
		txSum += uint64(nr.TxBps)
	}
	next := make(map[string]net.IOCountersStat, len(cur))
	for _, s := range cur {
		next[s.Name] = s
	}
	c.netPrev = next
	c.netPrevT = now
	return out, rxSum, txSum
}
