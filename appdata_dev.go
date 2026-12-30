//go:build !production

package main

// appDataScopeName separates development builds from the production logbook.
func appDataScopeName() string { return "dev" }

// isDevelopmentBuild reports whether this binary was built without the
// production tag, used for the dev watermark.
func isDevelopmentBuild() bool { return true }
