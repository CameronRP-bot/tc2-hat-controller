package comms

import "testing"

const at220Example = "$2C010F0A00250000000000020119000265020300F3000A00010000000000000000000000000000000300000000*8C2A"

func TestParseAT220Pack(t *testing.T) {
	p, err := parseAT220Pack(at220Example + "\r")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Data) != 44 || p.Data[1] != 0x0F {
		t.Fatalf("unexpected data %x", p.Data)
	}
}

func TestParseAT220PackStrayBytes(t *testing.T) {
	if _, err := parseAT220Pack("\x00\xff" + at220Example + "\r"); err != nil {
		t.Fatal(err)
	}
}

func TestParseAT220PackErrors(t *testing.T) {
	for name, line := range map[string]string{
		"bad crc":  at220Example[:len(at220Example)-4] + "8C2B",
		"no start": at220Example[1:],
		"short":    at220Example[:50],
		"empty":    "",
	} {
		if _, err := parseAT220Pack(line); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestStripNULs(t *testing.T) {
	got, n := stripNULs("\x00\x00$2C\x00\r")
	if got != "$2C\r" || n != 3 {
		t.Fatalf("got %q, %d", got, n)
	}
}

func TestAT220EventDetails(t *testing.T) {
	p, err := parseAT220Pack(at220Example)
	if err != nil {
		t.Fatal(err)
	}
	d := p.eventDetails("x")
	want := map[string]interface{}{
		"why": 15, "why-name": "Disarmed (set disarm 1)", "sequence": 10, "firmware": "37.10",
		"bar-state": 25, "battery-voltage": 10.1, "eye-2-lit": 3888, "disarm-source": 1, "pump-cycles": 3,
	}
	for k, v := range want {
		if d[k] != v {
			t.Errorf("%s = %v, want %v", k, d[k], v)
		}
	}
}

func TestAT220UploadNow(t *testing.T) {
	for why, want := range map[byte]bool{2: true, 6: true, 8: true, 4: false, 11: false, 12: false} {
		if at220UploadNow[why] != want {
			t.Errorf("why %d: upload now = %v, want %v", why, at220UploadNow[why], want)
		}
	}
}
