package pod

import (
	"log"

	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	"github.com/run-ai/fake-gpu-operator/internal/status-updater/util"
	v1 "k8s.io/api/core/v1"
)

// MIG pods request nvidia.com/mig-<profile> (mixed strategy). The kubelet and
// the NVIDIA device plugin pick the actual MIG device; the status updater
// keeps its own book in the node topology so that the features built on it
// (simulated utilization, DCGM-style metrics, topology server) cover MIG
// devices the same way they cover whole GPUs. The book assigns the first free
// MIG device of the requested profile, which may differ from the device the
// device plugin handed out; counts per profile always match.

func (p *PodHandler) handleMigGpuPodAddition(pod *v1.Pod, nodeTopology *topology.NodeTopology) {
	if !util.IsMigGpuPod(pod) {
		return
	}
	if isMigAlreadyAllocated(pod, nodeTopology) {
		p.handleMigGpuPodUpdate(pod, nodeTopology)
		return
	}

	containerName := pod.Spec.Containers[0].Name
	for profile, remaining := range util.MigRequests(pod) {
		for gpuIdx := range nodeTopology.Gpus {
			devices := nodeTopology.Gpus[gpuIdx].MigDevices
			for devIdx := range devices {
				device := &devices[devIdx]
				if remaining <= 0 {
					break
				}
				if device.Profile != profile || device.Status.AllocatedBy.Pod != "" {
					continue
				}
				log.Printf("MIG device %s (%s) is free, allocating to pod %s...\n", device.ID, profile, pod.Name)
				device.Status.AllocatedBy.Namespace = pod.Namespace
				device.Status.AllocatedBy.Pod = pod.Name
				device.Status.AllocatedBy.Container = containerName
				device.Status.PodGpuUsageStatus = topology.PodGpuUsageStatusMap{
					pod.UID: calculateUsage(p.dynamicClient, pod, device.Memory),
				}
				remaining--
			}
		}
		if remaining > 0 {
			log.Printf("Pod %s requests %d more MIG device(s) of profile %s than the topology has free\n",
				pod.Name, remaining, profile)
		}
	}
}

func (p *PodHandler) handleMigGpuPodUpdate(pod *v1.Pod, nodeTopology *topology.NodeTopology) {
	if !util.IsMigGpuPod(pod) {
		return
	}
	forEachMigDeviceOfPod(pod, nodeTopology, func(device *topology.MigDeviceDetails) {
		device.Status.PodGpuUsageStatus = topology.PodGpuUsageStatusMap{
			pod.UID: calculateUsage(p.dynamicClient, pod, device.Memory),
		}
	})
}

func (p *PodHandler) handleMigGpuPodDeletion(pod *v1.Pod, nodeTopology *topology.NodeTopology) {
	if !util.IsMigGpuPod(pod) {
		return
	}
	forEachMigDeviceOfPod(pod, nodeTopology, func(device *topology.MigDeviceDetails) {
		device.Status = topology.GpuStatus{}
	})
}

func isMigAlreadyAllocated(pod *v1.Pod, nodeTopology *topology.NodeTopology) bool {
	found := false
	forEachMigDeviceOfPod(pod, nodeTopology, func(*topology.MigDeviceDetails) { found = true })
	return found
}

func forEachMigDeviceOfPod(pod *v1.Pod, nodeTopology *topology.NodeTopology, fn func(*topology.MigDeviceDetails)) {
	containerName := pod.Spec.Containers[0].Name
	for gpuIdx := range nodeTopology.Gpus {
		devices := nodeTopology.Gpus[gpuIdx].MigDevices
		for devIdx := range devices {
			allocatedBy := devices[devIdx].Status.AllocatedBy
			if allocatedBy.Namespace == pod.Namespace && allocatedBy.Pod == pod.Name && allocatedBy.Container == containerName {
				fn(&devices[devIdx])
			}
		}
	}
}
