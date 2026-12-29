package metrics

import (
	"strconv"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
)

// buildGpuMetricLabels creates Prometheus labels for a GPU metric
func buildGpuMetricLabels(nodeName string, gpuIdx int, gpu *topology.GpuDetails, nodeTopology *topology.NodeTopology) prometheus.Labels {
	return prometheus.Labels{
		"gpu":       strconv.Itoa(gpuIdx),
		"UUID":      gpu.ID,
		"device":    "nvidia" + strconv.Itoa(gpuIdx),
		"modelName": nodeTopology.GpuProduct,
		"Hostname":  generateFakeHostname(nodeName),
		"namespace": gpu.Status.AllocatedBy.Namespace,
		"pod":       gpu.Status.AllocatedBy.Pod,
		"container": gpu.Status.AllocatedBy.Container,
		// Empty for a whole GPU; set per MIG device, as dcgm-exporter does.
		"GPU_I_PROFILE": "",
		"GPU_I_ID":      "",
	}
}

// buildMigMetricLabels creates Prometheus labels for one MIG device of a GPU.
// GPU_I_PROFILE / GPU_I_ID follow dcgm-exporter's naming for MIG instances.
func buildMigMetricLabels(nodeName string, gpuIdx, migIdx int, gpu *topology.GpuDetails, nodeTopology *topology.NodeTopology) prometheus.Labels {
	device := gpu.MigDevices[migIdx]
	labels := buildGpuMetricLabels(nodeName, gpuIdx, gpu, nodeTopology)
	labels["namespace"] = device.Status.AllocatedBy.Namespace
	labels["pod"] = device.Status.AllocatedBy.Pod
	labels["container"] = device.Status.AllocatedBy.Container
	labels["GPU_I_PROFILE"] = device.Profile
	labels["GPU_I_ID"] = strconv.Itoa(migIdx)
	return labels
}

// forEachMetricTarget calls fn once per metric series of a GPU: once for a
// whole GPU, or once per MIG device when the GPU is partitioned.
func forEachMetricTarget(nodeName string, gpuIdx int, gpu *topology.GpuDetails, nodeTopology *topology.NodeTopology,
	fn func(labels prometheus.Labels, usage *topology.PodGpuUsageStatusMap, memory int)) {
	if len(gpu.MigDevices) == 0 {
		fn(buildGpuMetricLabels(nodeName, gpuIdx, gpu, nodeTopology), &gpu.Status.PodGpuUsageStatus, nodeTopology.GpuMemory)
		return
	}
	for migIdx := range gpu.MigDevices {
		device := &gpu.MigDevices[migIdx]
		fn(buildMigMetricLabels(nodeName, gpuIdx, migIdx, gpu, nodeTopology), &device.Status.PodGpuUsageStatus, device.Memory)
	}
}
