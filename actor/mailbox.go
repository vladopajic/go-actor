package actor

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
)

// ErrMailboxStopped is an error returned by Mailbox.Send when sending is performed
// on a mailbox that has been stopped.
var ErrMailboxStopped = errors.New("Mailbox is stopped")

// Mailbox is interface for message transport mechanism between Actors.
type Mailbox[T any] interface {
	Actor
	MailboxSender[T]
	MailboxReceiver[T]
}

// MailboxSender is an interface that defines the sending capabilities of a Mailbox.
type MailboxSender[T any] interface {
	// Send sends a message via the mailbox.
	// Returns error if message could not be sent.
	Send(ctx Context, msg T) error
}

// MailboxReceiver is an interface that defines the receiving capabilities of a Mailbox.
type MailboxReceiver[T any] interface {
	// ReceiveC returns a channel from which messages can be received.
	ReceiveC() <-chan T
}

// FromMailboxes creates a single Actor by combining the Actors associated
// with the supplied Mailboxes.
//
// This helper function serves a similar purpose to the Combine function,
// allowing you to consolidate multiple Mailbox Actors into one. The resulting
// Actor can be started and stopped as a single unit, managing the lifecycles
// of all underlying Mailboxes collectively.
func FromMailboxes[T any](mm []Mailbox[T]) Actor {
	a := make([]Actor, len(mm))
	for i, m := range mm {
		a[i] = m
	}

	return Combine(a...).Build()
}

// FanOut spawns a new goroutine that forwards messages received from the
// provided receiveC channel to multiple mailbox senders.
//
// This function listens for incoming messages on the receiveC channel and
// forwards each message to all specified mailbox senders in the senders
// slice. The spawned goroutine will remain active as long as the receiveC
// channel is open, ensuring that all messages are dispatched until the
// channel is closed.
func FanOut[T any, MS MailboxSender[T]](receiveC <-chan T, senders []MS) {
	ctx := ContextStarted()

	go func(receiveC <-chan T, senders []MS) {
		for v := range receiveC {
			for _, m := range senders {
				m.Send(ctx, v) //nolint:errcheck // errors are swallowed
			}
		}
	}(receiveC, senders)
}

// NewMailboxes returns a slice of newly created Mailbox instances,
// with the specified count.
//
// This function generates multiple Mailbox instances, allowing for easy creation
// of a collection of mailboxes that can be used for message passing between
// Actors. Each Mailbox is configured with optional settings provided through
// MailboxOption.
func NewMailboxes[T any](count int, opt ...MailboxOption) []Mailbox[T] {
	mm := make([]Mailbox[T], count)
	for i := range count {
		mm[i] = NewMailbox[T](opt...)
	}

	return mm
}

// NewMailbox returns a new local Mailbox implementation.
//
// The default Mailbox closely resembles a native Go channel, with the key
// distinction that sending to the Mailbox will never block. All messages
// sent to the Mailbox are queued without limitations, ensuring that send
// operations will never cause the sender to wait.
//
// When the OptAsChan option is used, the Mailbox can behave identically
// to a native Go channel (buffered or unbuffered) with key exception that
// sending and receiving from this kind of mailbox will never panic.
// Sending to it can block only if underlying channel's buffer capacity is reached,
// as controlled by OptCapacity(...).
// Alternatively, when OptCapacity(0) or this option is not supplied, mailbox will
// behave like unbuffered channel.
//
// The Mailbox can send messages only after it has been started.
// Attempting to send a message before starting can block the caller. If a message is sent
// after the mailbox has been stopped,ErrMailboxStopped will be returned.
//
// A Mailbox can be started and stopped only once. Stop can be called before
// Start. Calling Start on a stopped mailbox has no effect.
//
// Throughout the entire lifecycle of the Mailbox, the reference to ReceiveC remains
// unchanged. Once the mailbox is stopped, this channel will be closed, signaling that
// no more messages will be received. Programs can use this as an indicator that
// the mailbox is no longer active.
func NewMailbox[T any](opt ...MailboxOption) Mailbox[T] {
	options := newOptions(opt).Mailbox

	if options.AsChan {
		return newMailboxChan[T](options)
	}

	return newMailbox[T](options)
}

const (
	mbxChanBufferCap = 64
	minQueueCapacity = mbxChanBufferCap
)

type mbxState = int32

const (
	mbxStateNotStarted mbxState = 0
	mbxStateRunning    mbxState = 1
	mbxStateStopped    mbxState = 2
)

func newMailboxChan[T any](options optionsMailbox) *mailboxChan[T] {
	return &mailboxChan[T]{
		c:           make(chan T, options.Capacity),
		stopSigC:    make(chan struct{}),
		state:       &atomic.Int32{},
		ongoingSend: &atomic.Int64{},
	}
}

type mailboxChan[T any] struct {
	c           chan T
	stopSigC    chan struct{}
	state       *atomic.Int32
	ongoingSend *atomic.Int64
	closeOnce   sync.Once
}

func (m *mailboxChan[T]) Start() {
	m.state.CompareAndSwap(mbxStateNotStarted, mbxStateRunning)
}

