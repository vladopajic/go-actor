package actor_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	. "github.com/vladopajic/go-actor/actor"
)

// A stop requested during combined startup must shut down every child.
func Test_Actor_StopDuringStart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		newChild func(onStop func()) Actor
	}{
		{"worker", func(onStop func()) Actor {
			return New(newWorker(), OptOnStop(onStop))
		}},
		{"idle", func(onStop func()) Actor {
			return Idle(OptOnStop(onStop))
		}},
		{"combined", func(onStop func()) Actor {
			return Combine(New(newWorker())).WithOptions(OptOnStopCombined(onStop)).Build()
		}},
		{"custom", func(onStop func()) Actor {
			child := Idle(OptOnStop(onStop))
			return delegateActor{start: child.Start, stop: child.Stop}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			childStoppedC, onChildStop := createOnStopOption(t, 1)
			child := tt.newChild(onChildStop)
			t.Cleanup(child.Stop)

			combinedStoppedC, onCombinedStop := createOnStopOption(t, 1)
			var combined Actor
			combined = Combine(child).WithOptions(
				OptOnStartCombined(func(Context) { combined.Stop() }),
				OptOnStopCombined(onCombinedStop),
			).Build()

			combined.Start()

			assert.Len(t, childStoppedC, 1, "startup callback should stop the child")
			assert.Len(t, combinedStoppedC, 1, "combined actor should report shutdown exactly once")
		})
	}
}
