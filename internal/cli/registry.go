package cli

import (
	"fmt"
	"sync"

	"github.com/spf13/cobra"
)

const (
	GroupNet  = "net"
	GroupSys  = "sys"
	GroupFile = "file"
	GroupDev  = "dev"
)

// Builder constructs a Cobra command bound to the given GlobalOptions instance.
type Builder func(opts *GlobalOptions) *cobra.Command

type registeredEntry struct {
	groupID string
	builder Builder
}

var (
	registryMu sync.RWMutex
	registry   []registeredEntry
)

func isValidGroup(groupID string) bool {
	switch groupID {
	case GroupNet, GroupSys, GroupFile, GroupDev:
		return true
	default:
		return false
	}
}

// Register adds a command builder under one of the four top-level Saber groups.
func Register(groupID string, b Builder) {
	if !isValidGroup(groupID) {
		panic(fmt.Sprintf("cli.Register: invalid group ID %q", groupID))
	}
	if b == nil {
		panic("cli.Register: nil command builder")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = append(registry, registeredEntry{
		groupID: groupID,
		builder: b,
	})
}

// RegisteredEntries returns the number of registered command builders.
func RegisteredEntries() int {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return len(registry)
}

func snapshotRegistry() []registeredEntry {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]registeredEntry, len(registry))
	copy(out, registry)
	return out
}
