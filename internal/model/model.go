package model

type Disk struct {
	Mount         string   `json:"mount"`
	Filesystem    string   `json:"filesystem"`
	Total         uint64   `json:"total"`
	Used          uint64   `json:"used"`
	Free          uint64   `json:"free"`
	InodesPercent *float64 `json:"inodesPercent,omitempty"`
}

type Interface struct {
	Name        string  `json:"name"`
	Received    uint64  `json:"received"`
	Sent        uint64  `json:"sent"`
	ReceiveRate float64 `json:"receiveRate"`
	SendRate    float64 `json:"sendRate"`
	Errors      uint64  `json:"errors"`
	Drops       uint64  `json:"drops"`
}

type Check struct {
	Name      string             `json:"name"`
	Kind      string             `json:"kind"`
	Target    string             `json:"target,omitempty"`
	Status    string             `json:"status"`
	Message   string             `json:"message,omitempty"`
	LatencyMS float64            `json:"latencyMs"`
	Metrics   map[string]float64 `json:"metrics,omitempty"`
}

type Sample struct {
	ID               string      `json:"id"`
	Time             int64       `json:"time"`
	Hostname         string      `json:"hostname"`
	OS               string      `json:"os"`
	Platform         string      `json:"platform"`
	Arch             string      `json:"arch"`
	AgentVersion     string      `json:"agentVersion"`
	Uptime           uint64      `json:"uptime"`
	Cores            int         `json:"cores"`
	CPU              *float64    `json:"cpu"`
	PerCore          []float64   `json:"perCore"`
	Load1            *float64    `json:"load1,omitempty"`
	MemoryTotal      uint64      `json:"memoryTotal"`
	MemoryUsed       uint64      `json:"memoryUsed"`
	MemoryAvailable  uint64      `json:"memoryAvailable"`
	SwapTotal        uint64      `json:"swapTotal"`
	SwapUsed         uint64      `json:"swapUsed"`
	NetworkIn        float64     `json:"networkIn"`
	NetworkOut       float64     `json:"networkOut"`
	DiskRead         float64     `json:"diskRead"`
	DiskWrite        float64     `json:"diskWrite"`
	NetworkAvailable *bool       `json:"networkAvailable,omitempty"`
	DiskIOAvailable  *bool       `json:"diskIOAvailable,omitempty"`
	Disks            []Disk      `json:"disks"`
	Interfaces       []Interface `json:"interfaces"`
	Checks           []Check     `json:"checks"`
	Errors           []string    `json:"errors"`
}

type Server struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Tags     string  `json:"tags"`
	Created  int64   `json:"created"`
	LastSeen int64   `json:"lastSeen"`
	Status   string  `json:"status"`
	Revoked  bool    `json:"revoked"`
	Latest   *Sample `json:"latest"`
}

type User struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	Role        string `json:"role"`
	TOTPEnabled bool   `json:"totpEnabled"`
}

type Point struct {
	Time          int64    `json:"time"`
	BucketSeconds int64    `json:"bucketSeconds"`
	CPU           *float64 `json:"cpu"`
	CPUMin        *float64 `json:"cpuMin"`
	CPUMax        *float64 `json:"cpuMax"`
	Memory        *float64 `json:"memory"`
	NetworkIn     *float64 `json:"networkIn"`
	NetworkOut    *float64 `json:"networkOut"`
	DiskRead      *float64 `json:"diskRead"`
	DiskWrite     *float64 `json:"diskWrite"`
	Count         int      `json:"count"`
}
