package pipeline

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/weavster-dev/weavster/internal/state"
)

type toggleSink struct{ fail bool }

func (s *toggleSink) Write(context.Context, Delivery) error {
	if s.fail {
		return errors.New("downstream unavailable")
	}
	return nil
}

func TestRetryDue(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	sink := &toggleSink{fail: true}
	obs := &recordingObserver{}
	p := New(store, func(Destination) (Sink, error) { return sink, nil }, obs, Options{MaxAttempts: 3, BackoffBase: time.Millisecond})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}
	lookup := func(context.Context, string) (Flow, error) { return f, nil }

	res, err := p.Process(ctx, f, []byte("x"))
	if err != nil || res.Status != state.StatusQueued {
		t.Fatalf("first attempt = %+v, %v", res, err)
	}
	m, _ := store.Get(ctx, res.ID)
	if m.Attempts["a"].NextAttemptAt.IsZero() {
		t.Error("failed attempt did not schedule a retry")
	}

	time.Sleep(5 * time.Millisecond)
	if n, err := p.RetryDue(ctx, lookup); err != nil || n != 1 {
		t.Fatalf("retry pass 1 = %d, %v", n, err)
	}
	if m, _ := store.Get(ctx, res.ID); m.Status != state.StatusQueued || m.Attempts["a"].Attempts != 2 {
		t.Errorf("after failed retry: %+v", m)
	}

	sink.fail = false
	time.Sleep(5 * time.Millisecond)
	if _, err := p.RetryDue(ctx, lookup); err != nil {
		t.Fatal(err)
	}
	if m, _ := store.Get(ctx, res.ID); m.Status != state.StatusSent || m.Attempts["a"].Attempts != 3 {
		t.Errorf("after successful retry: %+v", m)
	}
	if last := obs.retried[len(obs.retried)-1]; last.Status != state.StatusSent {
		t.Errorf("observer saw %s", last.Status)
	}
	if n, _ := p.RetryDue(ctx, lookup); n != 0 {
		t.Errorf("sent message retried again (%d)", n)
	}
}

func TestRetryDueDeadLetters(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	p := New(store, func(Destination) (Sink, error) { return &toggleSink{fail: true}, nil }, nil, Options{MaxAttempts: 2, BackoffBase: time.Millisecond})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}

	res, _ := p.Process(ctx, f, []byte("x"))
	time.Sleep(5 * time.Millisecond)
	if _, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil }); err != nil {
		t.Fatal(err)
	}
	if m, _ := store.Get(ctx, res.ID); m.Status != state.StatusDeadLettered {
		t.Errorf("status = %s, want dead-lettered after max attempts", m.Status)
	}

	// Not yet due: skipped.
	slow := New(store, func(Destination) (Sink, error) { return &toggleSink{fail: true}, nil }, nil, Options{BackoffBase: time.Hour})
	res2, _ := slow.Process(ctx, f, []byte("y"))
	if n, _ := slow.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil }); n != 0 {
		t.Errorf("retried a message that is not due (%d)", n)
	}

	// Flow deleted: dead-lettered with an explanation.
	store2 := state.NewMemStore()
	p2 := New(store2, func(Destination) (Sink, error) { return &toggleSink{fail: true}, nil }, nil, Options{BackoffBase: time.Millisecond})
	res3, _ := p2.Process(ctx, f, []byte("z"))
	time.Sleep(5 * time.Millisecond)
	if _, err := p2.RetryDue(ctx, func(context.Context, string) (Flow, error) { return Flow{}, ErrFlowGone }); err != nil {
		t.Fatal(err)
	}
	if m, _ := store2.Get(ctx, res3.ID); m.Status != state.StatusDeadLettered || m.Metadata["error"] == "" {
		t.Errorf("flow-gone message = %+v", m)
	}
	_ = res2

	// Lookup errors are returned.
	store3 := state.NewMemStore()
	p3 := New(store3, func(Destination) (Sink, error) { return &toggleSink{fail: true}, nil }, nil, Options{BackoffBase: time.Millisecond})
	_, _ = p3.Process(ctx, f, []byte("w"))
	time.Sleep(5 * time.Millisecond)
	if _, err := p3.RetryDue(ctx, func(context.Context, string) (Flow, error) { return Flow{}, errStore }); !errors.Is(err, errStore) {
		t.Errorf("lookup error = %v", err)
	}
}

