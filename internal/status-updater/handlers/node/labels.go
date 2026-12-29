package node

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/run-ai/fake-gpu-operator/internal/common/constants"
	"github.com/spf13/viper"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const defaultDeployLabelPrefix = "nvidia.com/gpu.deploy."

// The labels that place the fake components on a node. The prefix defaults to
// the one the NVIDIA GPU Operator uses, which lets the fake components stand
// in for it. On a cluster that also runs the real GPU Operator the two would
// fight over the same labels (and the fake DaemonSets would land on real GPU
// nodes), so DEPLOY_LABEL_PREFIX lets the chart move them to a private prefix.
func deployLabelKey(component string) string {
	prefix := viper.GetString(constants.EnvDeployLabelPrefix)
	if prefix == "" {
		prefix = defaultDeployLabelPrefix
	}
	return prefix + component
}

func deployLabelKeys() (dcgmExporter, devicePlugin, draPluginGpu, computeDomainDevicePlugin string) {
	return deployLabelKey("dcgm-exporter"), deployLabelKey("device-plugin"),
		deployLabelKey("dra-plugin-gpu"), deployLabelKey("compute-domain-dra-plugin")
}

// labelNode labels the node with required labels for the fake-gpu-operator to function.
func (p *NodeHandler) labelNode(node *v1.Node) error {
	dcgmExporterLabelKey, devicePluginLabelKey, draPluginGpuLabelKey, computeDomainDevicePluginLabelKey := deployLabelKeys()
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
	dcgmExporterLabelKey, devicePluginLabelKey, draPluginGpuLabelKey, computeDomainDevicePluginLabelKey := deployLabelKeys()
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
