package actor

import (
	"crypto/rand"
	"io"
	"testing"

	"github.com/vladopajic/go-actor/actor/internal/nilcheck"
)

// TestSuite is test helper function that tests all basic actor functionality.
//
// Deprecated: use actortest.AssertStartStopAtRandom or actortest.AssertWorkerEndSig from
// github.com/vladopajic/go-actor/actor/actortest.
//
//nolint:tparallel // this is helper to test case (lint fake positive)
func TestSuite(t *testing.T, fact func() Actor) {
	t.Helper()

	t.Run("start stop", func(t *testing.T) {
		t.Parallel()

		AssertStartStopAtRandom(t, fact())
	})

	t.Run("worker end signal", func(t *testing.T) {
		t.Parallel()

		AssertWorkerEndSig(t, fact())
	})
}

// AssertStartStopAtRandom is test helper that starts and stops actor repeatedly, which
// will catch potential panic, race conditions, or some other issues.
//
// Deprecated: use actortest.AssertStartStopAtRandom from
// github.com/vladopajic/go-actor/actor/actortest.
func AssertStartStopAtRandom(tb testing.TB, a Actor) {
	tb.Helper()

	if nilcheck.IsNil(a) {
		tb.Error("actor should not be nil")
		return
	}

	for range 1000 {
		if randInt32(tb)%2 == 0 {
			a.Start()
		} else {
			a.Stop()
		}
	}

	// Make sure that actor is stopped when exiting
	a.Stop()
}

// AssertWorkerEndSig test asserts that worker will respond to context.Done() signal.
//
// Deprecated: use actortest.AssertWorkerEndSig from
// github.com/vladopajic/go-actor/actor/actortest.
func AssertWorkerEndSig(tb testing.TB, aw any) {
	tb.Helper()

	AssertWorkerEndSigAfterIterations(tb, aw, 1)
}

// AssertWorkerEndSigAfterIterations test asserts that worker will respond
// to context.Done() signal after specified iterations count.
//
// Deprecated: use actortest.AssertWorkerEndSigAfterIterations from
// github.com/vladopajic/go-actor/actor/actortest.
func AssertWorkerEndSigAfterIterations(tb testing.TB, aw any, iterations int) {
	tb.Helper()

	if nilcheck.IsNil(aw) {
		tb.Error("actor or worker should not be nil")
		return
	}

	var w Worker

	if a, ok := aw.(*actor); ok {
		w = a.worker
	} else if ww, ok := aw.(Worker); ok {
		w = ww
	} else {
		tb.Skip("couldn't test worker end sig")
		return
	}

	if nilcheck.IsNil(w) {
		tb.Error("worker should be initialized")
		return
	}

	for range iterations {
		status := w.DoWork(ContextEnded())
		if status == WorkerEnd {
			return
		}
	}

	tb.Error("worker should end when context has ended")
}

func randInt32(tb testing.TB) int32 {
	tb.Helper()
	return randInt32WithReader(tb, rand.Reader)
}

func randInt32WithReader(tb testing.TB, randReader io.Reader) int32 {
	tb.Helper()

	const byteSize = 4

	b := make([]byte, byteSize)

	if _, err := io.ReadFull(randReader, b); err != nil {
		tb.Fatalf("failed to read random bytes: %v", err)
	}

	result := int32(0)
	for i := range byteSize {
		result <<= 8
		result += int32(b[i])
	}

	return result
}
