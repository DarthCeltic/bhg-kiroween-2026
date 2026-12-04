// Package windowsisolation contains Windows-only primitives for a future
// package-isolated BHG broker, including a low-capability AppContainer
// process launcher, a restricted named-pipe endpoint, and an HTTP adapter that
// accepts requests only after exact broker-launched process verification. The
// adapter is not wired into product startup or the development HTTP server and
// does not qualify the production boundary.
package windowsisolation
