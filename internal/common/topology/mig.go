package topology

import (
	"regexp"
	"strconv"
	"strings"
)

// MigResourcePrefix is the prefix of the extended resources the NVIDIA device
// plugin registers per MIG profile under the mixed strategy.
const MigResourcePrefix = "nvidia.com/mig-"

var migProfileMemory = regexp.MustCompile(`\.(\d+)gb`)

// MigResourceName returns the extended resource name of a MIG profile,
// e.g. "3g.71gb" -> "nvidia.com/mig-3g.71gb".
func MigResourceName(profile string) string {
	return MigResourcePrefix + profile
}

// MigProfileFromResource returns the MIG profile of an extended resource
// name, or "" if the resource is not a MIG resource.
func MigProfileFromResource(resourceName string) string {
	if !strings.HasPrefix(resourceName, MigResourcePrefix) {
		return ""
	}
	return strings.TrimPrefix(resourceName, MigResourcePrefix)
}

// MigDeviceProfile maps a profile name of a MIG layout to the name its
// devices are requested by. The media-extension variant ("1g.18gb+me") is
// registered by the device plugin under the base profile's resource name.
func MigDeviceProfile(profile string) string {
	return strings.TrimSuffix(profile, "+me")
}

// MigProfileMemoryMiB derives the memory of a MIG profile from its name
// ("3g.71gb" -> 71 * 1024). Returns 0 when the name carries no size.
func MigProfileMemoryMiB(profile string) int {
	m := migProfileMemory.FindStringSubmatch(profile)
	if m == nil {
		return 0
	}
	gb, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return gb * 1024
}
