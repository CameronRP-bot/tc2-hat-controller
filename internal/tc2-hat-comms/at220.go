package comms

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/TheCacophonyProject/event-reporter/v3/eventclient"
	"github.com/TheCacophonyProject/tc2-hat-controller/serialhelper"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"periph.io/x/conn/v3/gpio"
	"periph.io/x/conn/v3/gpio/gpioreg"
	"periph.io/x/host/v3"
)

// CommsOutAT220 reads the data packs a Gen2/Gen3 AT220 trap sends on its remote comms port.
const CommsOutAT220 = "at220"

const (
	at220BaudRate  = 115200
	at220PackBytes = 44

	// How long to hold the trap's request line high waiting for a pack. The trap looks at the
	// line about every 1.27 s and sends the pack about 1 s after it sees it high.
	at220RequestTimeout = 10 * time.Second
)

// at220UploadNow is the Why codes whose events are uploaded straight away rather than with
// the next regular upload: a pack that was asked for, a catch or the trap going off, and
// faults.
var at220UploadNow = map[byte]bool{
	2: true, 13: true, // Device request (manual request)
	5: true, 6: true, 10: true, 14: true, // Rat or possum caught, trap slipped, chipped cat
	8: true, 9: true, // Fault: timeout, low battery
}

// uploadNow asks event-reporter to send the queued events now.
func uploadNow() {
	if err := eventclient.UploadEvents(); err != nil {
		log.Errorf("Failed to request an events upload: %v", err)
	}
}

// at220Service is the DBus service (org.cacophony.trap) for asking the trap for a pack.
type at220Service struct {
	pin gpio.PinOut // The Pi's UART TX, which is the trap's pack request line.

	mu    sync.Mutex    // One request at a time.
	packs chan struct{} // A pack has been read and its event added.
}

// RequestPack asks the trap for a data pack by holding its request line high and waits for it.
// The pack's event is uploaded straight away, as for any pack that was asked for.
func (s *at220Service) RequestPack() *dbus.Error {
	s.mu.Lock()
	defer s.mu.Unlock()

	select { // Forget packs from before this request.
	case <-s.packs:
	default:
	}

	log.Info("Requesting a data pack from the trap.")
	if err := s.pin.Out(gpio.High); err != nil {
		return trapDbusErr(fmt.Errorf("failed to set the request line high: %v", err))
	}
	var timedOut bool
	select {
	case <-s.packs:
	case <-time.After(at220RequestTimeout):
		timedOut = true
	}
	if err := s.pin.Out(gpio.Low); err != nil {
		log.Errorf("Failed to set the request line low: %v", err)
	}
	if timedOut {
		err := eventclient.AddEvent(eventclient.Event{
			Timestamp: time.Now(),
			Type:      "at220CommsLost",
			Details: map[string]interface{}{
				"reason":          "no data pack from the trap after a request",
				"timeout-seconds": int(at220RequestTimeout.Seconds()),
			},
		})
		if err != nil {
			log.Errorf("Failed to add AT220 comms lost event: %v", err)
		}
		uploadNow()
		return trapDbusErr(fmt.Errorf("no data pack from the trap after %s", at220RequestTimeout))
	}
	return nil
}

// startAT220Service exports the service onto the system bus.
func startAT220Service(s *at220Service) error {
	conn, err := dbus.SystemBus()
	if err != nil {
		return err
	}
	reply, err := conn.RequestName(trapDbusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return errors.New("name already taken")
	}
	if err := conn.Export(s, trapDbusPath, trapDbusName); err != nil {
		return err
	}
	return conn.Export(introspect.NewIntrospectable(&introspect.Node{
		Interfaces: []introspect.Interface{{Name: trapDbusName, Methods: introspect.Methods(s)}},
	}), trapDbusPath, "org.freedesktop.DBus.Introspectable")
}

// at220Pack is a data pack from the trap: `$2C<88 hex chars>*<CRC, 4 hex chars>`.
type at220Pack struct {
	Data []byte // The 44 data bytes.
}

