package tray

// Options say how the tray serves the settings page and how it opens it.
type Options struct {
	// SettingsAddr is where to serve the settings page. An empty one keeps the on
	// demand loopback server, started when the page is asked for and shut down
	// once idle; a named address is served for as long as the program runs.
	SettingsAddr string
	// AppWindow opens the page in a window of its own with none of the browser
	// chrome around it, instead of a tab in the default browser, so it looks like
	// an application of its own. It is the explicit request for a window and keeps
	// that meaning. Without it a click on the icon asks for the window this build
	// draws itself when it has one and the machine can show it, and for the browser
	// otherwise; see platform.OwnWindowPreferred.
	AppWindow bool
}
