// Package collector collects local system metrics for the monitoring agent.
// It is adapted from the archived monitor project: the store/alert/hub hooks
// are replaced by a single Reporter that POSTs each combined report to the
// server, keeping the agent thin.
package collector

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/net"

	"SigxorOperations/internal/agentproto"
)

// Reporter sends one report to the server.
type Reporter interface {
	Report(rep *agentproto.Report) error
}

// Config holds the collection knobs (from agent.yaml) plus the host identity
// filled in by the caller.
type Config struct {
	IntervalSec        int // main metrics interval
	ProcessIntervalSec int
	ServiceIntervalSec int
	ProcessTopN        int
	MachineID          string
	AgentVersion       string
}

type Collector struct {
	rep Reporter
	cfg Config
	log *slog.Logger

	netPrev   map[string]net.IOCountersStat
	netPrevT  time.Time
	ioPrev    map[string]disk.IOCountersStat
	ioPrevT   time.Time
	firstMain bool

	lastProcs []agentproto.ProcessSample
	lastSvcs  []agentproto.ServiceState
	lastProcT time.Time
	lastSvcT  time.Time
}

func New(rep Reporter, cfg Config, log *slog.Logger) *Collector {
	if cfg.IntervalSec <= 0 {
		cfg.IntervalSec = 30
	}
	if cfg.ProcessIntervalSec <= 0 {
		cfg.ProcessIntervalSec = 60
	}
	if cfg.ServiceIntervalSec <= 0 {
		cfg.ServiceIntervalSec = 60
	}
	if cfg.ProcessTopN <= 0 {
		cfg.ProcessTopN = 10
	}
	return &Collector{
		rep:       rep,
		cfg:       cfg,
		log:       log,
		firstMain: true,
		netPrev:   map[string]net.IOCountersStat{},
		ioPrev:    map[string]disk.IOCountersStat{},
	}
}

// Run drives the single collection loop. One tick = one full report; process
// and service samples refresh on their own (slower) cadence. A panic in any
// collection step is logged and skipped so the loop survives.
func (c *Collector) Run(ctx context.Context) {
	c.log.Info("agent collector started",
		"interval", c.cfg.IntervalSec, "processInterval", c.cfg.ProcessIntervalSec,
		"serviceInterval", c.cfg.ServiceIntervalSec, "topN", c.cfg.ProcessTopN)

	c.tick(true) // first pass only builds the counter baselines
	ticker := time.NewTicker(time.Duration(c.cfg.IntervalSec) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.tick(false)
		}
	}
}

func (c *Collector) tick(baseline bool) {
	defer func() {
		if r := recover(); r != nil {
			c.log.Error("collector tick panic recovered", "err", r)
		}
	}()
	now := time.Now()
	snap := c.collectSnapshot(now)
	if baseline {
		c.log.Info("baseline collected (cpu/disk/net counters ready)")
		return
	}

	if now.Sub(c.lastProcT) >= time.Duration(c.cfg.ProcessIntervalSec)*time.Second {
		c.lastProcs = sampleTopProcesses(c.cfg.ProcessTopN)
		c.lastProcT = now
	}
	if now.Sub(c.lastSvcT) >= time.Duration(c.cfg.ServiceIntervalSec)*time.Second {
		c.lastSvcs = collectServices(c.log)
		c.lastSvcT = now
	}

	hostname, uptime := collectHost()
	snap.UptimeSec = uptime
	rep := &agentproto.Report{
		MachineID:    c.cfg.MachineID,
		Hostname:     hostname,
		OS:           runtime.GOOS,
		OSVersion:    osVersion(),
		Arch:         runtime.GOARCH,
		AgentVersion: c.cfg.AgentVersion,
		Snapshot:     snap,
		Processes:    c.lastProcs,
		Services:     c.lastSvcs,
	}
	if err := c.rep.Report(rep); err != nil {
		c.log.Error("report failed (will retry next tick)", "err", err)
	}
}

// collectSnapshot gathers the main metrics in one pass.
func (c *Collector) collectSnapshot(now time.Time) agentproto.Snapshot {
	cpuUsage, cores := collectCPU()
	memTotal, memUsed, memAvail, swapTotal, swapUsed, memUsage := collectMem()
	load1, load5, load15 := collectLoad()
	disks := collectDiskUsage()
	ioRates := c.collectDiskIORates(now)
	nics, rxSum, txSum := c.collectNetRates(now)

	return agentproto.Snapshot{
		Ts:          now.UnixMilli(),
		CPUUsage:    cpuUsage,
		CPUCores:    cores,
		Load1:       load1,
		Load5:       load5,
		Load15:      load15,
		MemTotal:    int64(memTotal),
		MemUsed:     int64(memUsed),
		MemAvail:    int64(memAvail),
		MemUsagePct: memUsage,
		SwapTotal:   int64(swapTotal),
		SwapUsed:    int64(swapUsed),
		Disks:       disks,
		DiskIO:      ioRates,
		Nics:        nics,
		NetRxBps:    int64(rxSum),
		NetTxBps:    int64(txSum),
	}
}

// collectHost returns hostname and uptime; host.Info() is slow on some
// platforms so it is only called once per report.
func collectHost() (string, int64) {
	hi, err := host.Info()
	if err != nil {
		if n, nerr := os.Hostname(); nerr == nil {
			return n, 0
		}
		return "", 0
	}
	return hi.Hostname, int64(hi.Uptime)
}

// osVersion returns a human-readable OS version string.
func osVersion() string {
	hi, err := host.Info()
	if err != nil {
		return ""
	}
	v := hi.Platform + " " + hi.PlatformVersion
	if v == " " {
		v = hi.KernelVersion
	}
	return v
}
