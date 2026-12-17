package config

import "github.com/tingly-dev/tingly-box/internal/remotehost"

// GetRemoteHosts returns a copy of the configured remote hosts.
func (c *Config) GetRemoteHosts() []remotehost.HostConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]remotehost.HostConfig, len(c.RemoteHosts))
	copy(out, c.RemoteHosts)
	return out
}

// SetRemoteHosts replaces the configured remote hosts and persists config.json.
func (c *Config) SetRemoteHosts(hosts []remotehost.HostConfig) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.RemoteHosts = hosts
	return c.saveLocked()
}
