package watch

// Running is the image an app runs now.
type Running struct {
	Name    string   // as it was asked for, such as nginx:1.27
	ID      string   // the image's own ID
	Digests []string // what registries call it
	Keeper  string   // the tool that sets the version and would undo an update, or empty
	Fixed   bool     // it can't be updated from here at all
}

// Usage is what one running app uses.
type Usage struct {
	Memory float64 // percent of its limit
	CPU    float64 // percent of one core; negative when not known yet
}
