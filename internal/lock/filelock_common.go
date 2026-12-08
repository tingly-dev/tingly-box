package lock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrLocked is what TryLock returns when another process holds the lock: the
// one failure that means "an instance is already running". Callers tell it
// apart from the others (an unusable config directory, a full disk) with
// errors.Is, because only a held lock calls for focusing or taking over the
// running instance.
var ErrLocked = errors.New("lock already held: server may already be running")

// ensureLockDir creates the directory the lock file lives in. A first launch
// reaches TryLock before anything has created the config directory (the GUI
// takes the lock first so a second launch never opens the running instance's
// database), and opening the lock file in a missing directory fails with
// "no such file or directory". 0700 matches how AppConfig creates the
// directory.
func (fl *FileLock) ensureLockDir() error {
	if err := os.MkdirAll(filepath.Dir(fl.lockFile), 0o700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}
	return nil
}

// GetLockFilePath returns the lock file path for debugging purposes.
func (fl *FileLock) GetLockFilePath() string {
	return fl.lockFile
}

// WritePort records the port the running server is listening on. It is a
// runtime artifact tied to this lock's lifetime: written after TryLock and
// removed by Unlock (or RemoveRuntimeFiles on the stopping side).
func (fl *FileLock) WritePort(port int) error {
	return fl.portFile.Write(port)
}

// ReadPort returns the port recorded by the running server. Callers must gate
// on IsLocked() and treat any error as "port unknown" (fall back to config).
func (fl *FileLock) ReadPort() (int, error) {
	return fl.portFile.Read()
}

// WriteVersion records the running server's build version. Same lifetime
// rules as WritePort.
func (fl *FileLock) WriteVersion(version string) error {
	return fl.versionFile.Write(version)
}

// ReadVersion returns the version recorded by the running server. Callers
// must gate on IsLocked() and treat any error as "version unknown" — servers
// started by builds predating version recording never wrote one.
func (fl *FileLock) ReadVersion() (string, error) {
	return fl.versionFile.Read()
}

// WriteHost records the host the running server listens on (--host, as
// given; empty for the default). Same lifetime rules as WritePort.
func (fl *FileLock) WriteHost(host string) error {
	return fl.hostFile.Write(host)
}

// ReadHost returns the listen host recorded by the running server. Callers
// must gate on IsLocked() and treat any error as "host unknown" (a server
// predating host recording): the default listen host.
func (fl *FileLock) ReadHost() (string, error) {
	return fl.hostFile.Read()
}

// RemoveRuntimeFiles deletes every runtime artifact tied to this lock (port,
// version and host files). Unlock already does this for the lock holder; the stop
// command uses it to clean up after a server that was killed without
// releasing the lock itself. Adding a new runtime artifact means adding it
// here (and to the per-platform constructors) so no removal site is missed.
func (fl *FileLock) RemoveRuntimeFiles() error {
	portErr := fl.portFile.Remove()
	if err := fl.versionFile.Remove(); err != nil {
		return err
	}
	if err := fl.hostFile.Remove(); err != nil {
		return err
	}
	return portErr
}

// readPIDFile reads a PID from the first line of the file at path.
// label names the file kind ("lock file" on Unix, "PID file" on Windows)
// in error messages.
func readPIDFile(path, label string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("failed to read %s: %w", label, err)
	}

	if len(data) == 0 {
		return 0, fmt.Errorf("%s is empty", label)
	}

	pidStr, _, _ := strings.Cut(string(data), "\n")
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		return 0, fmt.Errorf("invalid PID in %s: %w", label, err)
	}

	return pid, nil
}
