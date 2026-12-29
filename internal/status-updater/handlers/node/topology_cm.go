package node

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/run-ai/fake-gpu-operator/internal/common/constants"
	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	"github.com/spf13/viper"
	v1 "k8s.io/api/core/v1"
)

func (p *NodeHandler) createNodeTopologyCM(node *v1.Node) error {
	nodeTopology, _ := topology.GetNodeTopologyFromCM(p.kubeClient, node.Name)
	if nodeTopology != nil {
		return p.refreshMigDevices(node, nodeTopology)
	}

	nodePoolName, ok := node.Labels[p.clusterConfig.NodePoolLabelKey]
	if !ok {
		return fmt.Errorf("node %s does not have a nodepool label", node.Name)
	}

	poolConfig, ok := p.clusterConfig.NodePools[nodePoolName]
	if !ok {
		return fmt.Errorf("nodepool %s not found in cluster topology", nodePoolName)
	}

	namespace := viper.GetString(constants.EnvTopologyCmNamespace)
	resolved, err := topology.ResolveNodePool(p.kubeClient, namespace, poolConfig)
	if err != nil {
		return fmt.Errorf("failed to resolve nodepool %s: %w", nodePoolName, err)
	}

	nodeTopology = &topology.NodeTopology{
		GpuMemory:     resolved.GpuMemory,
		GpuProduct:    resolved.GpuProduct,
		DriverVersion: resolved.DriverVersion,
		CudaVersion:   resolved.CudaVersion,
		Gpus:          generateGpuDetails(resolved.GpuCount, node.Name, poolConfig.Gpu),
		MigStrategy:   p.clusterConfig.MigStrategy,
		OtherDevices:  resolved.OtherDevices,
	}

	err = topology.CreateNodeTopologyCM(p.kubeClient, nodeTopology, node)
	if err != nil {
		return fmt.Errorf("failed to create node topology: %w", err)
	}

	return nil
}

// refreshMigDevices rewrites the MIG devices of an existing node topology when
// the pool's MIG layout no longer matches it (the layout was changed, or MIG
// was turned on or off). Allocations are dropped; the pod controller records
// running pods again as it lists them.
func (p *NodeHandler) refreshMigDevices(node *v1.Node, nodeTopology *topology.NodeTopology) error {
	poolConfig, ok := p.clusterConfig.NodePools[node.Labels[p.clusterConfig.NodePoolLabelKey]]
	if !ok {
		return nil
	}

	changed := false
	for idx := range nodeTopology.Gpus {
		var want []topology.MigDeviceDetails
		if poolConfig.Gpu.MigEnabled() {
			want = generateMigDevices(node.Name, idx, poolConfig.Gpu.Mig)
		}
		have := nodeTopology.Gpus[idx].MigDevices
		same := len(want) == len(have)
		for i := 0; same && i < len(want); i++ {
			same = want[i].Profile == have[i].Profile
		}
		if !same {
			nodeTopology.Gpus[idx].MigDevices = want
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := topology.UpdateNodeTopologyCM(p.kubeClient, nodeTopology, node.Name); err != nil {
		return fmt.Errorf("failed to update MIG devices of node %s: %w", node.Name, err)
	}
	return nil
}

func generateGpuDetails(gpuCount int, nodeName string, gpuConfig topology.GpuConfig) []topology.GpuDetails {
	gpus := make([]topology.GpuDetails, gpuCount)
	for idx := range gpus {
		gpus[idx] = topology.GpuDetails{
			ID: fmt.Sprintf("GPU-%s", uuid.NewSHA1(uuid.Nil, []byte(fmt.Sprintf("%s-%d", nodeName, idx)))),
		}
		if gpuConfig.MigEnabled() {
			gpus[idx].MigDevices = generateMigDevices(nodeName, idx, gpuConfig.Mig)
		}
	}

	return gpus
}

// generateMigDevices expands a pool's MIG layout into the MIG devices of one GPU.
func generateMigDevices(nodeName string, gpuIdx int, mig *topology.MigConfig) []topology.MigDeviceDetails {
	var devices []topology.MigDeviceDetails
	for _, instance := range mig.GpuInstances {
		for i := 0; i < instance.Count; i++ {
			seed := fmt.Sprintf("%s-%d-mig-%d", nodeName, gpuIdx, len(devices))
			devices = append(devices, topology.MigDeviceDetails{
				ID:      fmt.Sprintf("MIG-%s", uuid.NewSHA1(uuid.Nil, []byte(seed))),
				Profile: topology.MigDeviceProfile(instance.Profile),
				Memory:  topology.MigProfileMemoryMiB(instance.Profile),
			})
		}
	}
	return devices
}