var at220Why = map[byte]string{
	0: "Unknown", 1: "Power on", 2: "Device request, Trap set", 3: "Wi-Fi test", 4: "Button press",
	5: "Rat caught", 6: "Possum caught", 7: "Reset, trap set again", 8: "Fault: timeout",
	9: "Fault: low battery", 10: "Trap slipped", 11: "Night", 12: "Dawn",
	13: "Device request, Trap not set", 14: "Chipped cat detected", 15: "Disarmed (set disarm 1)",
	16: "Armed again (set disarm 0)", 17: "Disarmed by trap enable (pin 5)",
	18: "Armed again by trap enable (pin 5)",
}

func (p *at220Pack) u16(i int) int { return int(p.Data[i])<<8 | int(p.Data[i+1]) }

// eventDetails is what is reported for the pack. Byte numbers are those in the trap's data pack
// description. Values are as sent, except the battery (volts) and the eye readings (12-bit).
func (p *at220Pack) eventDetails(raw string) map[string]interface{} {
	d := p.Data
	why := fmt.Sprintf("Unknown (%d)", d[1])
	if name, ok := at220Why[d[1]]; ok {
		why = name
	}
	return map[string]interface{}{
		"pack":              raw,
		"why":               int(d[1]),
		"why-name":          why,
		"sequence":          int(d[2]),
		"format":            int(d[3]),
		"firmware":          fmt.Sprintf("%d.%d", d[4], d[0x15]),
		"serial-number":     int(d[5])<<16 | p.u16(6),
		"features":          int(d[8]),
		"event-or-error":    int(d[9]),
		"boot-count":        int(d[0x0A]),
		"last-reset-reason": int(d[0x0B]),
		"bar-state":         int(d[0x0C]),
		"pump-state":        int(d[0x0D]),
		"eye-status":        int(d[0x0E]),
		"battery-voltage":   float64(d[0x0F]) / 10,
		"eye-1-dark":        int(d[0x10]) * 16,
		"eye-1-lit":         int(d[0x11]) * 16,
		"eye-2-dark":        int(d[0x12]) * 16,
		"eye-2-lit":         int(d[0x13]) * 16,
		"last-night-length": int(d[0x14]) * 256, // seconds
		"disarm-source":     int(d[0x17]),
		"life-cycles":       p.u16(0x18),
		"night-count":       p.u16(0x1A),
		"last-release-ms":   p.u16(0x1C),
		"run-on-ms":         p.u16(0x1E),
		"bar-cycles":        int(d[0x20]),
		"eye-triggers":      int(d[0x21]),
		"possums":           int(d[0x22]),
		"active-minutes":    int(d[0x23]),
		"pump-cycles":       p.u16(0x26),
	}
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

	service := &at220Service{pin: txPin, packs: make(chan struct{}, 1)}
	if err := startAT220Service(service); err != nil {
		return fmt.Errorf("failed to start the DBus service: %v", err)
	}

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
		pack, err := parseAT220Pack(text)
		if err != nil {
			log.Warnf("AT220 pack not valid: %v", err)
			continue
		}
		now := time.Now()
		raw := strings.ToUpper(hex.EncodeToString(pack.Data))
		if err := at220Packs.Add(at220HistoryEntry{Time: now, Raw: raw}); err != nil {
			log.Errorf("Failed to save AT220 pack to the history: %v", err)
		}
		err = eventclient.AddEvent(eventclient.Event{
			Timestamp: now,
			Type:      "at220Pack",
			Details:   pack.eventDetails(raw),
		})
		if err != nil {
			log.Errorf("Failed to add AT220 pack event: %v", err)
		} else if at220UploadNow[pack.Data[1]] {
			uploadNow()
		}
		select {
		case service.packs <- struct{}{}:
		default:
		}
	}
	return fmt.Errorf("serial port closed")
}
