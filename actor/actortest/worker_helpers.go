package actortest

import (
	"testing"

	"github.com/vladopajic/go-actor/actor"
	"github.com/vladopajic/go-actor/actor/internal/nilcheck"
)

// AssertWorkerEndSig test asserts that worker will respond to context.Done() signal.
// It blocks until DoWork returns, even if the worker ignores the ended context.
func AssertWorkerEndSig(tb testing.TB, w actor.Worker) {
	tb.Helper()

	AssertWorkerEndSigAfterIterations(tb, w, 1)
}

// AssertWorkerEndSigAfterIterations test asserts that worker will respond
// to context.Done() signal after specified iterations count.
// Each iteration blocks until DoWork returns, even if the worker ignores the
// ended context. The iteration limit only counts completed calls.
func AssertWorkerEndSigAfterIterations(tb testing.TB, w actor.Worker, iterations int) {
	tb.Helper()

	if nilcheck.IsNil(w) {
		tb.Error("worker should be initialized")
		return
	}

	if iterations < 1 {
		tb.Error("iterations should be >= 1")
		return
	}

	for range iterations {
		status := w.DoWork(actor.ContextEnded())
		if status == actor.WorkerEnd {
			return
		}
	}

	tb.Error("worker should end when context has ended")
}
