// Package wardcore runs Xray inside the iPhone app: in the Packet Tunnel
// extension (VPN mode) or in the app itself (proxy mode). gomobile turns it
// into WardCore.xcframework on the macOS build machine.
package wardcore

import (
	"errors"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"

	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
)

var (
	mu      sync.Mutex
	running *core.Instance
)

// Start runs Xray with the given JSON settings. tunFd is the system tunnel's
// file descriptor in VPN mode, or -1 in proxy mode.
func Start(config string, tunFd int) error {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		running.Close()
		running = nil
	}
	// iOS stops a tunnel extension that grows past about 50 MB.
	debug.SetMemoryLimit(32 << 20)
	debug.SetGCPercent(20)
	if tunFd >= 0 {
		if err := os.Setenv("XRAY_TUN_FD", strconv.Itoa(tunFd)); err != nil {
			return err
		}
	}
	settings, err := core.LoadConfig("json", strings.NewReader(config))
	if err != nil {
		return err
	}
	instance, err := core.New(settings)
	if err != nil {
		return err
	}
	if err := instance.Start(); err != nil {
		instance.Close()
		return err
	}
	running = instance
	return nil
}

// Stop ends Xray. Stopping twice is fine.
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if running != nil {
		running.Close()
		running = nil
	}
	debug.FreeOSMemory()
}

// Running reports whether Xray is up.
func Running() bool {
	mu.Lock()
	defer mu.Unlock()
	return running != nil
}

// Version is the Xray version inside, for the settings screen.
func Version() string { return core.Version() }

var errNoConfig = errors.New("no settings")

// Check parses settings without running them, so a bad server line is
// reported before the tunnel goes up.
func Check(config string) error {
	if strings.TrimSpace(config) == "" {
		return errNoConfig
	}
	_, err := core.LoadConfig("json", strings.NewReader(config))
	return err
}
