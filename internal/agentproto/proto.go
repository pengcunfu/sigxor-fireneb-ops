// Package agentproto defines the wire format between the monitoring agent and
// the platform. Reports travel over a WebSocket at /api/v1/agent/ws; the same
// structs are shared by the agent (cmd/agent) and the server so the protocol
// can never drift between the two binaries.
package agentproto

// WebSocket message types. Control frames (ping/pong) are handled by the
// WebSocket layer; these are JSON application messages.
const (
	WSHello    = "hello"
	WSHelloAck = "hello_ack"
	WSReport   = "report"
	WSAck      = "ack"
	WSConfig   = "config"
	WSError    = "error"
)

// WSMessage is one WebSocket frame. Type selects the populated field:
// hello → Hello, report → Report, ack/hello_ack → Ack, config → Config,
// error → Error. ID correlates a report with its ack.
type WSMessage struct {
	Type   string  `json:"type"`
	ID     string  `json:"id,omitempty"`
	Hello  *Hello  `json:"hello,omitempty"`
	Report *Report `json:"report,omitempty"`
	Ack    *Ack    `json:"ack,omitempty"`
	Config *Config `json:"config,omitempty"`
	Error  string  `json:"error,omitempty"`
}

// Hello is sent once after the socket opens, before the first report.
type Hello struct {
	MachineID    string `json:"machineId"`
	Hostname     string `json:"hostname,omitempty"`
	OS           string `json:"os,omitempty"`
	OSVersion    string `json:"osVersion,omitempty"`
	Arch         string `json:"arch,omitempty"`
	AgentVersion string `json:"agentVersion,omitempty"`
}

// Ack confirms a hello or report. Transition is non-empty when the host
// changed state (online/offline).
type Ack struct {
	OK         bool   `json:"ok"`
	HostID     uint   `json:"hostId,omitempty"`
	Status     string `json:"status,omitempty"`
	Transition string `json:"transition,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Config lets the platform push collection overrides. Zero fields mean
// "keep the agent's local value".
type Config struct {
	IntervalSec        int   `json:"intervalSec,omitempty"`
	ProcessIntervalSec int   `json:"processIntervalSec,omitempty"`
	ServiceIntervalSec int   `json:"serviceIntervalSec,omitempty"`
	ProcessTopN        int   `json:"processTopN,omitempty"`
	ServerTime         int64 `json:"serverTime,omitempty"`
}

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
	Name  string  `json:"name"`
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
