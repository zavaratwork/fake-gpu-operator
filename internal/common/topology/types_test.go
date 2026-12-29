package topology

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestNodePoolConfigUnmarshalsNuma(t *testing.T) {
	const data = `
gpu:
  backend: fake
  profile: a100
numa:
  zones: 2
  gpusPerZone: [4, 4]
  topologyManagerPolicy: single-numa-node
  topologyManagerScope: container
  cpuPerZone: "4"
  memPerZone: 64Gi
  distances:
    self: 10
    remote: 21
`
	var pool NodePoolConfig
	require.NoError(t, yaml.Unmarshal([]byte(data), &pool))

	require.NotNil(t, pool.Numa)
	assert.Equal(t, 2, pool.Numa.Zones)
	assert.Equal(t, []int{4, 4}, pool.Numa.GpusPerZone)
	assert.Equal(t, "single-numa-node", pool.Numa.TopologyManagerPolicy)
	assert.Equal(t, "container", pool.Numa.TopologyManagerScope)
	assert.Equal(t, "4", pool.Numa.CPUPerZone)
	assert.Equal(t, "64Gi", pool.Numa.MemPerZone)
	require.NotNil(t, pool.Numa.Distances)
	assert.Equal(t, 10, pool.Numa.Distances.Self)
	assert.Equal(t, 21, pool.Numa.Distances.Remote)
}

func TestNodePoolConfigNumaOmittedIsNil(t *testing.T) {
	var pool NodePoolConfig
	require.NoError(t, yaml.Unmarshal([]byte("gpu:\n  backend: fake\n  profile: a100\n"), &pool))
	assert.Nil(t, pool.Numa)
}

func TestMigConfigLabel(t *testing.T) {
	mig := func(name string, instances ...MigInstance) GpuConfig {
		return GpuConfig{Backend: "mock", Mig: &MigConfig{Enabled: true, GpuInstances: instances, ConfigName: name}}
	}
	assert.Equal(t, "", GpuConfig{Backend: "mock"}.MigConfigLabel(), "no MIG layout")
	assert.Equal(t, "", GpuConfig{Mig: &MigConfig{Enabled: false, GpuInstances: []MigInstance{{Profile: "1g.18gb", Count: 7}}}}.MigConfigLabel(), "MIG disabled")
	assert.Equal(t, "all-1g.18gb", mig("", MigInstance{Profile: "1g.18gb", Count: 7}).MigConfigLabel())
	assert.Equal(t, "custom-3g.71gb-2g.35gb-2x1g.18gb",
		mig("", MigInstance{Profile: "3g.71gb", Count: 1}, MigInstance{Profile: "2g.35gb", Count: 1}, MigInstance{Profile: "1g.18gb", Count: 2}).MigConfigLabel())
	assert.Equal(t, "lab-balanced", mig("lab-balanced", MigInstance{Profile: "1g.18gb", Count: 7}).MigConfigLabel(), "configured name wins")

	long := mig("")
	for i := 0; i < 12; i++ {
		long.Mig.GpuInstances = append(long.Mig.GpuInstances, MigInstance{Profile: "1g.18gb", Count: 1})
	}
	got := long.MigConfigLabel()
	assert.LessOrEqual(t, len(got), 63)
	assert.NotContains(t, "-_.", got[len(got)-1:])

	var parsed GpuConfig
	require.NoError(t, yaml.Unmarshal([]byte("backend: mock\nmig:\n  enabled: true\n  configName: named\n  gpuInstances:\n    - {profile: 1g.18gb, count: 1}\n"), &parsed))
	assert.Equal(t, "named", parsed.MigConfigLabel())
}
