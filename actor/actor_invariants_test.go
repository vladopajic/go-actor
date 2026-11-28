package actor_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	. "github.com/vladopajic/go-actor/actor"
)

// A stop requested from the combined startup callback cancels child startup.
func Test_Actor_StopDuringStart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		newChild func(onStart func(Context), onStop func()) Actor
	}{
		{"worker", func(onStart func(Context), onStop func()) Actor {
			return New(newWorker(), OptOnStart(onStart), OptOnStop(onStop))
		}},
		{"idle", func(onStart func(Context), onStop func()) Actor {
			return Idle(OptOnStart(onStart), OptOnStop(onStop))
		}},
		{"combined", func(onStart func(Context), onStop func()) Actor {
			return Combine(New(newWorker())).
				WithOptions(OptOnStartCombined(onStart), OptOnStopCombined(onStop)).
				Build()
		}},
		{"custom", func(onStart func(Context), onStop func()) Actor {
			child := Idle(OptOnStart(onStart), OptOnStop(onStop))
			return delegateActor{start: child.Start, stop: child.Stop}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			testActorStopDuringStart(t, tt.newChild)
		})
	}
}

func testActorStopDuringStart(
	t *testing.T,
	newChild func(onStart func(Context), onStop func()) Actor,
) {
	t.Helper()

	childStoppedC, onChildStop := createOnStopOption(t, 1)
	childStartedC, onChildStart := createOnStartOption(t, 1)
	child := newChild(onChildStart, onChildStop)
	t.Cleanup(child.Stop)

	combinedStoppedC, onCombinedStop := createOnStopOption(t, 1)

	var combined Actor

	combined = Combine(child).WithOptions(
		OptOnStartCombined(func(ctx Context) {
			combined.Stop()
			assert.ErrorIs(t, ctx.Err(), ErrStopped)
		}),
		OptOnStopCombined(onCombinedStop),
	).Build()

	combined.Start()

	assert.Empty(t, childStartedC, "canceled startup should not launch the child")
	assert.Empty(t, childStoppedC, "unstarted child should not report shutdown")
	assert.Len(t, combinedStoppedC, 1, "combined actor should report shutdown once")
}

func Test_Actor_StopWaitsForChildLaunch(t *testing.T) {
	t.Parallel()

	contextC := make(chan Context, 1)
	launchEntered := make(chan struct{})
	releaseLaunch := make(chan struct{})
	childStopped := make(chan struct{}, 1)
	nextChildStarted := make(chan struct{}, 1)
	child := delegateActor{
		start: func() {
			close(launchEntered)
			<-releaseLaunch
		},
		stop: func() { childStopped <- struct{}{} },
	}
	nextChild := delegateActor{start: func() { nextChildStarted <- struct{}{} }}
	combined := Combine(child, nextChild).WithOptions(
		OptOnStartCombined(func(ctx Context) { contextC <- ctx }),
	).Build()

	startReturned := make(chan struct{})
	go func() {
		defer close(startReturned)

		combined.Start()
	}()

	ctx := <-contextC

	<-launchEntered

	stopReturned := make(chan struct{})
	go func() {
		defer close(stopReturned)

		combined.Stop()
	}()

	<-ctx.Done()

	select {
	case <-stopReturned:
		t.Error("Stop returned while the child was still launching")
	default:
	}

	close(releaseLaunch)
	<-stopReturned

	assert.Len(t, childStopped, 1, "Stop returned before the child stopped")

	<-startReturned

	assert.Empty(t, nextChildStarted, "startup launched another child after cancellation")
}

func Test_Actor_RestartFromOnStopAfterStoppingChildren(t *testing.T) {
	t.Parallel()

	started := make(chan Context, 4)
	children := []Actor{
		New(newWorker(), OptOnStart(func(ctx Context) { started <- ctx })),
		New(newWorker(), OptOnStart(func(ctx Context) { started <- ctx })),
	}

	var combined Actor

	restart := true
	combined = Combine(children...).WithOptions(OptOnStopCombined(func() {
		if restart {
			restart = false

			combined.Start()
		}
	})).Build()
	t.Cleanup(combined.Stop)

	combined.Start()
	<-started
	<-started
	combined.Stop()

	// Both children were available for the restart, and the old stop pass
	// has already returned.
	for range children {
		select {
		case ctx := <-started:
			assert.NoError(t, ctx.Err(), "old stop pass stopped a restarted child")
		case <-time.After(time.Second):
			t.Fatal("child did not restart after the stop pass")
		}
	}
}
