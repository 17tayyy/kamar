// Package desktop holds kamar's desktop app for Windows, when kamar is built with it, so that the apps it serves can
// download it and keep themselves up to date.
package desktop

// App is the desktop app for Windows and its version, as built with this kamar; ok is false when kamar was built
// without it.
func App() (exe []byte, version string, ok bool) {
	return windowsApp, windowsVersion, len(windowsApp) > 0
}
