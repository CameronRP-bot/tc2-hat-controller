package comms

import (
	"testing"
	"time"
)

func TestLockoutMinuteFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"unset", "", time.Minute},
		{"seconds", "10", 10 * time.Second},
		{"fraction", "0.5", 500 * time.Millisecond},
		{"zero", "0", time.Minute},
		{"negative", "-3", time.Minute},
		{"not a number", "soon", time.Minute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(lockoutMinuteEnv, tt.value)
			if got := lockoutMinuteFromEnv(); got != tt.want {
				t.Errorf("lockoutMinuteFromEnv() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMinutesSince(t *testing.T) {
	defer func(m time.Duration) { lockoutMinute = m }(lockoutMinute)

	lockoutMinute = time.Minute
	if got := minutesSince(time.Now().Add(-90 * time.Second)); got < 1.49 || got > 1.51 {
		t.Errorf("with 60s minutes, 90s ago is %v minutes, want 1.5", got)
	}
	lockoutMinute = 10 * time.Second
	if got := minutesSince(time.Now().Add(-25 * time.Second)); got < 2.49 || got > 2.51 {
		t.Errorf("with 10s minutes, 25s ago is %v minutes, want 2.5", got)
	}
}
