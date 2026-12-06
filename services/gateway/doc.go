// Package gateway is the endpoint channel: one-time enrolment, then mTLS
// for heartbeat and certificate rotation. It also wakes kill-switch
// long-polls on the control-plane API. Policy push metrics stay in this package.
package gateway

// Name is the stable service id for later image and deploy names.
const Name = "gateway"
