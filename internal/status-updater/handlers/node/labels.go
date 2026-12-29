package node

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/run-ai/fake-gpu-operator/internal/common/constants"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const (
	dcgmExporterLabelKey              = "nvidia.com/gpu.deploy.dcgm-exporter"
	devicePluginLabelKey              = "nvidia.com/gpu.deploy.device-plugin"
	draPluginGpuLabelKey              = "nvidia.com/gpu.deploy.dra-plugin-gpu"
	computeDomainDevicePluginLabelKey = "nvidia.com/gpu.deploy.compute-domain-dra-plugin"
)

// labelNode labels the node with required labels for the fake-gpu-operator to function.
func (p *NodeHandler) labelNode(node *v1.Node) error {
	labels := map[string]interface{}{
		dcgmExporterLabelKey: "true",
	}
	// A MIG mock pool gets the NVIDIA device plugin from the mock controller
	// (it registers nvidia.com/mig-* resources); the fake device plugin must
	// stay off such nodes or it would advertise whole GPUs on top.
	if !isFakeNode(node) && !p.isMigMockNode(node) {
		labels[devicePluginLabelKey] = "true"
		labels[draPluginGpuLabelKey] = "true"
		labels[computeDomainDevicePluginLabelKey] = "true"
	}

	err := p.patchNodeLabels(node, labels)
	if err != nil {
		return fmt.Errorf("failed to label node %s: %w", node.Name, err)
	}

	return nil
}

func (p *NodeHandler) isMigMockNode(node *v1.Node) bool {
	if p.clusterConfig == nil {
		return false
	}
	pool, found := p.clusterConfig.NodePools[node.Labels[p.clusterConfig.NodePoolLabelKey]]
	return found && pool.Gpu.Backend == constants.BackendMock && pool.Gpu.MigEnabled()
}

// unlabelNode removes the labels from the node that were added by the fake-gpu-operator.
func (p *NodeHandler) unlabelNode(node *v1.Node) error {
	err := p.patchNodeLabels(node, map[string]interface{}{
		dcgmExporterLabelKey:              nil,
		devicePluginLabelKey:              nil,
		draPluginGpuLabelKey:              nil,
		computeDomainDevicePluginLabelKey: nil,
	})
	if err != nil && !errors.IsNotFound(err) {
		return fmt.Errorf("failed to unlabel node %s: %w", node.Name, err)
	}

	return nil
}

func (p *NodeHandler) patchNodeLabels(node *v1.Node, labels map[string]interface{}) error {
	patch := map[string]interface{}{
		"metadata": map[string]interface{}{
			"labels": labels,
		},
	}
	patchBytes, err := json.Marshal(patch)
	if err != nil {
		return fmt.Errorf("failed to marshal patch: %w", err)
	}

	_, err = p.kubeClient.CoreV1().Nodes().Patch(context.TODO(), node.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("failed to patch node %s labels: %w", node.Name, err)
	}

	return nil
}
