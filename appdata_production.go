//go:build production

package main

// appDataScopeName separates production builds from development builds.
func appDataScopeName() string { return "prod" }

// isDevelopmentBuild reports whether this binary was built without the
// production tag, used for the dev watermark.
func isDevelopmentBuild() bool { return false }
