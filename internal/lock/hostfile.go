package lock

import "path/filepath"

// HostFile records the host the running server listens on (--host, as
// given; empty for the default), so a CLI process can point a client at the
// running server's address (config.LocalBaseURLFor), not only its port. Same
// lifecycle and reader rules as PortFile.
type HostFile struct {
	runtimeFile
}

// NewHostFile creates a host file handle for the given config directory.
func NewHostFile(configDir string) *HostFile {
	return &HostFile{runtimeFile{path: filepath.Join(configDir, hostFileName)}}
}

// Write records the listen host. Empty is valid: the default host.
func (hf *HostFile) Write(host string) error {
	return hf.write(host)
}

// Read returns the recorded listen host.
func (hf *HostFile) Read() (string, error) {
	return hf.read()
}

// Remove deletes the host file. A missing file is not an error.
func (hf *HostFile) Remove() error {
	return hf.remove()
}
