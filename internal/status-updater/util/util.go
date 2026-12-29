package util

import (
	"github.com/spf13/viper"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/run-ai/fake-gpu-operator/internal/common/constants"
	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
)

func IsSharedGpuPod(pod *v1.Pod) bool {
	_, runaiGpuExists := pod.Annotations[constants.AnnotationGpuIdx]
	_, runaiGpuGroupExists := pod.Labels[constants.LabelGpuGroup]

	return !IsGpuReservationPod(pod) && (runaiGpuExists || runaiGpuGroupExists)
}

func IsDedicatedGpuPod(pod *v1.Pod) bool {
	return !pod.Spec.Containers[0].Resources.Limits[constants.GpuResourceName].Equal(resource.MustParse("0"))
}

// IsMigGpuPod returns true if the pod's first container requests a MIG
// resource (nvidia.com/mig-<profile>), as registered under the mixed strategy.
func IsMigGpuPod(pod *v1.Pod) bool {
	return len(MigRequests(pod)) > 0
}

// MigRequests returns the MIG profiles the pod's first container requests,
// keyed by profile with the requested count.
func MigRequests(pod *v1.Pod) map[string]int64 {
	requests := map[string]int64{}
	if len(pod.Spec.Containers) == 0 {
		return requests
	}
	for name, quantity := range pod.Spec.Containers[0].Resources.Limits {
		profile := topology.MigProfileFromResource(string(name))
		if profile == "" || quantity.Value() <= 0 {
			continue
		}
		requests[profile] = quantity.Value()
	}
	return requests
}

func IsPodRunning(pod *v1.Pod) bool {
	return pod.Status.Phase == v1.PodRunning
}

func IsPodTerminated(pod *v1.Pod) bool {
	return pod.Status.Phase == v1.PodSucceeded || pod.Status.Phase == v1.PodFailed
}

func IsPodScheduled(pod *v1.Pod) bool {
	// This may be checked using the pod's PodScheduled condition once https://github.com/run-ai/runai-engine/pull/174 is merged and available.
	return pod.Spec.NodeName != ""
}

func IsGpuReservationPod(pod *v1.Pod) bool {
	resourceReservationNs := viper.GetString(constants.EnvResourceReservationNamespace)
	return pod.Namespace == resourceReservationNs
}

// IsDraPod returns true if the pod uses Dynamic Resource Allocation (DRA)
// by checking if pod.Spec.ResourceClaims is non-empty.
func IsDraPod(pod *v1.Pod) bool {
	return len(pod.Spec.ResourceClaims) > 0
}
