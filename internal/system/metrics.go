package system

import (
	"context"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/sensors"
)

const bytesPerGiB = 1024.0 * 1024.0 * 1024.0

// System matches the JSON response shape of the original Java SystemAgentApplication.
type System struct {
	Processor Processor `json:"processor"`
	Memory    Memory    `json:"memory"`
	GPUs      []GPU     `json:"gpus,omitempty"`
}

// GPU holds graphics card metadata, temperature, utilization, and memory usage.
type GPU struct {
	Index           int     `json:"index"`
	Name            string  `json:"name"`
	Temp            float64 `json:"temp"`
	Utilization     float64 `json:"utilization"`
	MemoryUsed      float64 `json:"memoryUsed"`
	MemoryAvailable float64 `json:"memoryAvailable"`
	MemoryTotal     float64 `json:"memoryTotal"`
}

// Processor holds CPU metadata, load percentage, and temperature.
type Processor struct {
	Name    string  `json:"name"`
	Family  string  `json:"family"`
	Model   string  `json:"model"`
	Vendor  string  `json:"vendor"`
	CpuLoad float64 `json:"cpuLoad"`
	Temp    float64 `json:"temp"`
}

// Memory holds available, total, and used memory.
type Memory struct {
	Available float64 `json:"available"`
	Total     float64 `json:"total"`
	Used      float64 `json:"used"`
}

// Collector gathers host system metrics.
type Collector interface {
	Collect(ctx context.Context, memoryUnit string) (System, error)
}

// GopsutilCollector implements Collector using gopsutil.
type GopsutilCollector struct{}

// Collect gathers CPU and memory metrics. When memoryUnit is "gb" (case-insensitive),
// memory values are returned in GiB; otherwise in bytes.
func (GopsutilCollector) Collect(ctx context.Context, memoryUnit string) (System, error) {
	var proc Processor

	if infos, err := cpu.InfoWithContext(ctx); err == nil && len(infos) > 0 {
		info := infos[0]
		proc.Name = strings.TrimSpace(info.ModelName)
		proc.Family = info.Family
		proc.Model = info.Model
		proc.Vendor = info.VendorID
	}

	if pcts, err := cpu.PercentWithContext(ctx, 360*time.Millisecond, false); err == nil && len(pcts) > 0 {
		proc.CpuLoad = pcts[0]
	}

	if temps, err := sensors.TemperaturesWithContext(ctx); err == nil {
		for _, t := range temps {
			if t.Temperature > 0 {
				proc.Temp = t.Temperature
				break
			}
		}
	}

	vm, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return System{}, err
	}

	avail := float64(vm.Available)
	total := float64(vm.Total)
	used := total - avail

	if strings.EqualFold(strings.TrimSpace(memoryUnit), "gb") {
		avail /= bytesPerGiB
		total /= bytesPerGiB
		used = total - avail
	}

	return System{
		Processor: proc,
		Memory: Memory{
			Available: avail,
			Total:     total,
			Used:      used,
		},
		GPUs: collectGPUs(ctx, memoryUnit),
	}, nil
}
