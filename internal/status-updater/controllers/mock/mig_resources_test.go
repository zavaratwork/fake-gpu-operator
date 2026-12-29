package mock

import (
	"strings"
	"testing"

	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const migTestTable = `version: 1
supported_profiles:
  - name: "1g.18gb"
    placements: [{start: 0, size: 1}, {start: 1, size: 1}, {start: 2, size: 1}, {start: 3, size: 1}, {start: 4, size: 1}, {start: 5, size: 1}, {start: 6, size: 1}]
  - name: "2g.35gb"
    placements: [{start: 0, size: 2}, {start: 2, size: 2}, {start: 4, size: 2}]
  - name: "3g.71gb"
    placements: [{start: 0, size: 4}, {start: 4, size: 4}]
  - name: "7g.141gb"
    placements: [{start: 0, size: 8}]
`

func migTestConfig() *topology.ClusterConfig {
	return &topology.ClusterConfig{
		NodePoolLabelKey: "run.ai/simulated-gpu-node-pool",
		MigStrategy:      "mixed",
		NodePools: map[string]topology.NodePoolConfig{
			"mig": {Gpu: topology.GpuConfig{
				Backend: "mock", Profile: "h200", Count: 2,
				Mig: &topology.MigConfig{Enabled: true, GpuInstances: []topology.MigInstance{
					{Profile: "3g.71gb", Count: 1}, {Profile: "2g.35gb", Count: 1}, {Profile: "1g.18gb", Count: 2},
				}},
			}},
		},
	}
}

func migTestClient() *fake.Clientset {
	return fake.NewSimpleClientset(
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "gpu-profile-h200", Namespace: "fgo"},
			Data:       map[string]string{"profile.yaml": "system:\n  driver_version: \"580.65.06\"\ndevice_defaults:\n  name: NVIDIA H200\n  memory:\n    total_bytes: 150754820096\n"},
		},
		&corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "gpu-mig-profiles-h200", Namespace: "fgo"},
			Data:       map[string]string{"mig-profiles.yaml": migTestTable},
		},
	)
}

func TestComputeMockPoolResources_MigPool(t *testing.T) {
	cms, dss, err := ComputeMockPoolResources(migTestClient(), migTestConfig(), ReconcileParams{
		Namespace: "fgo", MigImage: "ghcr.io/nvidia/nvml-mock:0.10.0",
		DevicePluginImage: "nvcr.io/nvidia/k8s-device-plugin:v0.18.2", DevicePluginRuntimeClass: "runc",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cms) != 1 || len(dss) != 2 {
		t.Fatalf("want 1 ConfigMap and 2 DaemonSets, got %d and %d", len(cms), len(dss))
	}

	config := cms[0].Data["config.yaml"]
	for _, want := range []string{"gpu_instances", "profile: 3g.71gb", "profile: 1g.18gb", "mode_current: enabled", "max_gpu_instances: 7"} {
		if !strings.Contains(config, want) {
			t.Errorf("config.yaml misses %q:\n%s", want, config)
		}
	}
	if cms[0].Data["mig-profiles.yaml"] != migTestTable {
		t.Errorf("mig-profiles.yaml not carried over")
	}

	mock, plugin := dss[0], dss[1]
	if mock.Name != "nvml-mock-mig" || plugin.Name != "nvml-mock-mig-device-plugin" {
		t.Errorf("unexpected names %q, %q", mock.Name, plugin.Name)
	}
	for _, ds := range dss {
		if ds.Namespace != "fgo" || ds.Labels["fake-gpu-operator/pool"] != "mig" {
			t.Errorf("%s: namespace/labels not stamped", ds.Name)
		}
		if ds.Spec.Template.Spec.NodeSelector["run.ai/simulated-gpu-node-pool"] != "mig" {
			t.Errorf("%s: nodeSelector %v", ds.Name, ds.Spec.Template.Spec.NodeSelector)
		}
		if ds.Spec.Template.Annotations[ConfigHashAnnotation] == "" {
			t.Errorf("%s: config hash missing", ds.Name)
		}
	}
	if got := mock.Spec.Template.Spec.Containers[0].Image; got != "ghcr.io/nvidia/nvml-mock:0.10.0" {
		t.Errorf("nvml-mock image %q", got)
	}
	gpuCount := ""
	for _, c := range append(mock.Spec.Template.Spec.InitContainers, mock.Spec.Template.Spec.Containers...) {
		for _, env := range c.Env {
			if env.Name == "GPU_COUNT" {
				gpuCount = env.Value
			}
		}
	}
	if gpuCount != "2" {
		t.Errorf("GPU_COUNT = %q, want 2", gpuCount)
	}
	args := strings.Join(plugin.Spec.Template.Spec.Containers[0].Args, " ")
	if !strings.Contains(args, "--mig-strategy=mixed") {
		t.Errorf("device plugin args %q", args)
	}
	if rc := plugin.Spec.Template.Spec.RuntimeClassName; rc == nil || *rc != "runc" {
		t.Errorf("device plugin runtimeClassName not set")
	}
}

func TestComputeMockPoolResources_MigPoolNeedsProfileTable(t *testing.T) {
	client := fake.NewSimpleClientset(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "gpu-profile-h200", Namespace: "fgo"},
		Data:       map[string]string{"profile.yaml": "device_defaults:\n  name: NVIDIA H200\n"},
	})
	if _, _, err := ComputeMockPoolResources(client, migTestConfig(), ReconcileParams{Namespace: "fgo"}); err == nil {
		t.Fatal("expected an error when the MIG profile table ConfigMap is missing")
	}
}

func TestOrderMigInstances(t *testing.T) {
	// Declared 3g first: first-fit would put 3g on units 0-3, 2g on 4-5, one
	// 1g on 6 and leave the second 1g without a slot (unit 7 takes no 1g).
	ordered, err := OrderMigInstances([]topology.MigInstance{
		{Profile: "3g.71gb", Count: 1}, {Profile: "2g.35gb", Count: 1}, {Profile: "1g.18gb", Count: 2},
	}, migTestTable)
	if err != nil {
		t.Fatalf("3g+2g+1g+1g must fit: %v", err)
	}
	total := map[string]int{}
	for _, instance := range ordered {
		total[instance.Profile] += instance.Count
	}
	if total["3g.71gb"] != 1 || total["2g.35gb"] != 1 || total["1g.18gb"] != 2 {
		t.Errorf("counts changed: %v", ordered)
	}
	if ordered[len(ordered)-1].Profile != "3g.71gb" {
		t.Errorf("3g must be created last to land on the upper half, got %v", ordered)
	}

	if _, err := OrderMigInstances([]topology.MigInstance{{Profile: "3g.71gb", Count: 2}, {Profile: "1g.18gb", Count: 1}}, migTestTable); err == nil {
		t.Error("3g+3g+1g must not fit")
	}
	if _, err := OrderMigInstances([]topology.MigInstance{{Profile: "9g.999gb", Count: 1}}, migTestTable); err == nil {
		t.Error("unknown profile must be rejected")
	}
}
