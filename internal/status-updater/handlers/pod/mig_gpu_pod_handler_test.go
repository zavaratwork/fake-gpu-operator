package pod

import (
	"testing"

	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func migTopology() *topology.NodeTopology {
	return &topology.NodeTopology{GpuMemory: 143771, Gpus: []topology.GpuDetails{{
		ID: "GPU-0",
		MigDevices: []topology.MigDeviceDetails{
			{ID: "MIG-a", Profile: "3g.71gb", Memory: 72704},
			{ID: "MIG-b", Profile: "1g.18gb", Memory: 18432},
			{ID: "MIG-c", Profile: "1g.18gb", Memory: 18432},
		},
	}}}
}

func migPod(name, profile, utilization string) *v1.Pod {
	return &v1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "ns", UID: types.UID("uid-" + name),
			Annotations: map[string]string{"run.ai/simulated-gpu-utilization": utilization},
		},
		Spec: v1.PodSpec{Containers: []v1.Container{{Name: "main", Resources: v1.ResourceRequirements{
			Limits: v1.ResourceList{v1.ResourceName("nvidia.com/mig-" + profile): resource.MustParse("1")},
		}}}},
		Status: v1.PodStatus{Phase: v1.PodRunning},
	}
}

func TestMigGpuPodLifecycle(t *testing.T) {
	handler := &PodHandler{}
	nodeTopology := migTopology()

	first := migPod("first", "1g.18gb", "40-40")
	second := migPod("second", "1g.18gb", "70-70")
	third := migPod("third", "1g.18gb", "10-10")
	handler.handleMigGpuPodAddition(first, nodeTopology)
	handler.handleMigGpuPodAddition(second, nodeTopology)
	handler.handleMigGpuPodAddition(third, nodeTopology) // no free 1g left
	handler.handleMigGpuPodAddition(first, nodeTopology) // repeated add must not take another device

	devices := nodeTopology.Gpus[0].MigDevices
	if devices[0].Status.AllocatedBy.Pod != "" {
		t.Errorf("3g device must stay free, got %q", devices[0].Status.AllocatedBy.Pod)
	}
	if devices[1].Status.AllocatedBy.Pod != "first" || devices[2].Status.AllocatedBy.Pod != "second" {
		t.Errorf("unexpected allocation: %q, %q", devices[1].Status.AllocatedBy.Pod, devices[2].Status.AllocatedBy.Pod)
	}
	if got := devices[1].Status.PodGpuUsageStatus.Utilization(); got != 40 {
		t.Errorf("utilization of first = %d, want 40", got)
	}
	if got := devices[2].Status.PodGpuUsageStatus.FbUsed(devices[2].Memory); got <= 0 || got > 18432 {
		t.Errorf("fbUsed of second = %d, want within the MIG device memory", got)
	}

	handler.handleMigGpuPodDeletion(first, nodeTopology)
	if devices[1].Status.AllocatedBy.Pod != "" {
		t.Errorf("device not released after deletion")
	}
	handler.handleMigGpuPodAddition(third, nodeTopology)
	if devices[1].Status.AllocatedBy.Pod != "third" {
		t.Errorf("released device not reused, got %q", devices[1].Status.AllocatedBy.Pod)
	}
}
