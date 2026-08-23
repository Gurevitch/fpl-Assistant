// Package notify delivers FPL alerts and answers to the manager's phone.
//
// The transport is behind an interface so the messaging channel is a
// configuration detail rather than something baked through the codebase.
package notify

import (
	"context"
	"fmt"
)

// Notifier sends a message to the manager.
type Notifier interface {
	// SendText delivers a free-form message. For WhatsApp this only succeeds
	// inside the 24-hour customer service window; see CanSendFreeForm.
	SendText(ctx context.Context, body string) error

	// SendAlert delivers a proactive notification. Implementations fall back to
	// an approved template when free-form messaging is not permitted.
	SendAlert(ctx context.Context, a Alert) error

	// CanSendFreeForm reports whether a free-form message would be accepted
	// right now. Channels without a messaging window always return true.
	CanSendFreeForm(ctx context.Context) bool

	// Name identifies the channel in logs.
	Name() string
}

// AlertKind classifies a proactive notification. WhatsApp templates are
// approved per-kind, so this maps onto a template name.
type AlertKind string

const (
	// KindAvailability covers injuries, doubts and suspensions in the squad.
	KindAvailability AlertKind = "availability"
	// KindTransfer fires when a watched player changes club in FPL.
	KindTransfer AlertKind = "transfer"
	// KindPrice warns that a player is about to rise or fall.
	KindPrice AlertKind = "price"
	// KindDeadline is the pre-deadline nudge.
	KindDeadline AlertKind = "deadline"
	// KindGeneral is anything else.
	KindGeneral AlertKind = "general"
)

// Alert is one proactive notification.
//
// Title and Detail exist separately because WhatsApp templates take positional
// parameters rather than a single blob of text. A template approved as
// "{{1}} — {{2}}" is filled from these two fields, so keep both short.
type Alert struct {
	Kind   AlertKind
	Title  string
	Detail string
}

// Text renders the alert for channels that accept free-form messages.
func (a Alert) Text() string {
	if a.Detail == "" {
		return a.Title
	}
	return fmt.Sprintf("%s\n%s", a.Title, a.Detail)
}

// Noop is a Notifier that discards everything. It is the default when no
// channel is configured, so the rest of the app never needs a nil check.
type Noop struct{}

func (Noop) SendText(context.Context, string) error { return nil }
func (Noop) SendAlert(context.Context, Alert) error { return nil }
func (Noop) CanSendFreeForm(context.Context) bool   { return false }
func (Noop) Name() string                           { return "noop" }
