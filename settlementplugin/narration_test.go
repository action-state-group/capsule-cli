package settlementplugin

import (
	"testing"

	"github.com/action-state-group/capsule-cli/settlement"
	"github.com/stretchr/testify/assert"
)

func TestASettlementSaysItsWorstState(t *testing.T) {
	of := func(states ...string) settlement.Result {
		var r settlement.Result
		for _, s := range states {
			r.Settlements = append(r.Settlements, settlement.Settlement{PaymentState: s})
		}
		return r
	}
	assert.Equal(t, "say.settlement.terms_only", settlementKey(of()))
	assert.Equal(t, "say.settlement.agreed", settlementKey(of(settlement.PaymentAgreed)))
	assert.Equal(t, "say.settlement.one_side", settlementKey(of(settlement.PaymentAgreed, settlement.PaymentPayeeStated)))
	assert.Equal(t, "say.settlement.unjoined", settlementKey(of(settlement.PaymentPayerStated, settlement.PaymentUnjoined)))
	assert.Equal(t, "say.settlement.mismatch", settlementKey(of(settlement.PaymentUnjoined, settlement.PaymentMismatch, settlement.PaymentAgreed)))
}
