package topology

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/types"
)

type ClusterTopology struct {
	NodePools        map[string]NodePoolTopology `yaml:"nodePools"`
	NodePoolLabelKey string                      `yaml:"nodePoolLabelKey"`

	MigStrategy string `yaml:"migStrategy"`
}

type NodePoolTopology struct {
	GpuCount     int             `yaml:"gpuCount"`
	GpuMemory    int             `yaml:"gpuMemory"`
	GpuProduct   string          `yaml:"gpuProduct"`
	OtherDevices []GenericDevice `yaml:"otherDevices"`
	Numa         *NumaConfig     `yaml:"numa,omitempty"`
}

// ClusterConfig is the new top-level config structure (cluster: key in topology CM).
// Used alongside ClusterTopology during migration; callers switch in Phase 3.
type ClusterConfig struct {
	NodePoolLabelKey string                    `yaml:"nodePoolLabelKey"`
	MigStrategy      string                    `yaml:"migStrategy"`
	NodePools        map[string]NodePoolConfig `yaml:"nodePools"`
	GpuOperator      *GpuOperatorConfig        `yaml:"gpuOperator,omitempty"`
}

type NodePoolConfig struct {
	Gpu       GpuConfig        `yaml:"gpu"`
	Numa      *NumaConfig      `yaml:"numa,omitempty"`
	Resources []map[string]int `yaml:"resources,omitempty"`
}

// NumaConfig declares a node pool's simulated NUMA layout. Its presence opts the
// pool's nodes into NodeResourceTopology publishing (fake-NRT).
type NumaConfig struct {
	Zones                 int            `yaml:"zones"`
	GpusPerZone           []int          `yaml:"gpusPerZone,omitempty"`
	TopologyManagerPolicy string         `yaml:"topologyManagerPolicy,omitempty"`
	TopologyManagerScope  string         `yaml:"topologyManagerScope,omitempty"`
	CPUPerZone            string         `yaml:"cpuPerZone,omitempty"`
	MemPerZone            string         `yaml:"memPerZone,omitempty"`
	Distances             *NumaDistances `yaml:"distances,omitempty"`
}

type NumaDistances struct {
	Self   int `yaml:"self"`
	Remote int `yaml:"remote"`
}

type GpuConfig struct {
	Backend   string                 `yaml:"backend"`
	Profile   string                 `yaml:"profile,omitempty"`
	Overrides map[string]interface{} `yaml:"overrides,omitempty"`
	// Count overrides the number of GPUs the profile declares (mock backend).
	Count int `yaml:"count,omitempty"`
	// Mig declares the MIG layout applied to every GPU of a mock pool.
	Mig *MigConfig `yaml:"mig,omitempty"`
}

// MigConfig is the MIG layout of a mock pool. Each GPU of the pool is
// partitioned the same way.
type MigConfig struct {
	Enabled      bool          `yaml:"enabled"`
	GpuInstances []MigInstance `yaml:"gpuInstances,omitempty"`
	// ConfigName is the value written to the node label nvidia.com/mig.config,
	// the label the NVIDIA MIG Manager uses to name the applied layout. Empty
	// means a name derived from the layout (see MigConfigLabel).
	ConfigName string `yaml:"configName,omitempty"`
}

// MigInstance is one row of a MIG layout: Count instances of Profile per GPU.
type MigInstance struct {
	Profile string `yaml:"profile"`
	Count   int    `yaml:"count"`
}

// MigEnabled reports whether the pool is a mock pool with a MIG layout.
func (g GpuConfig) MigEnabled() bool {
	return g.Mig != nil && g.Mig.Enabled && len(g.Mig.GpuInstances) > 0
}

// MigConfigLabel returns the value for the node label nvidia.com/mig.config of
// a MIG mock pool: the configured name, or one derived from the layout the way
// the stock mig-parted configs are named ("all-1g.18gb" for a single profile,
// "custom-3g.71gb-2g.35gb-2x1g.18gb" for a mix). No MIG Manager runs on a mock
// node, so nothing else would write this label. Returns "" for non-MIG pools.
func (g GpuConfig) MigConfigLabel() string {
	if !g.MigEnabled() {
		return ""
	}
	if g.Mig.ConfigName != "" {
		return g.Mig.ConfigName
	}
	parts := []string{}
	for _, inst := range g.Mig.GpuInstances {
		if inst.Count <= 0 || inst.Profile == "" {
			continue
		}
		if inst.Count == 1 {
			parts = append(parts, inst.Profile)
		} else {
			parts = append(parts, fmt.Sprintf("%dx%s", inst.Count, inst.Profile))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	name := "custom-" + strings.Join(parts, "-")
	if len(g.Mig.GpuInstances) == 1 {
		name = "all-" + g.Mig.GpuInstances[0].Profile
	}
	// A label value is at most 63 characters and must end alphanumeric.
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-_.")
	}
	return name
}

type GpuOperatorConfig struct {
	Version string                 `yaml:"version,omitempty"`
	Values  map[string]interface{} `yaml:"values,omitempty"`
}

type NodeTopology struct {
	GpuMemory     int             `yaml:"gpuMemory"`
	GpuProduct    string          `yaml:"gpuProduct"`
	DriverVersion string          `yaml:"driverVersion,omitempty"`
	CudaVersion   string          `yaml:"cudaVersion,omitempty"`
	Gpus          []GpuDetails    `yaml:"gpus"`
	MigStrategy   string          `yaml:"migStrategy"`
	OtherDevices  []GenericDevice `yaml:"otherDevices,omitempty"`
}

type GpuDetails struct {
	ID     string    `yaml:"id"`
	Status GpuStatus `yaml:"status"`
	// MigDevices lists the MIG devices the GPU is partitioned into (mock
	// pools with a MIG layout). Empty for a GPU that is not partitioned.
	MigDevices []MigDeviceDetails `yaml:"migDevices,omitempty"`
}

// MigDeviceDetails is one MIG device of a GPU. Status has the same meaning as
// GpuDetails.Status, scoped to the MIG device.
type MigDeviceDetails struct {
	ID      string    `yaml:"id"`
	Profile string    `yaml:"profile"`
	Memory  int       `yaml:"memory"` // MiB
	Status  GpuStatus `yaml:"status"`
}

type PodGpuUsageStatusMap map[types.UID]GpuUsageStatus

type GpuStatus struct {
	AllocatedBy ContainerDetails `yaml:"allocatedBy"`
	// Maps PodUID to its GPU usage status
	PodGpuUsageStatus PodGpuUsageStatusMap `yaml:"podGpuUsageStatus"`
}

type ContainerDetails struct {
	Namespace string `yaml:"namespace"`
	Pod       string `yaml:"pod"`
	Container string `yaml:"container"`
}

type GpuUsageStatus struct {
	Utilization           Range `yaml:"utilization"`
	FbUsed                int   `yaml:"fbUsed"`
	UseKnativeUtilization bool  `yaml:"useKnativeUtilization"`
}

type Range struct {
	Min int `yaml:"min"`
	Max int `yaml:"max"`
}

type GenericDevice struct {
	Name  string `yaml:"name"`
	Count int    `yaml:"count"`
}
