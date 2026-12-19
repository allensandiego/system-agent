package system

import (
	"math"
	"testing"
)

func TestParseNvidiaSMI(t *testing.T) {
	sample := "0, NVIDIA GeForce RTX 5060 Ti, 39.81, 12, 15173, 16311\n" +
		"1, NVIDIA GeForce RTX 3060, 48.16, [N/A], 0, 12288\n"

	gpus := parseNvidiaSMI(sample, "gb")
	if len(gpus) != 2 {
		t.Fatalf("expected 2 GPUs, got %d", len(gpus))
	}

	if gpus[0].Index != 0 || gpus[0].Name != "NVIDIA GeForce RTX 5060 Ti" {
		t.Fatalf("unexpected GPU 0 metadata: %+v", gpus[0])
	}
	if gpus[0].Temp != 39.81 || gpus[0].Utilization != 12 {
		t.Fatalf("unexpected GPU 0 metrics: %+v", gpus[0])
	}
	if math.Abs(gpus[0].MemoryTotal-(16311.0/1024.0)) > 1e-6 {
		t.Fatalf("expected GPU 0 MemoryTotal in GiB, got %v", gpus[0].MemoryTotal)
	}

	if gpus[1].Index != 1 || gpus[1].Utilization != 0 {
		t.Fatalf("expected [N/A] utilization to parse as 0, got %+v", gpus[1])
	}
}
