package collector

import (
	"sort"
	"sync"

	"github.com/shirou/gopsutil/v4/process"

	"SigxorOperations/internal/agentproto"
)

// procStat is one process sample.
type procStat struct {
	pid   int32
	name  string
	user  string
	cpu   float64
	mem   float64
	rss   uint64
	state string
	cmd   string
}

// sampleTopProcesses collects all processes with a small worker pool and
// returns the top N by CPU usage.
func sampleTopProcesses(topN int) []agentproto.ProcessSample {
	pids, err := process.Pids()
	if err != nil || len(pids) == 0 {
		return nil
	}

	const workers = 8
	pidCh := make(chan int32, len(pids))
	resCh := make(chan *procStat, len(pids))
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pid := range pidCh {
				resCh <- readProcess(pid)
			}
		}()
	}
	for _, p := range pids {
		pidCh <- p
	}
	close(pidCh)
	wg.Wait()
	close(resCh)

	var stats []procStat
	for s := range resCh {
		if s != nil {
			stats = append(stats, *s)
		}
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].cpu > stats[j].cpu })
	if len(stats) > topN {
		stats = stats[:topN]
	}

	out := make([]agentproto.ProcessSample, 0, len(stats))
	for _, s := range stats {
		out = append(out, agentproto.ProcessSample{
			PID:        s.pid,
			Name:       s.name,
			User:       s.user,
			CPUPercent: s.cpu,
			MemPercent: s.mem,
			MemRSS:     int64(s.rss),
			State:      s.state,
			Cmdline:    truncate(s.cmd, 256),
		})
	}
	return out
}

// readProcess reads one process; nil when it has no usable info (gone or
// permission denied).
func readProcess(pid int32) *procStat {
	p, err := process.NewProcess(pid)
	if err != nil {
		return nil
	}
	st := &procStat{pid: pid}
	if v, err := p.Name(); err == nil {
		st.name = v
	}
	if v, err := p.Username(); err == nil {
		st.user = v
	}
	if v, err := p.CPUPercent(); err == nil {
		st.cpu = v
	}
	if v, err := p.MemoryPercent(); err == nil {
		st.mem = float64(v)
	}
	if mi, err := p.MemoryInfo(); err == nil && mi != nil {
		st.rss = mi.RSS
	}
	if v, err := p.Status(); err == nil && len(v) > 0 {
		st.state = v[0]
	}
	if v, err := p.Cmdline(); err == nil {
		st.cmd = v
	}
	if st.name == "" && st.cmd == "" && st.user == "" {
		return nil
	}
	return st
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
