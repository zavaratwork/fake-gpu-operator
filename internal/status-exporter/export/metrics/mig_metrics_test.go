package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	"k8s.io/apimachinery/pkg/types"
)

// A MIG device reports the engine-active ratio and no GPU_UTIL; a whole GPU
// reports GPU_UTIL and no engine-active ratio.
func TestSetUsageMetricsMigVsWholeGpu(t *testing.T) {
	gpuUtilization.Reset()
	gpuMigEngineActive.Reset()
	gpuFbUsed.Reset()
	gpuFbFree.Reset()

	usage := topology.PodGpuUsageStatusMap{
		types.UID("pod-1"): {Utilization: topology.Range{Min: 40, Max: 40}, FbUsed: 1024},
	}
	node := &topology.NodeTopology{
		GpuProduct: "NVIDIA-H200-NVL",
		GpuMemory:  143771,
		Gpus: []topology.GpuDetails{
			{ID: "GPU-whole", Status: topology.GpuStatus{PodGpuUsageStatus: usage}},
			{ID: "GPU-mig", MigDevices: []topology.MigDeviceDetails{
				{ID: "MIG-a", Profile: "3g.71gb", Memory: 71 * 1024, Status: topology.GpuStatus{PodGpuUsageStatus: usage}},
				{ID: "MIG-b", Profile: "1g.18gb", Memory: 18 * 1024},
			}},
		},
	}

	var migLabels, wholeLabels prometheus.Labels
	for gpuIdx := range node.Gpus {
		forEachMetricTarget("node-1", gpuIdx, &node.Gpus[gpuIdx], node,
			func(labels prometheus.Labels, u *topology.PodGpuUsageStatusMap, memory int) {
				setUsageMetrics(labels, u, memory)
				if labels["GPU_I_PROFILE"] == "3g.71gb" {
					migLabels = labels
				}
				if labels["UUID"] == "GPU-whole" {
					wholeLabels = labels
				}
			})
	}

	if got := seriesCount(gpuUtilization); got != 1 {
		t.Errorf("GPU_UTIL series = %d, want 1 (whole GPU only)", got)
	}
	if got := seriesCount(gpuMigEngineActive); got != 2 {
		t.Errorf("ENGINE_ACTIVE series = %d, want 2 (one per MIG device)", got)
	}
	if got := seriesCount(gpuFbUsed); got != 3 {
		t.Errorf("FB_USED series = %d, want 3", got)
	}
	if got := gaugeValue(gpuMigEngineActive.With(migLabels)); got != 0.4 {
		t.Errorf("ENGINE_ACTIVE = %v, want 0.4 (ratio of 40%%)", got)
	}
	if got := gaugeValue(gpuUtilization.With(wholeLabels)); got != 40 {
		t.Errorf("GPU_UTIL = %v, want 40", got)
	}

	deleteUsageMetrics(migLabels)
	if got := seriesCount(gpuMigEngineActive); got != 1 {
		t.Errorf("ENGINE_ACTIVE series after delete = %d, want 1", got)
	}
}

func seriesCount(c prometheus.Collector) int {
	ch := make(chan prometheus.Metric, 64)
	c.Collect(ch)
	close(ch)
	n := 0
	for range ch {
		n++
	}
	return n
}

func gaugeValue(g prometheus.Gauge) float64 {
	m := &dto.Metric{}
	if err := g.Write(m); err != nil {
		return -1
	}
	return m.GetGauge().GetValue()
}
