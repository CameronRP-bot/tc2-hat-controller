package comms

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/TheCacophonyProject/tc2-hat-controller/serialhelper"
	"periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/host/v3"
)

// CommsOutAT220 reads the data packs a Gen2/Gen3 AT220 trap sends on its remote comms port.
const CommsOutAT220 = "at220"

const (
	at220BaudRate  = 115200
	at220PackBytes = 44
)

// at220Pack is a data pack from the trap: `$2C<88 hex chars>*<CRC, 4 hex chars>`.
type at220Pack struct {
	Data []byte // The 44 data bytes.
}

// crc16CCITT is CRC16-CCITT (polynomial 0x1021, start 0xFFFF).
func crc16CCITT(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// parseAT220Pack checks the framing and CRC of one line (without its CR LF).
func parseAT220Pack(line string) (*at220Pack, error) {
	// The trap's UART turning on can put stray bytes in front of the '$'.
	start := strings.Index(line, "$")
	if start < 0 {
		return nil, fmt.Errorf("missing '$' start")
	}
	line = strings.TrimSpace(line[start:])
	body, crcHex, ok := strings.Cut(line[1:], "*")
	if !ok {
		return nil, fmt.Errorf("missing '*' before CRC")
	}
	if len(body) != 2+at220PackBytes*2 {
		return nil, fmt.Errorf("unexpected length %d", len(body))
	}
	if !strings.HasPrefix(body, "2C") {
		return nil, fmt.Errorf("unexpected length byte %s", body[:2])
	}
	data, err := hex.DecodeString(body[2:])
	if err != nil {
		return nil, fmt.Errorf("bad hex: %v", err)
	}
	crc, err := hex.DecodeString(crcHex)
	if err != nil || len(crc) != 2 {
		return nil, fmt.Errorf("bad CRC '%s'", crcHex)
	}
	got := uint16(crc[1])<<8 | uint16(crc[0]) // Sent low byte first.
	if want := crc16CCITT(data); got != want {
		return nil, fmt.Errorf("CRC mismatch: got %04X, want %04X", got, want)
	}
	return &at220Pack{Data: data}, nil
}

// stripNULs removes the 0x00 bytes the UART reads while the trap's TX line is low (its UART is
// off between packs), and says how many there were.
func stripNULs(s string) (string, int) {
	n := strings.Count(s, "\x00")
	if n == 0 {
		return s, 0
	}
	return strings.ReplaceAll(s, "\x00", ""), n
}

// processAT220 prints every pack the trap sends. It doesn't act on them yet.
func processAT220(config *CommsConfig) error {
	log.Infof("Reading AT220 data packs at %d baud.", at220BaudRate)
	port, err := serialhelper.OpenSerial(gpio.High, gpio.Low, at220BaudRate)
	if err != nil {
		return fmt.Errorf("failed to open serial port: %v", err)
	}
	defer port.Close()

	// The Pi's UART TX is the trap's RX, which is a plain digital input where high asks for a
	// pack. An idle UART line is high, so the trap would send a pack every few seconds. Take
	// the pin off the UART and hold it low so the trap only sends packs when events happen.
	// The UART's RX pin is separate and is still used to read the packs.
	if _, err := host.Init(); err != nil {
		return fmt.Errorf("failed to initialize periph: %v", err)
	}
	txPin := gpioreg.ByName(config.UartTxPin)
	if txPin == nil {
		return fmt.Errorf("failed to find TX pin '%s'", config.UartTxPin)
	}
	if err := txPin.Out(gpio.Low); err != nil {
		return fmt.Errorf("failed to hold TX pin low: %v", err)
	}
	log.Infof("Holding pin '%s' low so the trap only sends packs on events.", config.UartTxPin)

	for line := range port.Lines {
		text, nuls := stripNULs(string(line))
		if nuls > 0 {
			log.Debugf("Ignored %d NUL bytes read from the trap's port.", nuls)
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		// %q shows any other stray bytes around the pack.
		log.Infof("AT220 pack: %q", text)
		if _, err := parseAT220Pack(text); err != nil {
			log.Warnf("AT220 pack not valid: %v", err)
		}
	}
	return fmt.Errorf("serial port closed")
}
