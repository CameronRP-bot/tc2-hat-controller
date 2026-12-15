package comms

import (
	"github.com/TheCacophonyProject/go-config"
)

type CommsConfig struct {
	config.Comms

	UartTxPin string
	BaudRate  int

	// TrapConfig is how the output acts on classifications, whichever it is.
	TrapConfig config.Trap

	// LowPowerMode is set when the RP2040 does the recording rather than the Raspberry Pi.
	// The Pi is then only on now and then, so it doesn't enable the trap.
	LowPowerMode bool
}

// migrateLegacyCommsConfig moves trap settings an older config file has in the comms section to
// where they are now. This writes the config file, so it is done once at startup rather than
// each time the config is parsed to look for changes.
func migrateLegacyCommsConfig(configDir string) {
	conf, err := config.New(configDir)
	if err != nil {
		log.Errorf("Error loading config to migrate the trap settings: %v", err)
		return
	}
	if migrated, err := conf.MigrateLegacyComms(); err != nil {
		log.Errorf("Error migrating the trap settings out of the comms section: %v", err)
	} else if migrated {
		log.Info("Moved the trap settings in the comms section to where they are now.")
	}
}

func ParseCommsConfig(configDir string) (*CommsConfig, error) {
	conf, err := config.New(configDir)
	if err != nil {
		return nil, err
	}

	c := config.DefaultComms()
	if err := conf.Unmarshal(config.CommsKey, &c); err != nil {
		return nil, err
	}

	gpio := config.DefaultGPIO()
	if err := conf.Unmarshal(config.GPIOKey, &gpio); err != nil {
		return nil, err
	}

	trap := config.DefaultTrap()
	if err := conf.Unmarshal(config.TrapKey, &trap); err != nil {
		return nil, err
	}

	// A zero or negative duration would mean the trap is never enabled (or never protected),
	// so fall back to the default instead.
	defaults := config.DefaultTrap()
	if trap.TrapDuration <= 0 {
		log.Warnf("Invalid trap-duration '%s', using default of '%s'", trap.TrapDuration, defaults.TrapDuration)
		trap.TrapDuration = defaults.TrapDuration
	}
	if trap.ProtectDuration <= 0 {
		log.Warnf("Invalid protect-duration '%s', using default of '%s'", trap.ProtectDuration, defaults.ProtectDuration)
		trap.ProtectDuration = defaults.ProtectDuration
	}

	recorder := config.DefaultThermalRecorder()
	if err := conf.Unmarshal(config.ThermalRecorderKey, &recorder); err != nil {
		return nil, err
	}

	return &CommsConfig{
		Comms:        c,
		UartTxPin:    gpio.UartTx,
		TrapConfig:   trap,
		LowPowerMode: recorder.UseLowPowerMode,
	}, nil
}
