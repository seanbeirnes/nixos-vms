package herdr

import (
	"strings"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// maxNameLen is the longest agent name herdr accepts.
const maxNameLen = 32

// AgentName returns the herdr agent name for an agent: "<id>-<name>" lowercased, with characters herdr
// doesn't allow ([a-z][a-z0-9_-]{0,31}) replaced by '-', and cut to 32 characters.
func AgentName(ref project.AgentRef) string {
	var b strings.Builder
	for _, r := range strings.ToLower(ref.Project + "-" + ref.Name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	name := b.String()
	if name[0] < 'a' || name[0] > 'z' {
		name = "a" + name
	}
	if len(name) > maxNameLen {
		name = name[:maxNameLen]
	}
	return name
}