func TestRetryDueStoreFailures(t *testing.T) {
	ctx := context.Background()
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}
	for n := 1; n <= 4; n++ {
		for _, failGet := range []bool{false, true} {
			mem := state.NewMemStore()
			seed := New(mem, func(Destination) (Sink, error) { return &toggleSink{fail: true}, nil }, nil, Options{BackoffBase: time.Millisecond})
			if _, err := seed.Process(ctx, f, []byte("x")); err != nil {
				t.Fatal(err)
			}
			time.Sleep(3 * time.Millisecond)
			store := &flakyStore{MemStore: mem}
			if failGet {
				store.failGet = n
			} else {
				store.failPut = n
			}
			p := New(store, func(Destination) (Sink, error) { return &toggleSink{}, nil }, nil, Options{BackoffBase: time.Millisecond})
			_, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil })
			calls := store.puts
			if failGet {
				calls = store.gets
			}
			if calls >= n && !errors.Is(err, errStore) {
				t.Errorf("failing call %d (get=%v): err = %v", n, failGet, err)
			}
		}
	}
}

// TestRetryResumesInterruptedMessages covers crash recovery: messages left
// in "received" or "transformed" (with an untried destination) are finished.
func TestRetryResumesInterruptedMessages(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	sink := &recordingSink{}
	p := New(store, func(Destination) (Sink, error) { return sink, nil }, nil, Options{BackoffBase: time.Millisecond})
	f := Flow{ID: "f", Transform: transform(t, "name: t\nsteps:\n  - set: { field: ok, expr: yes }"),
		Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}, {Name: "b", Type: "file", Dir: "d"}}}
	lookup := func(context.Context, string) (Flow, error) { return f, nil }

	_ = store.Put(ctx, state.Message{ID: "r", FlowID: "f", Status: state.StatusReceived, ContentType: "json", Raw: []byte(`{}`)})
	_ = store.Put(ctx, state.Message{ID: "t", FlowID: "f", Status: state.StatusTransformed, ContentType: "json", Transformed: []byte(`{"x":1}`),
		Attempts: map[string]state.DestinationAttempt{"a": {Attempts: 1}}})
	_ = store.Put(ctx, state.Message{ID: "q", FlowID: "f", Status: state.StatusQueued, ContentType: "json", Transformed: []byte(`{"y":1}`),
		Attempts: map[string]state.DestinationAttempt{"a": {Attempts: 1, LastError: "x"}}}) // b never tried

	n, err := p.RetryDue(ctx, lookup)
	if err != nil || n != 3 {
		t.Fatalf("RetryDue = %d, %v; want 3", n, err)
	}
	for _, id := range []string{"r", "t", "q"} {
		if m, _ := store.Get(ctx, id); m.Status != state.StatusSent {
			t.Errorf("%s: status %s, want sent (attempts %+v)", id, m.Status, m.Attempts)
		}
	}
	if m, _ := store.Get(ctx, "r"); string(m.Transformed) != `{"ok":"yes"}` {
		t.Errorf("received message not transformed: %s", m.Transformed)
	}
}

