package remote

import (
	"reflect"
	"testing"

	"mcode/internal/remote/wire"
)

func TestThreadsChangedListenerSurvivesSetHook(t *testing.T) {
	backend := NewMemoryBackend(NewStreamHub(StreamHubOptions{}))
	defer backend.Close()

	var listenerCalls, baseCalls int
	backend.AddThreadsChangedListener(func(wire.ThreadsChanged) {
		listenerCalls++
	})
	backend.SetThreadsChangedHook(func(wire.ThreadsChanged) {
		baseCalls++
	})

	backend.mu.Lock()
	hook := backend.threadsChangedHook
	backend.mu.Unlock()
	if hook == nil {
		t.Fatal("expected threadsChangedHook to be non-nil")
	}
	hook(wire.ThreadsChanged{})
	if listenerCalls != 1 || baseCalls != 1 {
		t.Fatalf("expected both listener and base hook to run, got listener=%d base=%d", listenerCalls, baseCalls)
	}
}

func TestThreadsChangedListenerRemoveOutOfOrder(t *testing.T) {
	backend := NewMemoryBackend(NewStreamHub(StreamHubOptions{}))
	defer backend.Close()

	var calls []string
	removeA := backend.AddThreadsChangedListener(func(wire.ThreadsChanged) {
		calls = append(calls, "A")
	})
	removeB := backend.AddThreadsChangedListener(func(wire.ThreadsChanged) {
		calls = append(calls, "B")
	})
	removeC := backend.AddThreadsChangedListener(func(wire.ThreadsChanged) {
		calls = append(calls, "C")
	})

	removeA()
	removeA() // 重复注销应安全无副作用。

	backend.mu.Lock()
	hook := backend.threadsChangedHook
	backend.mu.Unlock()
	if hook == nil {
		t.Fatal("expected threadsChangedHook to be non-nil after removing A")
	}
	hook(wire.ThreadsChanged{})
	if !reflect.DeepEqual(calls, []string{"B", "C"}) {
		t.Fatalf("expected [B C] after removing A, got %v", calls)
	}

	calls = nil
	removeC()
	backend.mu.Lock()
	hook = backend.threadsChangedHook
	backend.mu.Unlock()
	if hook == nil {
		t.Fatal("expected threadsChangedHook to be non-nil after removing C")
	}
	hook(wire.ThreadsChanged{})
	if !reflect.DeepEqual(calls, []string{"B"}) {
		t.Fatalf("expected [B] after removing C, got %v", calls)
	}

	removeB()
	backend.mu.Lock()
	hook = backend.threadsChangedHook
	backend.mu.Unlock()
	if hook != nil {
		t.Fatal("expected threadsChangedHook to be nil after removing all listeners")
	}
}

func TestThreadsChangedListenerDispatcherCloseAndSetPush(t *testing.T) {
	backend := NewMemoryBackend(NewStreamHub(StreamHubOptions{}))
	defer backend.Close()

	d := NewDispatcher(nil, backend)
	backend.mu.Lock()
	countBeforeClose := len(backend.threadsChangedListeners)
	backend.mu.Unlock()
	if countBeforeClose != 1 {
		t.Fatalf("expected 1 listener registered by NewDispatcher, got %d", countBeforeClose)
	}

	push1 := &WebPushService{}
	d.SetPush(push1)
	backend.mu.Lock()
	countAfterPush1 := len(backend.threadsChangedListeners)
	backend.mu.Unlock()
	if countAfterPush1 != 2 {
		t.Fatalf("expected 2 listeners after first SetPush, got %d", countAfterPush1)
	}

	push2 := &WebPushService{}
	d.SetPush(push2)
	backend.mu.Lock()
	countAfterPush2 := len(backend.threadsChangedListeners)
	backend.mu.Unlock()
	if countAfterPush2 != 2 {
		t.Fatalf("expected SetPush to remove old listener before adding new one, got %d", countAfterPush2)
	}

	d.Close()
	d.Close()
	backend.mu.Lock()
	countAfterClose := len(backend.threadsChangedListeners)
	hookAfterClose := backend.threadsChangedHook
	backend.mu.Unlock()
	if countAfterClose != 0 || hookAfterClose != nil {
		t.Fatalf("expected all dispatcher listeners cleared after Close, got count=%d hookNil=%v", countAfterClose, hookAfterClose == nil)
	}
}
