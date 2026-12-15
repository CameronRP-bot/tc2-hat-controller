package comms

import (
	"testing"

	goconfig "github.com/TheCacophonyProject/go-config"
	"github.com/stretchr/testify/assert"
)

func commsConfig(enable bool, out string) *CommsConfig {
	return &CommsConfig{Comms: goconfig.Comms{Enable: enable, CommsOut: out}}
}

func TestNeedsDisableBeforeExit(t *testing.T) {
	for name, test := range map[string]struct {
		old, new *CommsConfig
		want     bool
	}{
		"turned off":                 {commsConfig(true, "simple"), commsConfig(false, "simple"), true},
		"trap control turned off":    {commsConfig(true, "trap-control"), commsConfig(false, "trap-control"), true},
		"sidekick's uart turned off": {commsConfig(true, "uart"), commsConfig(false, "uart"), true},
		"output changed":             {commsConfig(true, "simple"), commsConfig(true, "trap-control"), true},
		"changed from a trap":        {commsConfig(true, "trap-control"), commsConfig(true, "at-esl"), true},
		"uart renamed":               {commsConfig(true, "uart"), commsConfig(true, "trap-control"), false},
		"another setting changed":    {commsConfig(true, "simple"), commsConfig(true, "simple"), false},
		"was off":                    {commsConfig(false, "simple"), commsConfig(true, "simple"), false},
		"at-esl turned off":          {commsConfig(true, "at-esl"), commsConfig(false, "at-esl"), false},
		"json-out turned off":        {commsConfig(true, "json-out"), commsConfig(false, "json-out"), false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, test.want, needsDisableBeforeExit(test.old, test.new))
		})
	}
}

// A config that never set comms-out has no output, so nothing is done to disable a trap at start.
func TestDisableAtStartNeedsCommsOutSet(t *testing.T) {
	assert.False(t, isTrapOutput(outputOf(&commsConfig(false, "").Comms)))
	assert.True(t, isTrapOutput(outputOf(&commsConfig(false, "simple").Comms)))
	assert.True(t, isTrapOutput(outputOf(&commsConfig(false, "uart").Comms)))
}
