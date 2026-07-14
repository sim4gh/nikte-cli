package cli

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
)

type fakeWAConnection struct {
	connectErr        error
	onConnect         func(*fakeWAConnection)
	waitForConnection func(*fakeWAConnection, time.Duration) bool

	mu          sync.Mutex
	handler     whatsmeow.EventHandler
	removed     bool
	waitCalled  bool
	waitTimeout time.Duration
}

func (f *fakeWAConnection) Connect() error {
	if f.onConnect != nil {
		f.onConnect(f)
	}
	return f.connectErr
}

func (f *fakeWAConnection) AddEventHandler(handler whatsmeow.EventHandler) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handler = handler
	return 1
}

func (f *fakeWAConnection) RemoveEventHandler(id uint32) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = id == 1
	return f.removed
}

func (f *fakeWAConnection) WaitForConnection(timeout time.Duration) bool {
	f.mu.Lock()
	f.waitCalled = true
	f.waitTimeout = timeout
	wait := f.waitForConnection
	f.mu.Unlock()
	if wait == nil {
		return false
	}
	return wait(f, timeout)
}

func (f *fakeWAConnection) emit(evt any) {
	f.mu.Lock()
	handler := f.handler
	f.mu.Unlock()
	if handler != nil {
		handler(evt)
	}
}

func (f *fakeWAConnection) handlerWasRemoved() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.removed
}

func (f *fakeWAConnection) waitState() (called bool, timeout time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waitCalled, f.waitTimeout
}

func TestConnectWhatsAppWaitsForAuthenticatedConnection(t *testing.T) {
	waitStarted := make(chan struct{})
	releaseWait := make(chan struct{})
	client := &fakeWAConnection{
		onConnect: func(f *fakeWAConnection) {
			// Connected can be queued before a reconnect. The helper must still
			// consult whatsmeow's current socket+login state.
			f.emit(&events.Connected{})
		},
		waitForConnection: func(_ *fakeWAConnection, timeout time.Duration) bool {
			close(waitStarted)
			<-releaseWait
			return true
		},
	}

	done := make(chan error, 1)
	go func() {
		done <- connectWhatsApp(client, time.Second)
	}()

	select {
	case <-waitStarted:
	case err := <-done:
		t.Fatalf("connectWhatsApp() returned before authenticated readiness: %v", err)
	case <-time.After(time.Second):
		t.Fatal("connectWhatsApp() did not call WaitForConnection")
	}
	select {
	case err := <-done:
		t.Fatalf("connectWhatsApp() returned while readiness was blocked: %v", err)
	default:
	}
	close(releaseWait)

	if err := <-done; err != nil {
		t.Fatalf("connectWhatsApp() = %v, want nil", err)
	}
	if !client.handlerWasRemoved() {
		t.Fatal("connectWhatsApp() did not remove its temporary event handler")
	}
	if called, timeout := client.waitState(); !called || timeout != time.Second {
		t.Fatalf("WaitForConnection() state = (%v, %v), want (true, 1s)", called, timeout)
	}
}

func TestConnectWhatsAppAllowsTransientReconnect(t *testing.T) {
	client := &fakeWAConnection{
		onConnect: func(f *fakeWAConnection) {
			f.emit(&events.Connected{})
		},
		waitForConnection: func(f *fakeWAConnection, timeout time.Duration) bool {
			reconnected := make(chan struct{})
			go func() {
				f.emit(&events.Disconnected{})
				f.emit(&events.StreamError{Code: "503"})
				f.emit(&events.Connected{})
				close(reconnected)
			}()
			<-reconnected
			return true
		},
	}

	if err := connectWhatsApp(client, time.Second); err != nil {
		t.Fatalf("connectWhatsApp() after transient disconnect = %v, want nil", err)
	}
}

func TestConnectWhatsAppReportsAsyncPermanentFailure(t *testing.T) {
	waitStarted := make(chan struct{})
	releaseWait := make(chan struct{})
	client := &fakeWAConnection{
		onConnect: func(f *fakeWAConnection) {
			go func() {
				<-waitStarted
				f.emit(&events.ClientOutdated{})
			}()
		},
		waitForConnection: func(_ *fakeWAConnection, timeout time.Duration) bool {
			close(waitStarted)
			<-releaseWait
			return false
		},
	}

	err := connectWhatsApp(client, time.Second)
	close(releaseWait)
	if err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Fatalf("connectWhatsApp() = %v, want asynchronous outdated-client error", err)
	}
	if !client.handlerWasRemoved() {
		t.Fatal("connectWhatsApp() did not remove its handler after permanent failure")
	}
}

