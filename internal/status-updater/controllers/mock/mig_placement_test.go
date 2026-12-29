package mock

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/run-ai/fake-gpu-operator/internal/common/topology"
	"sigs.k8s.io/yaml"
)

// TestOrderMigInstances_AllLayouts walks every multiset of profiles of the
// H200 table (up to 7 instances) and checks OrderMigInstances against an
// independent answer:
//   - a layout that can be placed on the board by some choice of placements
//     must get an order, and replaying that order first-fit must place every
//     instance;
//   - a layout that cannot be placed must be rejected.
func TestOrderMigInstances_AllLayouts(t *testing.T) {
	raw, err := os.ReadFile("testdata/h200-mig-profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var table migProfileTable
	if err := yaml.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	placements := map[string][][2]int{}
	limits := map[string]int{}
	var names []string
	for _, profile := range table.SupportedProfiles {
		names = append(names, profile.Name)
		limits[profile.Name] = profile.Instances
		for _, placement := range profile.Placements {
			placements[profile.Name] = append(placements[profile.Name], [2]int{placement.Start, placement.Size})
		}
	}
	sort.Strings(names)

	fits, rejected, gaps := 0, 0, []string{}
	var walk func(idx int, layout []topology.MigInstance, total int)
	walk = func(idx int, layout []topology.MigInstance, total int) {
		if idx == len(names) {
			if total == 0 {
				return
			}
			feasible := anyPlacement(layout, placements, 0)
			for _, instance := range layout {
				if limit := limits[instance.Profile]; limit > 0 && instance.Count > limit {
					feasible = false
				}
			}
			ordered, err := OrderMigInstances(layout, string(raw))
			switch {
			case feasible && err != nil:
				gaps = append(gaps, describe(layout))
			case !feasible && err == nil:
				t.Errorf("layout %s cannot be placed but got order %v", describe(layout), ordered)
			case feasible:
				fits++
				if !replayFirstFit(ordered, placements) {
					t.Errorf("layout %s: order %v does not place first-fit", describe(layout), ordered)
				}
				if describe(ordered) != describe(layout) {
					t.Errorf("layout %s: order %v changed the counts", describe(layout), ordered)
				}
			default:
				rejected++
			}
			return
		}
		for count := 0; total+count <= maxGpuInstances; count++ {
			next := layout
			if count > 0 {
				next = append(append([]topology.MigInstance{}, layout...), topology.MigInstance{Profile: names[idx], Count: count})
			}
			walk(idx+1, next, total+count)
		}
	}
	walk(0, nil, 0)

	t.Logf("H200 table: %d profiles, %d layouts fit, %d rejected", len(names), fits, rejected)
	if len(gaps) > 0 {
		t.Errorf("%d layouts can be placed but no first-fit order was found:\n%s", len(gaps), strings.Join(gaps, "\n"))
	}
	if fits == 0 {
		t.Error("no layout fits; the table was not read")
	}
}

// anyPlacement reports whether the layout can be placed with a free choice of
// placement per instance (not first-fit).
func anyPlacement(layout []topology.MigInstance, placements map[string][][2]int, used uint64) bool {
	for i, instance := range layout {
		if instance.Count == 0 {
			continue
		}
		rest := append([]topology.MigInstance{}, layout...)
		rest[i].Count--
		for _, placement := range placements[instance.Profile] {
			mask := ((uint64(1) << placement[1]) - 1) << placement[0]
			if used&mask == 0 && anyPlacement(rest, placements, used|mask) {
				return true
			}
		}
		return false
	}
	return true
}

func replayFirstFit(ordered []topology.MigInstance, placements map[string][][2]int) bool {
	used := uint64(0)
	for _, instance := range ordered {
		for n := 0; n < instance.Count; n++ {
			placed := false
			for _, placement := range placements[instance.Profile] {
				mask := ((uint64(1) << placement[1]) - 1) << placement[0]
				if used&mask == 0 {
					used |= mask
					placed = true
					break
				}
			}
			if !placed {
				return false
			}
		}
	}
	return true
}

func describe(layout []topology.MigInstance) string {
	total := map[string]int{}
	for _, instance := range layout {
		total[instance.Profile] += instance.Count
	}
	var parts []string
	for name, count := range total {
		if count > 0 {
			parts = append(parts, fmt.Sprintf("%s x%d", name, count))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, " + ")
}
