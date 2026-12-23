package notification

import "context"

type Notifier interface {
	RequestPermission(ctx context.Context) error

	ShowInfo(ctx context.Context, title, body string) error
}

func New() Notifier {
	return newPlatformNotifier()
}
