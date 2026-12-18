package devui

// JobsChanged tells open pages that the application's jobs changed.
func (u *UI) JobsChanged() { u.notify() }
