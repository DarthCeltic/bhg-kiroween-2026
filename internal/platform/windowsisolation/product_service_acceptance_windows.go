//go:build windows && bhgproductacceptance

package windowsisolation

// The disposable packaged-product acceptance build records a service-token
// baseline after it has verified the connected broker under client
// impersonation and reverted to the service token. Release builds omit this
// diagnostic OpenProcess attempt.
const productServiceAcceptanceDiagnosticsEnabled = true
