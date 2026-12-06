package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/action-state-group/capsule-emit/go/artifact"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingLog is a CheckLog whose Publish appends, then its Get fails (read
// back) or whose Publish itself fails.
type failingLog struct {
	publishErr, getErr error
}

func (l failingLog) Publish(_ context.Context, r Request, key ed25519.PrivateKey) (Publication, error) {
	rec, err := Seal(r, key)
	if err != nil {
		return Publication{}, err
	}
	return Publication{CapsuleID: rec.CapsuleID, State: "pending"}, l.publishErr
}
func (l failingLog) Get(context.Context, string) (artifact.Record, error) {
	return artifact.Record{}, l.getErr
}
func (failingLog) Entries(context.Context, func(string, artifact.Record) bool) error { return nil }
func (failingLog) Claim(context.Context, artifact.Record) (string, bool, error) {
	return "", false, errors.New("unused")
}

// A failed append is not mistaken for the read back failure after an append:
// the core carries on only for the second.
func TestCheckerTellsAFailedAppendFromAFailedReadBack(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	digest := checkSHA256Hex([]byte("a"))
	record := map[string]any{"check": "answered", "ran": true}

	c := Checker{Log: failingLog{publishErr: ErrPending}, Key: key, Operator: "o", Developer: "d"}
	_, _, err = c.SealActionRecord(t.Context(), digest, record)
	require.ErrorIs(t, err, ErrPending)
	assert.NotErrorIs(t, err, errCheckReadBack)

	c.Log = failingLog{getErr: errors.New("cancelled")}
	pub, _, err := c.SealActionRecord(t.Context(), digest, record)
	require.ErrorIs(t, err, errCheckReadBack)
	assert.NotEmpty(t, pub.CapsuleID)
}
