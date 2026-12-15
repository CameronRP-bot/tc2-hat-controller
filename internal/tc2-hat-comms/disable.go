package comms

import (
	"fmt"
	"sync"
	"time"

	goconfig "github.com/TheCacophonyProject/go-config"
	"github.com/TheCacophonyProject/tc2-hat-controller/serialhelper"
	"periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/host/v3"
)

// Turning comms off (or changing its output) must leave a trap disabled, not as it last was:
// a simple output's pin high, or a trap enabled until its last ENABLE runs out. The running
// output registers what disables it, which is done before this process exits for the change
// in config, and a process started with comms disabled does the same, in case it was never
// done (the camera lost power or crashed while the trap was enabled).

// disableTimeout is the longest that disabling a trap is waited for.
const disableTimeout = 15 * time.Second

var (
	disableMu     sync.Mutex
	disableOutput func()

	// shutdownMu guards shuttingDown. An output holds it for reading while it enables its
	// trap; shutting down takes it for writing, so it waits for any enable in progress and
	// no enable can start after the trap has been disabled for exit.
	shutdownMu   sync.RWMutex
	shuttingDown bool
)

// whileNotShuttingDown runs f, which enables the trap, unless the service is shutting down
// to disable it. It reports whether f ran.
func whileNotShuttingDown(f func()) bool {
	shutdownMu.RLock()
	defer shutdownMu.RUnlock()
	if shuttingDown {
		return false
	}
	f()
	return true
}

// setDisableOutput sets what disables the running output's trap, or clears it.
func setDisableOutput(disable func()) {
	disableMu.Lock()
	defer disableMu.Unlock()
	disableOutput = disable
}

// outputOf is the comms output by its current name.
func outputOf(c *goconfig.Comms) string {
	return goconfig.NormaliseCommsOut(c.CommsOut)
}

// isTrapOutput is whether the output controls a trap, which needs disabling when it stops.
func isTrapOutput(output string) bool {
	return output == goconfig.CommsOutTrapControl || output == goconfig.CommsOutSimple
}

// needsDisableBeforeExit is whether the trap must be disabled before this service exits when
// the config file changes from old to new (systemd then restarts it with the new config). That
// is the case when old was running an output that controls a trap and new either turns comms
// off or switches to a different output, as nothing would disable the trap afterwards. Any
// other change (such as the species) just restarts the same output, which sets the trap's
// state again on startup, so no disable is needed.
func needsDisableBeforeExit(old, new *CommsConfig) bool {
	if !old.Enable || !isTrapOutput(outputOf(&old.Comms)) {
		return false
	}
	return !new.Enable || outputOf(&new.Comms) != outputOf(&old.Comms)
}

// disableBeforeExit disables the running output's trap, waiting up to disableTimeout.
func disableBeforeExit() {
	// Waits for any enable in progress, and stops the output from sending any more.
	shutdownMu.Lock()
	shuttingDown = true
	shutdownMu.Unlock()

	disableMu.Lock()
	disable := disableOutput
	disableMu.Unlock()
	if disable == nil {
		return
	}
	log.Info("Comms is being turned off or changed, disabling the trap first.")
	runWithTimeout(disable)
}

// disableAtStart disables the trap of the output that comms was last set to, when it starts
// with comms disabled. It is best effort: nothing may be connected.
func disableAtStart(config *CommsConfig) {
	output := outputOf(&config.Comms)
	if !isTrapOutput(output) {
		return
	}
	log.Infof("Comms is disabled, making sure the %s trap is disabled.", output)
	runWithTimeout(func() {
		var err error
		if output == goconfig.CommsOutSimple {
			err = setSimplePinLow(config.UartTxPin)
		} else {
			err = disableTrapOverUART()
		}
		if err != nil {
			log.Warnf("Couldn't make sure the trap is disabled: %v", err)
		}
	})
}

// runWithTimeout runs f, giving up waiting for it after disableTimeout.
func runWithTimeout(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(disableTimeout):
		log.Warn("Timed out waiting for the trap to be disabled.")
	}
}

// setSimplePinLow drives the simple output's pin low.
func setSimplePinLow(pinName string) error {
	if _, err := host.Init(); err != nil {
		return fmt.Errorf("failed to initialize periph: %v", err)
	}
	pin := gpioreg.ByName(pinName)
	if pin == nil {
		return fmt.Errorf("failed to find out pin '%s'", pinName)
	}
	return pin.Out(gpio.Low)
}

// disableTrapOverUART opens the UART (trap control is always at 9600 baud), sends the trap
// DISABLE and closes it.
func disableTrapOverUART() error {
	port, err := serialhelper.OpenSerial(gpio.High, gpio.Low, 9600)
	if err != nil {
		return fmt.Errorf("failed to open serial port: %v", err)
	}
	defer port.Close()
	messenger := NewTrapMessenger(port)
	messenger.Start()
	if _, err := messenger.SetEnable(false); err != nil {
		return fmt.Errorf("failed to disable the trap: %v", err)
	}
	return nil
}

// blockUntilExit blocks forever. An output that finds the service is shutting down calls it
// instead of returning, as returning would close the port that the trap is disabled over.
func blockUntilExit() {
	select {}
}
