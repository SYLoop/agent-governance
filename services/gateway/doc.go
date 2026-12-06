// Package gateway is the endpoint-facing edge of policy push and the
// in-process wake path for kill-switch long-polls. The persistent mTLS
// enrolment channel is a later component. This package records push and
// ack through a Controller and updates propagation metrics.
package gateway

// Name is the stable service id for later image and deploy names.
const Name = "gateway"