func TestRetrySkipsInFlightPausedAndContinuesPastErrors(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	p := New(store, func(Destination) (Sink, error) { return &recordingSink{}, nil }, nil, Options{BackoffBase: time.Millisecond})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}
	for _, id := range []string{"1", "2", "3"} {
		_ = store.Put(ctx, state.Message{ID: id, FlowID: id, Status: state.StatusQueued, Transformed: []byte("x")})
	}
	p.inflight.Store("1", struct{}{}) // being processed by a request
	lookup := func(_ context.Context, flowID string) (Flow, error) {
		switch flowID {
		case "2":
			return Flow{}, errStore // lookup failure: skipped, error collected
		case "3":
			paused := f
			paused.Paused = true
			return paused, nil
		}
		return f, nil
	}
	n, err := p.RetryDue(ctx, lookup)
	if n != 0 || !errors.Is(err, errStore) {
		t.Errorf("RetryDue = %d, %v; want 0 resumed and the lookup error", n, err)
	}
	for _, id := range []string{"1", "2", "3"} {
		if m, _ := store.Get(ctx, id); m.Status != state.StatusQueued {
			t.Errorf("%s changed to %s", id, m.Status)
		}
	}

	// Cancellation stops the pass before any message.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if n, _ := p.RetryDue(cancelled, func(context.Context, string) (Flow, error) { return f, nil }); n != 0 {
		t.Errorf("cancelled pass resumed %d", n)
	}
}

func TestRetryPagesThroughAllQueued(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	p := New(store, func(Destination) (Sink, error) { return &recordingSink{}, nil }, nil, Options{})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}
	total := retryPage*2 + 7
	for i := 0; i < total; i++ {
		_ = store.Put(ctx, state.Message{ID: fmt.Sprintf("%04d", i), FlowID: "f", Status: state.StatusQueued, Transformed: []byte("x")})
	}
	if n, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil }); err != nil || n != total {
		t.Errorf("RetryDue = %d, %v; want %d", n, err, total)
	}
}

// TestRetryRepairsStuckRollup: a crash between exhausting a destination and
// the rollup leaves "queued" with nothing to deliver; the retry pass fixes it.
func TestRetryRepairsStuckRollup(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	p := New(store, func(Destination) (Sink, error) { return &recordingSink{}, nil }, nil, Options{MaxAttempts: 2})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}, {Name: "b", Type: "file", Dir: "d"}}}
	_ = store.Put(ctx, state.Message{ID: "m", FlowID: "f", Status: state.StatusQueued,
		Attempts: map[string]state.DestinationAttempt{"a": {Attempts: 2, LastError: "x"}, "b": {Attempts: 1}}})
	if n, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil }); err != nil || n != 1 {
		t.Fatalf("RetryDue = %d, %v", n, err)
	}
	if m, _ := store.Get(ctx, "m"); m.Status != state.StatusDeadLettered {
		t.Errorf("status = %s, want dead-lettered", m.Status)
	}
}

// TestStoppedDestinationHoldsDespiteExhaustedPeer: a message held for a
// stopped destination stays queued even when another destination exhausts
// its attempts, and is delivered once the destination is started.
func TestStoppedDestinationHoldsDespiteExhaustedPeer(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	bad, held := &toggleSink{fail: true}, &recordingSink{}
	p := New(store, func(d Destination) (Sink, error) {
		if d.Name == "a" {
			return bad, nil
		}
		return held, nil
	}, nil, Options{MaxAttempts: 1})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "x"}, {Name: "b", Type: "file", Dir: "y", Stopped: true}}}
	res, err := p.Process(ctx, f, []byte("x"))
	if err != nil || res.Status != state.StatusQueued {
		t.Fatalf("res = %+v, %v; want queued while b holds it", res, err)
	}
	f.Destinations[1].Stopped = false // b started
	if _, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil }); err != nil {
		t.Fatal(err)
	}
	m, _ := store.Get(ctx, res.ID)
	if len(held.bodies) != 1 || m.Status != state.StatusDeadLettered {
		t.Errorf("b got %d deliveries, status %s; want b delivered, then dead-lettered for a", len(held.bodies), m.Status)
	}
}

