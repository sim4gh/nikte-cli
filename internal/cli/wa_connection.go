package cli

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	waConnectionTimeout  = 15 * time.Second
	waTerminalEventGrace = 250 * time.Millisecond
)

// waConnection is the small part of whatsmeow.Client needed to establish an
// authenticated session. Keeping this as an interface lets the connection
// lifecycle be tested without a real WhatsApp account.
type waConnection interface {
	Connect() error
	WaitForConnection(time.Duration) bool
	AddEventHandler(whatsmeow.EventHandler) uint32
	RemoveEventHandler(uint32) bool
}

// connectWhatsApp opens the websocket and waits until whatsmeow reports both a
// live socket and an authenticated login. Connect alone only completes the
// websocket and Noise handshake; sending before authenticated readiness races
// the login/reconnect sequence and can interrupt the first USync device query.
func connectWhatsApp(client waConnection, timeout time.Duration) error {
	permanentFailure := make(chan error, 1)

	var transientMu sync.Mutex
	var lastTransient error

	handlerID := client.AddEventHandler(func(evt any) {
		switch event := evt.(type) {
		case *events.Disconnected:
			transientMu.Lock()
			lastTransient = fmt.Errorf("websocket disconnected")
			transientMu.Unlock()
			return
		case *events.StreamError:
			transientMu.Lock()
			lastTransient = fmt.Errorf("stream error %s", event.Code)
			transientMu.Unlock()
			return
		}

		if err := permanentWAConnectionError(evt); err != nil {
			select {
			case permanentFailure <- err:
			default:
			}
		}
	})
	defer client.RemoveEventHandler(handlerID)

	if err := client.Connect(); err != nil {
		return fmt.Errorf("failed to open WhatsApp connection: %w", err)
	}

	ready := make(chan bool, 1)
	go func() {
		ready <- client.WaitForConnection(timeout)
	}()

	select {
	case err := <-permanentFailure:
		return err
	case authenticated := <-ready:
		// A permanent event and a readiness result may be dispatched together.
		// whatsmeow marks an expected disconnect synchronously, but dispatches
		// its terminal event from another goroutine. Wait briefly after a false
		// readiness result so that actionable reason isn't lost to that ordering.
		if err := waitForPermanentWAConnectionError(permanentFailure, authenticated, timeout); err != nil {
			return err
		}
		if authenticated {
			return nil
		}

		transientMu.Lock()
		transient := lastTransient
		transientMu.Unlock()
		if transient != nil {
			return fmt.Errorf("WhatsApp did not authenticate within %s (last connection event: %v); the linked session was not removed", timeout, transient)
		}
		return fmt.Errorf("WhatsApp did not authenticate within %s; check connectivity and try again (the linked session was not removed)", timeout)
	}
}

func waitForPermanentWAConnectionError(failures <-chan error, authenticated bool, timeout time.Duration) error {
	if authenticated {
		select {
		case err := <-failures:
			return err
		default:
			return nil
		}
	}

	grace := waTerminalEventGrace
	if timeout < grace {
		grace = timeout
	}
	if grace <= 0 {
		select {
		case err := <-failures:
			return err
		default:
			return nil
		}
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-failures:
		return err
	case <-timer.C:
		return nil
	}
}

func permanentWAConnectionError(evt any) error {
	switch event := evt.(type) {
	case *events.LoggedOut:
		return fmt.Errorf("WhatsApp session is no longer authorized (%s); link this profile again", event.Reason)
	case *events.StreamReplaced:
		return fmt.Errorf("WhatsApp connection was replaced by another process using this profile")
	case *events.ClientOutdated:
		return fmt.Errorf("WhatsApp rejected this nk client as outdated; update nk and try again")
	case *events.TemporaryBan:
		return fmt.Errorf("WhatsApp temporarily blocked this linked device: %s", event.String())
	case *events.CATRefreshError:
		return fmt.Errorf("WhatsApp credential refresh failed: %w", event.Error)
	case *events.ConnectFailure:
		detail := event.Reason.String()
		if message := strings.TrimSpace(event.Message); message != "" {
			detail += ": " + message
		}
		return fmt.Errorf("WhatsApp rejected the connection (%s)", detail)
	default:
		if event, ok := evt.(events.PermanentDisconnect); ok {
			return fmt.Errorf("WhatsApp connection closed permanently: %s", event.PermanentDisconnectDescription())
		}
		return nil
	}
}
