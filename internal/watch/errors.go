package watch

import "errors"

// ErrNoApp means no host has an app of that name.
var ErrNoApp = errors.New("there is no app of that name on that host")
