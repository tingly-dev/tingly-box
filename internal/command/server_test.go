package command

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/internal/app"
	"github.com/tingly-dev/tingly-box/internal/lock"
)

// TestServerManagerStopWithoutStart tests stopping a server that was never started
func TestServerManagerStopWithoutStart(t *testing.T) {
	// A subdirectory: the server keeps embedded Projects' data beside the
	// config dir ("<config dir>-project"), and both must go with the test.
	tempDir := filepath.Join(t.TempDir(), "config")

	appManager, err := app.NewAppManager(tempDir)
	if err != nil {
		t.Fatalf("Failed to create app manager: %v", err)
	}
	t.Cleanup(func() { _ = appManager.GetGlobalConfig().CloseStores() })

	serverManager := app.NewServerManager(appManager.AppConfig())

	// Stop without starting should not fail
	err = serverManager.Stop()
	if err != nil {
		t.Errorf("Stop without start should not fail, got: %v", err)
	}
}

// TestFileLockIntegration tests that file locks work correctly with server lifecycle
func TestFileLockIntegration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "tingly-test-filelock-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	_, err = app.NewAppManager(tempDir)
	if err != nil {
		t.Fatalf("Failed to create app manager: %v", err)
	}

	fileLock := lock.NewFileLock(tempDir)

	t.Run("File lock not acquired initially", func(t *testing.T) {
		if fileLock.IsLocked() {
			t.Error("File lock should not be locked initially")
		}
	})

	t.Run("Acquire and release file lock", func(t *testing.T) {
		err := fileLock.TryLock()
		if err != nil {
			t.Fatalf("Failed to acquire lock: %v", err)
		}

		if !fileLock.IsLocked() {
			t.Error("File lock should be locked after TryLock")
		}

		err = fileLock.Unlock()
		if err != nil {
			t.Fatalf("Failed to release lock: %v", err)
		}

		if fileLock.IsLocked() {
			t.Error("File lock should not be locked after Unlock")
		}
	})

	t.Run("Acquire lock twice fails", func(t *testing.T) {
		err := fileLock.TryLock()
		if err != nil {
			t.Fatalf("Failed to acquire lock: %v", err)
		}
		defer fileLock.Unlock()

		// Try to acquire again - should fail
		err = fileLock.TryLock()
		if err == nil {
			t.Error("Expected error when acquiring lock twice")
		}
	})
}

// TestServerPortConfiguration tests port configuration persistence
func TestServerPortConfiguration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "tingly-test-port-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	t.Run("Set and get server port", func(t *testing.T) {
		appManager, err := app.NewAppManager(tempDir)
		if err != nil {
			t.Fatalf("Failed to create app manager: %v", err)
		}

		testPort := 12580
		err = appManager.AppConfig().SetServerPort(testPort)
		if err != nil {
			t.Fatalf("Failed to set server port: %v", err)
		}

		if appManager.GetGlobalConfig().GetServerPort() != testPort {
			t.Errorf("Expected port %d, got %d", testPort, appManager.GetGlobalConfig().GetServerPort())
		}
	})

	t.Run("Runtime port prefers port file while server is running", func(t *testing.T) {
		appManager, err := app.NewAppManager(tempDir)
		if err != nil {
			t.Fatalf("Failed to create app manager: %v", err)
		}

		configPort := appManager.GetGlobalConfig().GetServerPort()

		// No server running: falls back to the configured port even if a
		// stale port file exists.
		portFile := lock.NewPortFile(tempDir)
		if err := portFile.Write(23456); err != nil {
			t.Fatalf("Failed to write port file: %v", err)
		}
		if got := appManager.GetRuntimeServerPort(); got != configPort {
			t.Errorf("Expected configured port %d when server is not running, got %d", configPort, got)
		}

		// Server running (lock held): the port file wins. A real server takes
		// the lock first and only then writes its port file — TryLock drops
		// runtime files left by a dead predecessor, so the stale one above
		// must not survive it and is rewritten the way a starting server does.
		fileLock := lock.NewFileLock(tempDir)
		if err := fileLock.TryLock(); err != nil {
			t.Fatalf("Failed to acquire lock: %v", err)
		}
		defer fileLock.Unlock()

		if err := portFile.Write(23456); err != nil {
			t.Fatalf("Failed to write port file: %v", err)
		}
		if got := appManager.GetRuntimeServerPort(); got != 23456 {
			t.Errorf("Expected runtime port 23456, got %d", got)
		}

		// Port file gone while running: falls back to configured port.
		if err := portFile.Remove(); err != nil {
			t.Fatalf("Failed to remove port file: %v", err)
		}
		if got := appManager.GetRuntimeServerPort(); got != configPort {
			t.Errorf("Expected configured port %d after port file removal, got %d", configPort, got)
		}
	})

	t.Run("Port persists when explicitly saved", func(t *testing.T) {
		// First instance: set port
		appManager1, err := app.NewAppManager(tempDir)
		if err != nil {
			t.Fatalf("Failed to create first app manager: %v", err)
		}

		testPort := 12582
		err = appManager1.AppConfig().SetServerPort(testPort)
		if err != nil {
			t.Fatalf("Failed to set server port: %v", err)
		}

		// Verify it was set
		if appManager1.GetGlobalConfig().GetServerPort() != testPort {
			t.Errorf("Expected port %d, got %d", testPort, appManager1.GetGlobalConfig().GetServerPort())
		}

		// Note: Port persistence is handled by config file, not by SaveConfig
		// The test just verifies that SetServerPort works within the same instance
	})
}

// A free lock does not guarantee that the previous listener is gone.
func TestWaitForStartPortDuringListenerShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	timer := time.AfterFunc(150*time.Millisecond, func() { _ = listener.Close() })
	defer timer.Stop()
	if err := waitForStartPort(port); err != nil {
		t.Fatal(err)
	}
}