func (m *mailboxChan[T]) Stop() {
	if m.state.Swap(mbxStateStopped) != mbxStateStopped {
		close(m.stopSigC)
		m.closeReceiveC()
	}
}

func (m *mailboxChan[T]) Send(ctx Context, msg T) error {
	m.ongoingSend.Add(1)
	defer m.finishSend()

	state := m.state.Load()
	if state == mbxStateStopped {
		return fmt.Errorf("Mailbox.Send failed: %w", ErrMailboxStopped)
	}

	select {
	case <-m.stopSigC:
		return fmt.Errorf("Mailbox.Send canceled: %w", ErrMailboxStopped)
	case <-ctx.Done():
		return fmt.Errorf("Mailbox.Send canceled: %w", ctx.Err())
	case m.c <- msg:
		return nil
	}
}

func (m *mailboxChan[T]) finishSend() {
	if m.ongoingSend.Add(-1) == 0 && m.state.Load() == mbxStateStopped {
		m.closeOnce.Do(func() { close(m.c) })
	}
}

func (m *mailboxChan[T]) closeReceiveC() {
	if m.ongoingSend.Load() == 0 {
		m.closeOnce.Do(func() { close(m.c) })
	}
}

func (m *mailboxChan[T]) ReceiveC() <-chan T {
	return m.c
}

func newMailbox[T any](options optionsMailbox) *mailbox[T] {
	var (
		sendC    = make(chan T, mbxChanBufferCap)
		receiveC = make(chan T, mbxChanBufferCap)
	)

	worker := newMailboxWorker(sendC, receiveC, options)

	return &mailbox[T]{
		actor:    New(worker),
		worker:   worker,
		sendC:    sendC,
		receiveC: receiveC,
		stopSigC: make(chan struct{}),
		state:    &atomic.Int32{},
	}
}

type mailbox[T any] struct {
	actor    Actor
	worker   *mailboxWorker[T]
	sendC    chan T
	receiveC <-chan T
	stopSigC chan struct{}
	state    *atomic.Int32

	// startLock serializes actor startup with the stop transition so Stop
	// can observe Running only after Start has launched the actor.
	startLock sync.Mutex
}

func (m *mailbox[T]) Start() {
	m.startLock.Lock()
	defer m.startLock.Unlock()

	if m.state.CompareAndSwap(mbxStateNotStarted, mbxStateRunning) {
		m.actor.Start()
	}
}

func (m *mailbox[T]) Stop() {
	m.startLock.Lock()
	previous := m.state.Swap(mbxStateStopped)
	m.startLock.Unlock()

	if previous == mbxStateStopped {
		return
	}

	close(m.stopSigC)

	if previous == mbxStateRunning {
		m.actor.Stop()
	} else {
		m.worker.OnStop()
	}
}

func (m *mailbox[T]) Send(ctx Context, msg T) error {
	state := m.state.Load()
	if state == mbxStateStopped {
		return fmt.Errorf("Mailbox.Send failed: %w", ErrMailboxStopped)
	}

	select {
	case <-m.stopSigC:
		// this block can potentially not be covered with tests because of race condition.
		// it can cause flakiness with CI.
		return fmt.Errorf("Mailbox.Send canceled: %w", ErrMailboxStopped)
	case <-ctx.Done():
		return fmt.Errorf("Mailbox.Send canceled: %w", ctx.Err())
	case m.sendC <- msg:
		return nil
	}
}

func (m *mailbox[T]) ReceiveC() <-chan T {
	return m.receiveC
}

type mailboxWorker[T any] struct {
	receiveC chan T
	sendC    chan T
	options  optionsMailbox
	queue    *queue[T]
}

func newMailboxWorker[T any](
	sendC,
	receiveC chan T,
	options optionsMailbox,
) *mailboxWorker[T] {
	return &mailboxWorker[T]{
		sendC:    sendC,
		receiveC: receiveC,
		options:  options,
		queue:    newQueue[T](options.Capacity),
	}
}

func (w *mailboxWorker[T]) DoWork(ctx Context) WorkerStatus {
	if w.queue.IsEmpty() {
		select {
		case <-ctx.Done():
			return WorkerEnd

		case value := <-w.sendC:
			if len(w.receiveC) < mbxChanBufferCap {
				w.receiveC <- value
			} else {
				w.queue.PushBack(value)
			}

			return WorkerContinue
		}
	}

	select {
	case <-ctx.Done():
		return WorkerEnd

	case w.receiveC <- w.queue.Front():
		w.queue.PopFront()
		return WorkerContinue

	case value := <-w.sendC:
		w.queue.PushBack(value)
		return WorkerContinue
	}
}

func (w *mailboxWorker[T]) OnStop() {
	// close receiveC, after receiving all data,
	// so everyone reading from this mailbox can be
	// notified that no more messages will ever be received.
	defer close(w.receiveC)

	// receiveC channel needs to receive all data before closing
	if w.options.StopAfterReceivingAll {
		// first: receive data from queue
		for !w.queue.IsEmpty() {
			w.receiveC <- w.queue.PopFront()
		}

		// second: received data from sendC
	sendCRead:
		for {
			select {
			case d := <-w.sendC:
				w.receiveC <- d
			default:
				break sendCRead
			}
		}
	}
}