// TestRetryReadsFlowPerMessage: a destination stopped while a retry pass is
// running is not delivered to for the rest of that pass.
func TestRetryReadsFlowPerMessage(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	sink := &recordingSink{}
	p := New(store, func(Destination) (Sink, error) { return sink, nil }, nil, Options{})
	for _, id := range []string{"m1", "m2"} {
		_ = store.Put(ctx, state.Message{ID: id, FlowID: "f", Status: state.StatusQueued, Transformed: []byte(id)})
	}
	lookups := 0
	lookup := func(context.Context, string) (Flow, error) {
		lookups++
		// The destination is stopped after the first message is resumed.
		return Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d", Stopped: lookups > 1}}}, nil
	}
	if _, err := p.RetryDue(ctx, lookup); err != nil {
		t.Fatal(err)
	}
	if len(sink.bodies) != 1 {
		t.Errorf("deliveries = %d, want 1: the stopped destination received a message", len(sink.bodies))
	}
	if m, _ := store.Get(ctx, "m2"); m.Status != state.StatusQueued {
		t.Errorf("m2 status = %s, want queued (held)", m.Status)
	}
}

// tallySink counts deliveries.
type tallySink struct{ n int }

func (s *tallySink) Write(context.Context, Delivery) error { s.n++; return nil }

// TestRetryStaleSnapshot: a retry pass that read a message before its first
// processing finished works from the stored message, so a message already
// sent is neither delivered again nor counted again.
func TestRetryStaleSnapshot(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	sink := &tallySink{}
	obs := &recordingObserver{}
	p := New(store, func(Destination) (Sink, error) { return sink, nil }, obs, Options{})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}, {Name: "b", Type: "file", Dir: "d"}}}
	lookup := func(context.Context, string) (Flow, error) { return f, nil }
	res, err := p.Process(ctx, f, []byte("x"))
	if err != nil || res.Status != state.StatusSent || sink.n != 2 {
		t.Fatalf("process = %+v, %v; %d deliveries", res, err, sink.n)
	}
	stale := state.Message{ID: res.ID, FlowID: "f", Status: state.StatusReceived} // as a search page saw it mid-processing
	if resumed, err := p.retryOne(ctx, stale, lookup); resumed || err != nil {
		t.Errorf("retryOne on a sent message = %v, %v", resumed, err)
	}
	if sink.n != 2 || len(obs.retried) != 0 {
		t.Errorf("a sent message was worked on again: %d deliveries, %d retry observations", sink.n, len(obs.retried))
	}
	if _, err := p.retryOne(ctx, state.Message{ID: "gone", FlowID: "f", Status: state.StatusReceived}, lookup); err == nil {
		t.Error("a message missing from the store: want error")
	}
}

// errSearch is returned by searchFailStore.Search.
var errSearch = errors.New("search down")

// searchFailStore fails every Search, as a durable store outage would.
type searchFailStore struct {
	*state.MemStore
}

func (s *searchFailStore) Search(context.Context, state.Query) ([]state.Message, error) {
	return nil, errSearch
}

// TestRetryDueSearchFailurePropagatesBeforeLookup: when the durable-store
// search fails, RetryDue returns the error without any per-message lookup.
func TestRetryDueSearchFailurePropagatesBeforeLookup(t *testing.T) {
	ctx := context.Background()
	mem := state.NewMemStore()
	_ = mem.Put(ctx, state.Message{ID: "1", FlowID: "f", Status: state.StatusReceived, ContentType: "json", Raw: []byte(`{}`)})
	p := New(&searchFailStore{MemStore: mem}, func(Destination) (Sink, error) { return &recordingSink{}, nil }, nil, Options{})
	lookups := 0
	n, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) {
		lookups++
		return Flow{ID: "f"}, nil
	})
	if n != 0 || !errors.Is(err, errSearch) {
		t.Errorf("RetryDue = %d, %v; want 0, %v", n, err, errSearch)
	}
	if lookups != 0 {
		t.Errorf("flow lookup called %d times after a search failure, want 0", lookups)
	}
}

