package plugin

import (
	"fmt"
	"sort"
	"sync"
)

// registry is the global plugin registry, following the database/sql driver pattern.
// Plugins register themselves via Register() in init() functions.
var (
	registryMu sync.RWMutex
	plugins    = make(map[string]Plugin)
)

// Register makes a plugin available by name. It is intended to be called from
// a plugin's init() function. Panics if called with a nil plugin or if a
// plugin with the same name is already registered.
//
// Example:
//
//	func init() {
//	    plugin.Register(&MyPlugin{})
//	}
func Register(p Plugin) {
	if p == nil {
		panic("plugin: Register called with nil plugin")
	}
	name := p.Name()
	if name == "" {
		panic("plugin: Register called with empty name")
	}

	registryMu.Lock()
	defer registryMu.Unlock()

	if _, dup := plugins[name]; dup {
		panic(fmt.Sprintf("plugin: Register called twice for plugin %q", name))
	}
	plugins[name] = p
}

// Lookup returns a registered plugin by name, or nil if not found.
func Lookup(name string) Plugin {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return plugins[name]
}

// Registered returns a sorted list of all registered plugin names.
func Registered() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(plugins))
	for name := range plugins {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// All returns all registered plugins in name-sorted order.
func All() []Plugin {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(plugins))
	for name := range plugins {
		names = append(names, name)
	}
	sort.Strings(names)

	result := make([]Plugin, len(names))
	for i, name := range names {
		result[i] = plugins[name]
	}
	return result
}

// Count returns the number of registered plugins.
func Count() int {
	registryMu.RLock()
	defer registryMu.RUnlock()
	return len(plugins)
}

// resetForTesting clears the global registry. Only for use in tests.
func resetForTesting() {
	registryMu.Lock()
	defer registryMu.Unlock()
	plugins = make(map[string]Plugin)
}
