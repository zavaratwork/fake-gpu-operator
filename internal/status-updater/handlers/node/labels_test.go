package node

import (
	"context"
	"testing"

	"github.com/run-ai/fake-gpu-operator/internal/common/constants"
	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kfake "k8s.io/client-go/kubernetes/fake"
)

const testPoolLabelKey = "run.ai/simulated-gpu-node-pool"

func migLabelConfig() *topology.ClusterConfig {
	return &topology.ClusterConfig{
		NodePoolLabelKey: testPoolLabelKey,
		NodePools: map[string]topology.NodePoolConfig{
			"mig": {Gpu: topology.GpuConfig{Backend: constants.BackendMock, Mig: &topology.MigConfig{
				Enabled: true,
				GpuInstances: []topology.MigInstance{
					{Profile: "3g.71gb", Count: 1}, {Profile: "2g.35gb", Count: 1}, {Profile: "1g.18gb", Count: 2},
				},
			}}},
			"whole": {Gpu: topology.GpuConfig{Backend: constants.BackendMock}},
		},
	}
}

func labelsOf(t *testing.T, handler *NodeHandler, name string) map[string]string {
	t.Helper()
	node, err := handler.kubeClient.CoreV1().Nodes().Get(context.TODO(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get node %s: %v", name, err)
	}
	return node.Labels
}

func poolNode(name, pool string, extra map[string]string) *v1.Node {
	labels := map[string]string{testPoolLabelKey: pool}
	for k, v := range extra {
		labels[k] = v
	}
	return &v1.Node{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
}

// A MIG mock pool node gets the labels the MIG Manager would keep on a real
// MIG node; a whole-GPU mock pool node does not.
func TestLabelNodeWritesMigConfigForMigMockPool(t *testing.T) {
	migNode := poolNode("mig-node", "mig", nil)
	wholeNode := poolNode("whole-node", "whole", nil)
	handler := NewNodeHandler(kfake.NewSimpleClientset(migNode, wholeNode), migLabelConfig(), false)

	if err := handler.labelNode(migNode); err != nil {
		t.Fatalf("label mig node: %v", err)
	}
	if err := handler.labelNode(wholeNode); err != nil {
		t.Fatalf("label whole node: %v", err)
	}

	got := labelsOf(t, handler, "mig-node")
	if got[migConfigLabelKey] != "custom-3g.71gb-2g.35gb-2x1g.18gb" || got[migConfigStateLabelKey] != "success" || got[migConfigOwnedLabelKey] != "true" {
		t.Fatalf("mig node labels = %v", got)
	}
	got = labelsOf(t, handler, "whole-node")
	for _, key := range []string{migConfigLabelKey, migConfigStateLabelKey, migConfigOwnedLabelKey} {
		if _, found := got[key]; found {
			t.Fatalf("whole-GPU node must not get %s: %v", key, got)
		}
	}
}

// Cleanup removes the MIG labels this handler wrote and leaves the ones a real
// MIG Manager wrote (no ownership marker).
func TestUnlabelNodeRemovesOnlyOwnedMigConfig(t *testing.T) {
	owned := poolNode("owned", "mig", map[string]string{
		migConfigLabelKey: "custom-x", migConfigStateLabelKey: "success", migConfigOwnedLabelKey: "true",
	})
	real := poolNode("real", "mig", map[string]string{
		migConfigLabelKey: "all-1g.18gb", migConfigStateLabelKey: "success",
	})
	handler := NewNodeHandler(kfake.NewSimpleClientset(owned, real), migLabelConfig(), false)

	if err := handler.unlabelNode(owned); err != nil {
		t.Fatalf("unlabel owned: %v", err)
	}
	if err := handler.unlabelNode(real); err != nil {
		t.Fatalf("unlabel real: %v", err)
	}

	got := labelsOf(t, handler, "owned")
	for _, key := range []string{migConfigLabelKey, migConfigStateLabelKey, migConfigOwnedLabelKey} {
		if _, found := got[key]; found {
			t.Fatalf("owned label %s not removed: %v", key, got)
		}
	}
	got = labelsOf(t, handler, "real")
	if got[migConfigLabelKey] != "all-1g.18gb" || got[migConfigStateLabelKey] != "success" {
		t.Fatalf("real MIG Manager labels were touched: %v", got)
	}
}
