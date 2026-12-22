package system

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	nvidiaSMITimeout = 2 * time.Second
	bytesPerMiB      = 1024.0 * 1024.0
	mibPerGiB        = 1024.0
)

func collectGPUs(ctx context.Context, memoryUnit string) []GPU {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nil
	}

	queryCtx, cancel := context.WithTimeout(ctx, nvidiaSMITimeout)
	defer cancel()

	cmd := exec.CommandContext(
		queryCtx,
		path,
		"--query-gpu=index,name,temperature.gpu,utilization.gpu,memory.used,memory.total",
		"--format=csv,noheader,nounits",
	)
	hideCommandWindow(cmd)

	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	return parseNvidiaSMI(string(out), memoryUnit)
}

func parseNvidiaSMI(output, memoryUnit string) []GPU {
	useGiB := strings.EqualFold(strings.TrimSpace(memoryUnit), "gb")
	lines := strings.Split(strings.TrimSpace(output), "\n")
	gpus := make([]GPU, 0, len(lines))

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 6 {
			continue
		}

		idx, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(parts[1])
		temp := parseFloatOrZero(parts[2])
		util := parseFloatOrZero(parts[3])
		memUsedMiB := parseFloatOrZero(parts[4])
		memTotalMiB := parseFloatOrZero(parts[5])

		memUsed := memUsedMiB * bytesPerMiB
		memTotal := memTotalMiB * bytesPerMiB
		if useGiB {
			memUsed = memUsedMiB / mibPerGiB
			memTotal = memTotalMiB / mibPerGiB
		}

		gpus = append(gpus, GPU{
			Index:           idx,
			Name:            name,
			Temp:            temp,
			Utilization:     util,
			MemoryUsed:      memUsed,
			MemoryAvailable: max(memTotal-memUsed, 0),
			MemoryTotal:     memTotal,
		})
	}

	return gpus
}

func parseFloatOrZero(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}
