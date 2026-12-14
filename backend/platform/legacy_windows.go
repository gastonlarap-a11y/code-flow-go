package platform

// LegacyRunning always says no on Windows: Wails holds a named mutex there rather than a file, and
// Windows builds are switched off (README). A move under a running app fails on the open database
// instead, which the start-up stage reports.
func LegacyRunning() bool { return false }