func TestConnectWhatsAppReportsPermanentFailureDispatchedAfterWaitStops(t *testing.T) {
	eventSent := make(chan struct{})
	client := &fakeWAConnection{
		waitForConnection: func(f *fakeWAConnection, timeout time.Duration) bool {
			go func() {
				// whatsmeow marks an expected disconnect before dispatching the
				// terminal event from another goroutine. Model that ordering by
				// letting readiness return first.
				time.Sleep(10 * time.Millisecond)
				f.emit(&events.ClientOutdated{})
				close(eventSent)
			}()
			return false
		},
	}

	err := connectWhatsApp(client, time.Second)
	<-eventSent
	if err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Fatalf("connectWhatsApp() = %v, want late outdated-client error", err)
	}
}

func TestConnectWhatsAppReportsInitialConnectError(t *testing.T) {
	client := &fakeWAConnection{connectErr: errors.New("dial failed")}

	err := connectWhatsApp(client, time.Second)
	if err == nil || !strings.Contains(err.Error(), "dial failed") {
		t.Fatalf("connectWhatsApp() = %v, want dial failure", err)
	}
	if !client.handlerWasRemoved() {
		t.Fatal("connectWhatsApp() did not remove its event handler after connect failure")
	}
	if called, _ := client.waitState(); called {
		t.Fatal("connectWhatsApp() called WaitForConnection after Connect failed")
	}
}

func TestConnectWhatsAppRegistersHandlerBeforeConnect(t *testing.T) {
	client := &fakeWAConnection{
		onConnect: func(f *fakeWAConnection) {
			f.emit(&events.ClientOutdated{})
		},
		waitForConnection: func(_ *fakeWAConnection, timeout time.Duration) bool { return false },
	}

	err := connectWhatsApp(client, time.Second)
	if err == nil || !strings.Contains(err.Error(), "outdated") {
		t.Fatalf("connectWhatsApp() = %v, want event emitted during Connect", err)
	}
}

func TestConnectWhatsAppReportsTerminalEvents(t *testing.T) {
	tests := []struct {
		name string
		evt  any
		want string
	}{
		{name: "client outdated", evt: &events.ClientOutdated{}, want: "outdated"},
		{name: "logged out", evt: &events.LoggedOut{OnConnect: true, Reason: events.ConnectFailureLoggedOut}, want: "no longer authorized"},
		{name: "stream replaced", evt: &events.StreamReplaced{}, want: "another process"},
		{name: "temporary ban", evt: &events.TemporaryBan{Code: events.TempBanReason(101), Expire: time.Minute}, want: "temporarily blocked"},
		{name: "connect failure", evt: &events.ConnectFailure{Reason: events.ConnectFailureGeneric, Message: "bad handshake"}, want: "bad handshake"},
		{name: "credential refresh", evt: &events.CATRefreshError{Error: errors.New("refresh failed")}, want: "refresh failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeWAConnection{
				waitForConnection: func(f *fakeWAConnection, timeout time.Duration) bool {
					f.emit(tt.evt)
					return false
				},
			}

			err := connectWhatsApp(client, time.Second)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.want)) {
				t.Fatalf("connectWhatsApp() = %v, want error containing %q", err, tt.want)
			}
		})
	}
}

func TestConnectWhatsAppTimesOutWithoutAuthentication(t *testing.T) {
	client := &fakeWAConnection{
		waitForConnection: func(_ *fakeWAConnection, timeout time.Duration) bool { return false },
	}

	err := connectWhatsApp(client, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not authenticate") {
		t.Fatalf("connectWhatsApp() = %v, want authentication timeout", err)
	}
}

func TestConnectWhatsAppTimeoutIncludesLastTransientError(t *testing.T) {
	client := &fakeWAConnection{
		waitForConnection: func(f *fakeWAConnection, timeout time.Duration) bool {
			f.emit(&events.StreamError{Code: "500"})
			return false
		},
	}

	err := connectWhatsApp(client, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "stream error 500") {
		t.Fatalf("connectWhatsApp() = %v, want timeout with last stream error", err)
	}
}
