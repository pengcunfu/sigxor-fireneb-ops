// Package agentproto defines the payload the monitoring agent POSTs to
// /api/v1/agent/report. The package is shared by the agent (cmd/agent) and the
// server so the wire format can never drift between the two binaries.
package agentproto

// Report is the full payload of one agent report: host identity plus one
// snapshot and the latest process/service samples.
type Report struct {
	MachineID    string          `json:"machineId"`
	Hostname     string          `json:"hostname"`
	OS           string          `json:"os"`
	OSVersion    string          `json:"osVersion"`
	Arch         string          `json:"arch"`
	AgentVersion string          `json:"agentVersion"`
	PublicIP     string          `json:"publicIp,omitempty"`
	Snapshot     Snapshot        `json:"snapshot"`
	Processes    []ProcessSample `json:"processes,omitempty"`
	Services     []ServiceState  `json:"services,omitempty"`
}

// Snapshot is one point-in-time set of system metrics. Ts is the agent's epoch
// millisecond and is informational only; the server stamps its own UTC time.
type Snapshot struct {
	Ts          int64        `json:"ts"`
	CPUUsage    float64      `json:"cpuUsage"`
	CPUCores    int          `json:"cpuCores"`
	Load1       float64      `json:"load1"`
	Load5       float64      `json:"load5"`
	Load15      float64      `json:"load15"`
	MemTotal    int64        `json:"memTotal"`
	MemUsed     int64        `json:"memUsed"`
	MemAvail    int64        `json:"memAvail"`
	MemUsagePct float64      `json:"memUsagePct"`
	SwapTotal   int64        `json:"swapTotal"`
	SwapUsed    int64        `json:"swapUsed"`
	Disks       []DiskUsage  `json:"disks,omitempty"`
	DiskIO      []DiskIORate `json:"diskIO,omitempty"`
	Nics        []NetRate    `json:"nics,omitempty"`
	NetRxBps    int64        `json:"netRxBps"`
	NetTxBps    int64        `json:"netTxBps"`
	UptimeSec   int64        `json:"uptimeSec"`
}

// DiskUsage is one mounted filesystem.
type DiskUsage struct {
	Mount   string  `json:"mount"`
	Total   int64   `json:"total"`
	Used    int64   `json:"used"`
	UsedPct float64 `json:"usedPct"`
}

// DiskIORate is a per-device rate since the previous sample.
type DiskIORate struct {
	Device    string  `json:"device"`
	ReadBps   float64 `json:"readBps"`
	WriteBps  float64 `json:"writeBps"`
	ReadIops  float64 `json:"readIops"`
	WriteIops float64 `json:"writeIops"`
}

// NetRate is a per-nic rate since the previous sample.
type NetRate struct {
	Name string  `json:"name"`
	RxBps float64 `json:"rxBps"`
	TxBps float64 `json:"txBps"`
}

// ProcessSample is one row of the top-N process table.
type ProcessSample struct {
	PID        int32   `json:"pid"`
	Name       string  `json:"name"`
	User       string  `json:"user"`
	CPUPercent float64 `json:"cpuPercent"`
	MemPercent float64 `json:"memPercent"`
	MemRSS     int64   `json:"memRss"`
	State      string  `json:"state"`
	Cmdline    string  `json:"cmdline"`
}

// ServiceState is one OS service (systemd unit on Linux, SCM service on
// Windows), normalised across platforms.
type ServiceState struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ActiveState string `json:"activeState"`
	IsActive    bool   `json:"isActive"`
	Enabled     bool   `json:"enabled"`
	MainPID     int32  `json:"mainPid"`
	ExitCode    int32  `json:"exitCode"`
}
