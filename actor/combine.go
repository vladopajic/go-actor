package actor

import "sync"

// Combine returns a builder that creates a single Actor by combining multiple
// specified Actors into one.
//
// This function allows you to aggregate multiple Actor instances, enabling
// collective management of their lifecycles. When the Start or Stop methods
// are called on the combined Actor, the respective method will be invoked on
// all underlying Actors in the order they were provided.
// For a nonempty group, Stop during the combined startup callback cancels
// startup before any child is launched. The combined stop callback runs after
// the startup callback returns.
func Combine(actors ...Actor) *CombineBuilder {
	return &CombineBuilder{
		actors: actors,
	}
}

type CombineBuilder struct {
	actors  []Actor
	options options
}

// Build returns the combined Actor created by the CombineBuilder.
//
// This method finalizes the configuration and returns a new Actor instance
// that integrates all the Actors specified during the building process.
// The returned Actor will manage the lifecycle of each underlying Actor,
// allowing you to start or stop them collectively.
func (b *CombineBuilder) Build() Actor {
	if len(b.actors) == 0 {
		options := combinedOptionsToRegularList(b.options.Combined)
		return Idle(options...)
	}

	a := &combinedActor{
		actors:  b.actors,
		options: b.options.Combined,
	}

	a.actors = wrapActors(a.actors, a.onActorStopped)

	return a
}

// WithOptions sets the configuration options for the combined Actor.
//
// Each call replaces the entire previous configuration. Calling WithOptions
// with no options resets the configuration to its defaults.
func (b *CombineBuilder) WithOptions(opt ...CombinedOption) *CombineBuilder {
	b.options = newOptions(opt)
	return b
}

type combinedActor struct {
	actors  []Actor
	options optionsCombined

	ctx          *context
	runningCount int
	startedCount int
	runningLock  sync.Mutex
	launchDone   chan struct{}
	launching    bool
	stopping     bool
}

func (a *combinedActor) onActorStopped() {
	a.runningLock.Lock()

	if a.ctx == nil {
		a.runningLock.Unlock()
		return
	}

	a.runningCount--
	ctx := a.ctx
	stopTogether := a.options.StopTogether && !a.stopping &&
		(a.launching || a.runningCount > 0)
	finished := a.finishIfIdle()

	a.runningLock.Unlock()

	if finished {
		a.onStop()
	}

	if stopTogether {
		// Child stop callbacks must return before the child can finish stopping.
		go a.stop(ctx)
	}
}

// finishIfIdle is called with runningLock held.
func (a *combinedActor) finishIfIdle() bool {
	if a.launching || a.stopping || a.runningCount != 0 {
		return false
	}

	a.ctx.end()
	a.ctx = nil

	return true
}

func (a *combinedActor) onStop() {
	if fn := a.options.OnStopFunc; fn != nil {
		fn()
	}
}

func (a *combinedActor) Stop() {
	a.stop(nil)
}

func (a *combinedActor) stop(expected *context) {
	a.runningLock.Lock()

	ctx := a.ctx
	if ctx == nil || (expected != nil && expected != ctx) || a.stopping {
		a.runningLock.Unlock()
		return
	}

	ctx.end()

	launchDone := a.launchDone
	if launchDone == nil {
		// The startup callback is still running. Cancellation prevents any child
		// from starting and allows the callback itself to call Stop.
		a.runningLock.Unlock()
		return
	}

	a.stopping = true
	a.runningLock.Unlock()

	<-launchDone

	children := a.actors[:a.startedCount]
	if a.options.StopParallel {
		stopAllParallel(children)
	} else {
		stopAll(children)
	}

	a.runningLock.Lock()
	a.stopping = false
	finished := a.finishIfIdle()
	a.runningLock.Unlock()

	if finished {
		a.onStop()
	}
}

func (a *combinedActor) Start() {
	a.runningLock.Lock()

	if a.ctx != nil {
		a.runningLock.Unlock()
		return
	}

	ctx := newContext()
	a.ctx = ctx
	a.launchDone = nil
	a.startedCount = 0
	a.launching = true

	a.runningLock.Unlock()

	if fn := a.options.OnStartFunc; fn != nil {
		fn(ctx)
	}

	a.runningLock.Lock()

	a.launchDone = make(chan struct{})
	for _, child := range a.actors {
		if ctx.Err() != nil {
			break
		}

		a.startedCount++
		a.runningCount++
		a.runningLock.Unlock()

		child.Start()

		a.runningLock.Lock()
	}

	a.launching = false
	close(a.launchDone)
	finished := a.finishIfIdle()
	a.runningLock.Unlock()

	if finished {
		a.onStop()
	}
}

func stopAll(actors []Actor) {
	for _, a := range actors {
		a.Stop()
	}
}

func stopAllParallel(actors []Actor) {
	wg := sync.WaitGroup{}

	wg.Add(len(actors))
	defer wg.Wait()

	for _, a := range actors {
		go func() {
			a.Stop()
			wg.Done()
		}()
	}
}

func wrapActors(
	actors []Actor,
	onStopFunc func(),
) []Actor {
	wrapActorStruct := func(a *actor) *actor {
		prevOnStopFunc := a.options.OnStopFunc

		a.options.OnStopFunc = func() {
			if prevOnStopFunc != nil {
				prevOnStopFunc()
			}

			onStopFunc()
		}

		return a
	}

	wrapCombinedActorStruct := func(a *combinedActor) *combinedActor {
		prevOnStopFunc := a.options.OnStopFunc

		a.options.OnStopFunc = func() {
			if prevOnStopFunc != nil {
				prevOnStopFunc()
			}

			onStopFunc()
		}

		return a
	}

	wrapActorInterface := func(a Actor) Actor {
		return &wrappedActor{
			actor:      a,
			onStopFunc: onStopFunc,
		}
	}

	for i, a := range actors {
		switch v := a.(type) {
		case *actor:
			actors[i] = wrapActorStruct(v)
		case *combinedActor:
			actors[i] = wrapCombinedActorStruct(v)
		default:
			actors[i] = wrapActorInterface(v)
		}
	}

	return actors
}

type wrappedActor struct {
	actor      Actor
	onStopFunc func()
}

func (a *wrappedActor) Start() {
	a.actor.Start()
}

func (a *wrappedActor) Stop() {
	a.actor.Stop()
	a.onStopFunc()
}

func combinedOptionsToRegularList(combined optionsCombined) []Option {
	var options []Option

	if fn := combined.OnStartFunc; fn != nil {
		options = append(options, OptOnStart(fn))
	}

	if fn := combined.OnStopFunc; fn != nil {
		options = append(options, OptOnStop(fn))
	}

	return options
}