// cancelOnWriteSink cancels the pass context on its first delivery.
type cancelOnWriteSink struct {
	cancel context.CancelFunc
	writes int
}

func (s *cancelOnWriteSink) Write(context.Context, Delivery) error {
	s.writes++
	s.cancel()
	return nil
}

// TestRetryDueCancellationBetweenMessages: cancellation during one message
// lets that message finish (retryOne runs without cancellation) but stops
// the pass before the next queued message.
func TestRetryDueCancellationBetweenMessages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := state.NewMemStore()
	sink := &cancelOnWriteSink{cancel: cancel}
	p := New(store, func(Destination) (Sink, error) { return sink, nil }, nil, Options{BackoffBase: time.Millisecond})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}
	for _, id := range []string{"1", "2"} {
		_ = store.Put(ctx, state.Message{ID: id, FlowID: "f", Status: state.StatusReceived, ContentType: "json", Raw: []byte(`{}`)})
	}
	n, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) { return f, nil })
	if err != nil || n != 1 {
		t.Fatalf("RetryDue = %d, %v; want 1, nil (first message completes despite cancellation)", n, err)
	}
	if sink.writes != 1 {
		t.Errorf("deliveries = %d, want 1 (pass must stop before the next message)", sink.writes)
	}
	if m, _ := store.Get(context.Background(), "1"); m.Status != state.StatusSent {
		t.Errorf("message 1 status = %s, want sent", m.Status)
	}
	if m, _ := store.Get(context.Background(), "2"); m.Status != state.StatusReceived {
		t.Errorf("message 2 status = %s, want untouched received", m.Status)
	}
}

// recordingGate counts ProcessFlow acquisitions and releases, and records
// whether the gate was held when its callbacks ran.
type recordingGate struct {
	acquired int
	released int
	flowIDs  []string
}

func (g *recordingGate) ProcessFlow(flowID string) (done func()) {
	g.acquired++
	g.flowIDs = append(g.flowIDs, flowID)
	return func() { g.released++ }
}

func (g *recordingGate) isHeld() bool { return g.acquired == g.released+1 }

// TestRetryDueGateHeldThroughLookupAndSinkFactory: the flow gate is held
// while RetryDue looks the flow up and constructs its sinks, and released
// exactly once when the message is done.
func TestRetryDueGateHeldThroughLookupAndSinkFactory(t *testing.T) {
	ctx := context.Background()
	store := state.NewMemStore()
	gate := &recordingGate{}
	heldAtLookup, heldAtSinkFactory := false, false
	p := New(store, func(Destination) (Sink, error) {
		heldAtSinkFactory = gate.isHeld()
		return &recordingSink{}, nil
	}, nil, Options{Gate: gate})
	f := Flow{ID: "f", Destinations: []Destination{{Name: "a", Type: "file", Dir: "d"}}}
	_ = store.Put(ctx, state.Message{ID: "1", FlowID: "f", Status: state.StatusReceived, ContentType: "json", Raw: []byte(`{}`)})
	n, err := p.RetryDue(ctx, func(context.Context, string) (Flow, error) {
		heldAtLookup = gate.isHeld()
		return f, nil
	})
	if err != nil || n != 1 {
		t.Fatalf("RetryDue = %d, %v; want 1, nil", n, err)
	}
	if !heldAtLookup {
		t.Error("gate was not held during flow lookup")
	}
	if !heldAtSinkFactory {
		t.Error("gate was not held during sink construction")
	}
	if gate.acquired != 1 || gate.released != 1 {
		t.Errorf("gate acquired %d released %d times, want exactly 1 and 1", gate.acquired, gate.released)
	}
	if len(gate.flowIDs) != 1 || gate.flowIDs[0] != "f" {
		t.Errorf("gate flowIDs = %v, want [f]", gate.flowIDs)
	}
}
