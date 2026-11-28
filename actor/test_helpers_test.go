package actor_test

import (
	"crypto/rand"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	. "github.com/vladopajic/go-actor/actor"
)

func Test_Suite(t *testing.T) {
	t.Parallel()

	// Test when actor is created with default constructor (New)
	TestSuite(t, func() Actor { return New(newWorker()) })

	// Test when actor is not created with default constructor
	TestSuite(t, func() Actor { return Idle() })

	// Test when actor is not created with default constructor
	TestSuite(t, Noop)
}

func Test_AssertWorkerEndSig(t *testing.T) {
	t.Parallel()

	// Test with worker
	AssertWorkerEndSig(t, newWorker())

	// Test with actor
	AssertWorkerEndSig(t, New(newWorker()))

	var nilWorker Worker = (*worker)(nil)
	for _, aw := range []any{nil, (*ActorImpl)(nil), nilWorker, New(nil), New(nilWorker)} {
		tw := &tWrapper{T: t}
		AssertWorkerEndSig(tw, aw)
		assert.True(t, tw.hadError)
	}

	// Test expected to fail because worker didn't return end signal
	tw := &tWrapper{T: t}
	AssertWorkerEndSig(tw, NewWorker(func(Context) WorkerStatus { return WorkerContinue }))
	assert.True(t, tw.hadError)
}

func Test_AssertStartStopAtRandom(t *testing.T) {
	t.Parallel()

	AssertStartStopAtRandom(t, New(newWorker()))
	AssertStartStopAtRandom(t, Noop())

	for _, a := range []Actor{nil, (*ActorImpl)(nil)} {
		tw := &tWrapper{T: t}
		AssertStartStopAtRandom(tw, a)
		assert.True(t, tw.hadError)
	}
}

func Test_RandInt32WithReader(t *testing.T) {
	t.Parallel()

	v := make(map[int32]struct{})
	for range 10000 {
		v[RandInt32WithReader(t, rand.Reader)] = struct{}{}
	}

	assert.GreaterOrEqual(t, len(v), 1000) // should have at least 1000 unique elements

	reader := io.MultiReader(strings.NewReader("\x01\x02"), strings.NewReader("\x03\x04"))
	assert.Equal(t, int32(0x01020304), RandInt32WithReader(t, reader))

	tb := &fatalTB{T: t}
	for _, reader := range []io.Reader{errReader{}, strings.NewReader("\x01\x02")} {
		assert.PanicsWithValue(t, "failed to read random bytes: unexpected EOF", func() {
			RandInt32WithReader(tb, reader)
		})
	}
}

type fatalTB struct{ *testing.T }

func (tb *fatalTB) Fatalf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...)) //nolint:forbidigo // Fatalf must not return.
}
