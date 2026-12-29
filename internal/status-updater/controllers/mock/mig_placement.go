package mock

import (
	"fmt"
	"sort"

	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	"sigs.k8s.io/yaml"
)

// migProfileTable is the part of nvml-mock's mig-profiles.yaml the placement
// search needs: where on the board each profile may sit, in memory units.
type migProfileTable struct {
	SupportedProfiles []struct {
		Name string `json:"name"`
		// Instances is the most instances of the profile one GPU can hold.
		Instances  int `json:"instances"`
		Placements []struct {
			Start int `json:"start"`
			Size  int `json:"size"`
		} `json:"placements"`
	} `json:"supported_profiles"`
}

// OrderMigInstances returns the MIG layout in a creation order that fits on
// one GPU. nvml-mock creates instances in the declared order, each on the
// first free placement of its profile; a layout that is valid on hardware can
// still fail when declared in the wrong order. The search tries the distinct
// orders of the requested instances against the profile table and returns the
// first that places every instance. It fails if a profile is not in the table
// or no order fits.
func OrderMigInstances(instances []topology.MigInstance, migProfiles string) ([]topology.MigInstance, error) {
	var table migProfileTable
	if err := yaml.Unmarshal([]byte(migProfiles), &table); err != nil {
		return nil, fmt.Errorf("parsing MIG profile table: %w", err)
	}
	placements := map[string][][2]int{}
	limits := map[string]int{}
	for _, profile := range table.SupportedProfiles {
		limits[profile.Name] = profile.Instances
		for _, placement := range profile.Placements {
			placements[profile.Name] = append(placements[profile.Name], [2]int{placement.Start, placement.Size})
		}
	}

	remaining := map[string]int{}
	var names []string
	for _, instance := range instances {
		if len(placements[instance.Profile]) == 0 {
			return nil, fmt.Errorf("MIG profile %q is not in the MIG profile table", instance.Profile)
		}
		if _, seen := remaining[instance.Profile]; !seen {
			names = append(names, instance.Profile)
		}
		remaining[instance.Profile] += instance.Count
	}
	sort.Strings(names) // deterministic output across reconciles
	for _, name := range names {
		if limit := limits[name]; limit > 0 && remaining[name] > limit {
			return nil, fmt.Errorf("MIG layout asks for %d instances of %q; one GPU holds at most %d", remaining[name], name, limit)
		}
	}

	var order []string
	if !placeMigInstances(names, remaining, placements, 0, &order) {
		return nil, fmt.Errorf("MIG layout %v does not fit on one GPU", instances)
	}

	var ordered []topology.MigInstance
	for _, name := range order {
		if n := len(ordered); n > 0 && ordered[n-1].Profile == name {
			ordered[n-1].Count++
			continue
		}
		ordered = append(ordered, topology.MigInstance{Profile: name, Count: 1})
	}
	return ordered, nil
}

// placeMigInstances is a depth-first search over creation orders. used is a
// bitmask of occupied memory units.
func placeMigInstances(names []string, remaining map[string]int, placements map[string][][2]int, used uint64, order *[]string) bool {
	done := true
	for _, name := range names {
		if remaining[name] == 0 {
			continue
		}
		done = false

		// First-fit, as nvml-mock does: the first placement that is free.
		mask, fits := uint64(0), false
		for _, placement := range placements[name] {
			candidate := ((uint64(1) << placement[1]) - 1) << placement[0]
			if used&candidate == 0 {
				mask, fits = candidate, true
				break
			}
		}
		if !fits {
			continue
		}

		remaining[name]--
		*order = append(*order, name)
		if placeMigInstances(names, remaining, placements, used|mask, order) {
			return true
		}
		*order = (*order)[:len(*order)-1]
		remaining[name]++
	}
	return done
}
