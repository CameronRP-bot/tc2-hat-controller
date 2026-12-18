package comms

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestAT220HistoryKeepsNewest(t *testing.T) {
	h := &at220History{path: filepath.Join(t.TempDir(), "sub", "h.jsonl"), max: 3}
	for i := 0; i < 5; i++ {
		if err := h.Add(at220HistoryEntry{Time: time.Unix(int64(i), 0), Raw: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(h.path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(data), []byte("\n"))
	if len(lines) != 3 || !bytes.Contains(lines[0], []byte(`"raw":"2"`)) || !bytes.Contains(lines[2], []byte(`"raw":"4"`)) {
		t.Fatalf("unexpected history: %s", data)
	}
}
