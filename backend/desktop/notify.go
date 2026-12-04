package desktop

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// The system notification an agent console raises when it needs the user and the window is not in
// front (AGT-012). Clicking it brings the window back; the renderer then shows the console that
// asked, which it remembered when it sent the notification.
//
// The notification service is started here, on first use, rather than listed in Options.Services:
// it refuses to start without a bundle identifier — `go run`, server mode — and a refused service
// there would stop the application starting at all. Here it only means no notifications.

type notifier struct {
	once    sync.Once
	service *notifications.NotificationService
	err     error
	onClick func()
}

var errNotificationsDenied = errors.New("notifications are turned off for CodeFlow in System Settings")

func (n *notifier) start() error {
	n.once.Do(func() {
		service := notifications.New()
		if err := service.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
			n.err = fmt.Errorf("system notifications unavailable: %w", err)
			return
		}
		// Asked once per run; macOS shows its prompt only the first time and answers from the
		// user's choice afterwards.
		granted, err := service.RequestNotificationAuthorization()
		if err != nil {
			n.err = fmt.Errorf("asking for permission to notify: %w", err)
			return
		}
		if !granted {
			n.err = errNotificationsDenied
			return
		}
		service.OnNotificationResponse(func(result notifications.NotificationResult) {
			if result.Error == nil && n.onClick != nil {
				n.onClick()
			}
		})
		n.service = service
	})
	return n.err
}

func (n *notifier) send(title, body string) error {
	if err := n.start(); err != nil {
		return err
	}
	return n.service.SendNotification(notifications.NotificationOptions{
		// Unique per notification: one with an existing id replaces it, and two agents waiting are
		// two things to answer.
		ID:    "codeflow-" + strconv.FormatInt(time.Now().UnixNano(), 36),
		Title: title,
		Body:  body,
	})
}

// Notify shows a system notification. An error says why none could be shown — no bundle, or the
// user turned them off — and the renderer keeps its in-app signal either way.
func (h *HostService) Notify(title, body string) error {
	return h.notify.send(truncateRunes(title, notificationTextLimit), truncateRunes(body, notificationTextLimit))
}

// notificationTextLimit keeps a runaway console title from becoming a wall of text.
const notificationTextLimit = 200
