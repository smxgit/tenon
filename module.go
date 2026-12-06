package tenon

import "fmt"

// Module is a feature switched on with one line in the wiring function,
// such as a.Install(mail.Module(mailFiles)). tenon add writes that line;
// removing it removes the feature.
type Module interface {
	// Install binds the module's configuration and registers its
	// routes, components and health checks. It runs during wiring.
	Install(a *App) error
}

// Install installs m now, during wiring, so that the code after it can
// use what m provides (see [App.Need]). An error does not stop the
// wiring function: it is reported with the other wiring errors and the
// application does not start.
func (a *App) Install(m Module) {
	if err := m.Install(a); err != nil {
		a.installErrs = append(a.installErrs, fmt.Errorf("install %T: %w", m, err))
	}
}
