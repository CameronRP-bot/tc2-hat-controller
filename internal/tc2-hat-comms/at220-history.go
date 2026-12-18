package comms

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// at220HistoryPath is read by management-interface. Each line is an at220HistoryEntry as
	// JSON, oldest first.
	at220HistoryPath = "/var/lib/tc2-hat-controller/at220-history.jsonl"
	at220HistoryMax  = 100
)

// at220HistoryEntry is a pack from the trap and when it was read.
type at220HistoryEntry struct {
	Time time.Time `json:"time"`
	Raw  string    `json:"raw"` // The 44 bytes of the pack as hex.
}

type at220History struct {
	mu   sync.Mutex
	path string
	max  int
}

var at220Packs = &at220History{path: at220HistoryPath, max: at220HistoryMax}

// Add appends an entry, keeping only the newest max. The file is written to a temporary file
// and renamed, so a power cut part way through doesn't lose the history. Packs are rare, so
// rewriting the file each time is fine.
func (h *at220History) Add(entry at220HistoryEntry) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	var lines [][]byte
	if data, err := os.ReadFile(h.path); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			if len(scanner.Bytes()) > 0 {
				lines = append(lines, bytes.Clone(scanner.Bytes()))
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	lines = append(lines, line)
	if len(lines) > h.max {
		lines = lines[len(lines)-h.max:]
	}

	if err := os.MkdirAll(filepath.Dir(h.path), 0755); err != nil {
		return err
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, append(bytes.Join(lines, []byte("\n")), '\n'), 0644); err != nil {
		return err
	}
	return os.Rename(tmp, h.path)
}
