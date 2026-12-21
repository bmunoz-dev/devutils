// Package docker is the domain layer of the Docker helper: plain data types
// and the Service interface that the CLI commands and the TUI depend on.
// It knows nothing about terminals. Adapters that talk to a real engine (the
// Moby SDK, the docker CLI for compose) live in other files and packages and
// implement Service; tests use dockertest.Fake instead.
//
// The structs below are also the stable `--json` output contract, so every
// exported field carries an explicit snake_case json tag.
package docker

import (
	"fmt"
	"strings"
	"time"
)

// ContainerState is the lifecycle state reported by the engine.
type ContainerState string

// Known container states.
const (
	StateRunning    ContainerState = "running"
	StateExited     ContainerState = "exited"
	StatePaused     ContainerState = "paused"
	StateCreated    ContainerState = "created"
	StateRestarting ContainerState = "restarting"
	StateDead       ContainerState = "dead"
)

// Container is one row of `docker ps`.
type Container struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Image   string         `json:"image"`
	State   ContainerState `json:"state"`
	Status  string         `json:"status"`  // human text from the engine, e.g. "Up 3 minutes"
	Project string         `json:"project"` // compose project label, "" if standalone
	Service string         `json:"service"` // compose service label, "" if standalone
	Ports   []Port         `json:"ports"`
	Created time.Time      `json:"created"`
	// Labels are kept for lookups but are not part of the JSON contract.
	Labels   map[string]string `json:"-"`
	Platform string            `json:"platform"` // "linux" | "windows"
}

// Port is a published (or exposed) container port.
type Port struct {
	HostIP        string `json:"host_ip"`
	HostPort      uint16 `json:"host_port"`
	ContainerPort uint16 `json:"container_port"`
	Proto         string `json:"proto"`
}

// PortsText renders ports for people, the same in the CLI and the panel:
// published ports as "8080→80" (the protocol is added when it is not tcp:
// "53→53/udp") and exposed-only ones as "5432/tcp", joined by ", ". Engines
// report a mapping once per IP family, so duplicates are dropped. No ports
// give "": each caller decides what to show instead.
func PortsText(ports []Port) string {
	var parts []string
	seen := map[string]bool{}
	for _, p := range ports {
		s := fmt.Sprintf("%d/%s", p.ContainerPort, p.Proto)
		if p.HostPort != 0 {
			s = fmt.Sprintf("%d→%d", p.HostPort, p.ContainerPort)
			if p.Proto != "" && p.Proto != "tcp" {
				s += "/" + p.Proto
			}
		}
		if !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

// ContainerDetail is a Container plus what `docker inspect` adds.
type ContainerDetail struct {
	Container
	Env      []EnvVar `json:"env"`
	Mounts   []Mount  `json:"mounts"`
	Networks []string `json:"networks"`
	Command  string   `json:"command"`
}

// EnvVar is one environment variable. When Secret is true, renderers must
// show a mask ("••••") instead of Value.
type EnvVar struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

// Mount is a bind mount or volume attached to a container.
type Mount struct {
	Type        string `json:"type"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	ReadOnly    bool   `json:"read_only"`
}

// StatsSample is one resource-usage reading. The *Available flags tell
// "metric does not exist" (e.g. Windows containers) apart from a real zero;
// renderers show "n/d" when the flag is false.
type StatsSample struct {
	At            time.Time `json:"at"`
	CPUPercent    float64   `json:"cpu_percent"`
	CPUAvailable  bool      `json:"cpu_available"`
	MemUsage      uint64    `json:"mem_usage"`
	MemLimit      uint64    `json:"mem_limit"`
	MemAvailable  bool      `json:"mem_available"`
	NetRxBytes    uint64    `json:"net_rx_bytes"`
	NetTxBytes    uint64    `json:"net_tx_bytes"`
	BlkReadBytes  uint64    `json:"blk_read_bytes"`
	BlkWriteBytes uint64    `json:"blk_write_bytes"`
	BlkAvailable  bool      `json:"blk_available"`
}

// Image is a local image.
type Image struct {
	ID         string    `json:"id"`
	Tags       []string  `json:"tags"`
	Size       int64     `json:"size"`
	Created    time.Time `json:"created"`
	Containers int64     `json:"containers"` // number of containers using it
	Dangling   bool      `json:"dangling"`
}

// Volume is a local volume.
type Volume struct {
	Name      string `json:"name"`
	Anonymous bool   `json:"anonymous"` // random 64-hex name, created without an explicit name
	Size      int64  `json:"size"`
	InUse     bool   `json:"in_use"`
}

// LogOptions selects which log lines to read.
type LogOptions struct {
	Follow bool   `json:"follow"`
	Since  string `json:"since"`
	Tail   string `json:"tail"`
	Grep   string `json:"grep"`
}

// DiskUsage summarizes space that is not covered by the list calls.
type DiskUsage struct {
	BuildCacheSize int64 `json:"build_cache_size"`
}
