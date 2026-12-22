package web

// HoldBackground makes work handlers leave for after the response wait
// until release is called.
func (a *App) HoldBackground() (release func()) {
	gate := make(chan struct{})
	a.bgMu.Lock()
	a.bgGate = gate
	a.bgMu.Unlock()
	return func() {
		a.bgMu.Lock()
		a.bgGate = nil
		a.bgMu.Unlock()
		close(gate)
	}
}

// DemoLocked are the paths a demo site refuses.
func DemoLocked() map[string]bool { return demoLocked }
