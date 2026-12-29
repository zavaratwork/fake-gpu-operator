package mock

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	commonprofile "github.com/run-ai/fake-gpu-operator/internal/common/profile"
	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

// MIG mock pools.
//
// A mock pool whose gpu block carries a MIG layout (gpu.mig) is served by
// nvml-mock 0.10.0, which simulates MIG devices, plus the NVIDIA device
// plugin running against the mock driver root. With migStrategy "mixed" the
// device plugin registers one extended resource per MIG profile
// (nvidia.com/mig-<profile>), the same way it does on real hardware.
//
// The two DaemonSets are kept as YAML templates rendered from the upstream
// chart / e2e asset rather than as Go builders: the 0.10.0 DaemonSet is large
// and changes with every nvml-mock release, so re-rendering it is the
// practical way to follow upstream.

const (
	// migProfilesKey is the data key of the MIG profile table, both in the
	// source ConfigMap and in the per-pool ConfigMap.
	migProfilesKey = "mig-profiles.yaml"

	// MigProfilesCmPrefix prefixes the ConfigMap holding the MIG profile
	// table of a GPU profile: "gpu-mig-profiles-<profile>".
	MigProfilesCmPrefix = "gpu-mig-profiles-"

	// maxGpuInstances is the number of compute slices of a MIG-capable GPU.
	maxGpuInstances = 7
)

//go:embed templates/nvml-mock-daemonset.yaml
var nvmlMockMigDaemonSetTemplate string

//go:embed templates/device-plugin.yaml
var devicePluginDaemonSetTemplate string

// devicePluginResourceName is the per-pool NVIDIA device plugin DaemonSet name.
func devicePluginResourceName(pool string) string {
	return resourceName(pool) + "-device-plugin"
}

// RenderMigConfig is RenderConfig for a MIG pool: it additionally writes the
// pool's MIG layout into device_defaults.mig, the block nvml-mock reads.
//
// nvml-mock creates the instances in the order given and puts each one on the
// first free placement of its profile, so the declared order decides whether
// a layout fits (3g+2g+1g+1g only fits with the 3g instance on the upper
// half). migProfiles, the MIG profile table, is used to find an order that fits.
func RenderMigConfig(kube kubernetes.Interface, namespace string, gpu topology.GpuConfig, migProfiles string) ([]byte, commonprofile.GpuSpec, error) {
	if gpu.Profile == "" {
		return nil, commonprofile.GpuSpec{}, fmt.Errorf("mock pool requires a non-empty profile")
	}
	base, err := commonprofile.Load(kube, namespace, gpu.Profile)
	if err != nil {
		return nil, commonprofile.GpuSpec{}, fmt.Errorf("loading profile %q: %w", gpu.Profile, err)
	}
	merged := commonprofile.Merge(base, gpu.Overrides)

	for _, instance := range gpu.Mig.GpuInstances {
		if instance.Profile == "" || instance.Count <= 0 {
			return nil, commonprofile.GpuSpec{}, fmt.Errorf("invalid MIG instance %+v: profile and a positive count are required", instance)
		}
	}
	ordered, err := OrderMigInstances(gpu.Mig.GpuInstances, migProfiles)
	if err != nil {
		return nil, commonprofile.GpuSpec{}, err
	}
	instances := make([]interface{}, 0, len(ordered))
	for _, instance := range ordered {
		instances = append(instances, map[string]interface{}{
			"profile": instance.Profile,
			"count":   instance.Count,
		})
	}
	merged = commonprofile.Merge(merged, map[string]interface{}{
		"device_defaults": map[string]interface{}{
			"mig": map[string]interface{}{
				"gpu_instances":     instances,
				"max_gpu_instances": maxGpuInstances,
				"mode_current":      "enabled",
				"mode_pending":      "enabled",
			},
		},
	})

	out, err := yaml.Marshal(merged)
	if err != nil {
		return nil, commonprofile.GpuSpec{}, fmt.Errorf("serializing merged profile: %w", err)
	}
	spec := commonprofile.Extract(merged)
	if gpu.Count > 0 {
		spec.GpuCount = gpu.Count
	}
	return out, spec, nil
}

// LoadMigProfiles reads the MIG profile table (partition geometry) of a GPU
// profile from the ConfigMap "gpu-mig-profiles-<profile>".
func LoadMigProfiles(kube kubernetes.Interface, namespace, profileName string) (string, error) {
	cmName := MigProfilesCmPrefix + profileName
	cm, err := kube.CoreV1().ConfigMaps(namespace).Get(context.TODO(), cmName, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to load MIG profile table %q: %w", cmName, err)
	}
	table, ok := cm.Data[migProfilesKey]
	if !ok {
		return "", fmt.Errorf("MIG profile table ConfigMap %q missing key %q", cmName, migProfilesKey)
	}
	return table, nil
}

// BuildMigConfigMap produces the per-pool ConfigMap of a MIG pool: the
// nvml-mock config plus the MIG profile table, mounted together.
func BuildMigConfigMap(namespace, pool string, configYAML []byte, migProfiles string) *corev1.ConfigMap {
	cm := BuildConfigMap(namespace, pool, configYAML)
	cm.Data[migProfilesKey] = migProfiles
	return cm
}

// BuildMigDaemonSetsParams captures everything BuildMigDaemonSets needs.
type BuildMigDaemonSetsParams struct {
	Namespace        string
	Pool             string
	NodePoolLabelKey string
	Image            string
	ImagePullPolicy  corev1.PullPolicy
	GpuCount         int
	DriverVersion    string
	ConfigHash       string

	DevicePluginImage        string
	DevicePluginRuntimeClass string
	MigStrategy              string
}

// BuildMigDaemonSets produces the two per-pool DaemonSets of a MIG pool:
// nvml-mock 0.10.0 and the NVIDIA device plugin.
func BuildMigDaemonSets(p BuildMigDaemonSetsParams) ([]*appsv1.DaemonSet, error) {
	migStrategy := p.MigStrategy
	if migStrategy == "" {
		migStrategy = "mixed"
	}
	replacer := strings.NewReplacer(
		"__NAME__", resourceName(p.Pool),
		"__NAMESPACE__", p.Namespace,
		"__POOL_KEY__", p.NodePoolLabelKey,
		"__POOL__", p.Pool,
		"__PULL_POLICY__", string(p.ImagePullPolicy),
		"__GPU_COUNT__", strconv.Itoa(p.GpuCount),
		"__DRIVER_VERSION__", p.DriverVersion,
		"__CONFIG_HASH__", p.ConfigHash,
		"__MIG_STRATEGY__", migStrategy,
	)

	mockDS, err := renderDaemonSet(replacer.Replace(strings.ReplaceAll(nvmlMockMigDaemonSetTemplate, "__IMAGE__", p.Image)))
	if err != nil {
		return nil, fmt.Errorf("rendering nvml-mock DaemonSet for pool %q: %w", p.Pool, err)
	}
	pluginDS, err := renderDaemonSet(replacer.Replace(strings.ReplaceAll(devicePluginDaemonSetTemplate, "__IMAGE__", p.DevicePluginImage)))
	if err != nil {
		return nil, fmt.Errorf("rendering device plugin DaemonSet for pool %q: %w", p.Pool, err)
	}
	if p.DevicePluginRuntimeClass != "" {
		pluginDS.Spec.Template.Spec.RuntimeClassName = &p.DevicePluginRuntimeClass
	}

	daemonSets := []*appsv1.DaemonSet{mockDS, pluginDS}
	for _, ds := range daemonSets {
		ds.Namespace = p.Namespace
		if ds.Labels == nil {
			ds.Labels = map[string]string{}
		}
		for key, value := range managedLabels(p.Pool) {
			ds.Labels[key] = value
		}
		if ds.Spec.Template.Annotations == nil {
			ds.Spec.Template.Annotations = map[string]string{}
		}
		// A layout change must restart both: nvml-mock to re-create the MIG
		// devices, the device plugin to enumerate them again.
		ds.Spec.Template.Annotations[ConfigHashAnnotation] = p.ConfigHash
	}
	return daemonSets, nil
}

func renderDaemonSet(manifest string) (*appsv1.DaemonSet, error) {
	ds := &appsv1.DaemonSet{}
	if err := yaml.UnmarshalStrict([]byte(manifest), ds); err != nil {
		return nil, err
	}
	return ds, nil
}
